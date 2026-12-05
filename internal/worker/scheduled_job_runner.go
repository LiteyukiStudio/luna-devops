package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/billing"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/resourcepolicy"
	"github.com/LiteyukiStudio/devops/internal/runtimeaccess"
	"github.com/LiteyukiStudio/devops/internal/scheduledjob"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	scheduledJobDefaultCPU    = "500m"
	scheduledJobDefaultMemory = "512Mi"
	scheduledJobMaxLogBytes   = 256 * 1024
	scheduledJobQueueStaleAge = 5 * time.Minute
	scheduledJobRunStaleGrace = 2 * time.Minute
)

type runtimeExecRunner interface {
	RuntimeExec(ctx context.Context, options kubeprovider.RuntimeExecOptions) (kubeprovider.RuntimeExecResult, error)
}

type scheduledJobVolumeMountSpec struct {
	Name            string `json:"name"`
	MountPath       string `json:"mountPath"`
	ProjectVolumeID string `json:"projectVolumeId"`
	ReadOnly        bool   `json:"readOnly"`
}

func (r *Runner) handleScheduledJobScan(ctx context.Context, _ *asynq.Task) error {
	now := time.Now().UTC()
	r.reapStaleScheduledJobRuns(ctx, now)
	return r.scanDueScheduledJobs(ctx, now)
}

func (r *Runner) reapStaleScheduledJobRuns(ctx context.Context, now time.Time) {
	// 1. Reap orphaned queued runs that never started within grace window.
	var staleQueued []model.ScheduledJobRun
	if err := r.db.WithContext(ctx).
		Where("status = ? AND created_at < ?", model.ScheduledJobRunStatusQueued, now.Add(-scheduledJobQueueStaleAge)).
		Limit(50).
		Find(&staleQueued).Error; err == nil {
		for _, run := range staleQueued {
			res := r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).
				Where("id = ? AND status = ?", run.ID, model.ScheduledJobRunStatusQueued).
				Updates(map[string]any{
					"status":       model.ScheduledJobRunStatusFailed,
					"failure_code": "scheduled_job.queue_stale",
					"message":      "queued run expired before worker pickup",
					"finished_at":  &now,
				})
			if res.Error == nil && res.RowsAffected > 0 {
				_ = r.db.WithContext(ctx).Model(&model.ScheduledJob{}).
					Where("id = ? AND last_run_id = ?", run.ScheduledJobID, run.ID).
					Updates(map[string]any{"last_status": model.ScheduledJobRunStatusFailed, "last_run_at": &now}).Error
			}
		}
	}

	// 2. Reap running runs that exceeded job timeout + grace (e.g. worker crash).
	var activeRuns []model.ScheduledJobRun
	if err := r.db.WithContext(ctx).
		Where("status = ? AND started_at IS NOT NULL", model.ScheduledJobRunStatusRunning).
		Limit(50).
		Find(&activeRuns).Error; err == nil {
		for _, run := range activeRuns {
			if run.StartedAt == nil {
				continue
			}
			timeoutSec := 300
			var job model.ScheduledJob
			if err := r.db.WithContext(ctx).Unscoped().Select("timeout_seconds").First(&job, "id = ?", run.ScheduledJobID).Error; err == nil && job.TimeoutSeconds > 0 {
				timeoutSec = job.TimeoutSeconds
			}
			deadline := run.StartedAt.Add(time.Duration(timeoutSec)*time.Second + scheduledJobRunStaleGrace)
			if now.Before(deadline) {
				continue
			}
			durationMs := now.Sub(*run.StartedAt).Milliseconds()
			res := r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).
				Where("id = ? AND status = ?", run.ID, model.ScheduledJobRunStatusRunning).
				Updates(map[string]any{
					"status":       model.ScheduledJobRunStatusTimedOut,
					"exit_code":    124,
					"failure_code": "scheduled_job.worker_stale",
					"message":      "run exceeded timeout window without completion",
					"duration_ms":  durationMs,
					"finished_at":  &now,
				})
			if res.Error == nil && res.RowsAffected > 0 {
				_ = r.db.WithContext(ctx).Model(&model.ScheduledJob{}).
					Where("id = ? AND last_run_id = ?", run.ScheduledJobID, run.ID).
					Updates(map[string]any{"last_status": model.ScheduledJobRunStatusTimedOut, "last_run_at": &now}).Error
				run.Status = model.ScheduledJobRunStatusTimedOut
				run.FinishedAt = &now
				if run.JobType == model.ScheduledJobTypeScriptJob {
					_ = (billing.Service{DB: r.db}).SettleScheduledJobRun(billing.ScheduledJobUsageInput{
						Context:    ctx,
						Run:        run,
						FinishedAt: now,
						ActorID:    run.TriggeredBy,
					})
				}
			}
		}
	}
}

