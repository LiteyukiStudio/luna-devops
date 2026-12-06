package runtimeapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/externalcert"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/runtimecluster"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) runtimeClusterForDeploymentTarget(ctx *gin.Context, target model.DeploymentTarget) (model.RuntimeCluster, bool) {
	cluster, err := runtimecluster.ResolveForTarget(h.host.DBFor(ctx), target.ClusterID)
	if err != nil {
		writeError(ctx, http.StatusNotFound, "runtime cluster not found")
		return cluster, false
	}
	return cluster, true
}

func (h *Handlers) runtimeClusterForProjectUse(ctx *gin.Context, user model.User, projectID string, clusterID string) (model.RuntimeCluster, bool) {
	clusterID = strings.TrimSpace(clusterID)
	if clusterID == "" {
		return model.RuntimeCluster{}, true
	}
	var cluster model.RuntimeCluster
	if err := runtimecluster.ActiveScope(h.host.DBFor(ctx)).First(&cluster, "id = ?", clusterID).Error; err != nil {
		writeError(ctx, http.StatusBadRequest, "运行集群不存在")
		return cluster, false
	}
	if canUseRuntimeClusterForProject(user, cluster, projectID, h.host.ScopedResourceProjectIDs(scopedResourceRuntimeCluster, cluster.ID, ctx.Request.Context())) {
		return cluster, true
	}
	writeErrorCode(ctx, http.StatusForbidden, "runtime_cluster.forbidden", "无权使用该运行集群")
	return cluster, false
}

// defaultRuntimeClusterID is the cluster an empty deployment target cluster
// reference resolves to; empty when none applies.
func (h *Handlers) defaultRuntimeClusterID(ctx context.Context) string {
	cluster, err := runtimecluster.ResolveForTarget(h.host.DBWithContext(ctx), "")
	if err != nil {
		return ""
	}
	return cluster.ID
}

func canUseRuntimeClusterForProject(user model.User, cluster model.RuntimeCluster, projectID string, boundProjectIDs []string) bool {
	if authz.IsPlatformAdmin(user.Role) {
		return true
	}
	switch normalizeOwnerScope(cluster.Scope) {
	case "global":
		return true
	case "project":
		for _, boundProjectID := range boundProjectIDs {
			if boundProjectID == projectID {
				return true
			}
		}
	case "user":
		return cluster.OwnerRef == user.ID
	}
	return false
}

func deploymentTargetNamespace(project model.Project, target model.DeploymentTarget) string {
	return runtimeProjectNamespace(project)
}

func runtimeProjectNamespace(project model.Project) string {
	return strings.TrimSpace(project.KubernetesNamespace)
}

func (h *Handlers) runtimeClusterResponseForUser(user model.User, cluster model.RuntimeCluster, ctx context.Context) (model.RuntimeCluster, error) {
	cluster.ProjectIDs = h.host.ScopedResourceProjectIDs(scopedResourceRuntimeCluster, cluster.ID, ctx)
	cluster.GatewayDomainSuffixes = runtimecluster.DecodeGatewayDomainSuffixes(cluster.GatewayDomainSuffixesRaw)
	cluster.KubeconfigSet = cluster.KubeconfigRef != ""
	cluster.Kubeconfig = ""
	cluster.GatewayExternalCertScope = externalcert.NormalizeScope(cluster.GatewayExternalCertScope)
	cluster.GatewayExternalCertSecretSet = strings.TrimSpace(cluster.GatewayExternalCertSecretRef) != ""
	canInspect, err := h.host.CanInspectScopedResourceConfigByID(user, cluster.Scope, cluster.OwnerRef, scopedResourceRuntimeCluster, cluster.ID, ctx)
	if err != nil {
		return model.RuntimeCluster{}, err
	}
	if !canInspect {
		cluster.Endpoint = ""
		cluster.GatewayExternalCertBaseURL = ""
		cluster.GatewayForwardAuthBaseURL = ""
	}
	return cluster, nil
}

func (h *Handlers) canReplaceRuntimeClusterKubeconfig(user model.User, cluster model.RuntimeCluster) bool {
	return user.Role == authz.PlatformRoleAdmin || cluster.CreatedBy == user.ID
}

func (h *Handlers) canInspectClusterResourceProject(ctx *gin.Context, user model.User, projectID string) bool {
	if user.Role == authz.PlatformRoleAdmin {
		return true
	}
	if _, ok := h.host.FindProjectForCurrentUserByID(ctx, projectID); ok {
		return true
	}
	return false
}

func (h *Handlers) canInspectClusterResourceSnapshot(ctx *gin.Context, user model.User, item kubeprovider.ResourceSnapshot) bool {
	if user.Role == authz.PlatformRoleAdmin {
		return true
	}
	if strings.TrimSpace(item.ProjectID) == "" {
		writeError(ctx, http.StatusForbidden, "无权查看无项目空间归属的集群资源")
		return false
	}
	return h.canInspectClusterResourceProject(ctx, user, item.ProjectID)
}

func (h *Handlers) canManageClusterResourceSnapshot(ctx *gin.Context, user model.User, item kubeprovider.ResourceSnapshot) bool {
	if user.Role == authz.PlatformRoleAdmin {
		return true
	}
	if strings.TrimSpace(item.ProjectID) == "" {
		writeError(ctx, http.StatusForbidden, "无权维护无项目空间归属的集群资源")
		return false
	}
	if _, _, ok := h.host.AuthorizeProjectByID(ctx, item.ProjectID, authz.ActionClusterManage); ok {
		return true
	}
	return false
}

func (h *Handlers) filterClusterResourceSnapshots(ctx *gin.Context, user model.User, items []kubeprovider.ResourceSnapshot, visibility projectservice.ListVisibility, projectID string) []kubeprovider.ResourceSnapshot {
	projectID = strings.TrimSpace(projectID)
	if visibility == projectservice.ListVisibilityAll && projectID == "" {
		return items
	}
	allowed := make(map[string]bool)
	if projectID != "" {
		allowed[projectID] = true
	} else {
		for _, visibleProjectID := range h.host.ProjectIDsForUser(ctx.Request.Context(), user.ID) {
			allowed[visibleProjectID] = true
		}
	}
	filtered := make([]kubeprovider.ResourceSnapshot, 0, len(items))
	for _, item := range items {
		if allowed[strings.TrimSpace(item.ProjectID)] {
			filtered = append(filtered, item)
		}
	}
	return filtered
}
