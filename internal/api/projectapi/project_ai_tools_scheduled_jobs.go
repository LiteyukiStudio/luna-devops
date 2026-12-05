package projectapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/runtimeaccess"
	"github.com/LiteyukiStudio/devops/internal/scheduledjob"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type lockedScheduledJobMutation struct {
	ProjectID     string `json:"projectId"`
	ResolvedJobID string `json:"resolvedJobId,omitempty"`
}

type scheduledJobListAIInput struct {
	Project  string  `json:"project" desc:"项目 ID 或 identifier"`
	Job      *string `json:"job,omitempty" desc:"可选，定时任务 ID（sjob_xxx）或同项目唯一名称；传入时返回完整详情与未来 3 次触发时间"`
	JobType  *string `json:"jobType,omitempty" enum:"script_job|container_exec" desc:"可选，按任务类型过滤"`
	Enabled  *bool   `json:"enabled,omitempty" desc:"可选，按启用状态过滤"`
	Page     *int    `json:"page,omitempty" min:"1" default:"1" desc:"页码"`
	PageSize *int    `json:"pageSize,omitempty" min:"1" max:"50" default:"20" desc:"每页条数（上限 50）"`
}

type scheduledJobListRunsAIInput struct {
	Project      string  `json:"project" desc:"项目 ID 或 identifier"`
	Job          string  `json:"job" desc:"定时任务 ID 或名称"`
	RunID        *string `json:"runId,omitempty" desc:"可选，精确查看单条执行记录与日志"`
	Status       *string `json:"status,omitempty" enum:"queued|running|succeeded|failed|timed_out|skipped" desc:"可选，按状态过滤"`
	LogTailBytes *int    `json:"logTailBytes,omitempty" min:"1" max:"32768" default:"8192" desc:"单条详情模式下返回的日志尾部字节上限"`
	Page         *int    `json:"page,omitempty" min:"1" default:"1" desc:"页码"`
	PageSize     *int    `json:"pageSize,omitempty" min:"1" max:"50" default:"20" desc:"每页条数"`
}

type scheduledJobSaveAIInput struct {
	Project             string                         `json:"project" desc:"项目 ID 或 identifier"`
	Job                 *string                        `json:"job,omitempty" desc:"修改时传入已有定时任务 ID 或名称；留空则创建新定时任务"`
	Name                string                         `json:"name" desc:"定时任务名称"`
	Description         string                         `json:"description,omitempty" desc:"可选描述"`
	JobType             string                         `json:"jobType" enum:"script_job|container_exec" desc:"执行类型：script_job（独立脚本 Job）或 container_exec（容器内执行命令）"`
	CronExpr            string                         `json:"cronExpr" desc:"标准 5 段 Cron 表达式，例如 0 3 * * *"`
	Timezone            string                         `json:"timezone,omitempty" default:"UTC" desc:"IANA 时区，例如 Asia/Shanghai"`
	ConcurrencyPolicy   string                         `json:"concurrencyPolicy,omitempty" enum:"forbid|allow" default:"forbid" desc:"并发策略"`
	TimeoutSeconds      int                            `json:"timeoutSeconds,omitempty" min:"10" max:"3600" default:"300" desc:"超时秒数"`
	Enabled             *bool                          `json:"enabled,omitempty" desc:"是否启用，创建时默认 true"`
	ClusterID           string                         `json:"clusterId,omitempty" desc:"可选目标集群 ID"`
	DeploymentTargetID  string                         `json:"deploymentTargetId,omitempty" desc:"关联部署配置 ID（container_exec 必填；script_job 可选）"`
	ContainerName       string                         `json:"containerName,omitempty" desc:"container_exec 可选指定容器名"`
	Command             string                         `json:"command,omitempty" desc:"container_exec 要执行的命令"`
	ImageSource         string                         `json:"imageSource,omitempty" enum:"target|custom" desc:"script_job 镜像来源"`
	ImageRef            string                         `json:"imageRef,omitempty" desc:"imageSource=custom 时的镜像地址"`
	ScriptSource        string                         `json:"scriptSource,omitempty" enum:"inline|hook" desc:"script_job 脚本来源"`
	HookConfigID        string                         `json:"hookConfigId,omitempty" desc:"scriptSource=hook 时引用的项目 Hook ID"`
	Shell               string                         `json:"shell,omitempty" enum:"sh|bash" default:"sh" desc:"script_job Shell 类型"`
	Script              string                         `json:"script,omitempty" desc:"scriptSource=inline 时的脚本正文"`
	RuntimeConfigSetIDs []string                       `json:"runtimeConfigSetIds,omitempty" desc:"可选引用的项目共享运行配置 ID 列表"`
	EnvVars             map[string]string              `json:"envVars,omitempty" desc:"可选额外明文环境变量"`
	CPURequest          string                         `json:"cpuRequest,omitempty" desc:"可选 CPU 配额，例如 500m"`
	MemoryRequest       string                         `json:"memoryRequest,omitempty" desc:"可选内存配额，例如 512Mi"`
	DataVolumes         []scheduledJobVolumeMountInput `json:"dataVolumes,omitempty" desc:"可选挂载的项目数据卷列表"`
}