func (r *Runner) scanDueScheduledJobs(ctx context.Context, now time.Time) error {
	type queuedDispatch struct {
		runID          string
		scheduledJobID string
		projectID      string
		actorID        string
	}
	var dispatches []queuedDispatch

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Where("enabled = ? AND next_run_at IS NOT NULL AND next_run_at <= ?", true, now).
			Order("next_run_at asc").
			Limit(50)
		if tx.Dialector.Name() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		var jobs []model.ScheduledJob
		if err := query.Find(&jobs).Error; err != nil {
			return err
		}
		for _, job := range jobs {
			scheduledFor := now
			if job.NextRunAt != nil {
				scheduledFor = job.NextRunAt.UTC()
			}
			nextRunAt, nextErr := scheduledjob.NextRunAt(job.CronExpr, job.Timezone, now)
			if nextErr != nil {
				_ = tx.Model(&model.ScheduledJob{}).Where("id = ?", job.ID).Updates(map[string]any{
					"enabled":     false,
					"next_run_at": nil,
					"last_status": model.ScheduledJobRunStatusFailed,
				}).Error
				continue
			}

			skip := false
			if job.ConcurrencyPolicy != model.ScheduledJobConcurrencyAllow {
				var activeCount int64
				if err := tx.Model(&model.ScheduledJobRun{}).
					Where("scheduled_job_id = ? AND status IN ?", job.ID, []string{model.ScheduledJobRunStatusQueued, model.ScheduledJobRunStatusRunning}).
					Count(&activeCount).Error; err != nil {
					return err
				}
				if activeCount > 0 {
					skip = true
				}
			}

			runID := id.New("sjrun")
			if skip {
				finishedAt := now
				skippedRun := model.ScheduledJobRun{
					ID:                 runID,
					ScheduledJobID:     job.ID,
					ProjectID:          job.ProjectID,
					ApplicationID:      job.ApplicationID,
					DeploymentTargetID: job.DeploymentTargetID,
					ClusterID:          job.ClusterID,
					JobName:            job.Name,
					JobType:            job.JobType,
					TriggerType:        model.ScheduledJobTriggerCron,
					TriggeredBy:        job.CreatedBy,
					Status:             model.ScheduledJobRunStatusSkipped,
					FailureCode:        "scheduled_job.concurrency_forbid",
					Message:            "previous run is still active",
					ScheduledFor:       &scheduledFor,
					StartedAt:          &now,
					FinishedAt:         &finishedAt,
				}
				if err := tx.Create(&skippedRun).Error; err != nil {
					return err
				}
				if err := tx.Model(&model.ScheduledJob{}).Where("id = ?", job.ID).Updates(map[string]any{
					"next_run_at": &nextRunAt,
					"last_run_id": runID,
					"last_run_at": &now,
					"last_status": model.ScheduledJobRunStatusSkipped,
				}).Error; err != nil {
					return err
				}
				continue
			}

			run := model.ScheduledJobRun{
				ID:                 runID,
				ScheduledJobID:     job.ID,
				ProjectID:          job.ProjectID,
				ApplicationID:      job.ApplicationID,
				DeploymentTargetID: job.DeploymentTargetID,
				ClusterID:          job.ClusterID,
				JobName:            job.Name,
				JobType:            job.JobType,
				TriggerType:        model.ScheduledJobTriggerCron,
				TriggeredBy:        job.CreatedBy,
				Status:             model.ScheduledJobRunStatusQueued,
				ScheduledFor:       &scheduledFor,
			}
			if err := tx.Create(&run).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.ScheduledJob{}).Where("id = ?", job.ID).Updates(map[string]any{
				"next_run_at": &nextRunAt,
				"last_run_id": runID,
				"last_run_at": &now,
				"last_status": model.ScheduledJobRunStatusQueued,
			}).Error; err != nil {
				return err
			}
			dispatches = append(dispatches, queuedDispatch{
				runID:          runID,
				scheduledJobID: job.ID,
				projectID:      job.ProjectID,
				actorID:        job.CreatedBy,
			})
		}
		return nil
	})
	if err != nil {
		return err
	}
	if r.taskClient == nil {
		return nil
	}
	for _, item := range dispatches {
		if _, enqueueErr := r.taskClient.EnqueueScheduledJobRun(ctx, tasks.ScheduledJobRunPayload{
			RunID:          item.runID,
			ScheduledJobID: item.scheduledJobID,
			ProjectID:      item.projectID,
			ActorID:        item.actorID,
		}); enqueueErr != nil {
			failedAt := time.Now().UTC()
			_ = r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).
				Where("id = ? AND status = ?", item.runID, model.ScheduledJobRunStatusQueued).
				Updates(map[string]any{
					"status":       model.ScheduledJobRunStatusFailed,
					"failure_code": "scheduled_job.queue_unavailable",
					"message":      "failed to enqueue scheduled job run",
					"finished_at":  &failedAt,
				}).Error
			_ = r.db.WithContext(ctx).Model(&model.ScheduledJob{}).
				Where("id = ? AND last_run_id = ?", item.scheduledJobID, item.runID).
				Updates(map[string]any{
					"last_status": model.ScheduledJobRunStatusFailed,
					"last_run_at": &failedAt,
				}).Error
			telemetry.LogError(ctx, "Failed to enqueue scheduled job run", "worker.scheduled_job.enqueue_failed",
				"worker.scheduled_job.scan", "scheduled_job.enqueue_failed", enqueueErr)
		}
	}
	return nil
}

