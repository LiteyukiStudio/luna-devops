package deploymentapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/applicationapi"
	runtimeapi "github.com/LiteyukiStudio/devops/internal/api/runtimeapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/resourceidentifier"
	"github.com/LiteyukiStudio/devops/internal/runtimecluster"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func (h *Handlers) ListDeploymentTargets(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	_, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRead)
	if !ok {
		return
	}
	app, ok := h.host.FindApplication(ctx)
	if !ok {
		return
	}
	var targets []model.DeploymentTarget
	query := h.host.DBFor(ctx).Model(&model.DeploymentTarget{}).Where("project_id = ? and application_id = ?", app.ProjectID, app.ID)
	query = applyExactDeploymentTargetStageFilter(ctx, query)
	query = applySearch(ctx, query, "name", "source_branch", "image_repository", "image_tag")
	pagination := paginationFromQueryWithSort(ctx, map[string]string{"name": "name", "createdAt": "created_at"}, "createdAt")
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := deploymentTargetPageQuery(query, pagination).Find(&targets).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.attachDeploymentTargetHookBindings(targets, ctx.Request.Context()); err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	mountsByTarget, err := h.deploymentTargetVolumeMountsByTarget(ctx.Request.Context(), targets)
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.observeDeploymentTargets(ctx.Request.Context(), project, targets)
	ctx.JSON(http.StatusOK, paginatedResponse(deploymentTargetResponses(targets, mountsByTarget), total, pagination))
}

func applyExactDeploymentTargetStageFilter(ctx *gin.Context, query *gorm.DB) *gorm.DB {
	if stage, present := ctx.GetQuery("stage"); present {
		return query.Where("stage = ?", stage)
	}
	return query
}

func deploymentTargetPageQuery(query *gorm.DB, pagination paginationParams) *gorm.DB {
	return query.Order(orderByClause(pagination, map[string]string{
		"name":      "name",
		"createdAt": "created_at",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset())
}

func (h *Handlers) CreateDeploymentTarget(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentUpdate)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	app, ok := h.host.FindApplication(ctx)
	if !ok {
		return
	}
	if !applicationCanMutate(app) {
		writeErrorCode(ctx, http.StatusConflict, "application.delete_in_progress", "应用正在删除中，不能新增部署配置")
		return
	}
	var input deploymentTargetInput
	if !bindJSON(ctx, &input) {
		return
	}
	if !h.host.EnsureBillingAllowsDeployChange(ctx, project.ID) {
		return
	}
	input.Enabled = true
	stage, validStage := normalizePublicStage(input.Stage)
	if !validStage {
		writeDeploymentStageInvalid(ctx, "stage", "deployment stage must be dev, test, staging, or prod")
		return
	}
	if err := resourceidentifier.Validate(stage, stageIdentifierMinLength, stageIdentifierMaxLength); err != nil {
		writeDeploymentStageInvalid(ctx, "stage", err.Error())
		return
	}
	if !h.ensureDeploymentStageAvailable(ctx, app.ID, stage, "") {
		return
	}
	targetID := id.New("dplt")
	kubernetesName := resourceidentifier.DeploymentTargetName(app.Identifier, stage)
	target, dataVolumes, secretMutation, ok := h.deploymentTargetFromInput(ctx, user, app, input, targetID, kubernetesName, nil, "")
	if !ok {
		return
	}
	buildEnvironment, ok := h.host.DeploymentBuildEnvironmentFromInput(ctx, user, project.ID, target.ID, input, nil)
	if !ok {
		return
	}
	changes, err := h.persistDeploymentTargetWithAfterPersist(target, dataVolumes, input.BuildHookBindings, buildEnvironment, nil, true, func(tx *gorm.DB, _ model.DeploymentTarget) error {
		return h.applyRuntimeSecretsInTx(ctx.Request.Context(), tx, user, &target, secretMutation)
	}, ctx.Request.Context())
	if errors.Is(err, errDeploymentStageExists) {
		writeErrorCode(ctx, http.StatusConflict, "deployment.stage_exists", "deployment stage already exists in this application")
		return
	} else if writeDeploymentTargetSecretError(ctx, err) {
		return
	} else if err != nil {
		h.auditDeploymentVolumeMountFailure(ctx.Request.Context(), user.ID, changes, err)
		if volume.ErrorCode(err) != "" {
			writeVolumeError(ctx, err)
		} else {
			writeError(ctx, http.StatusBadRequest, err.Error())
		}
		return
	}
	h.auditDeploymentVolumeMountChanges(ctx.Request.Context(), user.ID, target, changes)
	target, _ = h.deploymentTargetWithHookBindings(target, ctx.Request.Context())
	target = h.observeDeploymentTarget(ctx.Request.Context(), project, target)
	mountsByTarget, err := h.deploymentTargetVolumeMountsByTarget(ctx.Request.Context(), []model.DeploymentTarget{target})
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusCreated, deploymentTargetResponseFromModel(target, mountsByTarget[target.ID]))
}

