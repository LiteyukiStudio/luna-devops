package kubernetes

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
	clientset "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type NamespaceManager interface {
	Ping(ctx context.Context) error
	EnsureNamespace(ctx context.Context, name string, labels map[string]string) error
	ClusterNodeAddresses(ctx context.Context) ([]string, error)
	ProbeNetworkPolicyEnforcement(ctx context.Context, image string, clusterID string) (NetworkPolicyProbeResult, error)
	ListProjectNamespaces(ctx context.Context) (map[string]string, error)
	SyncWorkloadNetworkPolicies(ctx context.Context, namespace string, desired []networkingv1.NetworkPolicy) error
	WorkloadNetworkPolicyState(ctx context.Context, namespace string, desired []networkingv1.NetworkPolicy) (string, error)
	EnsureGatewayTrafficProbeAccess(ctx context.Context, spec GatewayTrafficProbeSpec) error
	PreflightApplicationResources(ctx context.Context, spec ApplicationResourcesSpec) error
	ApplyApplicationRuntimeConfig(ctx context.Context, spec ApplicationResourcesSpec) error
	ApplyApplicationResources(ctx context.Context, spec ApplicationResourcesSpec) error
	ScaleApplicationWorkload(ctx context.Context, spec ApplicationResourcesSpec, replicas int32) error
	RunHookJob(ctx context.Context, spec HookJobSpec) (HookJobResult, error)
	GetDeploymentSnapshot(ctx context.Context, namespace, name string) (DeploymentSnapshot, error)
	GetWorkloadSnapshot(ctx context.Context, namespace, name, workloadType string) (DeploymentSnapshot, error)
	ObserveClusterRuntimeUsage(ctx context.Context) (ClusterRuntimeUsageSnapshot, error)
	DetectGatewayAPISupport(ctx context.Context) error
	EnsureGateway(ctx context.Context, spec GatewaySpec) error
	ApplyHTTPRoute(ctx context.Context, spec HTTPRouteSpec) error
	DeleteHTTPRoute(ctx context.Context, namespace, name string) error
	CleanupGatewayAuth(ctx context.Context, gatewayClassName, namespace, routeName, routeID string) error
	GetHTTPRouteStatus(ctx context.Context, namespace, name string) (HTTPRouteStatusSnapshot, error)
	GetServiceBackendSnapshot(ctx context.Context, namespace, name string, servicePort int32) (ServiceBackendSnapshot, error)
	ApplyCertificate(ctx context.Context, spec CertificateSpec) error
	GetCertificateSnapshot(ctx context.Context, namespace, name string) (CertificateSnapshot, error)
	ReleaseGatewayCertificate(ctx context.Context, release GatewayCertificateRelease) (GatewayCertificateReleaseResult, error)
	HasManagedHTTPRoutes(ctx context.Context) (bool, error)
	ListManagedResources(ctx context.Context, options ResourceListOptions) ([]ResourceSnapshot, error)
	DeleteManagedResource(ctx context.Context, kind string, namespace string, name string) error
}

type Client struct {
	client             clientset.Interface
	dynamic            dynamic.Interface
	restConfig         *rest.Config
	nodeSummaryFetcher func(ctx context.Context, nodeName string) ([]byte, error)
	nodeSummaryTimeout time.Duration
}

func NewClientFromKubeconfig(kubeconfig string) (*Client, error) {
	config, err := SafeRESTConfigFromKubeconfig(kubeconfig)
	if err != nil {
		return nil, err
	}
	return NewClientForConfig(config)
}

func NewClientForConfig(config *rest.Config) (*Client, error) {
	config = InstrumentRESTConfig(config)
	client, err := clientset.NewForConfig(config)
	if err != nil {
		return nil, err
	}
	dynamicClient, err := dynamic.NewForConfig(config)
	if err != nil {
		return nil, err
	}
	return &Client{client: client, dynamic: dynamicClient, restConfig: rest.CopyConfig(config)}, nil
}

func NewClientForInterface(client clientset.Interface) *Client {
	return &Client{client: client}
}

func NewClientForInterfaces(client clientset.Interface, dynamicClient dynamic.Interface) *Client {
	return &Client{client: client, dynamic: dynamicClient}
}

func NewClientWithNodeSummaryFetcher(client clientset.Interface, fetcher func(ctx context.Context, nodeName string) ([]byte, error)) *Client {
	return &Client{client: client, nodeSummaryFetcher: fetcher}
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.client.Discovery().ServerVersion()
	return err
}

func (c *Client) EnsureNamespace(ctx context.Context, name string, labels map[string]string) error {
	name = strings.TrimSpace(name)
	if errs := validation.IsDNS1123Label(name); len(errs) > 0 {
		return fmt.Errorf("invalid namespace %q: %s", name, strings.Join(errs, "; "))
	}

	namespaces := c.client.CoreV1().Namespaces()
	existing, err := namespaces.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = namespaces.Create(ctx, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name:   name,
				Labels: labels,
			},
		}, metav1.CreateOptions{})
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
		// 同一项目空间的多个发布可能并发创建命名空间；被抢先创建时按已存在处理，继续校验归属与标签。
		existing, err = namespaces.Get(ctx, name, metav1.GetOptions{})
	}
	if err != nil {
		return err
	}
	if err := ensureResourceOwnership("Namespace", existing, labels); err != nil {
		return err
	}

	changed := false
	if existing.Labels == nil {
		existing.Labels = map[string]string{}
	}
	for key, value := range labels {
		if strings.TrimSpace(key) == "" || existing.Labels[key] == value {
			continue
		}
		existing.Labels[key] = value
		changed = true
	}
	if !changed {
		return nil
	}
	_, err = namespaces.Update(ctx, existing, metav1.UpdateOptions{})
	return err
}