func (r *Runner) handleScheduledJobRun(ctx context.Context, task *asynq.Task) error {
	var payload tasks.ScheduledJobRunPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return err
	}
	return r.executeScheduledJobRun(ctx, strings.TrimSpace(payload.RunID))
}

func (r *Runner) executeScheduledJobRun(ctx context.Context, runID string) error {
	if runID == "" {
		return nil
	}
	startedAt := time.Now().UTC()
	claim := r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).
		Where("id = ? AND status = ?", runID, model.ScheduledJobRunStatusQueued).
		Updates(map[string]any{
			"status":     model.ScheduledJobRunStatusRunning,
			"started_at": &startedAt,
		})
	if claim.Error != nil {
		return claim.Error
	}
	if claim.RowsAffected != 1 {
		return nil
	}

	var run model.ScheduledJobRun
	if err := r.db.WithContext(ctx).First(&run, "id = ?", runID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	run.StartedAt = &startedAt
	run.Status = model.ScheduledJobRunStatusRunning

	var job model.ScheduledJob
	if err := r.db.WithContext(ctx).Unscoped().First(&job, "id = ?", run.ScheduledJobID).Error; err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.not_found", err.Error(), "", "", nil)
	}
	var project model.Project
	if err := r.db.WithContext(ctx).First(&project, "id = ?", job.ProjectID).Error; err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "project.not_found", err.Error(), "", "", nil)
	}
	if status := strings.TrimSpace(project.DeleteStatus); status != "" && status != "active" && status != "delete_failed" {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "project.delete_in_progress", "project is being deleted", "", "", nil)
	}

	_ = r.db.WithContext(ctx).Model(&model.ScheduledJob{}).Where("id = ?", job.ID).Updates(map[string]any{
		"last_run_id": run.ID,
		"last_run_at": &startedAt,
		"last_status": model.ScheduledJobRunStatusRunning,
	}).Error

	switch job.JobType {
	case model.ScheduledJobTypeContainerExec:
		return r.executeScheduledContainerExec(ctx, project, job, run)
	default:
		return r.executeScheduledScriptJob(ctx, project, job, run)
	}
}