type scheduledJobToggleAIInput struct {
	Project string `json:"project" desc:"项目 ID 或 identifier"`
	Job     string `json:"job" desc:"定时任务 ID 或名称"`
	Enabled bool   `json:"enabled" desc:"目标启用状态"`
}

type scheduledJobTriggerAIInput struct {
	Project string `json:"project" desc:"项目 ID 或 identifier"`
	Job     string `json:"job" desc:"定时任务 ID 或名称"`
}

type scheduledJobDeleteAIInput struct {
	Project string `json:"project" desc:"项目 ID 或 identifier"`
	Job     string `json:"job" desc:"定时任务 ID 或名称"`
}

func (h *Handler) registerScheduledJobAITools(reg *aitool.Registry) {
	aitool.Register(reg, aitool.Spec[scheduledJobListAIInput, map[string]any]{
		Name:           "runtime_list_scheduled_jobs",
		Domain:         aitool.DomainRuntime,
		Title:          "查看项目定时任务",
		Summary:        "列出项目空间的定时任务，或查看单个定时任务的完整配置与未来触发时间",
		Tags:           []string{"scheduled-jobs", "cron", "backup"},
		AliasesZH:      []string{"定时任务列表", "查看定时任务", "定时备份列表"},
		AliasesEN:      []string{"list scheduled jobs", "get scheduled job", "cron jobs"},
		ApprovalTier:   aitool.ApprovalTierL0,
		Effect:         aitool.EffectRead,
		RequiredScopes: []string{string(authz.ActionScheduledJobRead)},
		Execute:        h.execScheduledJobListAI,
	})
	aitool.Register(reg, aitool.Spec[scheduledJobListRunsAIInput, map[string]any]{
		Name:           "runtime_list_scheduled_job_runs",
		Domain:         aitool.DomainRuntime,
		Title:          "查看定时任务执行记录",
		Summary:        "列出定时任务的执行历史，或查看单次执行的详细状态与尾部日志",
		Tags:           []string{"scheduled-jobs", "logs", "cron"},
		AliasesZH:      []string{"定时任务执行历史", "查看定时任务日志", "定时备份日志"},
		AliasesEN:      []string{"list scheduled job runs", "get scheduled job log"},
		ApprovalTier:   aitool.ApprovalTierL0,
		Effect:         aitool.EffectRead,
		RequiredScopes: []string{string(authz.ActionScheduledJobRead)},
		Execute:        h.execScheduledJobListRunsAI,
	})
	aitool.Register(reg, aitool.Spec[scheduledJobSaveAIInput, scheduledJobResponse]{
		Name:           "runtime_save_scheduled_job",
		Domain:         aitool.DomainRuntime,
		Title:          "保存项目定时任务",
		Summary:        "创建或更新项目空间定时任务（支持 script_job 独立脚本 Job 与 container_exec 容器命令）",
		Tags:           []string{"scheduled-jobs", "cron", "backup"},
		AliasesZH:      []string{"创建定时任务", "修改定时任务", "配置定时备份"},
		AliasesEN:      []string{"create scheduled job", "update scheduled job", "save cron job"},
		ApprovalTier:   aitool.ApprovalTierL2,
		Effect:         aitool.EffectWrite,
		RequiredScopes: []string{string(authz.ActionScheduledJobWrite)},
		Verification: []aitool.OperationVerification{
			{
				OperationID:    "runtime_list_scheduled_jobs",
				Family:         "resource",
				IDFrom:         "result.id",
				ReadIDArgument: "job",
				Expect:         "present",
			},
		},
		Preview: h.previewScheduledJobSaveAI,
		Execute: h.execScheduledJobSaveAI,
	})
	aitool.Register(reg, aitool.Spec[scheduledJobToggleAIInput, scheduledJobResponse]{
		Name:           "runtime_toggle_scheduled_job",
		Domain:         aitool.DomainRuntime,
		Title:          "启停项目定时任务",
		Summary:        "启用或暂停指定的项目定时任务",
		Tags:           []string{"scheduled-jobs", "cron"},
		AliasesZH:      []string{"启用定时任务", "暂停定时任务", "开关定时任务"},
		AliasesEN:      []string{"enable scheduled job", "disable scheduled job", "toggle cron job"},
		ApprovalTier:   aitool.ApprovalTierL1,
		Effect:         aitool.EffectWrite,
		RequiredScopes: []string{string(authz.ActionScheduledJobWrite)},
		Verification: []aitool.OperationVerification{
			{
				OperationID:    "runtime_list_scheduled_jobs",
				Family:         "resource",
				IDFrom:         "result.id",
				ReadIDArgument: "job",
				Expect:         "present",
			},
		},
		Execute: h.execScheduledJobToggleAI,
	})
	aitool.Register(reg, aitool.Spec[scheduledJobTriggerAIInput, model.ScheduledJobRun]{
		Name:           "runtime_trigger_scheduled_job",
		Domain:         aitool.DomainRuntime,
		Title:          "立即触发定时任务",
		Summary:        "立即手动触发执行一次项目定时任务",
		Tags:           []string{"scheduled-jobs", "cron", "backup"},
		AliasesZH:      []string{"立即执行定时任务", "手动触发定时任务", "立刻跑一次备份"},
		AliasesEN:      []string{"trigger scheduled job", "run scheduled job now"},
		ApprovalTier:   aitool.ApprovalTierL1,
		Effect:         aitool.EffectWrite,
		RequiredScopes: []string{string(authz.ActionScheduledJobTrigger)},
		Verification: []aitool.OperationVerification{
			{
				OperationID:    "runtime_list_scheduled_job_runs",
				Family:         "resource",
				IDFrom:         "result.id",
				ReadIDArgument: "runId",
				Expect:         "present",
			},
		},
		Execute: h.execScheduledJobTriggerAI,
	})
	aitool.Register(reg, aitool.Spec[scheduledJobDeleteAIInput, map[string]any]{
		Name:           "runtime_delete_scheduled_job",
		Domain:         aitool.DomainRuntime,
		Title:          "删除项目定时任务",
		Summary:        "删除指定的项目定时任务",
		Tags:           []string{"scheduled-jobs", "cron"},
		AliasesZH:      []string{"删除定时任务", "移除定时备份"},
		AliasesEN:      []string{"delete scheduled job", "remove cron job"},
		ApprovalTier:   aitool.ApprovalTierL2,
		Effect:         aitool.EffectWrite,
		RequiredScopes: []string{string(authz.ActionScheduledJobWrite)},
		Verification: []aitool.OperationVerification{
			{
				OperationID:    "runtime_list_scheduled_jobs",
				Family:         "resource",
				IDFrom:         "result.id",
				ReadIDArgument: "job",
				Expect:         "absent",
			},
		},
		Preview: h.previewScheduledJobDeleteAI,
		Execute: h.execScheduledJobDeleteAI,
	})
}

