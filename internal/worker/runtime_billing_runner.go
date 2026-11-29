package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/billing"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/hibiken/asynq"
	"github.com/shopspring/decimal"
	"go.opentelemetry.io/otel/attribute"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"k8s.io/apimachinery/pkg/api/resource"
)

const (
	runtimeBillingLookbackHours  = 6
	minRuntimeCPUCursorDelta     = 30 * time.Second
	maxRuntimeCPUCursorGap       = 2 * time.Minute
	maxRuntimeCPUSampleStaleness = 2 * time.Minute
	runtimeCPUCursorRetention    = 2 * time.Hour
)

type clusterObservationTarget struct {
	project model.Project
	target  model.DeploymentTarget
}

type clusterObservationGroup struct {
	targets []clusterObservationTarget
	cluster model.RuntimeCluster
}

type runtimeContainerCursorKey struct {
	podUID        string
	containerName string
}

func (r *Runner) handleBillingRuntime(ctx context.Context, task *asynq.Task) error {
	return r.settleRuntimeUsageWindows(ctx, time.Now())
}

func (r *Runner) settleRuntimeUsageWindows(ctx context.Context, now time.Time) error {
	windows := completedHourlyWindows(now, runtimeBillingLookbackHours)
	if len(windows) == 0 {
		return nil
	}
	entryWall := time.Now()
	clockNow := func() time.Time {
		return now.UTC().Add(time.Since(entryWall))
	}

	var targets []model.DeploymentTarget
	if err := r.db.WithContext(ctx).
		Joins("join projects on projects.id = deployment_targets.project_id").
		// 停用部署配置不会缩容工作负载，仍按真实副本观察与计费。
		Where("deployment_targets.delete_status in ? and projects.system_key = ?", []string{"active", ""}, "").
		Order("deployment_targets.created_at asc").
		Find(&targets).Error; err != nil {
		return err
	}

	var runtimeErr error
	if cleanupErr := r.db.WithContext(ctx).
		Where("updated_at < ?", clockNow().Add(-runtimeCPUCursorRetention)).
		Delete(&model.RuntimeCPUCursor{}).Error; cleanupErr != nil {
		runtimeErr = errors.Join(runtimeErr, cleanupErr)
	}

	projectsByID := make(map[string]model.Project)
	validTargets := make([]model.DeploymentTarget, 0, len(targets))
	clusterGroupsByID := make(map[string]*clusterObservationGroup)
	clusterOrder := make([]string, 0)

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		project, cached := projectsByID[target.ProjectID]
		if !cached {
			loadedProject, err := workerStageValue(ctx, "billing.load_project", func(stageCtx context.Context) (model.Project, error) {
				var item model.Project
				err := r.db.WithContext(stageCtx).First(&item, "id = ?", target.ProjectID).Error
				return item, err
			}, attribute.String("deployment_target.id", target.ID))
			if err != nil {
				continue
			}
			project = loadedProject
			projectsByID[target.ProjectID] = project
		}
		validTargets = append(validTargets, target)

		periodStart := clockNow().Truncate(time.Minute)
		cluster, err := r.runtimeClusterForDeploymentTarget(ctx, target)
		if err != nil {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed to resolve the cluster", "runtime.cluster_unavailable", err, target.ClusterID, target.ID, periodStart, periodStart.Add(time.Minute))
			continue
		}
		group, exists := clusterGroupsByID[cluster.ID]
		if !exists {
			group = &clusterObservationGroup{cluster: cluster}
			clusterGroupsByID[cluster.ID] = group
			clusterOrder = append(clusterOrder, cluster.ID)
		}
		group.targets = append(group.targets, clusterObservationTarget{target: target, project: project})
	}

	// 先完成当前自然分钟观察，避免耗时的小时回溯结算挤占本分钟观察窗口。
	for _, clusterID := range clusterOrder {
		if err := ctx.Err(); err != nil {
			return err
		}
		group := clusterGroupsByID[clusterID]
		if observeErr := r.observeClusterTargets(ctx, group, clockNow); observeErr != nil {
			runtimeErr = errors.Join(runtimeErr, observeErr)
		}
	}

	service := billing.Service{DB: r.db}
	for _, target := range validTargets {
		if err := ctx.Err(); err != nil {
			return err
		}
		settlementErr := workerStage(ctx, "billing.settle_runtime", func(stageCtx context.Context) error {
			return r.settleRuntimeUsageForTarget(stageCtx, service, target, windows)
		}, attribute.String("deployment_target.id", target.ID))
		runtimeErr = errors.Join(runtimeErr, settlementErr)
	}

	volumeErr := workerStage(ctx, "billing.settle_project_volumes", func(stageCtx context.Context) error {
		return r.settleProjectVolumeStorageWindows(stageCtx, service, windows)
	})
	transferErr := workerStage(ctx, "billing.settle_volume_transfers", func(stageCtx context.Context) error {
		return r.settleVolumeTransferUsage(stageCtx, service, clockNow())
	})
	return errors.Join(runtimeErr, volumeErr, transferErr)
}