func (r *Runner) executeScheduledContainerExec(ctx context.Context, project model.Project, job model.ScheduledJob, run model.ScheduledJobRun) error {
	var target model.DeploymentTarget
	if err := r.db.WithContext(ctx).First(&target, "id = ? AND project_id = ?", job.DeploymentTargetID, project.ID).Error; err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "deployment_target.not_found", "bound deployment target not found", "", "", nil)
	}
	if !runtimeaccess.Enabled(project.WebConsoleEnabled, target.WebConsoleEnabled) {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "runtime.web_console_disabled", "web console and container exec are disabled for this project or deployment target", "", "", nil)
	}
	manager, err := r.kubernetesManager(ctx, target)
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "cluster.unavailable", err.Error(), "", "", nil)
	}
	execRunner, ok := manager.(runtimeExecRunner)
	if !ok {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "cluster.exec_unsupported", "cluster client does not support runtime exec", "", "", nil)
	}

	timeout := time.Duration(normalizePositive(job.TimeoutSeconds, 300)) * time.Second
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sensitiveValues := r.deploymentHookSensitiveValues(ctx, project.ID, target)
	_ = r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"command_snapshot": job.Command,
		"cluster_id":       target.ClusterID,
	}).Error

	result, err := execRunner.RuntimeExec(execCtx, kubeprovider.RuntimeExecOptions{
		RuntimePodSelection: kubeprovider.RuntimePodSelection{
			Namespace:          projectNamespace(project),
			DeploymentTargetID: target.ID,
			Container:          strings.TrimSpace(job.ContainerName),
		},
		Command: job.Command,
	})
	logs := combineExecLogs(result.Stdout, result.Stderr)
	if err != nil {
		status := model.ScheduledJobRunStatusFailed
		failureCode := "scheduled_job.exec_failed"
		exitCode := result.ExitCode
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			status = model.ScheduledJobRunStatusTimedOut
			failureCode = "scheduled_job.timeout"
			exitCode = 124
		} else if errors.Is(err, kubeprovider.ErrRuntimePodNotFound) {
			failureCode = "runtime.pod_not_found"
			exitCode = 1
		} else if exitCode == 0 {
			exitCode = 1
		}
		return r.finishScheduledJobRun(ctx, run, status, exitCode, failureCode, err.Error(), result.Pod, logs, sensitiveValues)
	}
	if result.ExitCode != 0 {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, result.ExitCode, "scheduled_job.non_zero_exit", fmt.Sprintf("command exited with code %d", result.ExitCode), result.Pod, logs, sensitiveValues)
	}
	return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusSucceeded, 0, "", "command completed", result.Pod, logs, sensitiveValues)
}