func (h *Handlers) UpdateDeploymentTarget(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentUpdate)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	app, ok := h.host.FindApplication(ctx)
	if !ok {
		return
	}
	if !applicationCanMutate(app) {
		writeErrorCode(ctx, http.StatusConflict, "application.delete_in_progress", "应用正在删除中，不能修改部署配置")
		return
	}
	var existing model.DeploymentTarget
	if err := h.host.DBFor(ctx).First(&existing, "id = ? and project_id = ? and application_id = ?", ctx.Param("targetId"), app.ProjectID, app.ID).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "deployment target not found")
		return
	}
	if !h.host.EnsureDeploymentTargetCanMutate(ctx, existing) {
		return
	}
	var input deploymentTargetInput
	if !bindJSON(ctx, &input) {
		return
	}
	if !deploymentTargetInputStopsWorkload(input) && !h.host.EnsureBillingAllowsDeployChange(ctx, project.ID) {
		return
	}
	if strings.TrimSpace(input.Stage) != strings.TrimSpace(existing.Stage) {
		writeErrorCode(ctx, http.StatusConflict, "deployment.stage_immutable", "deployment stage cannot be changed")
		return
	}
	target, dataVolumes, secretMutation, ok := h.deploymentTargetFromInput(ctx, user, app, input, existing.ID, existing.KubernetesName, decodeSecretRefs(existing.SecretFiles), existing.RuntimeConfigRefs)
	if !ok {
		return
	}
	target.CreatedBy = existing.CreatedBy
	target.CreatedAt = existing.CreatedAt
	// Stage is immutable and may use an internal sys-* value for platform-managed
	// components. Keep the persisted value authoritative instead of passing it
	// through the public-stage normalizer used by create requests.
	target.Stage = existing.Stage
	target.SecretRefs = existing.SecretRefs
	target.PreviousReplicas = nextPreviousReplicas(existing.Replicas, existing.PreviousReplicas, target.Replicas)
	preserveSystemIdentity, ok := h.shouldPreserveSystemComponentServiceAccount(ctx, project, existing, target.ClusterID)
	if !ok {
		return
	}
	if preserveSystemIdentity {
		target.ServiceAccountName = existing.ServiceAccountName
		target.AutomountServiceAccountToken = existing.AutomountServiceAccountToken
	}
	existingBuildEnvironment, err := h.host.FindBuildEnvironmentConfig(h.host.DBFor(ctx), model.BuildEnvironmentScopeDeployment, target.ID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	buildEnvironment, ok := h.host.DeploymentBuildEnvironmentFromInput(ctx, user, project.ID, target.ID, input, &existingBuildEnvironment)
	if !ok {
		return
	}
	scaleOutcome := deploymentTargetScaleOutcome{}
	changes, err := h.saveDeploymentTargetWithAfterPersist(target, dataVolumes, input.BuildHookBindings, buildEnvironment, func(tx *gorm.DB, current model.DeploymentTarget) error {
		// 先在事务内完成加密配置与名称唯一性校验，再执行副本伸缩这一外部副作用。
		if err := h.applyRuntimeSecretsInTx(ctx.Request.Context(), tx, user, &target, secretMutation); err != nil {
			return err
		}
		if current.Replicas == target.Replicas {
			return nil
		}
		scaleOutcome.attempted = true
		var scaleErr error
		scaleOutcome.workloadFound, scaleErr = h.scaleDeploymentTargetReplicas(ctx.Request.Context(), project, current, target.Replicas)
		return scaleErr
	}, ctx.Request.Context())
	if errors.Is(err, errDeploymentTargetInternalHasRoutes) {
		writeErrorCode(ctx, http.StatusConflict, "deployment_target.internal_has_routes", "remove the gateway routes of this deployment target before making it internal")
		return
	}
	if writeDeploymentTargetSecretError(ctx, err) {
		return
	}
	if err != nil {
		var scaleErr *deploymentTargetScaleError
		if errors.As(err, &scaleErr) {
			h.host.AuditWithContext(user.ID, "deployment_target.scale", target.ID, false, scaleErr.Error(), ctx.Request.Context())
			writeDeploymentTargetScaleError(ctx, scaleErr)
			return
		}
		h.auditDeploymentVolumeMountFailure(ctx.Request.Context(), user.ID, changes, err)
		if volume.ErrorCode(err) != "" {
			writeVolumeError(ctx, err)
		} else {
			writeError(ctx, http.StatusBadRequest, err.Error())
		}
		return
	}
	if scaleOutcome.attempted {
		message := "workload_not_found"
		if scaleOutcome.workloadFound {
			if target.Replicas == 0 {
				message = "scaled_to_zero"
			} else {
				message = "scaled_to_positive"
			}
		}
		h.host.AuditWithContext(user.ID, "deployment_target.scale", target.ID, true, message, ctx.Request.Context())
	}
	h.auditDeploymentVolumeMountChanges(ctx.Request.Context(), user.ID, target, changes)
	h.reconcileNetworkPolicyAfterTargetUpdate(
		ctx.Request.Context(), h.host.DBFor(ctx), user.ID, project.ID, target,
		existing.InternalOnly != target.InternalOnly,
		strings.TrimSpace(existing.ClusterID) != strings.TrimSpace(target.ClusterID),
	)
	target, _ = h.deploymentTargetWithHookBindings(target, ctx.Request.Context())
	target = h.observeDeploymentTarget(ctx.Request.Context(), project, target)
	mountsByTarget, err := h.deploymentTargetVolumeMountsByTarget(ctx.Request.Context(), []model.DeploymentTarget{target})
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, deploymentTargetResponseFromModel(target, mountsByTarget[target.ID]))
}

