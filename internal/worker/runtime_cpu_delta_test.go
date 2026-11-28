package worker

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/billing"
	"github.com/LiteyukiStudio/devops/internal/database"
	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/testdb"
	"github.com/shopspring/decimal"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	kubefake "k8s.io/client-go/kubernetes/fake"
)

func TestEvaluateTargetRuntimeMetricsCapturesInterSampleCPUSpikesAndRestarts(t *testing.T) {
	u64 := func(v uint64) *uint64 { return &v }
	workloadCreated := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	containerStart := time.Date(2026, 11, 29, 0, 0, 1, 123456789, time.UTC)
	targetKey := kubeprovider.ClusterTargetKey{Namespace: "ns-demo", DeploymentTargetID: "dplt_spike"}

	workload := kubeprovider.DeploymentSnapshot{
		DesiredReplicas: 1,
		CreatedAt:       workloadCreated,
		Phase:           "running",
		Resources: kubeprovider.PodTemplateResources{
			CPURequestMilli:    100,
			MemoryRequestBytes: 256 << 20,
		},
	}

	// Minute 0 (12:00:10): long-running container seen for the first time -> bootstrap cursor, use instant 10m.
	t0 := time.Date(2026, 11, 29, 12, 0, 10, 0, time.UTC)
	p0Start := t0.Truncate(time.Minute)
	snap0 := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     t0,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:        true,
				PodCount:         1,
				ContainerCount:   1,
				MemoryUsageBytes: 300 << 20,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:               "uid-1",
					PodName:              "app-1",
					ContainerName:        "app",
					ContainerStartAt:     &containerStart,
					CPUTime:              t0,
					UsageNanoCores:       u64(10_000_000),
					UsageCoreNanoSeconds: u64(100_000_000_000),
				}},
			},
		},
	}

	cursors := map[runtimeContainerCursorKey]model.RuntimeCPUCursor{}
	m0, updates0 := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_spike", workload, snap0, cursors, p0Start, p0Start.Add(time.Minute), t0)
	if !m0.Available || m0.CPUUsageMilli != 10 || len(updates0) != 1 {
		t.Fatalf("minute 0 metrics = %#v, updates = %#v", m0, updates0)
	}
	for _, u := range updates0 {
		cursors[runtimeContainerCursorKey{podUID: u.PodUID, containerName: u.ContainerName}] = u
	}

	// Minute 1 (12:01:10): user ran a 6s * 4 vCPU spike (= 24 core-seconds) between samples and is idle (0 nanocores) at scrape time!
	t1 := t0.Add(time.Minute)
	p1Start := t1.Truncate(time.Minute)
	snap1 := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     t1,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:        true,
				PodCount:         1,
				ContainerCount:   1,
				MemoryUsageBytes: 300 << 20,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:               "uid-1",
					PodName:              "app-1",
					ContainerName:        "app",
					ContainerStartAt:     &containerStart,
					CPUTime:              t1,
					UsageNanoCores:       u64(0),
					UsageCoreNanoSeconds: u64(124_000_000_000),
				}},
			},
		},
	}

	m1, updates1 := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_spike", workload, snap1, cursors, p1Start, p1Start.Add(time.Minute), t1)
	if !m1.Available || m1.CPUUsageMilli != 400 || len(updates1) != 1 {
		t.Fatalf("minute 1 spike metrics = %#v (want 400m), updates = %#v", m1, updates1)
	}
	for _, u := range updates1 {
		cursors[runtimeContainerCursorKey{podUID: u.PodUID, containerName: u.ContainerName}] = u
	}

	// Minute 2 (12:02:10): container restarted at 12:01:40, burst 18 core-seconds in 4.5s, and sits at 0 nanocores at 12:02:10.
	t2 := t1.Add(time.Minute)
	p2Start := t2.Truncate(time.Minute)
	restartedAt := time.Date(2026, 11, 29, 12, 1, 40, 0, time.UTC)
	snap2 := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     t2,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:        true,
				PodCount:         1,
				ContainerCount:   1,
				MemoryUsageBytes: 300 << 20,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:               "uid-1",
					PodName:              "app-1",
					ContainerName:        "app",
					ContainerStartAt:     &restartedAt,
					CPUTime:              t2,
					UsageNanoCores:       u64(0),
					UsageCoreNanoSeconds: u64(18_000_000_000),
				}},
			},
		},
	}

	m2, updates2 := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_spike", workload, snap2, cursors, p2Start, p2Start.Add(time.Minute), t2)
	if !m2.Available || m2.CPUUsageMilli != 300 || len(updates2) != 1 {
		t.Fatalf("minute 2 restart spike metrics = %#v (want 300m), updates = %#v", m2, updates2)
	}
}