func (r *Runner) observeClusterTargets(
	ctx context.Context,
	group *clusterObservationGroup,
	clockNow func() time.Time,
) error {
	if group == nil || len(group.targets) == 0 {
		return nil
	}

	initialPeriodStart := clockNow().Truncate(time.Minute)
	initialPeriodEnd := initialPeriodStart.Add(time.Minute)

	targetIDs := make([]string, 0, len(group.targets))
	for _, entry := range group.targets {
		targetIDs = append(targetIDs, entry.target.ID)
	}

	alreadyObserved, err := r.loadObservedTargetsForMinute(ctx, targetIDs, initialPeriodStart)
	if err != nil {
		for _, entry := range group.targets {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed", "runtime.resource_observation_failed", err, group.cluster.ID, entry.target.ID, initialPeriodStart, initialPeriodEnd)
		}
		return err
	}

	pendingEntries := make([]clusterObservationTarget, 0, len(group.targets))
	for _, entry := range group.targets {
		if !alreadyObserved[entry.target.ID] {
			pendingEntries = append(pendingEntries, entry)
		}
	}
	if len(pendingEntries) == 0 {
		return nil
	}

	representativeTarget := pendingEntries[0].target
	representativeTarget.ClusterID = group.cluster.ID
	manager, err := workerStageValue(ctx, "billing.connect_runtime", func(stageCtx context.Context) (kubeprovider.NamespaceManager, error) {
		return r.kubernetesManager(stageCtx, representativeTarget)
	}, attribute.String("runtime_cluster.id", group.cluster.ID))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, entry := range pendingEntries {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed to connect to the cluster", "runtime.cluster_unavailable", err, group.cluster.ID, entry.target.ID, initialPeriodStart, initialPeriodEnd)
		}
		return nil
	}

	clusterSnapshot, err := workerStageValue(ctx, "billing.observe_runtime", func(stageCtx context.Context) (kubeprovider.ClusterRuntimeUsageSnapshot, error) {
		return manager.ObserveClusterRuntimeUsage(stageCtx)
	}, attribute.String("runtime_cluster.id", group.cluster.ID))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, entry := range pendingEntries {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed to query the cluster", "runtime.cluster_unavailable", err, group.cluster.ID, entry.target.ID, initialPeriodStart, initialPeriodEnd)
		}
		return nil
	}

	clusterObservedAt := clockNow()
	observationPeriodStart := clusterObservedAt.Truncate(time.Minute)
	observationPeriodEnd := observationPeriodStart.Add(time.Minute)
	if !observationPeriodStart.Equal(initialPeriodStart) {
		alreadyObserved, err = r.loadObservedTargetsForMinute(ctx, targetIDs, observationPeriodStart)
		if err != nil {
			for _, entry := range pendingEntries {
				logRuntimeObservationFailure(ctx, "Runtime resource observation failed", "runtime.resource_observation_failed", err, group.cluster.ID, entry.target.ID, observationPeriodStart, observationPeriodEnd)
			}
			return err
		}
		filtered := pendingEntries[:0]
		for _, entry := range pendingEntries {
			if !alreadyObserved[entry.target.ID] {
				filtered = append(filtered, entry)
			}
		}
		pendingEntries = filtered
		if len(pendingEntries) == 0 {
			return nil
		}
	}

	if len(clusterSnapshot.NodeErrors) > 0 {
		telemetry.LogWarn(
			ctx,
			"Runtime Kubelet summary scrape failed on one or more nodes",
			"runtime.kubelet_summary.degraded",
			"runtime.resource_observe",
			"runtime.metrics_unavailable",
			joinSortedNodeErrors(clusterSnapshot.NodeErrors),
			slog.String("resource.type", "runtime_cluster"),
			slog.String("resource.id", group.cluster.ID),
			slog.String("runtime_cluster_id", group.cluster.ID),
			slog.Int("failed_node_count", len(clusterSnapshot.NodeErrors)),
		)
	}

	pendingIDs := make([]string, 0, len(pendingEntries))
	for _, entry := range pendingEntries {
		pendingIDs = append(pendingIDs, entry.target.ID)
	}
	existingCursors, err := r.loadClusterCPUCursors(ctx, group.cluster.ID, pendingIDs)
	if err != nil {
		for _, entry := range pendingEntries {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed", "runtime.resource_observation_failed", err, group.cluster.ID, entry.target.ID, observationPeriodStart, observationPeriodEnd)
		}
		return err
	}

	var clusterResult error
	for _, entry := range pendingEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		namespace := projectNamespace(entry.project)
		workloadKey := kubeprovider.ClusterWorkloadKey{
			Namespace:    namespace,
			Name:         applicationResourceName(entry.target),
			WorkloadType: normalizedWorkloadKind(entry.target.WorkloadType),
		}
		snapshot, exists := clusterSnapshot.Workloads[workloadKey]
		if !exists {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed to query the workload", "runtime.workload_unavailable", errors.New("workload not found in cluster snapshot"), group.cluster.ID, entry.target.ID, observationPeriodStart, observationPeriodEnd)
			continue
		}
		snapshot.ObservedAt = clusterObservedAt

		metrics, cursorUpdates := evaluateTargetRuntimeMetrics(
			group.cluster.ID,
			namespace,
			entry.target.ID,
			snapshot,
			clusterSnapshot,
			existingCursors,
			observationPeriodStart,
			observationPeriodEnd,
			clusterObservedAt,
		)
		if observationErr := r.recordRuntimeObservationWithCursors(ctx, clockNow(), entry.target, group.cluster, snapshot, metrics, cursorUpdates); observationErr != nil {
			logRuntimeObservationFailure(ctx, "Runtime resource observation failed", "runtime.resource_observation_failed", observationErr, group.cluster.ID, entry.target.ID, observationPeriodStart, observationPeriodEnd)
			clusterResult = errors.Join(clusterResult, observationErr)
		}
	}

	return clusterResult
}