func (h *Handler) aiScratchGin(tc *aitool.ToolContext) *gin.Context {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	c.Request = req.WithContext(tc.Context())
	return c
}

func (h *Handler) resolveScheduledJobForAI(db *gorm.DB, projectID, ref string) (model.ScheduledJob, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return model.ScheduledJob{}, aitool.BadRequest("scheduled_job.required", "job is required")
	}
	var jobs []model.ScheduledJob
	if err := db.Where("project_id = ?", projectID).Find(&jobs).Error; err != nil {
		return model.ScheduledJob{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	return aitool.ResolveUniqueByIDOrName(
		jobs,
		"scheduled_job",
		"scheduled_job.not_found",
		ref,
		func(item model.ScheduledJob) string { return item.ID },
		func(item model.ScheduledJob) string { return item.Name },
	)
}

func (h *Handler) execScheduledJobListAI(tc *aitool.ToolContext, in scheduledJobListAIInput) (map[string]any, error) {
	_, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobRead)
	if err != nil {
		return nil, err
	}
	db := h.aiDB(tc)
	if in.Job != nil && strings.TrimSpace(*in.Job) != "" {
		job, err := h.resolveScheduledJobForAI(db, project.ID, *in.Job)
		if err != nil {
			return nil, err
		}
		return map[string]any{"job": scheduledJobToResponse(job, true)}, nil
	}
	page, pageSize := 1, 20
	if in.Page != nil && *in.Page > 0 {
		page = *in.Page
	}
	if in.PageSize != nil && *in.PageSize > 0 {
		pageSize = min(*in.PageSize, 50)
	}
	query := db.Model(&model.ScheduledJob{}).Where("project_id = ?", project.ID)
	if in.JobType != nil && strings.TrimSpace(*in.JobType) != "" {
		query = query.Where("job_type = ?", strings.TrimSpace(*in.JobType))
	}
	if in.Enabled != nil {
		query = query.Where("enabled = ?", *in.Enabled)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	var jobs []model.ScheduledJob
	if err := query.Order("created_at desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&jobs).Error; err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	items := make([]scheduledJobResponse, 0, len(jobs))
	for _, j := range jobs {
		items = append(items, scheduledJobToResponse(j, false))
	}
	return map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize}, nil
}

func (h *Handler) execScheduledJobListRunsAI(tc *aitool.ToolContext, in scheduledJobListRunsAIInput) (map[string]any, error) {
	_, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobRead)
	if err != nil {
		return nil, err
	}
	db := h.aiDB(tc)
	job, err := h.resolveScheduledJobForAI(db, project.ID, in.Job)
	if err != nil {
		return nil, err
	}
	if in.RunID != nil && strings.TrimSpace(*in.RunID) != "" {
		var run model.ScheduledJobRun
		if err := db.First(&run, "id = ? AND scheduled_job_id = ? AND project_id = ?", strings.TrimSpace(*in.RunID), job.ID, project.ID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, aitool.NotFound("scheduled_job_run.not_found", "scheduled job run not found")
			}
			return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
		}
		tail := defaultHookRunLogTailBytes
		if in.LogTailBytes != nil && *in.LogTailBytes > 0 {
			tail = min(*in.LogTailBytes, maxHookRunLogTailBytes)
		}
		var logRow model.ScheduledJobRunLog
		content := ""
		truncated := false
		if err := db.First(&logRow, "run_id = ? AND project_id = ?", run.ID, project.ID).Error; err == nil {
			content = logRow.Content
			truncated = logRow.Truncated
			if len(content) > tail {
				content = content[len(content)-tail:]
				truncated = true
			}
		}
		return map[string]any{"run": run, "logContent": content, "logTruncated": truncated}, nil
	}
	page, pageSize := 1, 20
	if in.Page != nil && *in.Page > 0 {
		page = *in.Page
	}
	if in.PageSize != nil && *in.PageSize > 0 {
		pageSize = min(*in.PageSize, 50)
	}
	query := db.Model(&model.ScheduledJobRun{}).Where("project_id = ? AND scheduled_job_id = ?", project.ID, job.ID)
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		query = query.Where("status = ?", strings.TrimSpace(*in.Status))
	}
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	var runs []model.ScheduledJobRun
	if err := query.Order("created_at desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&runs).Error; err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	return map[string]any{"items": runs, "total": total, "page": page, "pageSize": pageSize}, nil
}