func (h *Handlers) shouldPreserveSystemComponentServiceAccount(ctx *gin.Context, project model.Project, existing model.DeploymentTarget, nextClusterID string) (bool, bool) {
	if strings.TrimSpace(project.SystemKey) != "platform" || strings.TrimSpace(existing.ServiceAccountName) == "" {
		return false, true
	}
	clusterID := strings.TrimSpace(nextClusterID)
	if clusterID == "" || clusterID != strings.TrimSpace(existing.ClusterID) {
		return false, true
	}
	var installation model.SystemComponentInstallation
	err := h.host.DBFor(ctx).First(
		&installation,
		"project_id = ? and application_id = ? and deployment_target_id = ? and runtime_cluster_id = ?",
		project.ID,
		existing.ApplicationID,
		existing.ID,
		clusterID,
	).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, true
	}
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return false, false
	}
	return true, true
}

func (h *Handlers) ensureDeploymentStageAvailable(ctx *gin.Context, applicationID, stage, excludeTargetID string) bool {
	query := h.host.DBFor(ctx).Select("id", "delete_status").
		Where("application_id = ? and stage = ?", applicationID, stage)
	if strings.TrimSpace(excludeTargetID) != "" {
		query = query.Where("id <> ?", excludeTargetID)
	}
	var existing model.DeploymentTarget
	if err := query.First(&existing).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return true
	} else if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return false
	}
	writeDeploymentStageConflict(ctx, existing.DeleteStatus)
	return false
}

func writeDeploymentStageConflict(ctx *gin.Context, deleteStatus string) {
	switch strings.TrimSpace(deleteStatus) {
	case "deleting":
		writeErrorCode(ctx, http.StatusConflict, "deployment.stage_delete_in_progress", "同阶段部署配置正在删除，资源清理完成后才能复用")
	case "delete_failed":
		writeErrorCode(ctx, http.StatusConflict, "deployment.stage_delete_failed", "同阶段部署配置上次删除失败，请先完成资源清理")
	default:
		writeErrorCode(ctx, http.StatusConflict, "deployment.stage_exists", "deployment stage already exists in this application")
	}
}

func requireInteractiveSession(ctx *gin.Context) bool {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ctx.GetHeader("Authorization"))), "bearer ") {
		writeErrorCode(ctx, http.StatusForbidden, "auth.interactive_session_required", "该操作需要使用交互式登录会话")
		return false
	}
	if _, err := ctx.Cookie(sessionCookieName); err != nil {
		writeErrorKey(ctx, http.StatusUnauthorized, requestLanguage(ctx), "auth.session.missing")
		return false
	}
	return true
}