func joinSortedNodeErrors(nodeErrors map[string]error) error {
	names := make([]string, 0, len(nodeErrors))
	for name := range nodeErrors {
		names = append(names, name)
	}
	sort.Strings(names)
	joined := make([]error, 0, len(names))
	for _, name := range names {
		if err := nodeErrors[name]; err != nil {
			joined = append(joined, fmt.Errorf("node %s: %w", name, err))
		}
	}
	return errors.Join(joined...)
}

func logRuntimeObservationFailure(
	ctx context.Context,
	message string,
	errorCode string,
	err error,
	clusterID string,
	targetID string,
	periodStart time.Time,
	periodEnd time.Time,
) {
	telemetry.LogError(ctx, message, "runtime.resource_observation.failed", "runtime.resource_observe", errorCode, err,
		slog.String("resource.type", "deployment_target"),
		slog.String("resource.id", targetID),
		slog.String("runtime_cluster_id", clusterID),
		slog.String("deployment_target_id", targetID),
		slog.String("period_start", periodStart.Format(time.RFC3339)),
		slog.String("period_end", periodEnd.Format(time.RFC3339)),
		slog.Int("sample_count", 0),
		slog.Int("metrics_sample_count", 0),
	)
}

func normalizedWorkloadKind(workloadType string) string {
	if strings.TrimSpace(workloadType) == "StatefulSet" {
		return "StatefulSet"
	}
	return "Deployment"
}

func (r *Runner) loadObservedTargetsForMinute(ctx context.Context, targetIDs []string, periodStart time.Time) (map[string]bool, error) {
	observed := make(map[string]bool)
	if len(targetIDs) == 0 {
		return observed, nil
	}
	var ids []string
	if err := r.db.WithContext(ctx).
		Model(&model.RuntimeObservation{}).
		Where("period_start = ? AND deployment_target_id IN ?", periodStart, targetIDs).
		Pluck("deployment_target_id", &ids).Error; err != nil {
		return nil, err
	}
	for _, idValue := range ids {
		observed[idValue] = true
	}
	return observed, nil
}

func (r *Runner) loadClusterCPUCursors(ctx context.Context, clusterID string, targetIDs []string) (map[runtimeContainerCursorKey]model.RuntimeCPUCursor, error) {
	cursors := make(map[runtimeContainerCursorKey]model.RuntimeCPUCursor)
	if len(targetIDs) == 0 {
		return cursors, nil
	}
	var rows []model.RuntimeCPUCursor
	if err := r.db.WithContext(ctx).
		Where("runtime_cluster_id = ? AND deployment_target_id IN ?", clusterID, targetIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		cursors[runtimeContainerCursorKey{podUID: row.PodUID, containerName: row.ContainerName}] = row
	}
	return cursors, nil
}