func scheduledJobInputFromAI(in scheduledJobSaveAIInput) scheduledJobInput {
	return scheduledJobInput{
		Name:                in.Name,
		Description:         in.Description,
		JobType:             in.JobType,
		CronExpr:            in.CronExpr,
		Timezone:            in.Timezone,
		ConcurrencyPolicy:   in.ConcurrencyPolicy,
		TimeoutSeconds:      in.TimeoutSeconds,
		Enabled:             in.Enabled,
		ClusterID:           in.ClusterID,
		DeploymentTargetID:  in.DeploymentTargetID,
		ContainerName:       in.ContainerName,
		Command:             in.Command,
		ImageSource:         in.ImageSource,
		ImageRef:            in.ImageRef,
		ScriptSource:        in.ScriptSource,
		HookConfigID:        in.HookConfigID,
		Shell:               in.Shell,
		Script:              in.Script,
		RuntimeConfigSetIDs: in.RuntimeConfigSetIDs,
		EnvVars:             in.EnvVars,
		CPURequest:          in.CPURequest,
		MemoryRequest:       in.MemoryRequest,
		DataVolumes:         in.DataVolumes,
	}
}

func (h *Handler) authorizeContainerExecForAI(tc *aitool.ToolContext, projectRef string) error {
	if _, _, _, err := h.authorizeProjectForAI(tc, projectRef, authz.ActionDeploymentExec); err != nil {
		return err
	}
	if tc != nil && tc.Gin != nil {
		if token, bearer := h.host.CurrentAccessTokenFromContext(tc.Gin); bearer && !authz.AccessTokenAllows(token.Scope, string(authz.ActionDeploymentExec)) {
			return aitool.Forbidden("auth.token.scope_insufficient", "access token lacks deployment:exec scope")
		}
	}
	return nil
}

