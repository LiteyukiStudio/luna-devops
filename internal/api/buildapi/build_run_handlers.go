package buildapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errBuildRunNotCancelable = errors.New("build run is not cancelable")
var errBuildQueueUnavailable = errors.New("构建任务队列未配置")

func (h *Handlers) ListBuildRuns(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionBuildRead); !ok {
		return
	}
	pagination := paginationFromQueryWithSort(ctx, map[string]string{
		"createdAt": "created_at", "status": "status", "sourceCommit": "source_commit",
		"sourceBranch": "source_branch", "triggerType": "trigger_type", "createdBy": "created_by",
	}, "createdAt")
	query := h.host.DBFor(ctx).Where("project_id = ?", ctx.Param("projectId"))
	if applicationID := strings.TrimSpace(ctx.Query("applicationId")); applicationID != "" {
		query = query.Where("application_id = ?", applicationID)
	}
	if targetID := strings.TrimSpace(ctx.Query("deploymentTargetId")); targetID != "" {
		query = query.Where("deployment_target_id = ?", targetID)
	}
	if status := strings.TrimSpace(ctx.Query("status")); status != "" && buildRunStatusAllowed(status) {
		query = query.Where("status = ?", status)
	}
	if triggerType := strings.TrimSpace(ctx.Query("triggerType")); triggerType != "" && buildRunTriggerAllowed(triggerType) {
		query = query.Where("trigger_type = ?", triggerType)
	}
	if branch := strings.TrimSpace(ctx.Query("sourceBranch")); branch != "" {
		query = query.Where("source_branch = ?", branch)
	}
	if actor := strings.TrimSpace(ctx.Query("createdBy")); actor != "" {
		query = query.Where("created_by = ?", actor)
	}
	query = applySearch(ctx, query, "id", "status", "trigger_type", "source_branch", "source_tag", "source_commit", "target_repository", "image_ref", "created_by")
	var runs []model.BuildRun
	var total int64
	if err := query.Model(&model.BuildRun{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := buildRunPageQuery(query, pagination).Find(&runs).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	attachBuildRunAIDiagnoses(h.host.DBFor(ctx), ctx.Param("projectId"), runs)
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, paginatedResponse(runs, total, pagination))
}

func buildRunPageQuery(query *gorm.DB, pagination paginationParams) *gorm.DB {
	return query.Order(orderByClause(pagination, map[string]string{
		"createdAt":    "created_at",
		"status":       "status",
		"sourceCommit": "source_commit",
		"sourceBranch": "source_branch",
		"triggerType":  "trigger_type",
		"createdBy":    "created_by",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset())
}

func (h *Handlers) GetBuildRun(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionBuildRead); !ok {
		return
	}
	run, ok := h.findBuildRun(ctx)
	if !ok {
		return
	}
	runs := []model.BuildRun{run}
	attachBuildRunAIDiagnoses(h.host.DBFor(ctx), run.ProjectID, runs)
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, runs[0])
}