func (r *Runner) executeScheduledScriptJob(ctx context.Context, project model.Project, job model.ScheduledJob, run model.ScheduledJobRun) error {
	if err := r.ensureScheduledJobBillingAllowed(ctx, project); err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "billing.insufficient_balance", err.Error(), "", "", nil)
	}

	var target model.DeploymentTarget
	hasTarget := false
	if strings.TrimSpace(job.DeploymentTargetID) != "" {
		if err := r.db.WithContext(ctx).First(&target, "id = ? AND project_id = ?", job.DeploymentTargetID, project.ID).Error; err != nil {
			return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "deployment_target.not_found", "bound deployment target not found", "", "", nil)
		}
		hasTarget = true
	}

	clusterID := strings.TrimSpace(job.ClusterID)
	if hasTarget && strings.TrimSpace(target.ClusterID) != "" {
		clusterID = strings.TrimSpace(target.ClusterID)
	}
	cluster, err := r.runtimeClusterForClusterID(ctx, clusterID)
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "cluster.unavailable", err.Error(), "", "", nil)
	}
	if err := r.ensureClusterAuthorizedForProject(ctx, cluster, project.ID); err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "cluster.forbidden", err.Error(), "", "", nil)
	}
	var manager kubeprovider.NamespaceManager
	if hasTarget {
		manager, err = r.kubernetesManager(ctx, target)
	} else {
		manager, err = r.kubernetesManager(ctx, model.DeploymentTarget{ClusterID: cluster.ID})
	}
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "cluster.unavailable", err.Error(), "", "", nil)
	}

	imageRef, err := r.resolveScheduledJobImage(ctx, job, target, hasTarget)
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.image_missing", err.Error(), "", "", nil)
	}
	shell, script, err := r.resolveScheduledJobScript(ctx, project.ID, job)
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.script_missing", err.Error(), "", "", nil)
	}

	cpuQuota := firstNonEmpty(strings.TrimSpace(job.CPURequest), target.CPURequest, scheduledJobDefaultCPU)
	memoryQuota := firstNonEmpty(strings.TrimSpace(job.MemoryRequest), target.MemoryRequest, scheduledJobDefaultMemory)
	effectiveResources, err := resourcepolicy.Calculate(cpuQuota, memoryQuota, runtimeClusterResourcePolicy(cluster))
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.invalid_resources", err.Error(), "", "", nil)
	}

	envVars, secretData, sensitiveValues, err := r.resolveScheduledJobEnvAndSecrets(ctx, project.ID, job, target, hasTarget)
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.config_invalid", err.Error(), "", "", nil)
	}
	dataVolumes, err := r.resolveScheduledJobVolumes(ctx, project.ID, cluster.ID, job.DataVolumes)
	if err != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.volume_invalid", err.Error(), "", "", nil)
	}

	run.ClusterID = cluster.ID
	run.ImageRef = imageRef
	run.Shell = shell
	run.ScriptSnapshot = script
	run.CPURequest = cpuQuota
	run.MemoryRequest = memoryQuota
	_ = r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"cluster_id":      cluster.ID,
		"image_ref":       imageRef,
		"shell":           shell,
		"script_snapshot": script,
		"cpu_request":     cpuQuota,
		"memory_request":  memoryQuota,
	}).Error

	spec := kubeprovider.HookJobSpec{
		Name:               scheduledJobKubeName(run.ID),
		Namespace:          projectNamespace(project),
		ProjectID:          project.ID,
		ApplicationID:      job.ApplicationID,
		DeploymentTargetID: job.DeploymentTargetID,
		ScheduledJobID:     job.ID,
		ScheduledJobRunID:  run.ID,
		Image:              imageRef,
		Shell:              shell,
		Script:             script,
		EnvVars:            envVars,
		SecretData:         secretData,
		CPURequest:         effectiveResources.CPURequest,
		MemoryRequest:      effectiveResources.MemoryRequest,
		CPULimit:           effectiveResources.CPULimit,
		MemoryLimit:        effectiveResources.MemoryLimit,
		DataVolumes:        dataVolumes,
		TimeoutSeconds:     int32(normalizePositive(job.TimeoutSeconds, 300)),
	}
	if hasTarget {
		resourceName := applicationResourceName(target)
		spec.Stage = target.Stage
		spec.ConfigMapName = resourceName + "-config"
		spec.SecretName = resourceName + "-secret"
	}

	if nsErr := manager.EnsureNamespace(ctx, spec.Namespace, kubeprovider.ProjectNamespaceLabels(project.ID)); nsErr != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "cluster.namespace_failed", nsErr.Error(), "", "", sensitiveValues)
	}

	result, runErr := manager.RunHookJob(ctx, spec)
	if runErr != nil {
		return r.finishScheduledJobRun(ctx, run, model.ScheduledJobRunStatusFailed, 1, "scheduled_job.job_error", runErr.Error(), result.PodName, result.Logs, sensitiveValues)
	}
	status := model.ScheduledJobRunStatusSucceeded
	failureCode := ""
	if !result.Succeeded {
		if result.ExitCode == 124 {
			status = model.ScheduledJobRunStatusTimedOut
			failureCode = "scheduled_job.timeout"
		} else {
			status = model.ScheduledJobRunStatusFailed
			failureCode = "scheduled_job.job_failed"
		}
	}
	return r.finishScheduledJobRun(ctx, run, status, int(result.ExitCode), failureCode, result.Message, result.PodName, result.Logs, sensitiveValues)
}

