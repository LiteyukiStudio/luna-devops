package gatewayapi

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/observation"
	dnsprovider "github.com/LiteyukiStudio/devops/internal/provider/dns"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/resourcename"
	"github.com/LiteyukiStudio/devops/internal/runtimecluster"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

const gatewayObservationTimeout = 8 * time.Second

type gatewayRouteClusterClient struct {
	client            *kubeprovider.Client
	cluster           model.RuntimeCluster
	kubeconfigMissing bool
	invalidKubeconfig bool
}

type gatewayRouteObservationBatch struct {
	projectsByID       map[string]model.Project
	targetsByKey       map[string]model.DeploymentTarget
	clustersByRef      map[string]model.RuntimeCluster
	clientsByClusterID map[string]gatewayRouteClusterClient
	projectsErr        error
	targetsErr         error
	clustersErr        error
}

func gatewayRouteTargetKey(projectID, targetID string) string {
	return projectID + "\x00" + targetID
}

func (h *Handlers) prepareGatewayRouteObservationBatch(ctx context.Context, routes []model.GatewayRoute, includeDisabledAccessURL bool) *gatewayRouteObservationBatch {
	batch := &gatewayRouteObservationBatch{
		projectsByID:       make(map[string]model.Project),
		targetsByKey:       make(map[string]model.DeploymentTarget),
		clustersByRef:      make(map[string]model.RuntimeCluster),
		clientsByClusterID: make(map[string]gatewayRouteClusterClient),
	}
	if len(routes) == 0 {
		return batch
	}

	projectIDSet := make(map[string]struct{}, len(routes))
	projectIDs := make([]string, 0, len(routes))
	targetIDSet := make(map[string]struct{}, len(routes))
	targetIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		if !route.Enabled && !includeDisabledAccessURL {
			continue
		}
		if route.ProjectID != "" {
			if _, ok := projectIDSet[route.ProjectID]; !ok {
				projectIDSet[route.ProjectID] = struct{}{}
				projectIDs = append(projectIDs, route.ProjectID)
			}
		}
		if route.DeploymentTargetID != "" {
			if _, ok := targetIDSet[route.DeploymentTargetID]; !ok {
				targetIDSet[route.DeploymentTargetID] = struct{}{}
				targetIDs = append(targetIDs, route.DeploymentTargetID)
			}
		}
	}

	db := h.host.DBWithContext(ctx)
	if len(projectIDs) > 0 {
		var projects []model.Project
		if err := db.Where("id in ?", projectIDs).Find(&projects).Error; err != nil {
			batch.projectsErr = err
		} else {
			for _, project := range projects {
				batch.projectsByID[project.ID] = project
			}
		}
	}
	if len(targetIDs) > 0 {
		var targets []model.DeploymentTarget
		if err := db.Where("id in ?", targetIDs).Find(&targets).Error; err != nil {
			batch.targetsErr = err
		} else {
			clusterIDs := make([]string, 0, len(targets))
			for _, target := range targets {
				batch.targetsByKey[gatewayRouteTargetKey(target.ProjectID, target.ID)] = target
				clusterIDs = append(clusterIDs, target.ClusterID)
			}
			clustersByRef, err := runtimecluster.ResolveForTargets(db, clusterIDs)
			if err != nil {
				batch.clustersErr = err
			} else {
				batch.clustersByRef = clustersByRef
			}
		}
	}

	// 只为启用路由实际涉及的集群解析 kubeconfig 并构造单次请求复用的 K8s client。
	if batch.targetsErr == nil && batch.clustersErr == nil {
		for _, route := range routes {
			if !route.Enabled {
				continue
			}
			target, ok := batch.targetsByKey[gatewayRouteTargetKey(route.ProjectID, route.DeploymentTargetID)]
			if !ok {
				continue
			}
			cluster, ok := batch.clustersByRef[strings.TrimSpace(target.ClusterID)]
			if !ok {
				continue
			}
			if _, exists := batch.clientsByClusterID[cluster.ID]; exists {
				continue
			}
			entry := gatewayRouteClusterClient{cluster: cluster}
			kubeconfig := ""
			if strings.TrimSpace(cluster.KubeconfigRef) != "" {
				kubeconfig = strings.TrimSpace(h.secrets.ResolveContext(ctx, cluster.KubeconfigRef))
			}
			if kubeconfig == "" {
				entry.kubeconfigMissing = true
			} else if client, err := kubeprovider.NewClientFromKubeconfig(kubeconfig); err != nil {
				entry.invalidKubeconfig = true
			} else {
				entry.client = client
			}
			batch.clientsByClusterID[cluster.ID] = entry
		}
	}
	return batch
}