func (h *Handler) previewScheduledJobSaveAI(tc *aitool.ToolContext, in scheduledJobSaveAIInput) (*aitool.PreviewResult, error) {
	user, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobWrite)
	if err != nil {
		return nil, err
	}
	if err := ensureProjectCanMutateForAI(project); err != nil {
		return nil, err
	}
	db := h.aiDB(tc)
	var existing *model.ScheduledJob
	action := "create"
	resolvedID := ""
	if in.Job != nil && strings.TrimSpace(*in.Job) != "" {
		found, resolveErr := h.resolveScheduledJobForAI(db, project.ID, *in.Job)
		if resolveErr != nil {
			return nil, resolveErr
		}
		existing = &found
		resolvedID = found.ID
		action = "update"
	}
	if strings.TrimSpace(in.JobType) == model.ScheduledJobTypeContainerExec || (existing != nil && existing.JobType == model.ScheduledJobTypeContainerExec) {
		if execErr := h.authorizeContainerExecForAI(tc, in.Project); execErr != nil {
			return nil, execErr
		}
	}
	scratch := h.aiScratchGin(tc)
	draft, err := validateAndBuildScheduledJob(
		db,
		project,
		user.ID,
		scheduledJobInputFromAI(in),
		existing,
		func(clusterID string) (model.RuntimeCluster, bool) {
			return h.host.RuntimeClusterForProjectUse(scratch, user, project.ID, clusterID)
		},
	)
	if err != nil {
		return nil, aitool.BadRequest("scheduled_job.invalid_input", err.Error())
	}
	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("%s scheduled job %q (%s, %s %s)", action, draft.Name, draft.JobType, draft.CronExpr, draft.Timezone),
			TargetResource: "scheduled_job",
			TargetID:       resolvedID,
			ProjectID:      project.ID,
			Changes: []aitool.PreviewChange{
				{Field: "jobType", After: draft.JobType, Action: action},
				{Field: "cronExpr", After: draft.CronExpr, Action: action},
				{Field: "timezone", After: draft.Timezone, Action: action},
				{Field: "enabled", After: draft.Enabled, Action: action},
			},
		},
		LockedPayload: lockedScheduledJobMutation{
			ProjectID:     project.ID,
			ResolvedJobID: resolvedID,
		},
	}, nil
}