func attachBuildRunAIDiagnoses(db *gorm.DB, projectID string, runs []model.BuildRun) {
	if db == nil || len(runs) == 0 {
		return
	}
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		if r.Status == "failed" || r.Status == "timeout" {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	var rows []model.AIDeliveryDiagnosis
	if err := db.Where("project_id = ? AND subject_type = ? AND subject_id IN ?", projectID, model.AIDeliverySubjectBuildRun, ids).Find(&rows).Error; err != nil || len(rows) == 0 {
		return
	}
	bySubject := make(map[string]model.AIDeliveryDiagnosisView, len(rows))
	for _, row := range rows {
		bySubject[row.SubjectID] = row.ToView()
	}
	for idx := range runs {
		if view, found := bySubject[runs[idx].ID]; found {
			v := view
			runs[idx].AIDiagnosis = &v
		}
	}
}

func buildRunStatusAllowed(status string) bool {
	switch status {
	case "queued", "running", "succeeded", "failed", "canceled", "timeout":
		return true
	default:
		return false
	}
}

func buildRunCancelable(status string) bool {
	return status == "queued" || status == "running"
}

func buildRunTerminal(status string) bool {
	return status == "succeeded" || status == "failed" || status == "canceled" || status == "timeout"
}

func buildRunTriggerAllowed(triggerType string) bool {
	switch triggerType {
	case "manual", "webhook", "push", "tag", "api", "retry":
		return true
	default:
		return false
	}
}

func (h *Handlers) TriggerBuildRun(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionBuildTrigger)
	if !ok || !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	idempotencyKey, validKey := transport.DeliveryIdempotencyKey(ctx, "build.trigger")
	if !validKey {
		writeErrorCode(ctx, http.StatusBadRequest, "request.idempotency_key_invalid", "Idempotency-Key must contain 8 to 128 characters")
		return
	}
	var input buildRunInput
	if !bindJSON(ctx, &input) {
		return
	}
	idempotencyRequestHash := transport.DeliveryRequestHash(input)
	if idempotencyKey != "" {
		existing, found, available := h.findBuildRunByIdempotency(ctx, user.ID, project.ID, idempotencyKey, idempotencyRequestHash)
		if !available {
			return
		}
		if found {
			ctx.JSON(http.StatusCreated, existing)
			return
		}
	}
	if !h.host.EnsureBillingAllowsNewBuild(ctx, ctx.Param("projectId")) {
		return
	}
	run := h.buildRunFromInput(ctx.Param("projectId"), user, input)
	run.ID = id.New("bldr")
	run.Status = "queued"
	run.TriggerType = fallback(strings.TrimSpace(input.TriggerType), "manual")
	run.IdempotencyKey = idempotencyKey
	run.IdempotencyRequestHash = idempotencyRequestHash
	h.createQueuedBuildRun(ctx, user, run, strings.TrimSpace(input.TargetImageRef), http.StatusCreated)
}

func (h *Handlers) RetryBuildRun(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionBuildTrigger)
	if !ok || !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	idempotencyKey, validKey := transport.DeliveryIdempotencyKey(ctx, "build.retry")
	if !validKey {
		writeErrorCode(ctx, http.StatusBadRequest, "request.idempotency_key_invalid", "Idempotency-Key must contain 8 to 128 characters")
		return
	}
	idempotencyRequestHash := transport.DeliveryRequestHash(map[string]string{
		"projectId": project.ID,
		"runId":     ctx.Param("runId"),
	})
	if idempotencyKey != "" {
		existing, found, available := h.findBuildRunByIdempotency(ctx, user.ID, project.ID, idempotencyKey, idempotencyRequestHash)
		if !available {
			return
		}
		if found {
			ctx.JSON(http.StatusCreated, existing)
			return
		}
	}
	previous, ok := h.findBuildRun(ctx)
	if !ok {
		return
	}
	if !h.host.EnsureBillingAllowsNewBuild(ctx, previous.ProjectID) {
		return
	}
	run := model.BuildRun{
		ID:                      id.New("bldr"),
		ProjectID:               previous.ProjectID,
		ApplicationID:           previous.ApplicationID,
		DeploymentTargetID:      previous.DeploymentTargetID,
		BuildVariableSetIDs:     previous.BuildVariableSetIDs,
		BuildVariablesSnapshot:  previous.BuildVariablesSnapshot,
		BuildSecretRefsSnapshot: previous.BuildSecretRefsSnapshot,
		Status:                  "queued",
		TriggerType:             "retry",
		IdempotencyKey:          idempotencyKey,
		IdempotencyRequestHash:  idempotencyRequestHash,
		SourceBranch:            previous.SourceBranch,
		SourceTag:               previous.SourceTag,
		SourceCommit:            previous.SourceCommit,
		BuildDefinitionMode:     previous.BuildDefinitionMode,
		BuildTemplateID:         previous.BuildTemplateID,
		BuildTemplateVersion:    previous.BuildTemplateVersion,
		BuildTemplateValues:     previous.BuildTemplateValues,
		BuildTemplateDockerfile: previous.BuildTemplateDockerfile,
		BuildTemplateChecksum:   previous.BuildTemplateChecksum,
		DockerfilePath:          previous.DockerfilePath,
		BuildContext:            previous.BuildContext,
		BuildDirectory:          previous.BuildDirectory,
		BuildArgs:               previous.BuildArgs,
		BuildEnvironmentID:      previous.BuildEnvironmentID,
		BuildCPURequest:         previous.BuildCPURequest,
		BuildMemoryRequest:      previous.BuildMemoryRequest,
		BuildTimeoutSeconds:     previous.BuildTimeoutSeconds,
		TargetRegistryID:        previous.TargetRegistryID,
		TargetRepository:        previous.TargetRepository,
		TargetTag:               previous.TargetTag,
		CreatedBy:               user.ID,
		TriggeredByName:         buildRunActorName(user),
		TriggeredByEmail:        strings.TrimSpace(user.Email),
		SourceAuthorName:        previous.SourceAuthorName,
		SourceAuthorEmail:       previous.SourceAuthorEmail,
		SourceCommitMessage:     previous.SourceCommitMessage,
	}
	h.createQueuedBuildRun(ctx, user, run, "", http.StatusCreated)
}