func evaluateTargetRuntimeMetrics(
	clusterID string,
	namespace string,
	targetID string,
	workloadSnapshot kubeprovider.DeploymentSnapshot,
	clusterSnapshot kubeprovider.ClusterRuntimeUsageSnapshot,
	existingCursors map[runtimeContainerCursorKey]model.RuntimeCPUCursor,
	periodStart time.Time,
	periodEnd time.Time,
	observedAt time.Time,
) (kubeprovider.RuntimeMetricsSnapshot, []model.RuntimeCPUCursor) {
	targetStats, hasPods := clusterSnapshot.TargetStats[kubeprovider.ClusterTargetKey{
		Namespace:          namespace,
		DeploymentTargetID: targetID,
	}]
	if !hasPods {
		if !clusterSnapshot.NodesReachable {
			return kubeprovider.RuntimeMetricsSnapshot{
				Available: false,
				Reason:    "metrics_unavailable",
				UpdatedAt: observedAt,
			}, nil
		}
		return kubeprovider.RuntimeMetricsSnapshot{
			Available: true,
			UpdatedAt: observedAt,
		}, nil
	}
	if !targetStats.Available {
		return kubeprovider.RuntimeMetricsSnapshot{
			Available: false,
			Reason:    "metrics_unavailable",
			UpdatedAt: observedAt,
		}, nil
	}

	effectiveStart := periodStart
	if workloadSnapshot.CreatedAt.After(effectiveStart) {
		effectiveStart = workloadSnapshot.CreatedAt.UTC()
	}
	effectiveWindow := periodEnd.Sub(effectiveStart)
	if effectiveWindow < time.Second {
		effectiveWindow = time.Second
	}
	minDeltaFloor := min(minRuntimeCPUCursorDelta, effectiveWindow)

	var totalCPUMilli int64
	cursorUpdates := make([]model.RuntimeCPUCursor, 0, len(targetStats.Containers))

	for _, sample := range targetStats.Containers {
		hasFreshCPUTime := !sample.CPUTime.IsZero() &&
			!sample.CPUTime.Before(observedAt.Add(-maxRuntimeCPUSampleStaleness)) &&
			!sample.CPUTime.After(observedAt.Add(maxRuntimeCPUSampleStaleness))
		if !hasFreshCPUTime {
			return kubeprovider.RuntimeMetricsSnapshot{
				Available: false,
				Reason:    "metrics_unavailable",
				UpdatedAt: observedAt,
			}, nil
		}
		hasCumulative := sample.UsageCoreNanoSeconds != nil
		hasInstant := sample.UsageNanoCores != nil

		var containerMilli int64
		if hasCumulative {
			currentNanos := clampUint64ToInt64(*sample.UsageCoreNanoSeconds)
			sampleTime := sample.CPUTime.UTC().Truncate(time.Microsecond)
			startAt := truncateTimePtrMicrosecond(sample.ContainerStartAt)
			prev, hasPrev := existingCursors[runtimeContainerCursorKey{
				podUID:        sample.PodUID,
				containerName: sample.ContainerName,
			}]
			sameInstance := hasPrev &&
				sameContainerStartTime(prev.ContainerStartAt, startAt) &&
				currentNanos >= prev.UsageCoreNanoSeconds

			appendCursor := func() {
				if sample.PodUID != "" && sample.ContainerName != "" {
					cursorUpdates = append(cursorUpdates, model.RuntimeCPUCursor{
						RuntimeClusterID:     clusterID,
						PodUID:               sample.PodUID,
						ContainerName:        sample.ContainerName,
						DeploymentTargetID:   targetID,
						PeriodStart:          periodStart,
						ContainerStartAt:     startAt,
						UsageCoreNanoSeconds: currentNanos,
						SampleAt:             sampleTime,
						UpdatedAt:            observedAt,
					})
				}
			}

			if sameInstance {
				deltaT := sampleTime.Sub(prev.SampleAt.UTC().Truncate(time.Microsecond))
				switch {
				case deltaT > 0 && deltaT <= maxRuntimeCPUCursorGap:
					denom := max(deltaT, minDeltaFloor)
					containerMilli = nanoSecondsToMilliRate(currentNanos-prev.UsageCoreNanoSeconds, denom)
					appendCursor()
				case deltaT == 0:
					if hasInstant {
						containerMilli = nanoCoresToMilli(*sample.UsageNanoCores)
					}
				default:
					// Covers both backward NTP clock steps (deltaT < 0) and recovery after >2m Worker outage gaps.
					if hasInstant {
						containerMilli = nanoCoresToMilli(*sample.UsageNanoCores)
					}
					appendCursor()
				}
			} else {
				if startAt != nil {
					age := sampleTime.Sub(*startAt)
					if age >= 0 && age <= maxRuntimeCPUCursorGap {
						denom := max(age, effectiveWindow)
						containerMilli = nanoSecondsToMilliRate(currentNanos, denom)
					} else if hasInstant {
						containerMilli = nanoCoresToMilli(*sample.UsageNanoCores)
					}
				} else if hasInstant {
					containerMilli = nanoCoresToMilli(*sample.UsageNanoCores)
				}
				appendCursor()
			}
		} else if hasInstant {
			containerMilli = nanoCoresToMilli(*sample.UsageNanoCores)
		} else {
			return kubeprovider.RuntimeMetricsSnapshot{
				Available: false,
				Reason:    "metrics_unavailable",
				UpdatedAt: observedAt,
			}, nil
		}

		totalCPUMilli = addClampedInt64(totalCPUMilli, containerMilli)
	}

	return kubeprovider.RuntimeMetricsSnapshot{
		Available:        true,
		PodCount:         targetStats.PodCount,
		ContainerCount:   targetStats.ContainerCount,
		CPUUsageMilli:    totalCPUMilli,
		MemoryUsageBytes: targetStats.MemoryUsageBytes,
		UpdatedAt:        observedAt,
	}, deduplicateCPUCursorUpdates(cursorUpdates)
}

func deduplicateCPUCursorUpdates(updates []model.RuntimeCPUCursor) []model.RuntimeCPUCursor {
	if len(updates) <= 1 {
		return updates
	}
	type cursorPK struct {
		clusterID     string
		podUID        string
		containerName string
	}
	byKey := make(map[cursorPK]int, len(updates))
	deduped := make([]model.RuntimeCPUCursor, 0, len(updates))
	for _, item := range updates {
		key := cursorPK{
			clusterID:     item.RuntimeClusterID,
			podUID:        item.PodUID,
			containerName: item.ContainerName,
		}
		if idx, exists := byKey[key]; exists {
			if !item.SampleAt.Before(deduped[idx].SampleAt) {
				deduped[idx] = item
			}
			continue
		}
		byKey[key] = len(deduped)
		deduped = append(deduped, item)
	}
	return deduped
}

