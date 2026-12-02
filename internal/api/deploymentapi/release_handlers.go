package deploymentapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handlers) ListReleases(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRead); !ok {
		return
	}
	pagination := paginationFromQueryWithSort(ctx, map[string]string{"createdAt": "created_at", "status": "status", "revision": "revision"}, "createdAt")
	query := h.host.DBFor(ctx).Model(&model.Release{}).Where("project_id = ?", ctx.Param("projectId"))
	if applicationID := strings.TrimSpace(ctx.Query("applicationId")); applicationID != "" {
		query = query.Where("application_id = ?", applicationID)
	}
	if stage := strings.TrimSpace(ctx.Query("stage")); stage != "" {
		query = query.Joins("join deployment_targets on deployment_targets.id = releases.deployment_target_id").
			Where("deployment_targets.stage = ?", stage).
			Select("releases.*")
	}
	if targetID := strings.TrimSpace(ctx.Query("deploymentTargetId")); targetID != "" {
		query = query.Where("deployment_target_id = ?", targetID)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var releases []model.Release
	if err := query.Order(orderByClause(pagination, map[string]string{
		"createdAt": "created_at",
		"status":    "status",
		"revision":  "revision",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&releases).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	attachReleaseAIDiagnoses(h.host.DBFor(ctx), ctx.Param("projectId"), releases)
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, paginatedResponse(releases, total, pagination))
}

func (h *Handlers) GetRelease(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRead); !ok {
		return
	}
	release, ok := h.findRelease(ctx)
	if !ok {
		return
	}
	releases := []model.Release{release}
	attachReleaseAIDiagnoses(h.host.DBFor(ctx), release.ProjectID, releases)
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, releases[0])
}