func (r *Runner) ensureClusterAuthorizedForProject(ctx context.Context, cluster model.RuntimeCluster, projectID string) error {
	if cluster.Scope != "project" {
		return nil
	}
	if cluster.OwnerRef == projectID {
		return nil
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.ScopedResourceProjectBinding{}).
		Where("resource_type = ? AND resource_id = ? AND project_id = ?", "runtime_cluster", cluster.ID, projectID).
		Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("runtime cluster %s is not authorized for project %s", cluster.ID, projectID)
	}
	return nil
}

func (r *Runner) ensureScheduledJobBillingAllowed(ctx context.Context, project model.Project) error {
	if strings.TrimSpace(project.SystemKey) != "" {
		return nil
	}
	var cfg model.AppConfig
	blockEnabled := false
	if err := r.db.WithContext(ctx).First(&cfg, "key = ?", "billing.blockDeployChangesWhenInsufficient").Error; err == nil {
		blockEnabled = strings.EqualFold(strings.TrimSpace(cfg.Value), "true")
	}
	if !blockEnabled {
		return nil
	}
	ownerID := strings.TrimSpace(project.BillingOwnerUserID)
	if ownerID == "" {
		return errors.New("project has no billing owner")
	}
	wallet, err := (billing.Service{DB: r.db.WithContext(ctx)}).EnsureWallet(ownerID)
	if err != nil {
		return err
	}
	if wallet.BalanceCredits.IsNegative() || wallet.BalanceCredits.IsZero() {
		return errors.New("insufficient wallet balance for scheduled job execution")
	}
	return nil
}