func sameContainerStartTime(left, right *time.Time) bool {
	if left == nil && right == nil {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	return left.UTC().Truncate(time.Microsecond).Equal(right.UTC().Truncate(time.Microsecond))
}

func truncateTimePtrMicrosecond(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	truncated := value.UTC().Truncate(time.Microsecond)
	return &truncated
}

func clampUint64ToInt64(value uint64) int64 {
	if value > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(value)
}

func addClampedInt64(left, right int64) int64 {
	if right <= 0 {
		return left
	}
	if left > math.MaxInt64-right {
		return math.MaxInt64
	}
	return left + right
}

func nanoCoresToMilli(nanoCores uint64) int64 {
	const nanosPerMilli = 1_000_000
	rounded := (nanoCores + nanosPerMilli/2) / nanosPerMilli
	return clampUint64ToInt64(rounded)
}

func nanoSecondsToMilliRate(deltaNanos int64, duration time.Duration) int64 {
	if deltaNanos <= 0 || duration <= 0 {
		return 0
	}
	denom := big.NewInt(duration.Nanoseconds())
	if denom.Sign() <= 0 {
		return 0
	}
	twiceNum := new(big.Int).Mul(big.NewInt(deltaNanos), big.NewInt(2000))
	twiceDenom := new(big.Int).Mul(denom, big.NewInt(2))
	rounded := new(big.Int).Add(twiceNum, denom)
	rounded.Quo(rounded, twiceDenom)
	if !rounded.IsInt64() {
		return math.MaxInt64
	}
	return max(rounded.Int64(), 0)
}

func (r *Runner) settleRuntimeUsageForTarget(ctx context.Context, service billing.Service, target model.DeploymentTarget, windows []hourlyWindow) error {
	var result error
	for _, window := range windows {
		if err := ctx.Err(); err != nil {
			return err
		}
		var observations []model.RuntimeObservation
		if err := r.db.WithContext(ctx).
			Where("deployment_target_id = ? AND period_start < ? AND period_end > ?", target.ID, window.End, window.Start).
			Order("period_start asc").Find(&observations).Error; err != nil {
			telemetry.LogError(ctx, "Runtime billing settlement failed while loading observations",
				"billing.runtime_settlement.failed", "billing.runtime_settle", "dependency.postgres.unavailable", err,
				slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
				slog.String("deployment_target_id", target.ID), slog.String("runtime_cluster_id", target.ClusterID), slog.String("period_start", window.Start.Format(time.RFC3339)),
				slog.String("period_end", window.End.Format(time.RFC3339)), slog.Int("sample_count", 0), slog.Int("metrics_sample_count", 0))
			result = errors.Join(result, err)
			continue
		}
		if len(observations) == 0 {
			telemetry.LogWarn(ctx, "Runtime billing settlement skipped because no minute observations exist",
				"billing.runtime_settlement.skipped", "billing.runtime_settle", "billing.runtime_observation_missing", nil,
				slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
				slog.String("deployment_target_id", target.ID), slog.String("runtime_cluster_id", target.ClusterID),
				slog.String("period_start", window.Start.Format(time.RFC3339)), slog.String("period_end", window.End.Format(time.RFC3339)),
				slog.Int("sample_count", 0), slog.Int("metrics_sample_count", 0))
			continue
		}
		aggregation, ok := aggregateRuntimeObservations(window, observations)
		if !ok {
			continue
		}
		if !aggregation.cpuBilled.IsPositive() && !aggregation.memoryBilled.IsPositive() {
			telemetry.LogWarn(ctx, "Runtime billing settlement skipped because the observed workload produced no billable usage",
				"billing.runtime_settlement.skipped", "billing.runtime_settle", "billing.runtime_usage_zero", nil,
				slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
				slog.String("deployment_target_id", target.ID), slog.String("runtime_cluster_id", observations[0].RuntimeClusterID),
				slog.String("period_start", window.Start.Format(time.RFC3339)), slog.String("period_end", window.End.Format(time.RFC3339)),
				slog.Int("sample_count", aggregation.sampleCount), slog.Int("metrics_sample_count", aggregation.metricsSampleCount))
			continue
		}
		err := service.SettleRuntimeTargetAggregation(billing.RuntimeAggregatedUsageInput{
			Context:                       ctx,
			ProjectID:                     target.ProjectID,
			ApplicationID:                 target.ApplicationID,
			DeploymentTargetID:            target.ID,
			Stage:                         target.Stage,
			PeriodStart:                   window.Start,
			PeriodEnd:                     window.End,
			CPUCoreHours:                  aggregation.cpuBilled,
			MemoryGiBHours:                aggregation.memoryBilled,
			CPURequestFloorCoreHours:      aggregation.cpuRequest,
			MemoryRequestFloorGiBHours:    aggregation.memoryRequest,
			CPUActualObservedCoreHours:    aggregation.cpuActual,
			MemoryActualObservedGiBHours:  aggregation.memoryActual,
			SampleCount:                   aggregation.sampleCount,
			MetricsSampleCount:            aggregation.metricsSampleCount,
			ObservedDurationSeconds:       aggregation.observedSeconds,
			ExpectedDurationSeconds:       int64(window.End.Sub(window.Start) / time.Second),
			ClusterResourcePolicySnapshot: aggregation.policySnapshots,
			ActorID:                       "system",
		})
		if errors.Is(err, billing.ErrAlreadySettled) {
			telemetry.LogWarn(ctx, "Runtime billing settlement skipped because the hourly usage is already settled",
				"billing.runtime_settlement.skipped", "billing.runtime_settle", "billing.runtime_already_settled", nil,
				slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
				slog.String("deployment_target_id", target.ID), slog.String("runtime_cluster_id", observations[0].RuntimeClusterID),
				slog.String("period_start", window.Start.Format(time.RFC3339)), slog.String("period_end", window.End.Format(time.RFC3339)),
				slog.Int("sample_count", aggregation.sampleCount), slog.Int("metrics_sample_count", aggregation.metricsSampleCount))
		} else if err != nil {
			telemetry.LogError(ctx, "Runtime billing settlement failed", "billing.runtime_settlement.failed", "billing.runtime_settle", "billing.runtime_settlement_failed", err,
				slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
				slog.String("deployment_target_id", target.ID), slog.String("runtime_cluster_id", observations[0].RuntimeClusterID),
				slog.String("period_start", window.Start.Format(time.RFC3339)), slog.String("period_end", window.End.Format(time.RFC3339)),
				slog.Int("sample_count", aggregation.sampleCount), slog.Int("metrics_sample_count", aggregation.metricsSampleCount))
			result = errors.Join(result, err)
		} else {
			telemetry.Logger().InfoContext(ctx, "Runtime billing settlement completed",
				slog.String("event.name", "billing.runtime_settlement.completed"), slog.String("operation", "billing.runtime_settle"), slog.String("outcome", "succeeded"),
				slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
				slog.String("deployment_target_id", target.ID), slog.String("runtime_cluster_id", observations[0].RuntimeClusterID),
				slog.String("period_start", window.Start.Format(time.RFC3339)), slog.String("period_end", window.End.Format(time.RFC3339)),
				slog.Int("sample_count", aggregation.sampleCount), slog.Int("metrics_sample_count", aggregation.metricsSampleCount))
		}
	}
	return result
}

func (r *Runner) recordRuntimeObservation(ctx context.Context, target model.DeploymentTarget, cluster model.RuntimeCluster, snapshot kubeprovider.DeploymentSnapshot, metrics kubeprovider.RuntimeMetricsSnapshot) error {
	return r.recordRuntimeObservationWithCursors(ctx, time.Now().UTC(), target, cluster, snapshot, metrics, nil)
}

func (r *Runner) recordRuntimeObservationWithCursors(
	ctx context.Context,
	now time.Time,
	target model.DeploymentTarget,
	cluster model.RuntimeCluster,
	snapshot kubeprovider.DeploymentSnapshot,
	metrics kubeprovider.RuntimeMetricsSnapshot,
	cursorUpdates []model.RuntimeCPUCursor,
) error {
	observedAt := snapshot.ObservedAt.UTC()
	if observedAt.IsZero() {
		observedAt = now.UTC()
	}
	periodStart, periodEnd, ok := runtimeObservationWindow(observedAt, now.UTC())
	if !ok {
		return nil
	}
	observationCode := "runtime.metrics_observed"
	if !metrics.Available {
		observationCode = "runtime.metrics_unavailable"
	}
	observation := model.RuntimeObservation{
		ID:                     id.New("robs"),
		DeploymentTargetID:     target.ID,
		RuntimeClusterID:       cluster.ID,
		ProjectID:              target.ProjectID,
		PeriodStart:            periodStart,
		PeriodEnd:              periodEnd,
		DesiredReplicas:        snapshot.DesiredReplicas,
		UpdatedReplicas:        snapshot.UpdatedReplicas,
		ReadyReplicas:          snapshot.ReadyReplicas,
		AvailableReplicas:      snapshot.AvailableReplicas,
		EffectiveCPURequest:    milliQuantityString(snapshot.Resources.CPURequestMilli),
		EffectiveMemoryRequest: byteQuantityString(snapshot.Resources.MemoryRequestBytes),
		CPUUsageMilli:          metrics.CPUUsageMilli,
		MemoryUsageBytes:       metrics.MemoryUsageBytes,
		MetricsAvailable:       metrics.Available,
		PodCount:               metrics.PodCount,
		ContainerCount:         metrics.ContainerCount,
		WorkloadCreatedAt:      snapshot.CreatedAt,
		Status:                 snapshot.Phase,
		ObservationCode:        observationCode,
		ObservedAt:             observedAt,
	}
	if policy := snapshot.Resources.Policy; policy != nil {
		observation.CPURequestPercent, observation.MemoryRequestPercent = &policy.CPURequestPercent, &policy.MemoryRequestPercent
		observation.CPULimitPercent, observation.MemoryLimitPercent = &policy.CPULimitPercent, &policy.MemoryLimitPercent
	}

	dedupedCursors := deduplicateCPUCursorUpdates(cursorUpdates)
	for i := range dedupedCursors {
		dedupedCursors[i].PeriodStart = periodStart
	}

	inserted := false
	var err error
	if len(dedupedCursors) == 0 {
		res := r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "deployment_target_id"}, {Name: "period_start"}},
			DoNothing: true,
		}).Create(&observation)
		err = res.Error
		inserted = res.RowsAffected > 0
	} else {
		err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			res := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "deployment_target_id"}, {Name: "period_start"}},
				DoNothing: true,
			}).Create(&observation)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return nil
			}
			inserted = true
			return upsertRuntimeCPUCursors(tx, dedupedCursors)
		})
	}
	if err == nil && inserted {
		metricsSampleCount := 0
		if metrics.Available {
			metricsSampleCount = 1
		}
		telemetry.Logger().InfoContext(ctx, "Runtime resource observation completed",
			slog.String("event.name", "runtime.resource_observation.completed"), slog.String("operation", "runtime.resource_observe"), slog.String("outcome", "succeeded"),
			slog.String("resource.type", "deployment_target"), slog.String("resource.id", target.ID),
			slog.String("runtime_cluster_id", cluster.ID), slog.String("deployment_target_id", target.ID),
			slog.String("period_start", periodStart.Format(time.RFC3339)), slog.String("period_end", periodEnd.Format(time.RFC3339)),
			slog.Int("sample_count", 1), slog.Int("metrics_sample_count", metricsSampleCount))
	}
	return err
}