func attachReleaseAIDiagnoses(db *gorm.DB, projectID string, releases []model.Release) {
	if db == nil || len(releases) == 0 {
		return
	}
	ids := make([]string, 0, len(releases))
	for _, rel := range releases {
		if rel.Status == "failed" {
			ids = append(ids, rel.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var rows []model.AIDeliveryDiagnosis
	if err := db.Where("project_id = ? AND subject_type = ? AND subject_id IN ?", projectID, model.AIDeliverySubjectRelease, ids).Find(&rows).Error; err != nil || len(rows) == 0 {
		return
	}
	bySubject := make(map[string]model.AIDeliveryDiagnosisView, len(rows))
	for _, row := range rows {
		bySubject[row.SubjectID] = row.ToView()
	}
	for idx := range releases {
		if view, found := bySubject[releases[idx].ID]; found {
			v := view
			releases[idx].AIDiagnosis = &v
		}
	}
}

func (h *Handlers) CreateRelease(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRelease)
	if !ok {
		return
	}
	idempotencyKey, validKey := transport.DeliveryIdempotencyKey(ctx, "release.create")
	if !validKey {
		writeErrorCode(ctx, http.StatusBadRequest, "request.idempotency_key_invalid", "Idempotency-Key must contain 8 to 128 characters")
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	var input releaseInput
	if !bindJSON(ctx, &input) {
		return
	}
	idempotencyRequestHash := transport.DeliveryRequestHash(input)
	if idempotencyKey != "" {
		existing, found, available := h.findReleaseByIdempotency(ctx, user.ID, project.ID, idempotencyKey, idempotencyRequestHash)
		if !available {
			return
		}
		if found {
			ctx.JSON(http.StatusCreated, existing)
			return
		}
	}
	release := releaseFromInput(ctx.Param("projectId"), user.ID, input, "")
	release.IdempotencyKey = idempotencyKey
	release.IdempotencyRequestHash = idempotencyRequestHash
	if !h.validateReleaseForCreate(ctx, &release) {
		return
	}
	if !h.host.EnsureBillingAllowsDeployChange(ctx, project.ID) {
		return
	}
	release.ID = id.New("rel")
	if err := h.host.DBFor(ctx).Create(&release).Error; err != nil {
		if idempotencyKey != "" {
			existing, found, available := h.findReleaseByIdempotency(ctx, user.ID, project.ID, idempotencyKey, idempotencyRequestHash)
			if !available {
				return
			}
			if found {
				ctx.JSON(http.StatusCreated, existing)
				return
			}
		}
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if !h.enqueueDeployRun(ctx.Request.Context(), release) {
		if release.IdempotencyKey != "" {
			writeError(ctx, http.StatusServiceUnavailable, "部署队列暂不可用")
			return
		}
		if err := h.markReleaseDispatchFailed(ctx, release); err != nil {
			writeError(ctx, http.StatusInternalServerError, err.Error())
			return
		}
		writeError(ctx, http.StatusServiceUnavailable, "部署队列暂不可用")
		return
	}
	ctx.JSON(http.StatusCreated, release)
}

func (h *Handlers) RollbackRelease(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRollback)
	if !ok {
		return
	}
	idempotencyKey, validKey := transport.DeliveryIdempotencyKey(ctx, "release.rollback")
	if !validKey {
		writeErrorCode(ctx, http.StatusBadRequest, "request.idempotency_key_invalid", "Idempotency-Key must contain 8 to 128 characters")
		return
	}
	idempotencyRequestHash := transport.DeliveryRequestHash(map[string]string{
		"projectId": project.ID,
		"releaseId": ctx.Param("releaseId"),
	})
	if idempotencyKey != "" {
		existing, found, available := h.findReleaseByIdempotency(ctx, user.ID, project.ID, idempotencyKey, idempotencyRequestHash)
		if !available {
			return
		}
		if found {
			ctx.JSON(http.StatusCreated, existing)
			return
		}
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	source, ok := h.findRelease(ctx)
	if !ok {
		return
	}
	var sourceTarget model.DeploymentTarget
	if err := h.host.DBFor(ctx).First(&sourceTarget, "id = ? and project_id = ? and application_id = ?", source.DeploymentTargetID, source.ProjectID, source.ApplicationID).Error; err != nil {
		writeError(ctx, http.StatusBadRequest, "部署配置不存在或不可用")
		return
	}
	if !h.host.EnsureDeploymentTargetCanMutate(ctx, sourceTarget) {
		return
	}
	if !h.host.EnsureBillingAllowsDeployChange(ctx, project.ID) {
		return
	}
	target, ok := h.findPreviousSuccessfulRelease(ctx, source)
	if !ok {
		return
	}
	revision, err := h.nextReleaseRevision(source, ctx.Request.Context())
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	release := rollbackReleaseFromTarget(source, target, user.ID, revision)
	release.IdempotencyKey = idempotencyKey
	release.IdempotencyRequestHash = idempotencyRequestHash
	release.ID = id.New("rel")
	if err := h.host.DBFor(ctx).Create(&release).Error; err != nil {
		if idempotencyKey != "" {
			existing, found, available := h.findReleaseByIdempotency(ctx, user.ID, project.ID, idempotencyKey, idempotencyRequestHash)
			if !available {
				return
			}
			if found {
				ctx.JSON(http.StatusCreated, existing)
				return
			}
		}
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if !h.enqueueDeployRun(ctx.Request.Context(), release) {
		if release.IdempotencyKey != "" {
			writeError(ctx, http.StatusServiceUnavailable, "部署队列暂不可用")
			return
		}
		if err := h.markReleaseDispatchFailed(ctx, release); err != nil {
			writeError(ctx, http.StatusInternalServerError, err.Error())
			return
		}
		writeError(ctx, http.StatusServiceUnavailable, "部署队列暂不可用")
		return
	}
	ctx.JSON(http.StatusCreated, release)
}

func (h *Handlers) GetReleaseLogs(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentRead); !ok {
		return
	}
	release, ok := h.findRelease(ctx)
	if !ok {
		return
	}
	var log model.ReleaseLog
	err := h.host.DBFor(ctx).First(&log, "release_id = ? and project_id = ?", release.ID, release.ProjectID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		ctx.JSON(http.StatusOK, model.ReleaseLog{
			ReleaseID: release.ID,
			ProjectID: release.ProjectID,
			Content:   "",
		})
		return
	}
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, log)
}

func (h *Handlers) markReleaseDispatchFailed(ctx *gin.Context, release model.Release) error {
	return markReleaseDispatchFailed(h.host.DBFor(ctx), release)
}

// markReleaseDispatchFailed terminates a release whose deploy task could not
// be enqueued. Releases that already left the active states are not touched.
func markReleaseDispatchFailed(db *gorm.DB, release model.Release) error {
	finishedAt := time.Now()
	return db.Model(&model.Release{}).
		Where("id = ? and status in ?", release.ID, model.ReleaseActiveStatuses).
		Updates(map[string]any{
			"status":       "failed",
			"failure_code": model.ReleaseFailureDispatchFailed,
			"message":      "deploy task dispatch failed",
			"finished_at":  &finishedAt,
		}).Error
}