func TestEvaluateTargetRuntimeMetricsHandlesOutageGapClockSkewAndBoundaryFloor(t *testing.T) {
	u64 := func(v uint64) *uint64 { return &v }
	started := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	t0 := time.Date(2026, 11, 29, 12, 0, 55, 0, time.UTC)
	targetKey := kubeprovider.ClusterTargetKey{Namespace: "ns-demo", DeploymentTargetID: "dplt_gap"}
	workload := kubeprovider.DeploymentSnapshot{DesiredReplicas: 1, CreatedAt: started, Phase: "running"}

	cursors := map[runtimeContainerCursorKey]model.RuntimeCPUCursor{
		{podUID: "uid-1", containerName: "app"}: {
			RuntimeClusterID:     "clu_1",
			PodUID:               "uid-1",
			ContainerName:        "app",
			DeploymentTargetID:   "dplt_gap",
			ContainerStartAt:     truncateTimePtrMicrosecond(&started),
			UsageCoreNanoSeconds: 100_000_000_000,
			SampleAt:             t0,
		},
	}

	// 1. Boundary straddle (12:00:55 -> 12:01:05, deltaT = 10s < 30s floor): 15 core-seconds divided by 30s floor = 500m.
	tStraddle := time.Date(2026, 11, 29, 12, 1, 5, 0, time.UTC)
	pStraddle := tStraddle.Truncate(time.Minute)
	straddleSnap := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     tStraddle,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:      true,
				PodCount:       1,
				ContainerCount: 1,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:               "uid-1",
					PodName:              "app-1",
					ContainerName:        "app",
					ContainerStartAt:     &started,
					CPUTime:              tStraddle,
					UsageNanoCores:       u64(0),
					UsageCoreNanoSeconds: u64(115_000_000_000),
				}},
			},
		},
	}
	mStraddle, updatesStraddle := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_gap", workload, straddleSnap, cursors, pStraddle, pStraddle.Add(time.Minute), tStraddle)
	if !mStraddle.Available || mStraddle.CPUUsageMilli != 500 || len(updatesStraddle) != 1 {
		t.Fatalf("straddle metrics = %#v (want 500m), updates = %#v", mStraddle, updatesStraddle)
	}

	// 2. Backward NTP clock step: must re-baseline cursor!
	tBack := time.Date(2026, 11, 29, 12, 0, 30, 0, time.UTC)
	backSnap := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     tBack,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:      true,
				PodCount:       1,
				ContainerCount: 1,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:               "uid-1",
					PodName:              "app-1",
					ContainerName:        "app",
					ContainerStartAt:     &started,
					CPUTime:              tBack,
					UsageNanoCores:       u64(80_000_000),
					UsageCoreNanoSeconds: u64(140_000_000_000),
				}},
			},
		},
	}
	mBack, updatesBack := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_gap", workload, backSnap, cursors, tBack.Truncate(time.Minute), tBack.Truncate(time.Minute).Add(time.Minute), tBack)
	if !mBack.Available || mBack.CPUUsageMilli != 80 || len(updatesBack) != 1 || updatesBack[0].UsageCoreNanoSeconds != 140_000_000_000 || !updatesBack[0].SampleAt.Equal(tBack) {
		t.Fatalf("backward NTP step must re-baseline cursor: metrics=%#v updates=%#v", mBack, updatesBack)
	}

	// 3. Future node clock skew (>2m ahead of observedAt): rejected as unavailable.
	futureSnap := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     t0,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:      true,
				PodCount:       1,
				ContainerCount: 1,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:               "uid-1",
					PodName:              "app-1",
					ContainerName:        "app",
					ContainerStartAt:     &started,
					CPUTime:              t0.Add(3 * time.Minute),
					UsageNanoCores:       u64(100_000_000),
					UsageCoreNanoSeconds: u64(120_000_000_000),
				}},
			},
		},
	}
	if mFuture, _ := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_gap", workload, futureSnap, cursors, t0.Truncate(time.Minute), t0.Truncate(time.Minute).Add(time.Minute), t0); mFuture.Available {
		t.Fatalf("expected future-skewed sample to be unavailable, got %#v", mFuture)
	}

	// 4. Stale kubelet cgroup sample (>2m behind observedAt), even on instantaneous-only fallback: rejected as unavailable.
	staleInstantSnap := kubeprovider.ClusterRuntimeUsageSnapshot{
		ObservedAt:     t0,
		NodesReachable: true,
		TargetStats: map[kubeprovider.ClusterTargetKey]kubeprovider.TargetWorkloadStatsSnapshot{
			targetKey: {
				Available:      true,
				PodCount:       1,
				ContainerCount: 1,
				Containers: []kubeprovider.ContainerRuntimeStatsSample{{
					PodUID:           "uid-1",
					PodName:          "app-1",
					ContainerName:    "app",
					ContainerStartAt: &started,
					CPUTime:          t0.Add(-3 * time.Minute),
					UsageNanoCores:   u64(100_000_000),
				}},
			},
		},
	}
	if mStale, _ := evaluateTargetRuntimeMetrics("clu_1", "ns-demo", "dplt_gap", workload, staleInstantSnap, cursors, t0.Truncate(time.Minute), t0.Truncate(time.Minute).Add(time.Minute), t0); mStale.Available {
		t.Fatalf("expected stale instantaneous-only sample to be unavailable, got %#v", mStale)
	}
}