func (h *Handler) execScheduledJobSaveAI(tc *aitool.ToolContext, in scheduledJobSaveAIInput) (scheduledJobResponse, error) {
	user, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobWrite)
	if err != nil {
		return scheduledJobResponse{}, err
	}
	if err := ensureProjectCanMutateForAI(project); err != nil {
		return scheduledJobResponse{}, err
	}
	db := h.aiDB(tc)
	var locked lockedScheduledJobMutation
	if len(tc.LockedPayload) > 0 {
		if err := tc.UnmarshalLockedPayload(&locked); err != nil {
			return scheduledJobResponse{}, aitool.BadRequest("ai.preview_lock_invalid", "invalid preview lock payload")
		}
		if locked.ProjectID != "" && locked.ProjectID != project.ID {
			return scheduledJobResponse{}, aitool.Forbidden("ai.preview_lock_mismatch", "preview lock project mismatch")
		}
	}
	var existing *model.ScheduledJob
	if locked.ResolvedJobID != "" {
		var found model.ScheduledJob
		if err := db.First(&found, "id = ? AND project_id = ?", locked.ResolvedJobID, project.ID).Error; err != nil {
			return scheduledJobResponse{}, aitool.NotFound("scheduled_job.not_found", "scheduled job not found")
		}
		existing = &found
	} else if in.Job != nil && strings.TrimSpace(*in.Job) != "" {
		found, resolveErr := h.resolveScheduledJobForAI(db, project.ID, *in.Job)
		if resolveErr != nil {
			return scheduledJobResponse{}, resolveErr
		}
		existing = &found
	}
	if strings.TrimSpace(in.JobType) == model.ScheduledJobTypeContainerExec || (existing != nil && existing.JobType == model.ScheduledJobTypeContainerExec) {
		if execErr := h.authorizeContainerExecForAI(tc, in.Project); execErr != nil {
			return scheduledJobResponse{}, execErr
		}
	}
	scratch := h.aiScratchGin(tc)
	draft, err := validateAndBuildScheduledJob(
		db,
		project,
		user.ID,
		scheduledJobInputFromAI(in),
		existing,
		func(clusterID string) (model.RuntimeCluster, bool) {
			return h.host.RuntimeClusterForProjectUse(scratch, user, project.ID, clusterID)
		},
	)
	if err != nil {
		return scheduledJobResponse{}, aitool.BadRequest("scheduled_job.invalid_input", err.Error())
	}
	if existing == nil {
		if err := db.Create(&draft).Error; err != nil {
			return scheduledJobResponse{}, aitool.NewError(http.StatusInternalServerError, "database.write_failed", err.Error())
		}
		h.host.AuditWithContext(user.ID, "scheduled_job.create", draft.ID, true, draft.Name, tc.Context())
	} else {
		if err := db.Save(&draft).Error; err != nil {
			return scheduledJobResponse{}, aitool.NewError(http.StatusInternalServerError, "database.write_failed", err.Error())
		}
		h.host.AuditWithContext(user.ID, "scheduled_job.update", draft.ID, true, draft.Name, tc.Context())
	}
	return scheduledJobToResponse(draft, true), nil
}