func (h *Handlers) observeGatewayRoutes(ctx context.Context, routes []model.GatewayRoute) []model.GatewayRoute {
	batch := h.prepareGatewayRouteObservationBatch(ctx, routes, false)
	observed := h.observeGatewayRoutesWith(ctx, routes, func(ctx context.Context, route model.GatewayRoute) model.GatewayRoute {
		return h.observeGatewayRouteWithBatch(ctx, route, batch)
	})
	return h.observeExternalCertificatesBatch(ctx, observed)
}

// observeGatewayRouteStatuses 只读取 HTTPRoute 状态，不探测 DNS 与证书，供只需要就绪计数的聚合视图使用。
func (h *Handlers) observeGatewayRouteStatuses(ctx context.Context, routes []model.GatewayRoute) []model.GatewayRoute {
	batch := h.prepareGatewayRouteObservationBatch(ctx, routes, false)
	return h.observeGatewayRoutesWith(ctx, routes, func(ctx context.Context, route model.GatewayRoute) model.GatewayRoute {
		probeCtx, cancel := context.WithTimeout(ctx, gatewayObservationTimeout)
		defer cancel()
		route, _, _ = h.observeGatewayRouteStatusWithBatch(probeCtx, route, batch)
		return route
	})
}

// observeGatewayRouteDiagnostics 实时读取 HTTPRoute 状态、TLS 证书状态并计算 AccessURL，
// 不执行外部 CNAME DNS 网络探测，供项目与部署诊断聚合接口使用。
func (h *Handlers) observeGatewayRouteDiagnostics(ctx context.Context, routes []model.GatewayRoute) []model.GatewayRoute {
	batch := h.prepareGatewayRouteObservationBatch(ctx, routes, true)
	observed := h.observeGatewayRoutesWith(ctx, routes, func(ctx context.Context, route model.GatewayRoute) model.GatewayRoute {
		probeCtx, cancel := context.WithTimeout(ctx, gatewayObservationTimeout)
		defer cancel()
		if batch.targetsErr == nil && batch.clustersErr == nil {
			if target, ok := batch.targetsByKey[gatewayRouteTargetKey(route.ProjectID, route.DeploymentTargetID)]; ok {
				if cluster, found := batch.clustersByRef[strings.TrimSpace(target.ClusterID)]; found {
					route.AccessURL = gatewayRouteAccessURL(route, h.gatewayPublicScheme(cluster), h.gatewayPublicPort(cluster))
				}
			}
		}
		route, probe, observed := h.observeGatewayRouteStatusWithBatch(probeCtx, route, batch)
		if !observed {
			return route
		}
		if probe == nil {
			route.CertificateStatus = gatewayRouteCertificateFallback(route)
			return route
		}
		if strings.TrimSpace(route.AccessURL) == "" {
			route.AccessURL = gatewayRouteAccessURL(route, h.gatewayPublicScheme(probe.cluster), h.gatewayPublicPort(probe.cluster))
		}
		observeGatewayRouteCertificate(probeCtx, probe.client, probe.cluster, probe.namespace, probe.resourceName, &route)
		return route
	})
	return h.observeExternalCertificatesBatch(ctx, observed)
}

func (h *Handlers) observeGatewayRoutesWith(ctx context.Context, routes []model.GatewayRoute, observe func(context.Context, model.GatewayRoute) model.GatewayRoute) []model.GatewayRoute {
	const concurrency = 6
	result := append([]model.GatewayRoute(nil), routes...)
	guard := make(chan struct{}, concurrency)
	var wait sync.WaitGroup
	for index := range result {
		index := index
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case guard <- struct{}{}:
				defer func() { <-guard }()
			case <-ctx.Done():
				result[index] = unavailableGatewayRoute(result[index], "gateway_route.observation_cancelled")
				return
			}
			result[index] = observe(ctx, result[index])
		}()
	}
	wait.Wait()
	return result
}