func TestUpsertRuntimeCPUCursorsDeduplicatesAndGuardsMonotonicPeriodStart(t *testing.T) {
	dryDB, err := gorm.Open(postgres.New(postgres.Config{
		DSN: "host=127.0.0.1 port=1 user=test dbname=test sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}

	var capturedSQL string
	if err := dryDB.Callback().Create().After("gorm:create").Register("test:capture_cursor_sql", func(tx *gorm.DB) {
		capturedSQL = tx.Statement.SQL.String()
	}); err != nil {
		t.Fatalf("register callback: %v", err)
	}

	t1 := time.Date(2026, 11, 29, 12, 0, 5, 0, time.UTC)
	t2 := time.Date(2026, 11, 29, 12, 0, 15, 0, time.UTC)
	deduped := deduplicateCPUCursorUpdates([]model.RuntimeCPUCursor{
		{RuntimeClusterID: "clu_1", PodUID: "uid-1", ContainerName: "app", DeploymentTargetID: "dplt_1", PeriodStart: t1.Truncate(time.Minute), UsageCoreNanoSeconds: 100, SampleAt: t1, UpdatedAt: t1},
		{RuntimeClusterID: "clu_1", PodUID: "uid-1", ContainerName: "app", DeploymentTargetID: "dplt_1", PeriodStart: t1.Truncate(time.Minute), UsageCoreNanoSeconds: 150, SampleAt: t2, UpdatedAt: t2},
	})
	if len(deduped) != 1 || deduped[0].UsageCoreNanoSeconds != 150 {
		t.Fatalf("deduplicateCPUCursorUpdates = %#v", deduped)
	}

	if err := upsertRuntimeCPUCursors(dryDB, deduped); err != nil {
		t.Fatalf("upsertRuntimeCPUCursors dry-run: %v", err)
	}
	if !strings.Contains(capturedSQL, `ON CONFLICT ("runtime_cluster_id","pod_uid","container_name") DO UPDATE SET`) ||
		!strings.Contains(capturedSQL, `WHERE EXCLUDED.period_start > runtime_cpu_cursors.period_start`) {
		t.Fatalf("unexpected upsert SQL: %s", capturedSQL)
	}
}

func TestSettleRuntimeUsageWindowsPersistsCumulativeDeltasAndSkipsDuplicateMinute(t *testing.T) {
	db := testdb.OpenDatabase(t, testdb.Options{
		SchemaPrefix: "runtime_cpu_cursor_worker",
		Migrate: func(db *gorm.DB) error {
			return database.MigrateContext(context.Background(), db)
		},
	})

	startedAt := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	owner := model.User{ID: "usr_cursor_owner", Email: "cursor-owner@example.invalid", Name: "Cursor Owner", Role: authz.PlatformRoleUser}
	project := model.Project{
		ID:                  "prj_cursor",
		Identifier:          "cursor",
		Name:                "Cursor",
		KubernetesNamespace: "luna-cursor",
		BillingOwnerUserID:  owner.ID,
		DeleteStatus:        "active",
	}
	application := model.Application{
		ID:           "app_cursor",
		ProjectID:    project.ID,
		Identifier:   "api",
		Name:         "API",
		Icon:         "box",
		DeleteStatus: "active",
	}
	cluster := model.RuntimeCluster{
		ID:                   "clu_cursor",
		Name:                 "Cluster",
		IsDefault:            true,
		DeleteStatus:         "active",
		CPURequestPercent:    10,
		MemoryRequestPercent: 25,
		CPULimitPercent:      100,
		MemoryLimitPercent:   100,
	}
	target := model.DeploymentTarget{
		ID:             "dplt_cursor",
		ProjectID:      project.ID,
		ApplicationID:  application.ID,
		ClusterID:      "",
		Name:           "prod",
		Stage:          "prod",
		SourceType:     "image",
		KubernetesName: "api-prod",
		WorkloadType:   "Deployment",
		DeleteStatus:   "active",
		Replicas:       1,
		CPURequest:     "1",
		MemoryRequest:  "1Gi",
	}
	wallet := model.UserWallet{
		ID:             "wlt_cursor_owner",
		UserID:         owner.ID,
		BalanceCredits: decimal.NewFromInt(100),
	}
	for _, record := range []any{&owner, &project, &application, &cluster, &target, &wallet} {
		if err := db.Create(record).Error; err != nil {
			t.Fatalf("seed record %T: %v", record, err)
		}
	}
	if err := db.Create(&model.RuntimeCPUCursor{
		RuntimeClusterID:     cluster.ID,
		PodUID:               "uid-expired",
		ContainerName:        "app",
		DeploymentTargetID:   target.ID,
		PeriodStart:          startedAt,
		UsageCoreNanoSeconds: 50,
		SampleAt:             startedAt,
		UpdatedAt:            time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC),
	}).Error; err != nil {
		t.Fatalf("seed expired cursor: %v", err)
	}

	replicas := int32(1)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "api-prod",
			Namespace:         "luna-cursor",
			CreationTimestamp: metav1.NewTime(startedAt),
			Labels:            map[string]string{kubeprovider.ManagedByLabel: kubeprovider.ManagedByValue},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("100m"),
								corev1.ResourceMemory: resource.MustParse("256Mi"),
							},
						},
					}},
				},
			},
		},
		Status: appsv1.DeploymentStatus{Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1},
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "api-prod-1",
			Namespace: "luna-cursor",
			UID:       types.UID("uid-live"),
			Labels: map[string]string{
				kubeprovider.ManagedByLabel:          kubeprovider.ManagedByValue,
				kubeprovider.DeploymentTargetIDLabel: target.ID,
				kubeprovider.ScopeLabel:              "project",
			},
		},
		Spec: corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{{Name: "app"}}},
		Status: corev1.PodStatus{
			Phase:             corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}},
		},
	}

	var currentCPUTime time.Time
	var currentCoreNanoSeconds uint64
	var currentNanoCores uint64
	client := kubeprovider.NewClientWithNodeSummaryFetcher(kubefake.NewSimpleClientset(deployment, pod), func(_ context.Context, _ string) ([]byte, error) {
		mem := uint64(256 << 20)
		return json.Marshal(map[string]any{
			"pods": []map[string]any{{
				"podRef": map[string]any{"name": "api-prod-1", "namespace": "luna-cursor", "uid": "uid-live"},
				"containers": []map[string]any{{
					"name":      "app",
					"startTime": startedAt.Format(time.RFC3339Nano),
					"cpu": map[string]any{
						"time":                 currentCPUTime.Format(time.RFC3339Nano),
						"usageNanoCores":       currentNanoCores,
						"usageCoreNanoSeconds": currentCoreNanoSeconds,
					},
					"memory": map[string]any{
						"time":            currentCPUTime.Format(time.RFC3339Nano),
						"workingSetBytes": mem,
					},
				}},
			}},
		})
	})

	runner := &Runner{
		db: db,
		kubernetesManagerFactory: func(tModel model.DeploymentTarget) (kubeprovider.NamespaceManager, error) {
			if tModel.ClusterID != cluster.ID {
				t.Fatalf("expected resolved ClusterID %q on representativeTarget, got %q", cluster.ID, tModel.ClusterID)
			}
			return client, nil
		},
	}

	// Minute 1 (12:00:10): bootstrap
	t0 := time.Date(2026, 11, 29, 12, 0, 10, 0, time.UTC)
	currentCPUTime = t0
	currentNanoCores = 50_000_000
	currentCoreNanoSeconds = 100_000_000_000
	if err := runner.settleRuntimeUsageWindows(t.Context(), t0); err != nil {
		t.Fatalf("minute 1 settleRuntimeUsageWindows: %v", err)
	}

	// Duplicate call in the same natural minute (12:00:45) must NOT advance cursor!
	currentCPUTime = time.Date(2026, 11, 29, 12, 0, 45, 0, time.UTC)
	currentCoreNanoSeconds = 115_000_000_000
	if err := runner.settleRuntimeUsageWindows(t.Context(), currentCPUTime); err != nil {
		t.Fatalf("duplicate minute settleRuntimeUsageWindows: %v", err)
	}

	// Minute 2 (12:01:10): 30 core-seconds consumed since 12:00:10 (= 500m average across 60s), even with instant=0.
	t1 := time.Date(2026, 11, 29, 12, 1, 10, 0, time.UTC)
	currentCPUTime = t1
	currentNanoCores = 0
	currentCoreNanoSeconds = 130_000_000_000
	if err := runner.settleRuntimeUsageWindows(t.Context(), t1); err != nil {
		t.Fatalf("minute 2 settleRuntimeUsageWindows: %v", err)
	}

	var observations []model.RuntimeObservation
	if err := db.Order("period_start asc").Find(&observations).Error; err != nil {
		t.Fatalf("load observations: %v", err)
	}
	if len(observations) != 2 || observations[0].CPUUsageMilli != 50 || observations[1].CPUUsageMilli != 500 {
		t.Fatalf("observations = %#v", observations)
	}

	var cursors []model.RuntimeCPUCursor
	if err := db.Find(&cursors).Error; err != nil {
		t.Fatalf("load cursors: %v", err)
	}
	if len(cursors) != 1 || cursors[0].PodUID != "uid-live" || cursors[0].UsageCoreNanoSeconds != 130_000_000_000 {
		t.Fatalf("cursors = %#v", cursors)
	}

	// Next hour (13:00:10): settles completed [12:00, 13:00) window into BillingUsageRecord & BillingLedgerEntry.
	tSettle := time.Date(2026, 11, 29, 13, 0, 10, 0, time.UTC)
	currentCPUTime = tSettle
	currentCoreNanoSeconds = 200_000_000_000
	if err := runner.settleRuntimeUsageWindows(t.Context(), tSettle); err != nil {
		t.Fatalf("hourly settleRuntimeUsageWindows: %v", err)
	}
	var usageRecords []model.BillingUsageRecord
	if err := db.Where("project_id = ? AND meter = ?", project.ID, billing.MeterRuntimeCPU).Find(&usageRecords).Error; err != nil {
		t.Fatalf("load runtime CPU usage records: %v", err)
	}
	if len(usageRecords) != 1 {
		t.Fatalf("runtime CPU usage record count = %d, want 1", len(usageRecords))
	}
}
