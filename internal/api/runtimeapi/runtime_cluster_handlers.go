package runtimeapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/observation"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/runtimecluster"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *Handlers) ListRuntimeClusters(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	visibility, ok := resolveListVisibility(ctx, user)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(ctx.Query("projectId"))

	var clusters []model.RuntimeCluster
	query := h.host.DBFor(ctx).Model(&model.RuntimeCluster{})
	var visible bool
	query, visible = h.host.ApplyScopedResourceListVisibility(ctx, query, scopedResourceRuntimeCluster, user, projectID, visibility)
	if !visible {
		return
	}
	query = applyRuntimeClusterSearch(ctx, query, user)
	pagination := paginationFromQueryWithSort(ctx, map[string]string{
		"name": "name", "scope": "scope", "createdAt": "created_at",
	}, "createdAt")
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := query.Order(orderByClause(pagination, map[string]string{
		"name":      "name",
		"scope":     "scope",
		"createdAt": "created_at",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&clusters).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	for index := range clusters {
		response, err := h.runtimeClusterResponseForUser(user, clusters[index], ctx.Request.Context())
		if err != nil {
			writeProjectAuthorizationError(ctx, err)
			return
		}
		clusters[index] = response
	}
	h.observeRuntimeClusters(ctx.Request.Context(), clusters)
	ctx.JSON(http.StatusOK, paginatedResponse(clusters, total, pagination))
}

func (h *Handlers) CreateRuntimeCluster(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var input runtimeClusterInput
	if !bindJSON(ctx, &input) {
		return
	}
	clusterID := id.New("clu")
	cluster, flattenedKubeconfig, ok := h.runtimeClusterFromInput(ctx, user, input, clusterID, nil)
	if !ok {
		return
	}
	auditMetadata := runtimeClusterSafeAuditMetadata(model.RuntimeCluster{}, cluster, strings.TrimSpace(input.Kubeconfig) != "")
	persisted, err := h.createRuntimeClusterWithDefault(cluster, flattenedKubeconfig, user.ID, ctx.Request.Context())
	if err != nil {
		auditWithSafeMetadata(h, user.ID, "runtime_cluster.create", cluster.ID, false, runtimeClusterPersistenceAuditMessage(err), auditMetadata, ctx.Request.Context())
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	auditWithSafeMetadata(h, user.ID, "runtime_cluster.create", persisted.ID, true, "", auditMetadata, ctx.Request.Context())
	h.host.EnqueueNetworkPolicyProbe(ctx.Request.Context(), persisted.ID)
	persisted, err = h.runtimeClusterResponseForUser(user, persisted, ctx.Request.Context())
	if err != nil {
		writeProjectAuthorizationError(ctx, err)
		return
	}
	ctx.JSON(http.StatusCreated, h.observeRuntimeCluster(ctx.Request.Context(), persisted))
}

func (h *Handlers) UpdateRuntimeCluster(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var existing model.RuntimeCluster
	if err := h.host.DBFor(ctx).First(&existing, "id = ?", ctx.Param("clusterId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "runtime cluster not found")
		return
	}
	if !runtimecluster.IsActive(existing) {
		writeErrorCode(ctx, http.StatusConflict, "runtime_cluster.not_active", "runtime cluster is not active")
		return
	}
	if !h.host.CanManageScopedResourceByID(ctx, user, existing.Scope, existing.OwnerRef, scopedResourceRuntimeCluster, existing.ID, "无权维护该运行集群") {
		return
	}
	var input runtimeClusterInput
	if !bindJSON(ctx, &input) {
		return
	}
	if strings.TrimSpace(input.Kubeconfig) != "" && !h.canReplaceRuntimeClusterKubeconfig(user, existing) {
		writeError(ctx, http.StatusForbidden, "只有创建者或平台管理员可以替换 kubeconfig")
		return
	}
	next, flattenedKubeconfig, ok := h.runtimeClusterFromInput(ctx, user, input, existing.ID, &existing)
	if !ok {
		return
	}
	kubeconfigReplaced := strings.TrimSpace(input.Kubeconfig) != ""
	previous, updated, grantsPruned, networkChanged, forwardAuthChanged, err := h.updateRuntimeClusterWithDefault(existing.ID, next, flattenedKubeconfig, kubeconfigReplaced, user.ID, ctx.Request.Context())
	if err != nil {
		if previous.ID == "" {
			previous = existing
		}
		auditMetadata := runtimeClusterSafeAuditMetadata(previous, next, kubeconfigReplaced)
		auditWithSafeMetadata(h, user.ID, "runtime_cluster.update", existing.ID, false, runtimeClusterPersistenceAuditMessage(err), auditMetadata, ctx.Request.Context())
		if errors.Is(err, errRuntimeClusterNotActive) {
			writeErrorCode(ctx, http.StatusConflict, "runtime_cluster.not_active", "runtime cluster is not active")
			return
		}
		if errors.Is(err, errRuntimeClusterInUse) {
			writeErrorCode(ctx, http.StatusConflict, "runtime_cluster.in_use", "runtime cluster is referenced by active deployment targets or project volumes")
			return
		}
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	auditMetadata := runtimeClusterSafeAuditMetadata(previous, updated, kubeconfigReplaced)
	auditWithSafeMetadata(h, user.ID, "runtime_cluster.update", updated.ID, true, "", auditMetadata, ctx.Request.Context())
	if networkChanged || grantsPruned {
		// 立即重新下发项目空间网络策略；入队失败时由 Worker 周期同步兜底。
		h.host.EnqueueNetworkPolicyReconcile(ctx.Request.Context(), updated.ID)
	}
	if forwardAuthChanged {
		h.reconcileClusterForwardAuthRoutes(ctx.Request.Context(), updated, user.ID)
	}
	if kubeconfigReplaced {
		// 换了集群凭据可能换了集群，重新探测 NetworkPolicy 执行能力；失败时由周期探测兜底。
		h.host.EnqueueNetworkPolicyProbe(ctx.Request.Context(), updated.ID)
	}
	updated, err = h.runtimeClusterResponseForUser(user, updated, ctx.Request.Context())
	if err != nil {
		writeProjectAuthorizationError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, h.observeRuntimeCluster(ctx.Request.Context(), updated))
}

func applyRuntimeClusterSearch(ctx *gin.Context, query *gorm.DB, user model.User) *gorm.DB {
	keyword := strings.TrimSpace(ctx.Query("search"))
	if keyword == "" {
		return query
	}
	escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(keyword)
	pattern := "%" + escaped + "%"
	nameCondition := "LOWER(runtime_clusters.name) LIKE LOWER(?) ESCAPE '\\'"
	endpointCondition := "LOWER(runtime_clusters.endpoint) LIKE LOWER(?) ESCAPE '\\'"
	if authz.IsPlatformAdmin(user.Role) {
		return query.Where("("+nameCondition+" OR "+endpointCondition+")", pattern, pattern)
	}

	managePolicy, ok := authz.ProjectPolicyForAction(authz.ActionProjectManage)
	if !ok {
		return query.Where(nameCondition, pattern)
	}
	inspectableCondition := `(runtime_clusters.scope = 'user' AND runtime_clusters.owner_ref = ?) OR (` +
		`runtime_clusters.scope = 'project' AND EXISTS (` +
		`SELECT 1 FROM scoped_resource_project_bindings AS runtime_cluster_bindings ` +
		`JOIN project_members AS runtime_cluster_members ON runtime_cluster_members.project_id = runtime_cluster_bindings.project_id ` +
		`WHERE runtime_cluster_bindings.resource_type = ? AND runtime_cluster_bindings.resource_id = runtime_clusters.id ` +
		`AND runtime_cluster_members.user_id = ? AND runtime_cluster_members.role IN ?))`
	return query.Where("("+nameCondition+" OR (("+inspectableCondition+") AND "+endpointCondition+"))",
		pattern, user.ID, scopedResourceRuntimeCluster, user.ID, managePolicy.AllowedRoles, pattern)
}

func runtimeClusterSafeAuditMetadata(previous, cluster model.RuntimeCluster, kubeconfigUpdated bool) runtimeClusterAuditMetadata {
	return runtimeClusterAuditMetadata{
		Scope: cluster.Scope, IsDefault: cluster.IsDefault,
		ProjectCount: len(normalizeStringList(cluster.ProjectIDs)), KubeconfigUpdated: kubeconfigUpdated,
		BuildEgressMode: cluster.BuildEgressMode,
		BuildPrivateEgressChanged: previous.BuildPrivateEgressCIDRs != cluster.BuildPrivateEgressCIDRs ||
			previous.BuildPrivateEgressPorts != cluster.BuildPrivateEgressPorts,
		NetworkBlockedChanged: previous.NetworkBlockedCIDRs != cluster.NetworkBlockedCIDRs,
	}
}

func runtimeClusterPersistenceAuditMessage(_ error) string {
	return "persist_failed"
}

func (h *Handlers) DeleteRuntimeCluster(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var cluster model.RuntimeCluster
	if err := h.host.DBFor(ctx).First(&cluster, "id = ?", ctx.Param("clusterId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "runtime cluster not found")
		return
	}
	if !h.host.CanManageScopedResourceByID(ctx, user, cluster.Scope, cluster.OwnerRef, scopedResourceRuntimeCluster, cluster.ID, "无权维护该运行集群") {
		return
	}
	if !h.host.DeleteStatusCanStart(cluster.DeleteStatus) {
		writeErrorCode(ctx, http.StatusConflict, "runtime_cluster.delete_in_progress", "runtime cluster deletion is already in progress")
		return
	}
	if err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		var locked model.RuntimeCluster
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, "id = ?", cluster.ID).Error; err != nil {
			return err
		}
		targetCount, volumeCount, err := runtimeClusterReferenceCounts(tx, locked)
		if err != nil {
			return err
		}
		if targetCount > 0 || volumeCount > 0 {
			return errRuntimeClusterInUse
		}
		return h.host.MarkResourceDeleting(tx, &model.RuntimeCluster{}, locked.ID)
	}); err != nil {
		if errors.Is(err, errRuntimeClusterInUse) {
			writeErrorCode(ctx, http.StatusConflict, "runtime_cluster.in_use", "runtime cluster is referenced by active deployment targets or project volumes")
			return
		}
		if h.host.ResourceDeleteAlreadyStarted(err) {
			writeErrorCode(ctx, http.StatusConflict, "runtime_cluster.delete_in_progress", "runtime cluster deletion is already in progress")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.host.EnqueueResourceCleanup(ctx.Request.Context(), "runtime_cluster", cluster.ID, "", user.ID) {
		_ = h.host.MarkResourceDeleteFailed(h.host.DBFor(ctx), &model.RuntimeCluster{}, cluster.ID, "资源清理任务投递失败，请稍后重试")
		h.host.AuditWithContext(user.ID, "runtime_cluster.delete", cluster.ID, false, "cleanup_enqueue_failed", ctx.Request.Context())
		writeErrorCode(ctx, http.StatusServiceUnavailable, "runtime_cluster.cleanup_enqueue_failed", "failed to enqueue runtime cluster cleanup")
		return
	}
	h.host.AuditWithContext(user.ID, "runtime_cluster.delete", cluster.ID, true, "cleanup_queued", ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}

func runtimeClusterReferenceCounts(db *gorm.DB, cluster model.RuntimeCluster) (int64, int64, error) {
	targetCount, volumeCount, err := runtimecluster.ActiveProjectReferenceCounts(db, cluster.ID)
	if err != nil {
		return 0, 0, err
	}
	if cluster.Scope == "global" {
		defaultCluster, err := runtimecluster.ResolveForTarget(db, "")
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, 0, err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) || defaultCluster.ID == cluster.ID {
			var implicitTargetCount int64
			if err := db.Model(&model.DeploymentTarget{}).
				Joins("join projects on projects.id = deployment_targets.project_id and projects.deleted_at is null").
				Where("cluster_id = ''").
				Count(&implicitTargetCount).Error; err != nil {
				return 0, 0, err
			}
			targetCount += implicitTargetCount
		}
	}
	return targetCount, volumeCount, nil
}

func (h *Handlers) TestRuntimeCluster(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var cluster model.RuntimeCluster
	if err := runtimecluster.ActiveScope(h.host.DBFor(ctx)).First(&cluster, "id = ?", ctx.Param("clusterId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "runtime cluster not found")
		return
	}
	if !h.host.CanUseScopedResourceByID(user, cluster.Scope, cluster.OwnerRef, scopedResourceRuntimeCluster, cluster.ID, ctx.Request.Context()) {
		writeErrorCode(ctx, http.StatusForbidden, "runtime_cluster.forbidden", "无权测试该运行集群")
		return
	}
	cluster, err := h.runtimeClusterResponseForUser(user, cluster, ctx.Request.Context())
	if err != nil {
		writeProjectAuthorizationError(ctx, err)
		return
	}
	cluster = h.observeRuntimeCluster(ctx.Request.Context(), cluster)
	switch cluster.Status {
	case observation.StatusNotConfigured:
		writeErrorCode(ctx, http.StatusBadRequest, cluster.ObservationCode, "运行集群缺少可用的 kubeconfig")
	case observation.StatusUnavailable:
		writeErrorCode(ctx, http.StatusBadGateway, cluster.ObservationCode, "无法连接运行集群")
	default:
		// 连接正常时，集群维护者顺带重新探测 NetworkPolicy 执行能力；Worker 对同一集群 10 分钟内只探测一次。
		if canManage, err := h.host.CanInspectScopedResourceConfigByID(user, cluster.Scope, cluster.OwnerRef, scopedResourceRuntimeCluster, cluster.ID, ctx.Request.Context()); err == nil && canManage {
			h.host.EnqueueNetworkPolicyProbe(ctx.Request.Context(), cluster.ID)
		}
		ctx.JSON(http.StatusOK, cluster)
	}
}

func (h *Handlers) DeleteRuntimeClusterResource(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var cluster model.RuntimeCluster
	if err := runtimecluster.ActiveScope(h.host.DBFor(ctx)).First(&cluster, "id = ?", ctx.Param("clusterId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "runtime cluster not found")
		return
	}
	if !h.host.CanManageScopedResourceByID(ctx, user, cluster.Scope, cluster.OwnerRef, scopedResourceRuntimeCluster, cluster.ID, "无权维护该集群资源") {
		return
	}
	kubeconfig := h.secrets.ResolveContext(ctx.Request.Context(), cluster.KubeconfigRef)
	if strings.TrimSpace(kubeconfig) == "" {
		writeError(ctx, http.StatusBadRequest, "运行集群缺少 kubeconfig，无法维护资源")
		return
	}
	client, err := kubeprovider.NewClientFromKubeconfig(kubeconfig)
	if err != nil {
		writeError(ctx, http.StatusBadRequest, "运行集群 kubeconfig 无效")
		return
	}
	kind := strings.TrimSpace(ctx.Query("resourceKind"))
	namespace := strings.TrimSpace(ctx.Query("namespace"))
	name := strings.TrimSpace(ctx.Query("name"))
	if !validRuntimeResourceKind(kind) {
		writeRuntimeResourceArgumentError(ctx, "cluster.resource_kind_invalid", "resourceKind", runtimeResourceKinds)
		return
	}
	if name == "" {
		writeErrorCode(ctx, http.StatusBadRequest, "cluster.resource_name_required", "resource name is required")
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx.Request.Context(), 10*time.Second)
	defer cancel()
	snapshot, err := client.GetManagedResource(requestCtx, kind, namespace, name)
	if err != nil {
		writeError(ctx, http.StatusBadGateway, "集群资源读取失败，请确认资源仍存在且归属平台管理")
		return
	}
	if !h.canManageClusterResourceSnapshot(ctx, user, snapshot) {
		return
	}
	if err := client.DeleteManagedResource(requestCtx, kind, namespace, name); err != nil {
		writeError(ctx, http.StatusBadGateway, "集群资源删除失败，请确认资源仍存在且归属平台管理")
		return
	}
	h.host.AuditWithContext(user.ID, "runtime_cluster_resource.delete", cluster.ID, true, strings.Join([]string{kind, namespace, name}, "/"), ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}