func (h *Handlers) CancelBuildRun(ctx *gin.Context) {
	user, _, ok := h.host.AuthorizeProject(ctx, authz.ActionBuildCancel)
	if !ok {
		return
	}
	run, ok := h.findBuildRun(ctx)
	if !ok {
		return
	}
	if !buildRunCancelable(run.Status) {
		writeError(ctx, http.StatusConflict, "只有排队中或运行中的构建可以终止")
		return
	}

	finishedAt := time.Now()
	var jobs []model.BuildJob
	if err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		var lockedRun model.BuildRun
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedRun, "id = ? and project_id = ?", run.ID, run.ProjectID).Error; err != nil {
			return err
		}
		if !buildRunCancelable(lockedRun.Status) {
			return errBuildRunNotCancelable
		}
		if err := tx.Where("build_run_id = ? and project_id = ? and status in ?", lockedRun.ID, lockedRun.ProjectID, model.BuildActiveStatuses).Find(&jobs).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BuildJob{}).
			Where("build_run_id = ? and project_id = ? and status in ?", lockedRun.ID, lockedRun.ProjectID, model.BuildActiveStatuses).
			Updates(map[string]any{
				"status":       "canceled",
				"failure_code": model.BuildFailureCanceledByUser,
				"finished_at":  &finishedAt,
			}).Error; err != nil {
			return err
		}
		return tx.Model(&model.BuildRun{}).
			Where("id = ? and status in ?", lockedRun.ID, model.BuildActiveStatuses).
			Updates(map[string]any{
				"status":       "canceled",
				"failure_code": model.BuildFailureCanceledByUser,
				"finished_at":  &finishedAt,
			}).Error
	}); err != nil {
		if errors.Is(err, errBuildRunNotCancelable) {
			writeError(ctx, http.StatusConflict, "只有排队中或运行中的构建可以终止")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}

	h.host.AuditWithContext(user.ID, "build_run.cancel", run.ID, true, "", ctx.Request.Context())
	if err := h.host.DBFor(ctx).First(&run, "id = ? and project_id = ?", run.ID, run.ProjectID).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, run)
}

func (h *Handlers) DeleteBuildRun(ctx *gin.Context) {
	user, _, ok := h.host.AuthorizeProject(ctx, authz.ActionBuildDelete)
	if !ok {
		return
	}
	run, ok := h.findBuildRun(ctx)
	if !ok {
		return
	}
	if !buildRunTerminal(run.Status) {
		writeError(ctx, http.StatusConflict, "只有已结束的构建记录可以删除")
		return
	}
	if err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		var hookRuns []model.HookRun
		if err := tx.Where("build_run_id = ? and project_id = ?", run.ID, run.ProjectID).Find(&hookRuns).Error; err != nil {
			return err
		}
		hookRunIDs := make([]string, 0, len(hookRuns))
		for _, hookRun := range hookRuns {
			hookRunIDs = append(hookRunIDs, hookRun.ID)
		}
		if len(hookRunIDs) > 0 {
			if err := tx.Where("hook_run_id in ? and project_id = ?", hookRunIDs, run.ProjectID).Delete(&model.HookRunLog{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id in ? and project_id = ?", hookRunIDs, run.ProjectID).Delete(&model.HookRun{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("build_run_id = ? and project_id = ?", run.ID, run.ProjectID).Delete(&model.BuildLog{}).Error; err != nil {
			return err
		}
		if err := tx.Where("build_run_id = ? and project_id = ?", run.ID, run.ProjectID).Delete(&model.BuildJob{}).Error; err != nil {
			return err
		}
		return tx.Delete(&run).Error
	}); err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "build_run.delete", run.ID, true, "", ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}