func upsertRuntimeCPUCursors(tx *gorm.DB, cursors []model.RuntimeCPUCursor) error {
	if len(cursors) == 0 {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "runtime_cluster_id"},
			{Name: "pod_uid"},
			{Name: "container_name"},
		},
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "EXCLUDED.period_start > runtime_cpu_cursors.period_start"},
		}},
		DoUpdates: clause.AssignmentColumns([]string{
			"deployment_target_id",
			"period_start",
			"container_start_at",
			"usage_core_nano_seconds",
			"sample_at",
			"updated_at",
		}),
	}).Create(&cursors).Error
}

func runtimeObservationWindow(observedAt, now time.Time) (time.Time, time.Time, bool) {
	observedAt = observedAt.UTC()
	now = now.UTC()
	periodStart := observedAt.Truncate(time.Minute)
	if !periodStart.Equal(now.Truncate(time.Minute)) {
		return time.Time{}, time.Time{}, false
	}
	return periodStart, periodStart.Add(time.Minute), true
}

type runtimePolicySnapshot struct {
	CPURequestPercent    int `json:"cpuRequestPercent"`
	MemoryRequestPercent int `json:"memoryRequestPercent"`
	CPULimitPercent      int `json:"cpuLimitPercent"`
	MemoryLimitPercent   int `json:"memoryLimitPercent"`
}

