package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestObserveClusterRuntimeUsageCollectsBatchWorkloadsAndIsolatesNamespaces(t *testing.T) {
	replicas := int32(2)
	startedAt := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC)
	sampleAt := startedAt.Add(5 * time.Minute)

	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web-prod",
			Namespace: "luna-demo",
			Labels: map[string]string{
				ManagedByLabel:          ManagedByValue,
				DeploymentTargetIDLabel: "dplt_web",
			},
			CreationTimestamp: metav1.NewTime(startedAt),
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					InitContainers: []corev1.Container{{Name: "migrate"}},
					Containers: []corev1.Container{
						{
							Name: "app",
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("100m"),
									corev1.ResourceMemory: resource.MustParse("256Mi"),
								},
							},
						},
						{
							Name: "sidecar",
							Resources: corev1.ResourceRequirements{
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("50m"),
									corev1.ResourceMemory: resource.MustParse("64Mi"),
								},
							},
						},
					},
				},
			},
		},
		Status: appsv1.DeploymentStatus{Replicas: 2, UpdatedReplicas: 2, ReadyReplicas: 2, AvailableReplicas: 2},
	}

	podA := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web-prod-a",
			Namespace: "luna-demo",
			UID:       types.UID("uid-pod-a"),
			Labels: map[string]string{
				ManagedByLabel:          ManagedByValue,
				DeploymentTargetIDLabel: "dplt_web",
				ScopeLabel:              "project",
			},
		},
		Spec: corev1.PodSpec{
			NodeName:       "node-1",
			InitContainers: []corev1.Container{{Name: "migrate"}},
			Containers:     []corev1.Container{{Name: "app"}, {Name: "sidecar"}, {Name: "crashloop-sidecar"}},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{
				{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(startedAt)}}},
				{Name: "sidecar", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(startedAt)}}},
				{Name: "crashloop-sidecar", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}},
			},
		},
	}

	spoofedNamespacePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "spoof-pod",
			Namespace: "luna-other",
			UID:       types.UID("uid-spoof"),
			Labels: map[string]string{
				ManagedByLabel:          ManagedByValue,
				DeploymentTargetIDLabel: "dplt_web",
				ScopeLabel:              "project",
			},
		},
		Spec: corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{{Name: "app"}}},
		Status: corev1.PodStatus{
			Phase:             corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}},
		},
	}

	hookPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web-prod-hook",
			Namespace: "luna-demo",
			UID:       types.UID("uid-hook"),
			Labels: map[string]string{
				ManagedByLabel:          ManagedByValue,
				DeploymentTargetIDLabel: "dplt_web",
				ScopeLabel:              "project",
				HookRunIDLabel:          "hrun_1",
			},
		},
		Spec:   corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{{Name: "hook"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}

	u64 := func(v uint64) *uint64 { return &v }
	olderStart := startedAt.Add(-time.Minute)
	staleTime := startedAt.Add(-10 * time.Minute)
	summaryJSON, err := json.Marshal(kubeletSummaryPayload{
		Pods: []kubeletPodStatsPayload{
			{
				PodRef: kubeletPodRefPayload{Name: "web-prod-a", Namespace: "luna-demo", UID: "uid-pod-a"},
				Containers: []kubeletContainerStatsPayload{
					{
						Name:      "migrate",
						StartTime: &startedAt,
						CPU:       &kubeletCPUStatsPayload{Time: sampleAt, UsageCoreNanoSeconds: u64(99_000_000_000)},
						Memory:    &kubeletMemoryStatsPayload{Time: sampleAt, WorkingSetBytes: u64(512 << 20)},
					},
					{
						Name:      "app",
						StartTime: &olderStart,
						CPU:       &kubeletCPUStatsPayload{Time: staleTime, UsageNanoCores: u64(999_000_000), UsageCoreNanoSeconds: u64(999_000_000_000)},
						Memory:    &kubeletMemoryStatsPayload{Time: staleTime, WorkingSetBytes: u64(900 << 20)},
					},
					{
						Name:      "app",
						StartTime: &startedAt,
						CPU:       &kubeletCPUStatsPayload{Time: sampleAt, UsageNanoCores: u64(250_000_000), UsageCoreNanoSeconds: u64(45_000_000_000)},
						Memory:    &kubeletMemoryStatsPayload{Time: sampleAt, WorkingSetBytes: u64(300 << 20)},
					},
					{
						Name:      "sidecar",
						StartTime: &startedAt,
						CPU:       &kubeletCPUStatsPayload{Time: sampleAt, UsageNanoCores: u64(50_000_000), UsageCoreNanoSeconds: u64(6_000_000_000)},
						Memory:    &kubeletMemoryStatsPayload{Time: sampleAt, WorkingSetBytes: u64(40 << 20)},
					},
					{
						Name:      "crashloop-sidecar",
						StartTime: &olderStart,
						CPU:       &kubeletCPUStatsPayload{Time: staleTime, UsageCoreNanoSeconds: u64(12_000_000_000)},
						Memory:    &kubeletMemoryStatsPayload{Time: staleTime, WorkingSetBytes: u64(2 << 30)},
					},
				},
			},
			{
				PodRef: kubeletPodRefPayload{Name: "spoof-pod", Namespace: "luna-other", UID: "uid-spoof"},
				Containers: []kubeletContainerStatsPayload{{
					Name:   "app",
					CPU:    &kubeletCPUStatsPayload{Time: sampleAt, UsageCoreNanoSeconds: u64(500_000_000_000)},
					Memory: &kubeletMemoryStatsPayload{Time: sampleAt, WorkingSetBytes: u64(4 << 30)},
				}},
			},
			{
				PodRef: kubeletPodRefPayload{Name: "web-prod-hook", Namespace: "luna-demo", UID: "uid-hook"},
				Containers: []kubeletContainerStatsPayload{{
					Name:   "hook",
					CPU:    &kubeletCPUStatsPayload{Time: sampleAt, UsageCoreNanoSeconds: u64(80_000_000_000)},
					Memory: &kubeletMemoryStatsPayload{Time: sampleAt, WorkingSetBytes: u64(1 << 30)},
				}},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}

	client := NewClientWithNodeSummaryFetcher(kubefake.NewSimpleClientset(deployment, podA, spoofedNamespacePod, hookPod), func(_ context.Context, nodeName string) ([]byte, error) {
		if nodeName != "node-1" {
			t.Fatalf("unexpected node scrape %q", nodeName)
		}
		return summaryJSON, nil
	})

	clusterSnap, err := client.ObserveClusterRuntimeUsage(context.Background())
	if err != nil {
		t.Fatalf("ObserveClusterRuntimeUsage error = %v", err)
	}
	workload, ok := clusterSnap.Workloads[ClusterWorkloadKey{Namespace: "luna-demo", Name: "web-prod", WorkloadType: "Deployment"}]
	if !ok || workload.DesiredReplicas != 2 || workload.Resources.CPURequestMilli != 150 {
		t.Fatalf("workload snapshot = %#v, ok=%v", workload, ok)
	}
	stats, ok := clusterSnap.TargetStats[ClusterTargetKey{Namespace: "luna-demo", DeploymentTargetID: "dplt_web"}]
	if !ok || !stats.Available || stats.PodCount != 1 || stats.ContainerCount != 2 {
		t.Fatalf("target stats = %#v, ok=%v", stats, ok)
	}
	if stats.MemoryUsageBytes != int64((300+40)<<20) {
		t.Fatalf("memory usage = %d, want %d", stats.MemoryUsageBytes, (300+40)<<20)
	}
	if len(stats.Containers) != 2 || *stats.Containers[0].UsageCoreNanoSeconds != 45_000_000_000 || *stats.Containers[1].UsageCoreNanoSeconds != 6_000_000_000 {
		t.Fatalf("containers = %#v", stats.Containers)
	}
}

func TestObserveClusterRuntimeUsageIsolatesPartialNodeFailureAndTimeout(t *testing.T) {
	u64 := func(v uint64) *uint64 { return &v }
	now := time.Date(2026, 11, 29, 2, 0, 0, 0, time.UTC)

	podHealthy := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "ok-pod", Namespace: "ns-a", UID: types.UID("uid-ok"),
			Labels: map[string]string{ManagedByLabel: ManagedByValue, DeploymentTargetIDLabel: "dplt_ok", ScopeLabel: "project"},
		},
		Spec: corev1.PodSpec{NodeName: "node-ok", Containers: []corev1.Container{{Name: "app"}}},
		Status: corev1.PodStatus{
			Phase:             corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}},
		},
	}
	podHungNode := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "hung-pod", Namespace: "ns-b", UID: types.UID("uid-hung"),
			Labels: map[string]string{ManagedByLabel: ManagedByValue, DeploymentTargetIDLabel: "dplt_hung", ScopeLabel: "project"},
		},
		Spec: corev1.PodSpec{NodeName: "node-hung", Containers: []corev1.Container{{Name: "app"}}},
		Status: corev1.PodStatus{
			Phase:             corev1.PodRunning,
			ContainerStatuses: []corev1.ContainerStatus{{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}},
		},
	}

	okPayload, _ := json.Marshal(kubeletSummaryPayload{
		Pods: []kubeletPodStatsPayload{{
			PodRef:     kubeletPodRefPayload{Name: "ok-pod", Namespace: "ns-a", UID: "uid-ok"},
			Containers: kubeletPodStatsPayloadContainer(now, u64(10_000_000_000), u64(128<<20)),
		}},
	})

	client := NewClientWithNodeSummaryFetcher(kubefake.NewSimpleClientset(podHealthy, podHungNode), func(ctx context.Context, nodeName string) ([]byte, error) {
		if nodeName == "node-ok" {
			return okPayload, nil
		}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	client.nodeSummaryTimeout = 25 * time.Millisecond

	start := time.Now()
	snap, err := client.ObserveClusterRuntimeUsage(context.Background())
	if err != nil {
		t.Fatalf("ObserveClusterRuntimeUsage error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("hung node scrape was not bounded by nodeSummaryTimeout: elapsed=%s", elapsed)
	}
	if !snap.TargetStats[ClusterTargetKey{Namespace: "ns-a", DeploymentTargetID: "dplt_ok"}].Available {
		t.Fatalf("expected dplt_ok to stay Available=true, got %#v", snap.TargetStats)
	}
	if snap.TargetStats[ClusterTargetKey{Namespace: "ns-b", DeploymentTargetID: "dplt_hung"}].Available {
		t.Fatalf("expected dplt_hung on timed-out node to be Available=false, got %#v", snap.TargetStats)
	}
	if !errors.Is(snap.NodeErrors["node-hung"], context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded in NodeErrors[node-hung], got %#v", snap.NodeErrors)
	}
}

func kubeletPodStatsPayloadContainer(at time.Time, coreNanoSeconds *uint64, workingSet *uint64) []kubeletContainerStatsPayload {
	return []kubeletContainerStatsPayload{{
		Name:   "app",
		CPU:    &kubeletCPUStatsPayload{Time: at, UsageCoreNanoSeconds: coreNanoSeconds},
		Memory: &kubeletMemoryStatsPayload{Time: at, WorkingSetBytes: workingSet},
	}}
}

func TestObserveClusterRuntimeUsageProbesNodeAndSurfacesNodeListForbidden(t *testing.T) {
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "node-ready"},
		Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}},
	}

	forbiddenClient := NewClientWithNodeSummaryFetcher(kubefake.NewSimpleClientset(node), func(_ context.Context, _ string) ([]byte, error) {
		return nil, errors.New("forbidden: nodes/proxy")
	})
	forbiddenSnap, err := forbiddenClient.ObserveClusterRuntimeUsage(context.Background())
	if err != nil {
		t.Fatalf("ObserveClusterRuntimeUsage error = %v", err)
	}
	if forbiddenSnap.NodesReachable || len(forbiddenSnap.NodeErrors) != 1 {
		t.Fatalf("expected NodesReachable=false with NodeErrors when nodes/proxy is forbidden: %#v", forbiddenSnap)
	}

	// Nodes().List 403 Forbidden must also record NodeErrors["<nodes-list>"] rather than silently disappearing.
	fakeListErrCS := kubefake.NewSimpleClientset()
	fakeListErrCS.PrependReactor("list", "nodes", func(_ k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("nodes is forbidden: User cannot list resource nodes")
	})
	listForbiddenClient := NewClientWithNodeSummaryFetcher(fakeListErrCS, func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`{"pods":[]}`), nil
	})
	listForbiddenSnap, err := listForbiddenClient.ObserveClusterRuntimeUsage(context.Background())
	if err != nil {
		t.Fatalf("ObserveClusterRuntimeUsage error = %v", err)
	}
	if listForbiddenSnap.NodesReachable || listForbiddenSnap.NodeErrors["<nodes-list>"] == nil {
		t.Fatalf("expected NodeErrors[<nodes-list>] when Nodes().List fails: %#v", listForbiddenSnap)
	}

	okClient := NewClientWithNodeSummaryFetcher(kubefake.NewSimpleClientset(node), func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`{"pods":[]}`), nil
	})
	okSnap, err := okClient.ObserveClusterRuntimeUsage(context.Background())
	if err != nil {
		t.Fatalf("ObserveClusterRuntimeUsage error = %v", err)
	}
	if !okSnap.NodesReachable || len(okSnap.NodeErrors) != 0 {
		t.Fatalf("expected NodesReachable=true with no NodeErrors when probe node summary succeeds: %#v", okSnap)
	}
}
