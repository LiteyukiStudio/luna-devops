package projectapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/runtimeaccess"
	"github.com/LiteyukiStudio/devops/internal/scheduledjob"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"k8s.io/apimachinery/pkg/api/resource"
)

const (
	scheduledJobMaxCPUMilli  int64 = 8000
	scheduledJobMaxMemBytes  int64 = 16 * 1024 * 1024 * 1024
)

type scheduledJobVolumeMountInput struct {
	Name            string `json:"name"`
	MountPath       string `json:"mountPath"`
	ProjectVolumeID string `json:"projectVolumeId"`
	ReadOnly        bool   `json:"readOnly"`
}

type scheduledJobInput struct {
	Name                string                         `json:"name"`
	Description         string                         `json:"description"`
	JobType             string                         `json:"jobType"`
	CronExpr            string                         `json:"cronExpr"`
	Timezone            string                         `json:"timezone"`
	ConcurrencyPolicy   string                         `json:"concurrencyPolicy"`
	TimeoutSeconds      int                            `json:"timeoutSeconds"`
	Enabled             *bool                          `json:"enabled"`
	ClusterID           string                         `json:"clusterId"`
	ApplicationID       string                         `json:"applicationId"`
	DeploymentTargetID  string                         `json:"deploymentTargetId"`
	ContainerName       string                         `json:"containerName"`
	Command             string                         `json:"command"`
	ImageSource         string                         `json:"imageSource"`
	ImageRef            string                         `json:"imageRef"`
	ScriptSource        string                         `json:"scriptSource"`
	HookConfigID        string                         `json:"hookConfigId"`
	Shell               string                         `json:"shell"`
	Script              string                         `json:"script"`
	RuntimeConfigSetIDs []string                       `json:"runtimeConfigSetIds"`
	EnvVars             map[string]string              `json:"envVars"`
	CPURequest          string                         `json:"cpuRequest"`
	MemoryRequest       string                         `json:"memoryRequest"`
	DataVolumes         []scheduledJobVolumeMountInput `json:"dataVolumes"`
}

type scheduledJobResponse struct {
	ID                  string                         `json:"id"`
	ProjectID           string                         `json:"projectId"`
	Name                string                         `json:"name"`
	Description         string                         `json:"description"`
	JobType             string                         `json:"jobType"`
	CronExpr            string                         `json:"cronExpr"`
	Timezone            string                         `json:"timezone"`
	ConcurrencyPolicy   string                         `json:"concurrencyPolicy"`
	TimeoutSeconds      int                            `json:"timeoutSeconds"`
	Enabled             bool                           `json:"enabled"`
	ClusterID           string                         `json:"clusterId"`
	ApplicationID       string                         `json:"applicationId"`
	DeploymentTargetID  string                         `json:"deploymentTargetId"`
	ContainerName       string                         `json:"containerName"`
	Command             string                         `json:"command"`
	ImageSource         string                         `json:"imageSource"`
	ImageRef            string                         `json:"imageRef"`
	ScriptSource        string                         `json:"scriptSource"`
	HookConfigID        string                         `json:"hookConfigId"`
	Shell               string                         `json:"shell"`
	Script              string                         `json:"script"`
	RuntimeConfigSetIDs []string                       `json:"runtimeConfigSetIds"`
	EnvVars             map[string]string              `json:"envVars"`
	CPURequest          string                         `json:"cpuRequest"`
	MemoryRequest       string                         `json:"memoryRequest"`
	DataVolumes         []scheduledJobVolumeMountInput `json:"dataVolumes"`
	NextRunAt           *time.Time                     `json:"nextRunAt,omitempty"`
	NextRuns            []time.Time                    `json:"nextRuns,omitempty"`
	LastRunID           string                         `json:"lastRunId"`
	LastRunAt           *time.Time                     `json:"lastRunAt,omitempty"`
	LastStatus          string                         `json:"lastStatus"`
	CreatedBy           string                         `json:"createdBy"`
	UpdatedBy           string                         `json:"updatedBy"`
	CreatedAt           time.Time                      `json:"createdAt"`
	UpdatedAt           time.Time                      `json:"updatedAt"`
}