func (h *Handler) execScheduledJobToggleAI(tc *aitool.ToolContext, in scheduledJobToggleAIInput) (scheduledJobResponse, error) {
	user, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobWrite)
	if err != nil {
		return scheduledJobResponse{}, err
	}
	if err := ensureProjectCanMutateForAI(project); err != nil {
		return scheduledJobResponse{}, err
	}
	db := h.aiDB(tc)
	job, err := h.resolveScheduledJobForAI(db, project.ID, in.Job)
	if err != nil {
		return scheduledJobResponse{}, err
	}
	var nextRunPtr *time.Time
	if in.Enabled {
		if job.JobType == model.ScheduledJobTypeContainerExec {
			if execErr := h.authorizeContainerExecForAI(tc, in.Project); execErr != nil {
				return scheduledJobResponse{}, execErr
			}
		}
		next, nextErr := scheduledjob.NextRunAt(job.CronExpr, job.Timezone, time.Now().UTC())
		if nextErr != nil {
			return scheduledJobResponse{}, aitool.BadRequest("scheduled_job.invalid_cron", nextErr.Error())
		}
		nextRunPtr = &next
	}
	job.Enabled = in.Enabled
	job.NextRunAt = nextRunPtr
	job.UpdatedBy = user.ID
	if err := db.Model(&job).Updates(map[string]any{
		"enabled":     in.Enabled,
		"next_run_at": nextRunPtr,
		"updated_by":  user.ID,
	}).Error; err != nil {
		return scheduledJobResponse{}, aitool.NewError(http.StatusInternalServerError, "database.write_failed", err.Error())
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.toggle", job.ID, true, fmt.Sprintf("enabled=%t", in.Enabled), tc.Context())
	return scheduledJobToResponse(job, true), nil
}