func (r *Runner) finishScheduledJobRun(
	ctx context.Context,
	run model.ScheduledJobRun,
	status string,
	exitCode int,
	failureCode string,
	message string,
	podName string,
	rawLogs string,
	sensitiveValues []string,
) error {
	finishedAt := time.Now().UTC()
	var durationMs int64
	if run.StartedAt != nil && finishedAt.After(*run.StartedAt) {
		durationMs = finishedAt.Sub(*run.StartedAt).Milliseconds()
	}

	redactedLogs := redactSensitiveLogContent(rawLogs, sensitiveValues)
	truncated := false
	if len(redactedLogs) > scheduledJobMaxLogBytes {
		redactedLogs = redactedLogs[len(redactedLogs)-scheduledJobMaxLogBytes:]
		truncated = true
	}
	if redactedLogs != "" {
		_ = r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "run_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"content", "truncated", "updated_at"}),
		}).Create(&model.ScheduledJobRunLog{
			ID:        id.New("sjlog"),
			RunID:     run.ID,
			ProjectID: run.ProjectID,
			Content:   redactedLogs,
			Truncated: truncated,
		}).Error
	}

	redactedMsg := redactSensitiveLogContent(message, sensitiveValues)
	if err := r.db.WithContext(ctx).Model(&model.ScheduledJobRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"status":       status,
		"exit_code":    exitCode,
		"failure_code": failureCode,
		"message":      redactedMsg,
		"pod_name":     podName,
		"duration_ms":  durationMs,
		"finished_at":  &finishedAt,
	}).Error; err != nil {
		return err
	}
	_ = r.db.WithContext(ctx).Model(&model.ScheduledJob{}).Where("id = ?", run.ScheduledJobID).Updates(map[string]any{
		"last_run_id": run.ID,
		"last_run_at": &finishedAt,
		"last_status": status,
	}).Error

	run.Status = status
	run.FinishedAt = &finishedAt
	if run.JobType == model.ScheduledJobTypeScriptJob && run.StartedAt != nil {
		if billErr := (billing.Service{DB: r.db}).SettleScheduledJobRun(billing.ScheduledJobUsageInput{
			Context:    ctx,
			Run:        run,
			FinishedAt: finishedAt,
			ActorID:    run.TriggeredBy,
		}); billErr != nil {
			telemetry.LogError(ctx, "Failed to settle scheduled job billing", "worker.scheduled_job.billing_failed",
				"worker.scheduled_job.billing", "scheduled_job.billing_failed", billErr)
		}
	}
	return nil
}

func (r *Runner) resolveScheduledJobImage(ctx context.Context, job model.ScheduledJob, target model.DeploymentTarget, hasTarget bool) (string, error) {
	if job.ImageSource == model.ScheduledJobImageSourceTarget {
		if !hasTarget {
			return "", errors.New("imageSource=target requires a bound deployment target")
		}
		var release model.Release
		if err := r.db.WithContext(ctx).
			Where("deployment_target_id = ? AND image_ref <> '' AND status = ?", target.ID, "succeeded").
			Order("created_at desc").
			First(&release).Error; err != nil {
			if err := r.db.WithContext(ctx).
				Where("deployment_target_id = ? AND image_ref <> ''", target.ID).
				Order("created_at desc").
				First(&release).Error; err != nil {
				return "", errors.New("bound deployment target has no deployed image yet")
			}
		}
		return strings.TrimSpace(release.ImageRef), nil
	}
	if strings.TrimSpace(job.ImageRef) == "" {
		return "", errors.New("custom imageRef is required")
	}
	return strings.TrimSpace(job.ImageRef), nil
}

func (r *Runner) resolveScheduledJobScript(ctx context.Context, projectID string, job model.ScheduledJob) (string, string, error) {
	if job.ScriptSource == model.ScheduledJobScriptSourceHook {
		if strings.TrimSpace(job.HookConfigID) == "" {
			return "", "", errors.New("hookConfigId is required when scriptSource=hook")
		}
		var hook model.ProjectHookConfig
		if err := r.db.WithContext(ctx).First(&hook, "id = ? AND project_id = ?", job.HookConfigID, projectID).Error; err != nil {
			return "", "", fmt.Errorf("referenced hook config not found: %w", err)
		}
		return firstNonEmpty(strings.TrimSpace(hook.Shell), "sh"), hook.Script, nil
	}
	if strings.TrimSpace(job.Script) == "" {
		return "", "", errors.New("script is required")
	}
	return firstNonEmpty(strings.TrimSpace(job.Shell), "sh"), job.Script, nil
}

