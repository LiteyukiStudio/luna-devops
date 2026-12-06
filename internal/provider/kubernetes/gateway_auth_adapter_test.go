package kubernetes

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

func newGatewayAuthTestClient(t *testing.T, objects ...runtime.Object) (*Client, *fake.Clientset, *dynamicfake.FakeDynamicClient) {
	t.Helper()
	scheme := runtime.NewScheme()
	dynamicClient := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		gatewayClassGVR:      "GatewayClassList",
		gatewayGVR:           "GatewayList",
		httpRouteGVR:         "HTTPRouteList",
		traefikMiddlewareGVR: "MiddlewareList",
	}, objects...)
	kubeClient := fake.NewSimpleClientset()
	return NewClientForInterfaces(kubeClient, dynamicClient), kubeClient, dynamicClient
}

func TestResolveGatewayAuthAdapter(t *testing.T) {
	if adapter, ok := ResolveGatewayAuthAdapter("traefik"); !ok || adapter.Name() != "traefik" {
		t.Fatalf("ResolveGatewayAuthAdapter(traefik) = (%v, %v), want traefik", adapter, ok)
	}
	if adapter, ok := ResolveGatewayAuthAdapter(""); !ok || adapter.Name() != "traefik" {
		t.Fatalf("ResolveGatewayAuthAdapter(empty) = (%v, %v), want traefik default", adapter, ok)
	}
	if _, ok := ResolveGatewayAuthAdapter("envoy-gateway"); ok {
		t.Fatalf("ResolveGatewayAuthAdapter(envoy-gateway) unexpectedly succeeded")
	}
}

func TestApplyHTTPRouteWithTraefikBasicAuthAndCleanup(t *testing.T) {
	client, kubeClient, dynamicClient := newGatewayAuthTestClient(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("super-secret-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt hash: %v", err)
	}

	spec := HTTPRouteSpec{
		Name:                   "luna-gwr-1",
		Namespace:              "ns-demo",
		ProjectID:              "prj_1",
		ApplicationID:          "app_1",
		DeploymentTargetID:     "dplt_1",
		RouteID:                "gwr_1",
		Host:                   "loki.example.com",
		Path:                   "/",
		PathMatchType:          "PathPrefix",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "loki",
		ServicePort:            3100,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
			BasicAuthUsers:   []string{"ops:" + string(hash)},
		},
	}

	if err := client.ApplyHTTPRoute(context.Background(), spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(basic) error = %v", err)
	}

	authName := gatewayAuthResourceName(spec.Name)
	secret, err := kubeClient.CoreV1().Secrets("ns-demo").Get(context.Background(), authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected basic auth Secret: %v", err)
	}
	if secret.StringData["users"] != "ops:"+string(hash) {
		t.Fatalf("unexpected Secret users payload: %q", secret.StringData["users"])
	}
	if secret.Labels[GatewayRouteIDLabel] != "gwr_1" || secret.Labels[ManagedByLabel] != ManagedByValue {
		t.Fatalf("unexpected Secret labels: %#v", secret.Labels)
	}

	mw, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(context.Background(), authName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected Traefik Middleware: %v", err)
	}
	mwSecret, _, _ := unstructured.NestedString(mw.Object, "spec", "basicAuth", "secret")
	mwRemoveHeader, _, _ := unstructured.NestedBool(mw.Object, "spec", "basicAuth", "removeHeader")
	if mwSecret != authName || !mwRemoveHeader {
		t.Fatalf("unexpected Middleware spec: secret=%q removeHeader=%v", mwSecret, mwRemoveHeader)
	}

	route, err := dynamicClient.Resource(httpRouteGVR).Namespace("ns-demo").Get(context.Background(), spec.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected HTTPRoute: %v", err)
	}
	rules, _, _ := unstructured.NestedSlice(route.Object, "spec", "rules")
	filters, _, _ := unstructured.NestedSlice(rules[0].(map[string]any), "filters")
	if len(filters) != 1 {
		t.Fatalf("expected 1 ExtensionRef filter, got %#v", filters)
	}
	extRef := filters[0].(map[string]any)["extensionRef"].(map[string]any)
	if extRef["group"] != "traefik.io" || extRef["kind"] != "Middleware" || extRef["name"] != authName {
		t.Fatalf("unexpected ExtensionRef: %#v", extRef)
	}

	// Switch back to none -> HTTPRoute loses ExtensionRef and Middleware + Secret are cleaned up.
	spec.Auth.Mode = GatewayAuthModeNone
	spec.Auth.BasicAuthUsers = nil
	if err := client.ApplyHTTPRoute(context.Background(), spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(none) error = %v", err)
	}
	if _, err := dynamicClient.Resource(traefikMiddlewareGVR).Namespace("ns-demo").Get(context.Background(), authName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected Middleware to be deleted, err = %v", err)
	}
	if _, err := kubeClient.CoreV1().Secrets("ns-demo").Get(context.Background(), authName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected Secret to be deleted, err = %v", err)
	}
}

func TestTraefikBasicAuthFailClosedWhenEmptyUsers(t *testing.T) {
	client, kubeClient, _ := newGatewayAuthTestClient(t)
	spec := HTTPRouteSpec{
		Name:                   "luna-gwr-empty",
		Namespace:              "ns-demo",
		RouteID:                "gwr_empty",
		Host:                   "tempo.example.com",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "tempo",
		ServicePort:            3200,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
			BasicAuthUsers:   nil,
		},
	}

	if err := client.ApplyHTTPRoute(context.Background(), spec); err != nil {
		t.Fatalf("ApplyHTTPRoute(basic empty) error = %v", err)
	}
	secret, err := kubeClient.CoreV1().Secrets("ns-demo").Get(context.Background(), gatewayAuthResourceName(spec.Name), metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected fail-closed Secret: %v", err)
	}
	payload := secret.StringData["users"]
	if !strings.HasPrefix(payload, lockedBasicAuthUser+":$2") {
		t.Fatalf("expected locked bcrypt entry, got %q", payload)
	}
}

func TestTraefikAuthAdapterRejectsUnmanagedSecretOverwrite(t *testing.T) {
	client, kubeClient, _ := newGatewayAuthTestClient(t)
	authName := gatewayAuthResourceName("luna-gwr-conflict")
	if _, err := kubeClient.CoreV1().Secrets("ns-demo").Create(context.Background(), &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      authName,
			Namespace: "ns-demo",
			Labels:    map[string]string{"app": "user-owned"},
		},
	}, metav1.CreateOptions{}); err != nil {
		t.Fatalf("seed unmanaged secret: %v", err)
	}

	err := client.ApplyHTTPRoute(context.Background(), HTTPRouteSpec{
		Name:                   "luna-gwr-conflict",
		Namespace:              "ns-demo",
		RouteID:                "gwr_conflict",
		Host:                   "prom.example.com",
		ParentGatewayName:      "luna-gateway",
		ParentGatewayNamespace: "kube-system",
		ServiceName:            "prom",
		ServicePort:            9090,
		Auth: GatewayAuthSpec{
			GatewayClassName: "traefik",
			Mode:             GatewayAuthModeBasic,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "not managed") {
		t.Fatalf("expected ownership protection error, got %v", err)
	}

	if err := verifyGatewayAuthOwnership("Secret", map[string]string{ManagedByLabel: ManagedByValue, GatewayRouteIDLabel: "gwr_1"}, ""); err == nil || !strings.Contains(err.Error(), "route id is required") {
		t.Fatalf("expected fail-closed error for empty routeID, got %v", err)
	}
}