type runtimeAggregation struct {
	cpuBilled, memoryBilled   decimal.Decimal
	cpuRequest, memoryRequest decimal.Decimal
	cpuActual, memoryActual   decimal.Decimal
	policySnapshots           []runtimePolicySnapshot
	sampleCount               int
	metricsSampleCount        int
	observedSeconds           int64
}

func aggregateRuntimeObservations(window hourlyWindow, observations []model.RuntimeObservation) (runtimeAggregation, bool) {
	result := runtimeAggregation{}
	sort.Slice(observations, func(i, j int) bool { return observations[i].PeriodStart.Before(observations[j].PeriodStart) })
	cursor := window.Start
	seenPolicies := map[runtimePolicySnapshot]bool{}
	for _, observation := range observations {
		start := observation.PeriodStart
		if start.Before(window.Start) {
			start = window.Start
		}
		if start.Before(cursor) {
			start = cursor
		}
		if observation.WorkloadCreatedAt.After(start) {
			start = observation.WorkloadCreatedAt
		}
		end := observation.PeriodEnd
		if end.After(window.End) {
			end = window.End
		}
		if !end.After(start) {
			continue
		}
		cursor = end
		result.sampleCount++
		if observation.MetricsAvailable {
			result.metricsSampleCount++
		}
		if policy, ok := observationPolicySnapshot(observation); ok && !seenPolicies[policy] {
			seenPolicies[policy] = true
			result.policySnapshots = append(result.policySnapshots, policy)
		}
		if observation.DesiredReplicas <= 0 {
			continue
		}
		durationNanos := decimal.NewFromInt(end.Sub(start).Nanoseconds())
		durationHours := durationNanos.Div(decimal.NewFromInt(int64(time.Hour)))
		result.observedSeconds += int64(end.Sub(start) / time.Second)

		requestCPUMilli := quantityMilliValue(observation.EffectiveCPURequest) * int64(observation.DesiredReplicas)
		actualCPUMilli := int64(0)
		if observation.MetricsAvailable {
			actualCPUMilli = observation.CPUUsageMilli
		}
		billedCPUMilli := requestCPUMilli
		if actualCPUMilli > billedCPUMilli {
			billedCPUMilli = actualCPUMilli
		}
		cpuRequest := decimal.NewFromInt(requestCPUMilli).Div(decimal.NewFromInt(1000)).Mul(durationHours)
		cpuActual := decimal.NewFromInt(actualCPUMilli).Div(decimal.NewFromInt(1000)).Mul(durationHours)
		result.cpuRequest = result.cpuRequest.Add(cpuRequest)
		result.cpuActual = result.cpuActual.Add(cpuActual)
		result.cpuBilled = result.cpuBilled.Add(decimal.NewFromInt(billedCPUMilli).Div(decimal.NewFromInt(1000)).Mul(durationHours))

		requestMemoryBytes := quantityValue(observation.EffectiveMemoryRequest) * int64(observation.DesiredReplicas)
		actualMemoryBytes := int64(0)
		if observation.MetricsAvailable {
			actualMemoryBytes = observation.MemoryUsageBytes
		}
		billedMemoryBytes := requestMemoryBytes
		if actualMemoryBytes > billedMemoryBytes {
			billedMemoryBytes = actualMemoryBytes
		}
		gib := decimal.NewFromInt(1024 * 1024 * 1024)
		result.memoryRequest = result.memoryRequest.Add(decimal.NewFromInt(requestMemoryBytes).Div(gib).Mul(durationHours))
		result.memoryActual = result.memoryActual.Add(decimal.NewFromInt(actualMemoryBytes).Div(gib).Mul(durationHours))
		result.memoryBilled = result.memoryBilled.Add(decimal.NewFromInt(billedMemoryBytes).Div(gib).Mul(durationHours))
	}
	return result, result.sampleCount > 0
}