func (h *Handlers) observeGatewayRouteWithBatch(ctx context.Context, route model.GatewayRoute, batch *gatewayRouteObservationBatch) model.GatewayRoute {
	probeCtx, cancel := context.WithTimeout(ctx, gatewayObservationTimeout)
	defer cancel()
	route, probe, observed := h.observeGatewayRouteStatusWithBatch(probeCtx, route, batch)
	if !observed {
		return route
	}
	route.DNSStatus = observeGatewayRouteDNS(ctx, route)
	if probe == nil {
		route.CertificateStatus = gatewayRouteCertificateFallback(route)
		return route
	}
	observeGatewayRouteCertificate(probeCtx, probe.client, probe.cluster, probe.namespace, probe.resourceName, &route)
	return route
}

// gatewayRouteStatusProbe 是读取 HTTPRoute 状态时建立的集群连接，完整观察复用它继续读取证书。
type gatewayRouteStatusProbe struct {
	client       *kubeprovider.Client
	namespace    string
	resourceName string
	cluster      model.RuntimeCluster
}

// observeGatewayRouteStatusWithBatch 读取访问入口的 HTTPRoute 状态。observed 为 false 表示入口停用或无法观察，
// DNS 与证书状态已按终态填写；probe 为 nil 表示运行集群未配置，无法继续读取证书。
func (h *Handlers) observeGatewayRouteStatusWithBatch(ctx context.Context, route model.GatewayRoute, batch *gatewayRouteObservationBatch) (model.GatewayRoute, *gatewayRouteStatusProbe, bool) {
	observedAt := time.Now().UTC()
	route.ObservedAt = &observedAt
	if !route.Enabled {
		route.Status = "disabled"
		route.DNSStatus = "disabled"
		route.CertificateStatus = "disabled"
		return route, nil, false
	}

	if batch.projectsErr != nil {
		return unavailableGatewayRoute(route, "gateway_route.project_reference_unavailable"), nil, false
	}
	project, ok := batch.projectsByID[route.ProjectID]
	if !ok {
		return unavailableGatewayRoute(route, "gateway_route.project_reference_unavailable"), nil, false
	}
	if batch.targetsErr != nil || batch.clustersErr != nil {
		return unavailableGatewayRoute(route, "gateway_route.runtime_cluster_unavailable"), nil, false
	}

	target, ok := batch.targetsByKey[gatewayRouteTargetKey(route.ProjectID, route.DeploymentTargetID)]
	if !ok {
		route.Status = observation.StatusNotConfigured
		route.ObservationCode = "gateway_route.runtime_cluster_not_configured"
		return route, nil, true
	}
	cluster, found := batch.clustersByRef[strings.TrimSpace(target.ClusterID)]
	if !found {
		route.Status = observation.StatusNotConfigured
		route.ObservationCode = "gateway_route.runtime_cluster_not_configured"
		return route, nil, true
	}
	entry := batch.clientsByClusterID[cluster.ID]

	if strings.TrimSpace(route.TLSMode) != "external" {
		route.CertificateIssuerKind = gatewayRouteCertificateIssuerKind(cluster)
		route.CertificateIssuerName = strings.TrimSpace(cluster.GatewayCertIssuerName)
	} else {
		route.CertificateIssuerKind = ""
		route.CertificateIssuerName = ""
	}

	if entry.kubeconfigMissing {
		route.Status = observation.StatusNotConfigured
		route.ObservationCode = "gateway_route.kubeconfig_not_configured"
		return route, nil, true
	}
	if entry.invalidKubeconfig || entry.client == nil {
		return unavailableGatewayRoute(route, "gateway_route.invalid_kubeconfig"), nil, false
	}

	namespace := h.host.RuntimeProjectNamespace(project)
	resourceName := resourcename.GatewayRoute(route.ID)
	snapshot, err := entry.client.GetHTTPRouteStatus(ctx, namespace, resourceName)
	switch {
	case apierrors.IsNotFound(err):
		route.Status = observation.StatusNotFound
		route.ObservationCode = "gateway_route.http_route_not_found"
	case err != nil:
		route.Status = observation.StatusUnavailable
		route.ObservationCode = "gateway_route.http_route_unavailable"
	default:
		route.Status = gatewayRouteStatusFromSummary(snapshot.Summary)
		route.RouteSummary = snapshot.Summary
		route.Conditions = gatewayRouteConditions(snapshot.Conditions)
	}
	return route, &gatewayRouteStatusProbe{client: entry.client, cluster: cluster, namespace: namespace, resourceName: resourceName}, true
}