func (h *Handlers) RestartDeploymentTarget(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRestart)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	app, ok := h.host.FindApplication(ctx)
	if !ok {
		return
	}
	if !applicationCanMutate(app) {
		writeErrorCode(ctx, http.StatusConflict, "application.delete_in_progress", "应用正在删除中，不能重启部署")
		return
	}
	var target model.DeploymentTarget
	if err := h.host.DBFor(ctx).First(&target, "id = ? and project_id = ? and application_id = ?", ctx.Param("targetId"), app.ProjectID, app.ID).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "deployment target not found")
		return
	}
	if !h.host.EnsureDeploymentTargetCanMutate(ctx, target) {
		return
	}
	client, namespace, ok := h.kubernetesClientForDeploymentTarget(ctx, project, target, "运行集群不可用，无法重启部署")
	if !ok {
		return
	}
	requestCtx, cancel := context.WithTimeout(ctx.Request.Context(), 10*time.Second)
	defer cancel()
	resourceName := deploymentTargetResourceName(target)
	if err := client.RestartDeployment(requestCtx, namespace, resourceName); err != nil {
		h.host.AuditWithContext(user.ID, "deployment_target.restart", target.ID, false, err.Error(), ctx.Request.Context())
		if apierrors.IsNotFound(err) {
			writeError(ctx, http.StatusNotFound, "运行 Deployment 不存在，请先完成一次部署")
			return
		}
		writeError(ctx, http.StatusBadGateway, "部署重启失败，请检查运行集群状态")
		return
	}
	h.host.AuditWithContext(user.ID, "deployment_target.restart", target.ID, true, resourceName, ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}

// deploymentTargetDeleteEnqueueFailedCode 标记清理任务未能投递导致的删除失败，前端按此码显示本地化原因。
const deploymentTargetDeleteEnqueueFailedCode = "deployment_target.delete_enqueue_failed"