func (h *Handlers) createQueuedBuildRun(ctx *gin.Context, user model.User, run model.BuildRun, targetImageRef string, statusCode int) {
	if !h.validateBuildRunRequest(ctx, user, &run) {
		return
	}
	_ = targetImageRef
	queuedRun, err := h.queueBuildRun(ctx.Request.Context(), user, run)
	if err != nil {
		if run.IdempotencyKey != "" && !errors.Is(err, errBuildQueueUnavailable) && !strings.Contains(err.Error(), "投递失败") {
			existing, found, available := h.findBuildRunByIdempotency(ctx, user.ID, run.ProjectID, run.IdempotencyKey, run.IdempotencyRequestHash)
			if !available {
				return
			}
			if found {
				ctx.JSON(statusCode, existing)
				return
			}
		}
		if errors.Is(err, errBuildQueueUnavailable) || strings.Contains(err.Error(), "投递失败") {
			writeError(ctx, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	ctx.JSON(statusCode, queuedRun)
}

func (h *Handlers) queueBuildRun(ctx context.Context, user model.User, run model.BuildRun) (model.BuildRun, error) {
	job := model.BuildJob{
		ID:         id.New("bldj"),
		BuildRunID: run.ID,
		ProjectID:  run.ProjectID,
		Status:     "queued",
	}
	if err := h.host.DBWithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		return tx.Create(&job).Error
	}); err != nil {
		return run, err
	}
	if !h.host.BuildQueueAvailable() {
		if run.IdempotencyKey == "" {
			h.markBuildRunDispatchFailed(run, job, "build queue is not configured", ctx)
		}
		return run, errBuildQueueUnavailable
	}
	if err := h.host.EnqueueBuildRun(ctx, tasks.BuildRunPayload{
		BuildRunID: run.ID,
		BuildJobID: job.ID,
		ProjectID:  run.ProjectID,
		ActorID:    user.ID,
	}); err != nil {
		// Idempotent producers keep the run queued so a retry with the same key
		// re-dispatches it; the Worker reclaims runs that stay queued too long.
		if run.IdempotencyKey == "" {
			h.markBuildRunDispatchFailed(run, job, "build task dispatch failed: "+err.Error(), ctx)
		}
		return run, errors.New("构建任务投递失败")
	}
	return run, nil
}

func (h *Handlers) markBuildRunDispatchFailed(run model.BuildRun, job model.BuildJob, message string, ctx context.Context) {
	finishedAt := time.Now()
	_ = h.host.DBWithContext(ctx).Model(&model.BuildJob{}).Where("id = ? and project_id = ? and status in ?", job.ID, job.ProjectID, model.BuildActiveStatuses).Updates(map[string]any{
		"status":       "failed",
		"failure_code": model.BuildFailureDispatchFailed,
		"message":      message,
		"finished_at":  &finishedAt,
	}).Error
	_ = h.host.DBWithContext(ctx).Model(&model.BuildRun{}).Where("id = ? and project_id = ? and status in ?", run.ID, run.ProjectID, model.BuildActiveStatuses).Updates(map[string]any{
		"status":       "failed",
		"failure_code": model.BuildFailureDispatchFailed,
		"finished_at":  &finishedAt,
	}).Error
}

func (h *Handlers) findBuildRun(ctx *gin.Context) (model.BuildRun, bool) {
	var run model.BuildRun
	if err := h.host.DBFor(ctx).First(&run, "id = ? and project_id = ?", ctx.Param("runId"), ctx.Param("projectId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "build run not found")
		return run, false
	}
	return run, true
}

func (h *Handlers) buildRunFromInput(projectID string, user model.User, input buildRunInput) model.BuildRun {
	targetRepository, targetTag := splitTargetImageRef(input.TargetImageRef)
	if targetRepository == "" {
		targetRepository = strings.Trim(strings.TrimSpace(input.TargetRepository), "/")
		targetTag = strings.TrimSpace(input.TargetTag)
	}
	return model.BuildRun{
		ProjectID:           projectID,
		ApplicationID:       strings.TrimSpace(input.ApplicationID),
		DeploymentTargetID:  strings.TrimSpace(input.DeploymentTargetID),
		BuildVariableSetIDs: encodeBuildVariableSetIDs(input.BuildVariableSetIDs),
		SourceBranch:        strings.TrimSpace(input.SourceBranch),
		SourceTag:           strings.TrimSpace(input.SourceTag),
		SourceCommit:        strings.TrimSpace(input.SourceCommit),
		DockerfilePath:      fallback(strings.TrimSpace(input.DockerfilePath), "Dockerfile"),
		BuildContext:        fallback(strings.TrimSpace(input.BuildContext), "."),
		BuildDirectory:      strings.TrimSpace(input.BuildDirectory),
		BuildArgs:           normalizeBuildArgsInputValue(input.BuildArgs),
		BuildEnvironmentID:  strings.TrimSpace(input.BuildEnvironmentID),
		BuildCPURequest:     strings.TrimSpace(input.BuildCPURequest),
		BuildMemoryRequest:  strings.TrimSpace(input.BuildMemoryRequest),
		BuildTimeoutSeconds: input.BuildTimeoutSeconds,
		TargetRegistryID:    strings.TrimSpace(input.TargetRegistryID),
		TargetRepository:    targetRepository,
		TargetTag:           fallback(targetTag, "latest"),
		ImageRef:            "",
		CreatedBy:           user.ID,
		TriggeredByName:     buildRunActorName(user),
		TriggeredByEmail:    strings.TrimSpace(user.Email),
	}
}

func buildRunActorName(user model.User) string {
	return fallback(strings.TrimSpace(user.Name), strings.TrimSpace(user.Email))
}

func splitTargetImageRef(value string) (string, string) {
	normalized := strings.Trim(strings.TrimSpace(value), "/")
	if normalized == "" {
		return "", ""
	}
	lastSlash := strings.LastIndex(normalized, "/")
	lastColon := strings.LastIndex(normalized, ":")
	if lastColon > lastSlash {
		repository := strings.Trim(strings.TrimSpace(normalized[:lastColon]), "/")
		tag := strings.TrimSpace(normalized[lastColon+1:])
		return repository, tag
	}
	return normalized, "latest"
}

type buildRunInput struct {
	ApplicationID       string   `json:"applicationId"`
	DeploymentTargetID  string   `json:"deploymentTargetId"`
	TriggerType         string   `json:"triggerType"`
	SourceBranch        string   `json:"sourceBranch"`
	SourceTag           string   `json:"sourceTag"`
	SourceCommit        string   `json:"sourceCommit"`
	DockerfilePath      string   `json:"dockerfilePath"`
	BuildContext        string   `json:"buildContext"`
	BuildDirectory      string   `json:"buildDirectory"`
	BuildArgs           string   `json:"buildArgs"`
	BuildEnvironmentID  string   `json:"buildEnvironmentId"`
	BuildCPURequest     string   `json:"buildCpuRequest"`
	BuildMemoryRequest  string   `json:"buildMemoryRequest"`
	TargetRegistryID    string   `json:"targetRegistryId"`
	TargetImageRef      string   `json:"targetImageRef"`
	TargetRepository    string   `json:"targetRepository"`
	TargetTag           string   `json:"targetTag"`
	ImageRef            string   `json:"imageRef"`
	BuildVariableSetIDs []string `json:"buildVariableSetIds"`
	BuildTimeoutSeconds int      `json:"buildTimeoutSeconds"`
}