func scheduledJobToResponse(job model.ScheduledJob, includePreview bool) scheduledJobResponse {
	var configSetIDs []string
	_ = json.Unmarshal([]byte(job.RuntimeConfigSetIDs), &configSetIDs)
	if configSetIDs == nil {
		configSetIDs = []string{}
	}
	envVars := map[string]string{}
	_ = json.Unmarshal([]byte(job.EnvVars), &envVars)
	var volumes []scheduledJobVolumeMountInput
	_ = json.Unmarshal([]byte(job.DataVolumes), &volumes)
	if volumes == nil {
		volumes = []scheduledJobVolumeMountInput{}
	}
	resp := scheduledJobResponse{
		ID:                  job.ID,
		ProjectID:           job.ProjectID,
		Name:                job.Name,
		Description:         job.Description,
		JobType:             job.JobType,
		CronExpr:            job.CronExpr,
		Timezone:            job.Timezone,
		ConcurrencyPolicy:   job.ConcurrencyPolicy,
		TimeoutSeconds:      job.TimeoutSeconds,
		Enabled:             job.Enabled,
		ClusterID:           job.ClusterID,
		ApplicationID:       job.ApplicationID,
		DeploymentTargetID:  job.DeploymentTargetID,
		ContainerName:       job.ContainerName,
		Command:             job.Command,
		ImageSource:         job.ImageSource,
		ImageRef:            job.ImageRef,
		ScriptSource:        job.ScriptSource,
		HookConfigID:        job.HookConfigID,
		Shell:               job.Shell,
		Script:              job.Script,
		RuntimeConfigSetIDs: configSetIDs,
		EnvVars:             envVars,
		CPURequest:          job.CPURequest,
		MemoryRequest:       job.MemoryRequest,
		DataVolumes:         volumes,
		NextRunAt:           job.NextRunAt,
		LastRunID:           job.LastRunID,
		LastRunAt:           job.LastRunAt,
		LastStatus:          job.LastStatus,
		CreatedBy:           job.CreatedBy,
		UpdatedBy:           job.UpdatedBy,
		CreatedAt:           job.CreatedAt,
		UpdatedAt:           job.UpdatedAt,
	}
	if includePreview {
		if runs, err := scheduledjob.PreviewNextRuns(job.CronExpr, job.Timezone, time.Now().UTC(), 3); err == nil {
			resp.NextRuns = runs
		}
	}
	return resp
}

type clusterAuthFunc func(clusterID string) (model.RuntimeCluster, bool)