func (h *Handlers) DeleteDeploymentTarget(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentDelete)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	app, ok := h.host.FindApplication(ctx)
	if !ok {
		return
	}
	var target model.DeploymentTarget
	if err := h.host.DBFor(ctx).First(&target, "id = ? and project_id = ? and application_id = ?", ctx.Param("targetId"), app.ProjectID, app.ID).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "deployment target not found")
		return
	}
	if !h.host.DeleteStatusCanStart(target.DeleteStatus) {
		writeError(ctx, http.StatusConflict, "部署配置正在删除中，请等待资源清理完成")
		return
	}
	volumeChanges, enqueueFailed, err := h.initiateDeploymentTargetDelete(ctx.Request.Context(), h.host.DBFor(ctx), user, target)
	if err != nil {
		if applicationapi.WriteServiceBindingInUseError(ctx, err) {
			return
		}
		if h.host.IsResourceDeleteAlreadyStarted(err) {
			writeErrorCode(ctx, http.StatusConflict, "deployment_target.delete_in_progress", "部署配置正在删除中，请等待资源清理完成")
			return
		}
		h.auditDeploymentVolumeMountFailure(ctx.Request.Context(), user.ID, volumeChanges, err)
		if volume.ErrorCode(err) != "" {
			writeVolumeError(ctx, err)
		} else {
			writeError(ctx, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if enqueueFailed {
		writeErrorCode(ctx, http.StatusServiceUnavailable, deploymentTargetDeleteEnqueueFailedCode, "deployment target cleanup task enqueue failed")
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (h *Handlers) reconcileNetworkPolicyAfterTargetUpdate(
	ctx context.Context,
	db *gorm.DB,
	userID, projectID string,
	target model.DeploymentTarget,
	internalChanged, clusterChanged bool,
) {
	if internalChanged {
		h.host.AuditWithContext(userID, "deployment_target.internal_only", target.ID, true, fmt.Sprintf("internalOnly=%t", target.InternalOnly), ctx)
		// 内部服务决定网关能否访问该部署配置的 Pod，变化后立即重新下发网络策略。
		h.host.EnqueueNetworkPolicyProjectReconcile(ctx, projectID)
	}
	if clusterChanged {
		// 跨项目共享只在提供方部署配置所在集群渲染，换集群后双方都要在新旧集群重新下发，
		// 新集群上是否需要批准也随之重新判断。
		// 部署配置已保存：查询失败时记录并交给 5 分钟周期同步，不把已成功的更新报成失败。
		peers, err := runtimecluster.SharePeerProjectIDs(db, "deployment_target_id = ?", target.ID)
		if err != nil {
			slog.WarnContext(ctx, "network share peers lookup failed", "event.name", "network_share.peer_lookup_failed", "error", err)
		}
		for _, peerProjectID := range peers {
			h.host.EnqueueNetworkPolicyProjectReconcile(ctx, peerProjectID)
		}
	}
}

func (h *Handlers) initiateDeploymentTargetDelete(
	ctx context.Context,
	db *gorm.DB,
	user model.User,
	target model.DeploymentTarget,
) (volumeChanges deploymentVolumeMountChanges, enqueueFailed bool, err error) {
	if txErr := db.Transaction(func(tx *gorm.DB) error {
		// 排他锁与创建服务关系时对目标部署配置加的共享锁互斥：入站关系检查和进入 deleting 是同一个原子判断。
		var locked model.DeploymentTarget
		if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
			Select("id").
			First(&locked, "id = ? and project_id = ?", target.ID, target.ProjectID).Error; err != nil {
			return err
		}
		if err := applicationapi.EnsureNoIncomingServiceBindingsTx(tx, target.ProjectID, target.ApplicationID, target.ID); err != nil {
			return err
		}
		if err := h.host.MarkResourceDeleting(tx, &model.DeploymentTarget{}, target.ID); err != nil {
			return err
		}
		if err := tx.Model(&model.DeploymentTarget{}).Where("id = ?", target.ID).Update("delete_code", "").Error; err != nil {
			return err
		}
		if err := h.host.MarkDeploymentTargetGatewayRoutesDeleting(tx, target); err != nil {
			return err
		}
		var syncErr error
		volumeChanges, syncErr = syncDeploymentTargetVolumeMounts(ctx, tx, target, nil)
		return syncErr
	}); txErr != nil {
		return volumeChanges, false, txErr
	}
	h.auditDeploymentVolumeMountChanges(ctx, user.ID, target, volumeChanges)
	if !h.host.EnqueueResourceCleanup(ctx, "deployment_target", target.ID, target.ProjectID, user.ID) {
		const message = "deployment target cleanup task enqueue failed"
		_ = h.host.MarkResourceDeleteFailed(db, &model.DeploymentTarget{}, target.ID, message)
		_ = db.Model(&model.DeploymentTarget{}).Where("id = ?", target.ID).Update("delete_code", deploymentTargetDeleteEnqueueFailedCode).Error
		_ = h.host.MarkDeploymentTargetGatewayRoutesDeleteFailed(db, target, message)
		h.host.AuditWithContext(user.ID, "deployment.delete", target.ID, false, "cleanup_enqueue_failed", ctx)
		return volumeChanges, true, nil
	}
	h.host.AuditWithContext(user.ID, "deployment.delete", target.ID, true, "cleanup_queued", ctx)
	return volumeChanges, false, nil
}

// deploymentTargetSecretError 标记保存事务中由加密配置导致的失败，便于映射为稳定错误码。
type deploymentTargetSecretError struct{ err error }

func (e *deploymentTargetSecretError) Error() string { return e.err.Error() }
func (e *deploymentTargetSecretError) Unwrap() error { return e.err }

// applyRuntimeSecretsInTx 在保存事务内应用统一键值表的加密操作，并把最新引用回写到响应使用的 target。
// 即使没有加密操作也会执行，以校验普通配置不会与已有密钥同名。
func (h *Handlers) applyRuntimeSecretsInTx(ctx context.Context, tx *gorm.DB, user model.User, target *model.DeploymentTarget, input runtimeapi.RuntimeSecretMutationInput) error {
	encoded, err := h.host.ApplyDeploymentTargetRuntimeSecretsTx(ctx, tx, user, target.ProjectID, target.ApplicationID, target.ID, input)
	if err != nil {
		return &deploymentTargetSecretError{err: err}
	}
	target.SecretRefs = encoded
	return nil
}

func writeDeploymentTargetSecretError(ctx *gin.Context, err error) bool {
	var secretErr *deploymentTargetSecretError
	if !errors.As(err, &secretErr) {
		return false
	}
	runtimeapi.WriteRuntimeSecretMutationError(ctx, "deployment_target", secretErr.err)
	return true
}