func (r *Runner) resolveScheduledJobEnvAndSecrets(
	ctx context.Context,
	projectID string,
	job model.ScheduledJob,
	target model.DeploymentTarget,
	hasTarget bool,
) (map[string]string, map[string]string, []string, error) {
	envVars := map[string]string{}
	secretData := map[string]string{}
	sensitive := make([]string, 0, 8)
	if hasTarget {
		sensitive = append(sensitive, r.deploymentHookSensitiveValues(ctx, projectID, target)...)
	}

	var configSetIDs []string
	if raw := strings.TrimSpace(job.RuntimeConfigSetIDs); raw != "" && raw != "[]" {
		if err := json.Unmarshal([]byte(raw), &configSetIDs); err != nil {
			return nil, nil, nil, fmt.Errorf("invalid runtimeConfigSetIds: %w", err)
		}
	}
	if len(configSetIDs) > 0 {
		var sets []model.ProjectRuntimeConfigSet
		if err := r.db.WithContext(ctx).Where("project_id = ? AND id IN ?", projectID, configSetIDs).Find(&sets).Error; err != nil {
			return nil, nil, nil, err
		}
		setByID := make(map[string]model.ProjectRuntimeConfigSet, len(sets))
		for _, s := range sets {
			setByID[s.ID] = s
		}
		for _, setID := range configSetIDs {
			set, ok := setByID[setID]
			if !ok {
				continue
			}
			for k, v := range decodeStringMap(set.EnvVars) {
				envVars[k] = v
			}
			for k, ref := range decodeStringMap(set.SecretRefs) {
				val := r.secrets.ResolveContext(ctx, ref)
				if val != "" {
					secretData[k] = val
					sensitive = append(sensitive, val)
				}
			}
		}
	}
	for k, v := range decodeStringMap(job.EnvVars) {
		envVars[k] = v
	}
	return envVars, secretData, sensitive, nil
}

func (r *Runner) resolveScheduledJobVolumes(ctx context.Context, projectID, clusterID, raw string) ([]kubeprovider.ApplicationDataVolume, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "[]" {
		return nil, nil
	}
	var mounts []scheduledJobVolumeMountSpec
	if err := json.Unmarshal([]byte(trimmed), &mounts); err != nil {
		return nil, fmt.Errorf("invalid dataVolumes: %w", err)
	}
	volumes := make([]kubeprovider.ApplicationDataVolume, 0, len(mounts))
	for i, m := range mounts {
		volID := strings.TrimSpace(m.ProjectVolumeID)
		if volID == "" {
			return nil, fmt.Errorf("dataVolumes[%d].projectVolumeId is required", i)
		}
		var pv model.ProjectVolume
		if err := r.db.WithContext(ctx).First(&pv, "id = ? AND project_id = ?", volID, projectID).Error; err != nil {
			return nil, fmt.Errorf("project volume %s not found", volID)
		}
		if pv.ClusterID != clusterID {
			return nil, fmt.Errorf("project volume %s belongs to a different cluster", volID)
		}
		if pv.LifecycleState != model.ProjectVolumeLifecycleReady {
			return nil, fmt.Errorf("project volume %s is not ready (%s)", volID, pv.LifecycleState)
		}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = fmt.Sprintf("vol-%d", i+1)
		}
		volumes = append(volumes, kubeprovider.ApplicationDataVolume{
			Name:            name,
			MountPath:       strings.TrimSpace(m.MountPath),
			SourceType:      "projectVolume",
			ProjectVolumeID: pv.ID,
			ClaimName:       pv.ClaimName,
			ReadOnly:        m.ReadOnly,
			ReferencedClaim: pv.OwnershipMode == model.ProjectVolumeOwnershipReferenced,
		})
	}
	return volumes, nil
}

func scheduledJobKubeName(runID string) string {
	clean := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(runID), "_", "-"))
	if len(clean) > 48 {
		clean = clean[:48]
	}
	return "sjob-" + clean
}

func combineExecLogs(stdout, stderr string) string {
	stdout = strings.TrimSpace(stdout)
	stderr = strings.TrimSpace(stderr)
	switch {
	case stdout != "" && stderr != "":
		return stdout + "\n--- stderr ---\n" + stderr
	case stderr != "":
		return stderr
	default:
		return stdout
	}
}

func decodeStringMap(raw string) map[string]string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "{}" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(trimmed), &m); err != nil {
		return nil
	}
	return m
}