func validateAndBuildScheduledJob(
	db *gorm.DB,
	project model.Project,
	actorID string,
	input scheduledJobInput,
	existing *model.ScheduledJob,
	authorizeCluster clusterAuthFunc,
) (model.ScheduledJob, error) {
	projectID := project.ID
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return model.ScheduledJob{}, errors.New("scheduled job name is required")
	}
	if len(name) > 120 {
		return model.ScheduledJob{}, errors.New("scheduled job name cannot exceed 120 characters")
	}
	jobType := strings.TrimSpace(input.JobType)
	if jobType == "" {
		jobType = model.ScheduledJobTypeScriptJob
	}
	if jobType != model.ScheduledJobTypeScriptJob && jobType != model.ScheduledJobTypeContainerExec {
		return model.ScheduledJob{}, errors.New("jobType must be script_job or container_exec")
	}
	cronExpr := strings.TrimSpace(input.CronExpr)
	timezone := strings.TrimSpace(input.Timezone)
	if timezone == "" {
		timezone = "UTC"
	}
	nextRun, err := scheduledjob.NextRunAt(cronExpr, timezone, time.Now().UTC())
	if err != nil {
		return model.ScheduledJob{}, err
	}
	concurrencyPolicy := strings.TrimSpace(input.ConcurrencyPolicy)
	if concurrencyPolicy == "" {
		concurrencyPolicy = model.ScheduledJobConcurrencyForbid
	}
	if concurrencyPolicy != model.ScheduledJobConcurrencyForbid && concurrencyPolicy != model.ScheduledJobConcurrencyAllow {
		return model.ScheduledJob{}, errors.New("concurrencyPolicy must be forbid or allow")
	}
	timeoutSeconds := input.TimeoutSeconds
	if timeoutSeconds == 0 {
		timeoutSeconds = 300
	}
	if timeoutSeconds < 10 || timeoutSeconds > 3600 {
		return model.ScheduledJob{}, errors.New("timeoutSeconds must be between 10 and 3600")
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	} else if existing != nil {
		enabled = existing.Enabled
	}

	targetID := strings.TrimSpace(input.DeploymentTargetID)
	appID := ""
	clusterID := strings.TrimSpace(input.ClusterID)
	var target model.DeploymentTarget
	if targetID != "" {
		if err := db.First(&target, "id = ? AND project_id = ?", targetID, projectID).Error; err != nil {
			return model.ScheduledJob{}, errors.New("deploymentTargetId not found in project")
		}
		appID = target.ApplicationID
		if strings.TrimSpace(target.ClusterID) != "" {
			clusterID = strings.TrimSpace(target.ClusterID)
		}
	} else if reqAppID := strings.TrimSpace(input.ApplicationID); reqAppID != "" {
		var app model.Application
		if err := db.First(&app, "id = ? AND project_id = ?", reqAppID, projectID).Error; err != nil {
			return model.ScheduledJob{}, errors.New("applicationId not found in project")
		}
		appID = app.ID
	}

	if clusterID != "" && authorizeCluster != nil {
		if _, ok := authorizeCluster(clusterID); !ok {
			return model.ScheduledJob{}, errors.New("clusterId is not authorized for this project")
		}
	}

	job := model.ScheduledJob{
		ID:                 id.New("sjob"),
		ProjectID:          projectID,
		Name:               name,
		Description:        strings.TrimSpace(input.Description),
		JobType:            jobType,
		CronExpr:           cronExpr,
		Timezone:           timezone,
		ConcurrencyPolicy:  concurrencyPolicy,
		TimeoutSeconds:     timeoutSeconds,
		Enabled:            enabled,
		ClusterID:          clusterID,
		ApplicationID:      appID,
		DeploymentTargetID: targetID,
		CreatedBy:          actorID,
		UpdatedBy:          actorID,
	}
	if existing != nil {
		job.ID = existing.ID
		job.CreatedAt = existing.CreatedAt
		job.CreatedBy = existing.CreatedBy
		job.LastRunID = existing.LastRunID
		job.LastRunAt = existing.LastRunAt
		job.LastStatus = existing.LastStatus
	}
	if enabled {
		job.NextRunAt = &nextRun
	}

	if jobType == model.ScheduledJobTypeContainerExec {
		if targetID == "" {
			return model.ScheduledJob{}, errors.New("deploymentTargetId is required for container_exec")
		}
		if !runtimeaccess.Enabled(project.WebConsoleEnabled, target.WebConsoleEnabled) {
			return model.ScheduledJob{}, errors.New("web console and container exec are disabled for this project or deployment target")
		}
		command := strings.TrimSpace(input.Command)
		if command == "" {
			return model.ScheduledJob{}, errors.New("command is required for container_exec")
		}
		if len(command) > 2000 {
			return model.ScheduledJob{}, errors.New("command cannot exceed 2000 characters")
		}
		job.ContainerName = strings.TrimSpace(input.ContainerName)
		job.Command = command
		job.ImageSource = model.ScheduledJobImageSourceTarget
		job.ScriptSource = model.ScheduledJobScriptSourceInline
		job.Shell = "sh"
		job.RuntimeConfigSetIDs = "[]"
		job.EnvVars = "{}"
		job.SecretRefs = "{}"
		job.DataVolumes = "[]"
		return job, nil
	}

	// script_job validation
	imageSource := strings.TrimSpace(input.ImageSource)
	if imageSource == "" {
		if targetID != "" && strings.TrimSpace(input.ImageRef) == "" {
			imageSource = model.ScheduledJobImageSourceTarget
		} else {
			imageSource = model.ScheduledJobImageSourceCustom
		}
	}
	if imageSource != model.ScheduledJobImageSourceTarget && imageSource != model.ScheduledJobImageSourceCustom {
		return model.ScheduledJob{}, errors.New("imageSource must be target or custom")
	}
	if imageSource == model.ScheduledJobImageSourceTarget && targetID == "" {
		return model.ScheduledJob{}, errors.New("deploymentTargetId is required when imageSource is target")
	}
	if imageSource == model.ScheduledJobImageSourceCustom && strings.TrimSpace(input.ImageRef) == "" {
		return model.ScheduledJob{}, errors.New("imageRef is required when imageSource is custom")
	}

	scriptSource := strings.TrimSpace(input.ScriptSource)
	if scriptSource == "" {
		if strings.TrimSpace(input.HookConfigID) != "" {
			scriptSource = model.ScheduledJobScriptSourceHook
		} else {
			scriptSource = model.ScheduledJobScriptSourceInline
		}
	}
	if scriptSource != model.ScheduledJobScriptSourceInline && scriptSource != model.ScheduledJobScriptSourceHook {
		return model.ScheduledJob{}, errors.New("scriptSource must be inline or hook")
	}
	shell := strings.TrimSpace(input.Shell)
	if shell == "" {
		shell = "sh"
	}
	if shell != "sh" && shell != "bash" {
		return model.ScheduledJob{}, errors.New("shell must be sh or bash")
	}
	if scriptSource == model.ScheduledJobScriptSourceHook {
		hookID := strings.TrimSpace(input.HookConfigID)
		if hookID == "" {
			return model.ScheduledJob{}, errors.New("hookConfigId is required when scriptSource is hook")
		}
		var hook model.ProjectHookConfig
		if err := db.First(&hook, "id = ? AND project_id = ?", hookID, projectID).Error; err != nil {
			return model.ScheduledJob{}, errors.New("hookConfigId not found in project")
		}
		job.HookConfigID = hookID
	} else {
		if strings.TrimSpace(input.Script) == "" {
			return model.ScheduledJob{}, errors.New("script is required when scriptSource is inline")
		}
		if len(input.Script) > maxHookScriptBytes {
			return model.ScheduledJob{}, fmt.Errorf("script exceeds maximum size of %d bytes", maxHookScriptBytes)
		}
		job.Script = input.Script
	}

	if cpu := strings.TrimSpace(input.CPURequest); cpu != "" {
		qty, err := resource.ParseQuantity(cpu)
		if err != nil {
			return model.ScheduledJob{}, fmt.Errorf("invalid cpuRequest: %w", err)
		}
		if qty.Sign() <= 0 || qty.MilliValue() > scheduledJobMaxCPUMilli {
			return model.ScheduledJob{}, errors.New("cpuRequest must be > 0 and <= 8")
		}
		job.CPURequest = cpu
	}
	if mem := strings.TrimSpace(input.MemoryRequest); mem != "" {
		qty, err := resource.ParseQuantity(mem)
		if err != nil {
			return model.ScheduledJob{}, fmt.Errorf("invalid memoryRequest: %w", err)
		}
		if qty.Sign() <= 0 || qty.Value() > scheduledJobMaxMemBytes {
			return model.ScheduledJob{}, errors.New("memoryRequest must be > 0 and <= 16Gi")
		}
		job.MemoryRequest = mem
	}

	validatedSetIDs := make([]string, 0, len(input.RuntimeConfigSetIDs))
	if len(input.RuntimeConfigSetIDs) > 0 {
		for _, rawID := range input.RuntimeConfigSetIDs {
			setID := strings.TrimSpace(rawID)
			if setID == "" {
				continue
			}
			var count int64
			if err := db.Model(&model.ProjectRuntimeConfigSet{}).Where("id = ? AND project_id = ?", setID, projectID).Count(&count).Error; err != nil || count == 0 {
				return model.ScheduledJob{}, fmt.Errorf("runtimeConfigSetId %s not found in project", setID)
			}
			validatedSetIDs = append(validatedSetIDs, setID)
		}
	}

	for i, vol := range input.DataVolumes {
		if strings.TrimSpace(vol.ProjectVolumeID) == "" {
			return model.ScheduledJob{}, fmt.Errorf("dataVolumes[%d].projectVolumeId is required", i)
		}
		if !strings.HasPrefix(strings.TrimSpace(vol.MountPath), "/") {
			return model.ScheduledJob{}, fmt.Errorf("dataVolumes[%d].mountPath must be an absolute path", i)
		}
		var pv model.ProjectVolume
		if err := db.First(&pv, "id = ? AND project_id = ?", strings.TrimSpace(vol.ProjectVolumeID), projectID).Error; err != nil {
			return model.ScheduledJob{}, fmt.Errorf("dataVolumes[%d].projectVolumeId not found in project", i)
		}
		if clusterID != "" && pv.ClusterID != clusterID {
			return model.ScheduledJob{}, fmt.Errorf("dataVolumes[%d] belongs to a different cluster", i)
		}
		if clusterID == "" {
			if authorizeCluster != nil {
				if _, ok := authorizeCluster(pv.ClusterID); !ok {
					return model.ScheduledJob{}, fmt.Errorf("dataVolumes[%d] cluster is not authorized for this project", i)
				}
			}
			clusterID = pv.ClusterID
			job.ClusterID = clusterID
		}
	}

	setIDsJSON, _ := json.Marshal(validatedSetIDs)
	envJSON, _ := json.Marshal(nonNilMap(input.EnvVars))
	volJSON, _ := json.Marshal(nonNilVolumeSlice(input.DataVolumes))

	job.ImageSource = imageSource
	job.ImageRef = strings.TrimSpace(input.ImageRef)
	job.RegistryCredentialID = ""
	job.ScriptSource = scriptSource
	job.Shell = shell
	job.RuntimeConfigSetIDs = string(setIDsJSON)
	job.EnvVars = string(envJSON)
	job.SecretRefs = "{}"
	job.DataVolumes = string(volJSON)
	return job, nil
}