// observationPolicySnapshot returns the render-time policy recorded with the
// observation; workloads rendered before the policy annotation have none.
func observationPolicySnapshot(observation model.RuntimeObservation) (runtimePolicySnapshot, bool) {
	if observation.CPURequestPercent == nil || observation.MemoryRequestPercent == nil ||
		observation.CPULimitPercent == nil || observation.MemoryLimitPercent == nil {
		return runtimePolicySnapshot{}, false
	}
	return runtimePolicySnapshot{
		CPURequestPercent: *observation.CPURequestPercent, MemoryRequestPercent: *observation.MemoryRequestPercent,
		CPULimitPercent: *observation.CPULimitPercent, MemoryLimitPercent: *observation.MemoryLimitPercent,
	}, true
}

// milliQuantityString and byteQuantityString encode the per-replica Pod
// template requests; an omitted request is stored as an empty quantity.
func milliQuantityString(milli int64) string {
	if milli <= 0 {
		return ""
	}
	return resource.NewMilliQuantity(milli, resource.DecimalSI).String()
}

func byteQuantityString(bytes int64) string {
	if bytes <= 0 {
		return ""
	}
	return resource.NewQuantity(bytes, resource.BinarySI).String()
}

func quantityMilliValue(value string) int64 {
	if value == "" {
		return 0
	}
	quantity, err := resource.ParseQuantity(value)
	if err != nil || quantity.Sign() <= 0 {
		return 0
	}
	return quantity.MilliValue()
}

func quantityValue(value string) int64 {
	if value == "" {
		return 0
	}
	quantity, err := resource.ParseQuantity(value)
	if err != nil || quantity.Sign() <= 0 {
		return 0
	}
	return quantity.Value()
}

func (r *Runner) settleProjectVolumeStorageWindows(ctx context.Context, service billing.Service, windows []hourlyWindow) error {
	if len(windows) == 0 {
		return nil
	}
	const pageSize = 100
	type observationGroup struct {
		clusterID string
		namespace string
		projectID string
	}
	cursor := ""
	var result error
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		items := make([]model.ProjectVolume, 0, pageSize)
		query := r.db.WithContext(ctx).Where("ownership_mode = ?", model.ProjectVolumeOwnershipManaged)
		if cursor != "" {
			query = query.Where("id > ?", cursor)
		}
		if err := query.Order("id ASC").Limit(pageSize).Find(&items).Error; err != nil {
			return err
		}
		groups := make(map[observationGroup][]model.ProjectVolume)
		for _, item := range items {
			key := observationGroup{clusterID: item.ClusterID, namespace: item.Namespace, projectID: item.ProjectID}
			groups[key] = append(groups[key], item)
		}
		for key, volumes := range groups {
			provider, err := r.projectVolumeProvider(ctx, key.clusterID)
			if err != nil {
				result = errors.Join(result, err)
				continue
			}
			claimNames := make([]string, 0, len(volumes))
			for _, item := range volumes {
				claimNames = append(claimNames, item.ClaimName)
			}
			observations, err := provider.ObserveProjectVolumeClaims(ctx, key.namespace, key.projectID, claimNames)
			if err != nil {
				result = errors.Join(result, err)
				continue
			}
			for _, item := range volumes {
				observation, exists := observations[item.ClaimName]
				if !exists || !observation.Exists {
					continue
				}
				storageCreatedAt := item.CreatedAt
				if observation.CreatedAt.After(storageCreatedAt) {
					storageCreatedAt = observation.CreatedAt
				}
				capacity := observation.Capacity
				if capacity == "" {
					capacity = observation.RequestedCapacity
				}
				quantity, parseErr := resource.ParseQuantity(capacity)
				if parseErr != nil || quantity.Value() <= 0 {
					continue
				}
				for _, window := range windows {
					periodStart, periodEnd, ok := storageBillingEffectivePeriod(window.Start, window.End, storageCreatedAt)
					if !ok {
						continue
					}
					err := service.SettleProjectVolumeStorageWindow(ctx, billing.ProjectVolumeStorageUsageInput{
						Volume: item, ObservedCapacityBytes: quantity.Value(),
						PeriodStart: periodStart, PeriodEnd: periodEnd, ActorID: "system",
					})
					if err != nil && !errors.Is(err, billing.ErrAlreadySettled) {
						result = errors.Join(result, err)
					}
				}
			}
		}
		if len(items) < pageSize {
			break
		}
		cursor = items[len(items)-1].ID
	}
	return result
}

type hourlyWindow struct {
	Start time.Time
	End   time.Time
}

func completedHourlyWindows(now time.Time, lookbackHours int) []hourlyWindow {
	if lookbackHours <= 0 {
		return nil
	}
	end := now.UTC().Truncate(time.Hour)
	windows := make([]hourlyWindow, 0, lookbackHours)
	for index := lookbackHours; index >= 1; index-- {
		start := end.Add(-time.Duration(index) * time.Hour)
		windows = append(windows, hourlyWindow{Start: start, End: start.Add(time.Hour)})
	}
	return windows
}

func storageBillingEffectivePeriod(windowStart time.Time, windowEnd time.Time, targetCreatedAt time.Time) (time.Time, time.Time, bool) {
	start := windowStart
	if targetCreatedAt.After(start) {
		start = targetCreatedAt
	}
	if !windowEnd.After(start) {
		return time.Time{}, time.Time{}, false
	}
	return start, windowEnd, true
}