func unavailableGatewayRoute(route model.GatewayRoute, code string) model.GatewayRoute {
	observedAt := time.Now().UTC()
	route.Status = observation.StatusUnavailable
	route.DNSStatus = observation.StatusUnavailable
	route.CertificateStatus = gatewayRouteCertificateFallback(route)
	route.ObservationCode = code
	route.ObservedAt = &observedAt
	return route
}

func gatewayRouteStatusFromSummary(summary string) string {
	switch strings.ToLower(strings.TrimSpace(summary)) {
	case "accepted", "ready", "active":
		return observation.StatusReady
	case "pending", "progressing":
		return observation.StatusProgressing
	case "failed", "rejected":
		return observation.StatusDegraded
	default:
		return observation.StatusUnknown
	}
}

func gatewayRouteConditions(conditions []kubeprovider.RouteConditionSnapshot) []model.RouteCondition {
	result := make([]model.RouteCondition, 0, len(conditions))
	for _, condition := range conditions {
		result = append(result, model.RouteCondition{
			Type:               condition.Type,
			Status:             condition.Status,
			Reason:             condition.Reason,
			Message:            condition.Message,
			ObservedGeneration: condition.ObservedGeneration,
		})
	}
	return result
}

func observeGatewayRouteDNS(ctx context.Context, route model.GatewayRoute) string {
	if strings.TrimSpace(route.CNAMEName) == "" || strings.TrimSpace(route.CNAMETarget) == "" {
		return observation.StatusNotConfigured
	}
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := dnsprovider.CheckCNAME(probeCtx, dnsprovider.NewNetResolver(), route.CNAMEName, route.CNAMETarget)
	if err == nil {
		return "verified"
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return observation.StatusUnavailable
	}
	return "failed"
}

func observeGatewayRouteCertificate(
	ctx context.Context,
	client *kubeprovider.Client,
	cluster model.RuntimeCluster,
	projectNamespace string,
	resourceName string,
	route *model.GatewayRoute,
) {
	if route == nil {
		return
	}
	if route.TLSMode != "http-challenge" {
		route.CertificateStatus = gatewayRouteCertificateFallback(*route)
		return
	}
	namespace := firstNonEmpty(
		strings.TrimSpace(cluster.GatewayCertificateNamespace),
		strings.TrimSpace(cluster.GatewayNamespace),
		projectNamespace,
	)
	snapshot, err := client.GetCertificateSnapshot(ctx, namespace, resourceName)
	switch {
	case apierrors.IsNotFound(err):
		route.CertificateStatus = observation.StatusNotFound
		route.CertificateMessage = ""
	case err != nil:
		route.CertificateStatus = observation.StatusUnavailable
		route.CertificateMessage = ""
	default:
		route.CertificateStatus = snapshot.Phase
		route.CertificateMessage = snapshot.Message
		route.CertificateNotAfter = snapshot.NotAfter
	}
}

func gatewayRouteCertificateFallback(route model.GatewayRoute) string {
	switch route.TLSMode {
	case "http-only":
		return "disabled"
	case "manual-cert":
		return "manual"
	case "external":
		return observation.StatusNotConfigured
	default:
		return observation.StatusUnavailable
	}
}

func gatewayRouteCertificateIssuerKind(cluster model.RuntimeCluster) string {
	if strings.EqualFold(strings.TrimSpace(cluster.GatewayCertIssuerKind), "Issuer") {
		return "Issuer"
	}
	return "ClusterIssuer"
}