func nonNilMap(in map[string]string) map[string]string {
	if in == nil {
		return map[string]string{}
	}
	return in
}

func nonNilVolumeSlice(in []scheduledJobVolumeMountInput) []scheduledJobVolumeMountInput {
	if in == nil {
		return []scheduledJobVolumeMountInput{}
	}
	return in
}

func hasActiveScheduledJobRun(db *gorm.DB, jobID string) (bool, error) {
	var count int64
	err := db.Model(&model.ScheduledJobRun{}).
		Where("scheduled_job_id = ? AND status IN ?", jobID, []string{model.ScheduledJobRunStatusQueued, model.ScheduledJobRunStatusRunning}).
		Count(&count).Error
	return count > 0, err
}

func (h *Handler) ListScheduledJobs(ctx *gin.Context) {
	if _, _, ok := h.authorizeProject(ctx, authz.ActionScheduledJobRead); !ok {
		return
	}
	pagination := paginationFromQueryWithSort(ctx, map[string]string{
		"createdAt": "created_at",
		"updatedAt": "updated_at",
		"name":      "name",
		"nextRunAt": "next_run_at",
		"lastRunAt": "last_run_at",
	}, "createdAt")
	query := h.host.DBFor(ctx).Model(&model.ScheduledJob{}).Where("project_id = ?", ctx.Param("projectId"))
	if q := strings.TrimSpace(ctx.Query("q")); q != "" {
		like := "%" + q + "%"
		query = query.Where("name ILIKE ? OR description ILIKE ?", like, like)
	}
	if enabledParam := strings.TrimSpace(ctx.Query("enabled")); enabledParam == "true" {
		query = query.Where("enabled = ?", true)
	} else if enabledParam == "false" {
		query = query.Where("enabled = ?", false)
	}
	if jobType := strings.TrimSpace(ctx.Query("jobType")); jobType != "" {
		query = query.Where("job_type = ?", jobType)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var jobs []model.ScheduledJob
	if err := query.Order(orderByClause(pagination, map[string]string{
		"createdAt": "created_at",
		"updatedAt": "updated_at",
		"name":      "name",
		"nextRunAt": "next_run_at",
		"lastRunAt": "last_run_at",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&jobs).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	items := make([]scheduledJobResponse, 0, len(jobs))
	for _, job := range jobs {
		items = append(items, scheduledJobToResponse(job, false))
	}
	ctx.JSON(http.StatusOK, paginatedResponse(items, total, pagination))
}

func (h *Handler) GetScheduledJob(ctx *gin.Context) {
	if _, _, ok := h.authorizeProject(ctx, authz.ActionScheduledJobRead); !ok {
		return
	}
	var job model.ScheduledJob
	if err := h.host.DBFor(ctx).First(&job, "id = ? AND project_id = ?", ctx.Param("jobId"), ctx.Param("projectId")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "scheduled_job.not_found", "scheduled job not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, scheduledJobToResponse(job, true))
}

func (h *Handler) authorizeContainerExecAccess(ctx *gin.Context) bool {
	if _, _, ok := h.authorizeProject(ctx, authz.ActionDeploymentExec); !ok {
		return false
	}
	if token, bearer := h.host.CurrentAccessTokenFromContext(ctx); bearer && !authz.AccessTokenAllows(token.Scope, string(authz.ActionDeploymentExec)) {
		writeErrorCode(ctx, http.StatusForbidden, "auth.token.scope_insufficient", "access token lacks deployment:exec scope")
		return false
	}
	return true
}

func (h *Handler) CreateScheduledJob(ctx *gin.Context) {
	user, project, ok := h.authorizeProject(ctx, authz.ActionScheduledJobWrite)
	if !ok || !h.ensureProjectCanMutate(ctx, project) {
		return
	}
	var input scheduledJobInput
	if !bindJSON(ctx, &input) {
		return
	}
	if strings.TrimSpace(input.JobType) == model.ScheduledJobTypeContainerExec {
		if !h.authorizeContainerExecAccess(ctx) {
			return
		}
	}
	job, err := validateAndBuildScheduledJob(
		h.host.DBFor(ctx),
		project,
		user.ID,
		input,
		nil,
		func(clusterID string) (model.RuntimeCluster, bool) {
			return h.host.RuntimeClusterForProjectUse(ctx, user, project.ID, clusterID)
		},
	)
	if err != nil {
		if ctx.Writer.Written() {
			return
		}
		writeErrorCode(ctx, http.StatusBadRequest, "scheduled_job.invalid_input", err.Error())
		return
	}
	if err := h.host.DBFor(ctx).Create(&job).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.create", job.ID, true, job.Name, ctx.Request.Context())
	ctx.JSON(http.StatusCreated, scheduledJobToResponse(job, true))
}

func (h *Handler) UpdateScheduledJob(ctx *gin.Context) {
	user, project, ok := h.authorizeProject(ctx, authz.ActionScheduledJobWrite)
	if !ok || !h.ensureProjectCanMutate(ctx, project) {
		return
	}
	var existing model.ScheduledJob
	if err := h.host.DBFor(ctx).First(&existing, "id = ? AND project_id = ?", ctx.Param("jobId"), project.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "scheduled_job.not_found", "scheduled job not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var input scheduledJobInput
	if !bindJSON(ctx, &input) {
		return
	}
	if strings.TrimSpace(input.JobType) == model.ScheduledJobTypeContainerExec || existing.JobType == model.ScheduledJobTypeContainerExec {
		if !h.authorizeContainerExecAccess(ctx) {
			return
		}
	}
	updated, err := validateAndBuildScheduledJob(
		h.host.DBFor(ctx),
		project,
		user.ID,
		input,
		&existing,
		func(clusterID string) (model.RuntimeCluster, bool) {
			return h.host.RuntimeClusterForProjectUse(ctx, user, project.ID, clusterID)
		},
	)
	if err != nil {
		if ctx.Writer.Written() {
			return
		}
		writeErrorCode(ctx, http.StatusBadRequest, "scheduled_job.invalid_input", err.Error())
		return
	}
	if err := h.host.DBFor(ctx).Save(&updated).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.update", updated.ID, true, updated.Name, ctx.Request.Context())
	ctx.JSON(http.StatusOK, scheduledJobToResponse(updated, true))
}

func (h *Handler) ToggleScheduledJobEnabled(ctx *gin.Context) {
	user, project, ok := h.authorizeProject(ctx, authz.ActionScheduledJobWrite)
	if !ok || !h.ensureProjectCanMutate(ctx, project) {
		return
	}
	var input struct {
		Enabled bool `json:"enabled"`
	}
	if !bindJSON(ctx, &input) {
		return
	}
	var job model.ScheduledJob
	if err := h.host.DBFor(ctx).First(&job, "id = ? AND project_id = ?", ctx.Param("jobId"), project.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "scheduled_job.not_found", "scheduled job not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var nextRunPtr *time.Time
	if input.Enabled {
		if job.JobType == model.ScheduledJobTypeContainerExec && !h.authorizeContainerExecAccess(ctx) {
			return
		}
		next, err := scheduledjob.NextRunAt(job.CronExpr, job.Timezone, time.Now().UTC())
		if err != nil {
			writeErrorCode(ctx, http.StatusBadRequest, "scheduled_job.invalid_cron", err.Error())
			return
		}
		nextRunPtr = &next
	}
	job.Enabled = input.Enabled
	job.NextRunAt = nextRunPtr
	job.UpdatedBy = user.ID
	if err := h.host.DBFor(ctx).Model(&job).Updates(map[string]any{
		"enabled":     input.Enabled,
		"next_run_at": nextRunPtr,
		"updated_by":  user.ID,
	}).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.toggle", job.ID, true, fmt.Sprintf("enabled=%t", input.Enabled), ctx.Request.Context())
	ctx.JSON(http.StatusOK, scheduledJobToResponse(job, true))
}

func (h *Handler) DeleteScheduledJob(ctx *gin.Context) {
	user, project, ok := h.authorizeProject(ctx, authz.ActionScheduledJobWrite)
	if !ok || !h.ensureProjectCanMutate(ctx, project) {
		return
	}
	var job model.ScheduledJob
	if err := h.host.DBFor(ctx).First(&job, "id = ? AND project_id = ?", ctx.Param("jobId"), project.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "scheduled_job.not_found", "scheduled job not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.host.DBFor(ctx).Delete(&job).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.delete", job.ID, true, job.Name, ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}

func (h *Handler) TriggerScheduledJob(ctx *gin.Context) {
	user, project, ok := h.authorizeProject(ctx, authz.ActionScheduledJobTrigger)
	if !ok || !h.ensureProjectCanMutate(ctx, project) {
		return
	}
	var job model.ScheduledJob
	if err := h.host.DBFor(ctx).First(&job, "id = ? AND project_id = ?", ctx.Param("jobId"), project.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "scheduled_job.not_found", "scheduled job not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if job.JobType == model.ScheduledJobTypeContainerExec {
		if !h.authorizeContainerExecAccess(ctx) {
			return
		}
		var target model.DeploymentTarget
		if err := h.host.DBFor(ctx).First(&target, "id = ? AND project_id = ?", job.DeploymentTargetID, project.ID).Error; err != nil {
			writeErrorCode(ctx, http.StatusNotFound, "deployment_target.not_found", "bound deployment target not found")
			return
		}
		if !runtimeaccess.Enabled(project.WebConsoleEnabled, target.WebConsoleEnabled) {
			writeErrorCode(ctx, http.StatusForbidden, "runtime.web_console_disabled", "web console and container exec are disabled for this project or deployment target")
			return
		}
	} else {
		if !h.host.EnsureBillingAllowsDeployChange(ctx, project.ID) {
			return
		}
	}

	now := time.Now().UTC()
	var run model.ScheduledJobRun
	var conflict bool
	if err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		q := tx.Where("id = ? AND project_id = ?", job.ID, project.ID)
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var lockedJob model.ScheduledJob
		if err := q.First(&lockedJob).Error; err != nil {
			return err
		}
		if lockedJob.ConcurrencyPolicy != model.ScheduledJobConcurrencyAllow {
			active, err := hasActiveScheduledJobRun(tx, lockedJob.ID)
			if err != nil {
				return err
			}
			if active {
				conflict = true
				return nil
			}
		}
		run = model.ScheduledJobRun{
			ID:                 id.New("sjrun"),
			ScheduledJobID:     lockedJob.ID,
			ProjectID:          project.ID,
			ApplicationID:      lockedJob.ApplicationID,
			DeploymentTargetID: lockedJob.DeploymentTargetID,
			ClusterID:          lockedJob.ClusterID,
			JobName:            lockedJob.Name,
			JobType:            lockedJob.JobType,
			TriggerType:        model.ScheduledJobTriggerManual,
			TriggeredBy:        user.ID,
			Status:             model.ScheduledJobRunStatusQueued,
			ScheduledFor:       &now,
		}
		if err := tx.Create(&run).Error; err != nil {
			return err
		}
		return tx.Model(&model.ScheduledJob{}).Where("id = ?", lockedJob.ID).Updates(map[string]any{
			"last_run_id": run.ID,
			"last_run_at": &now,
			"last_status": model.ScheduledJobRunStatusQueued,
		}).Error
	}); err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if conflict {
		writeErrorCode(ctx, http.StatusConflict, "scheduled_job.concurrency_forbid", "a run for this scheduled job is already active")
		return
	}
	if !h.host.EnqueueScheduledJobRun(ctx.Request.Context(), run.ID, job.ID, project.ID, user.ID) {
		failedAt := time.Now().UTC()
		_ = h.host.DBFor(ctx).Model(&model.ScheduledJobRun{}).Where("id = ?", run.ID).Updates(map[string]any{
			"status":       model.ScheduledJobRunStatusFailed,
			"failure_code": "scheduled_job.queue_unavailable",
			"message":      "worker task queue is unavailable",
			"finished_at":  &failedAt,
		}).Error
		_ = h.host.DBFor(ctx).Model(&model.ScheduledJob{}).Where("id = ? AND last_run_id = ?", job.ID, run.ID).Updates(map[string]any{
			"last_status": model.ScheduledJobRunStatusFailed,
			"last_run_at": &failedAt,
		}).Error
		writeErrorCode(ctx, http.StatusServiceUnavailable, "scheduled_job.queue_unavailable", "worker task queue is unavailable")
		return
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.trigger", job.ID, true, run.ID, ctx.Request.Context())
	ctx.JSON(http.StatusAccepted, run)
}

func (h *Handler) ListScheduledJobRuns(ctx *gin.Context) {
	if _, _, ok := h.authorizeProject(ctx, authz.ActionScheduledJobRead); !ok {
		return
	}
	pagination := paginationFromQueryWithSort(ctx, map[string]string{
		"createdAt": "created_at",
		"startedAt": "started_at",
		"status":    "status",
	}, "createdAt")
	query := h.host.DBFor(ctx).Model(&model.ScheduledJobRun{}).
		Where("project_id = ? AND scheduled_job_id = ?", ctx.Param("projectId"), ctx.Param("jobId"))
	if status := strings.TrimSpace(ctx.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var runs []model.ScheduledJobRun
	if err := query.Order(orderByClause(pagination, map[string]string{
		"createdAt": "created_at",
		"startedAt": "started_at",
		"status":    "status",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&runs).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, paginatedResponse(runs, total, pagination))
}

func (h *Handler) GetScheduledJobRunLog(ctx *gin.Context) {
	if _, _, ok := h.authorizeProject(ctx, authz.ActionScheduledJobRead); !ok {
		return
	}
	var run model.ScheduledJobRun
	if err := h.host.DBFor(ctx).First(&run, "id = ? AND scheduled_job_id = ? AND project_id = ?",
		ctx.Param("runId"), ctx.Param("jobId"), ctx.Param("projectId")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "scheduled_job_run.not_found", "scheduled job run not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var logRow model.ScheduledJobRunLog
	if err := h.host.DBFor(ctx).First(&logRow, "run_id = ? AND project_id = ?", run.ID, run.ProjectID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ctx.JSON(http.StatusOK, gin.H{"runId": run.ID, "content": "", "truncated": false})
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"runId":     run.ID,
		"content":   logRow.Content,
		"truncated": logRow.Truncated,
		"updatedAt": logRow.UpdatedAt,
	})
}

func (h *Handler) PreviewScheduledJobCron(ctx *gin.Context) {
	if _, _, ok := h.authorizeProject(ctx, authz.ActionScheduledJobRead); !ok {
		return
	}
	var input struct {
		CronExpr string `json:"cronExpr"`
		Timezone string `json:"timezone"`
		Count    int    `json:"count"`
	}
	if !bindJSON(ctx, &input) {
		return
	}
	count := input.Count
	if count <= 0 || count > 10 {
		count = 3
	}
	runs, err := scheduledjob.PreviewNextRuns(input.CronExpr, input.Timezone, time.Now().UTC(), count)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "scheduled_job.invalid_cron", err.Error())
		return
	}
	tz := strings.TrimSpace(input.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	ctx.JSON(http.StatusOK, gin.H{
		"cronExpr": strings.TrimSpace(input.CronExpr),
		"timezone": tz,
		"nextRuns": runs,
	})
}