func (h *Handler) execScheduledJobTriggerAI(tc *aitool.ToolContext, in scheduledJobTriggerAIInput) (model.ScheduledJobRun, error) {
	user, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobTrigger)
	if err != nil {
		return model.ScheduledJobRun{}, err
	}
	if err := ensureProjectCanMutateForAI(project); err != nil {
		return model.ScheduledJobRun{}, err
	}
	db := h.aiDB(tc)
	job, err := h.resolveScheduledJobForAI(db, project.ID, in.Job)
	if err != nil {
		return model.ScheduledJobRun{}, err
	}
	if job.JobType == model.ScheduledJobTypeContainerExec {
		if execErr := h.authorizeContainerExecForAI(tc, in.Project); execErr != nil {
			return model.ScheduledJobRun{}, execErr
		}
		var target model.DeploymentTarget
		if err := db.First(&target, "id = ? AND project_id = ?", job.DeploymentTargetID, project.ID).Error; err != nil {
			return model.ScheduledJobRun{}, aitool.NotFound("deployment_target.not_found", "bound deployment target not found")
		}
		if !runtimeaccess.Enabled(project.WebConsoleEnabled, target.WebConsoleEnabled) {
			return model.ScheduledJobRun{}, aitool.Forbidden("runtime.web_console_disabled", "web console and container exec are disabled for this project or deployment target")
		}
	} else {
		scratch := h.aiScratchGin(tc)
		if !h.host.EnsureBillingAllowsDeployChange(scratch, project.ID) {
			return model.ScheduledJobRun{}, aitool.Forbidden("billing.insufficient_balance", "project billing does not allow launching scheduled job")
		}
	}

	now := time.Now().UTC()
	var run model.ScheduledJobRun
	var conflict bool
	if err := db.Transaction(func(tx *gorm.DB) error {
		q := tx.Where("id = ? AND project_id = ?", job.ID, project.ID)
		if tx.Dialector.Name() == "postgres" {
			q = q.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		var lockedJob model.ScheduledJob
		if err := q.First(&lockedJob).Error; err != nil {
			return err
		}
		if lockedJob.ConcurrencyPolicy != model.ScheduledJobConcurrencyAllow {
			active, activeErr := hasActiveScheduledJobRun(tx, lockedJob.ID)
			if activeErr != nil {
				return activeErr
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
		return model.ScheduledJobRun{}, aitool.NewError(http.StatusInternalServerError, "database.write_failed", err.Error())
	}
	if conflict {
		return model.ScheduledJobRun{}, aitool.NewError(http.StatusConflict, "scheduled_job.concurrency_forbid", "a run for this scheduled job is already active")
	}
	if !h.host.EnqueueScheduledJobRun(tc.Context(), run.ID, job.ID, project.ID, user.ID) {
		failedAt := time.Now().UTC()
		_ = db.Model(&model.ScheduledJobRun{}).Where("id = ?", run.ID).Updates(map[string]any{
			"status":       model.ScheduledJobRunStatusFailed,
			"failure_code": "scheduled_job.queue_unavailable",
			"message":      "worker task queue is unavailable",
			"finished_at":  &failedAt,
		}).Error
		_ = db.Model(&model.ScheduledJob{}).Where("id = ? AND last_run_id = ?", job.ID, run.ID).Updates(map[string]any{
			"last_status": model.ScheduledJobRunStatusFailed,
			"last_run_at": &failedAt,
		}).Error
		return model.ScheduledJobRun{}, aitool.NewError(http.StatusServiceUnavailable, "scheduled_job.queue_unavailable", "worker task queue is unavailable")
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.trigger", job.ID, true, run.ID, tc.Context())
	return run, nil
}

func (h *Handler) previewScheduledJobDeleteAI(tc *aitool.ToolContext, in scheduledJobDeleteAIInput) (*aitool.PreviewResult, error) {
	_, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobWrite)
	if err != nil {
		return nil, err
	}
	if err := ensureProjectCanMutateForAI(project); err != nil {
		return nil, err
	}
	job, err := h.resolveScheduledJobForAI(h.aiDB(tc), project.ID, in.Job)
	if err != nil {
		return nil, err
	}
	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("Delete scheduled job %q (%s)", job.Name, job.ID),
			TargetResource: "scheduled_job",
			TargetID:       job.ID,
			ProjectID:      project.ID,
			Changes:        []aitool.PreviewChange{{Field: "scheduledJob", Before: job.ID, Action: "delete"}},
		},
		LockedPayload: lockedScheduledJobMutation{
			ProjectID:     project.ID,
			ResolvedJobID: job.ID,
		},
	}, nil
}

func (h *Handler) execScheduledJobDeleteAI(tc *aitool.ToolContext, in scheduledJobDeleteAIInput) (map[string]any, error) {
	user, project, _, err := h.authorizeProjectForAI(tc, in.Project, authz.ActionScheduledJobWrite)
	if err != nil {
		return nil, err
	}
	if err := ensureProjectCanMutateForAI(project); err != nil {
		return nil, err
	}
	db := h.aiDB(tc)
	var locked lockedScheduledJobMutation
	if len(tc.LockedPayload) > 0 {
		if err := tc.UnmarshalLockedPayload(&locked); err != nil {
			return nil, aitool.BadRequest("ai.preview_lock_invalid", "invalid preview lock payload")
		}
		if locked.ProjectID != "" && locked.ProjectID != project.ID {
			return nil, aitool.Forbidden("ai.preview_lock_mismatch", "preview lock project mismatch")
		}
	}
	var job model.ScheduledJob
	if locked.ResolvedJobID != "" {
		if err := db.First(&job, "id = ? AND project_id = ?", locked.ResolvedJobID, project.ID).Error; err != nil {
			return nil, aitool.NotFound("scheduled_job.not_found", "scheduled job not found")
		}
	} else {
		var resolveErr error
		job, resolveErr = h.resolveScheduledJobForAI(db, project.ID, in.Job)
		if resolveErr != nil {
			return nil, resolveErr
		}
	}
	if err := db.Delete(&job).Error; err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.write_failed", err.Error())
	}
	h.host.AuditWithContext(user.ID, "scheduled_job.delete", job.ID, true, job.Name, tc.Context())
	return map[string]any{"deleted": true, "id": job.ID, "name": job.Name}, nil
}
