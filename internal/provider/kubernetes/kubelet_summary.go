package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"go.opentelemetry.io/otel/trace"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	maxNodeSummaryConcurrency       = 4
	maxNodeSummaryResponseBytes     = 32 << 20
	defaultNodeSummaryScrapeTimeout = 10 * time.Second
)

// ClusterWorkloadKey uniquely addresses a platform-managed workload in a cluster.
type ClusterWorkloadKey struct {
	Namespace    string
	Name         string
	WorkloadType string
}

// ClusterTargetKey isolates Pod runtime stats by both Kubernetes namespace and DeploymentTarget ID.
type ClusterTargetKey struct {
	Namespace          string
	DeploymentTargetID string
}

// ContainerRuntimeStatsSample holds one running container's Kubelet Summary CPU
// counter watermark, fallback instantaneous rate, and memory working set.
type ContainerRuntimeStatsSample struct {
	CPUTime               time.Time
	ContainerStartAt      *time.Time
	UsageNanoCores        *uint64
	UsageCoreNanoSeconds  *uint64
	MemoryWorkingSetBytes *uint64
	PodUID                string
	PodName               string
	ContainerName         string
}

// TargetWorkloadStatsSnapshot aggregates Kubelet Summary observations across all
// scheduled non-terminal workload Pods belonging to a single DeploymentTarget.
type TargetWorkloadStatsSnapshot struct {
	ObservedAt       time.Time
	Reason           string
	Containers       []ContainerRuntimeStatsSample
	PodCount         int
	ContainerCount   int
	MemoryUsageBytes int64
	Available        bool
}

// ClusterRuntimeUsageSnapshot contains batch-observed workload snapshots and
// namespace-isolated per-target Kubelet Summary container stats for one RuntimeCluster.
type ClusterRuntimeUsageSnapshot struct {
	ObservedAt     time.Time
	NodeErrors     map[string]error
	Workloads      map[ClusterWorkloadKey]DeploymentSnapshot
	TargetStats    map[ClusterTargetKey]TargetWorkloadStatsSnapshot
	NodesReachable bool
}

type kubeletSummaryPayload struct {
	Pods []kubeletPodStatsPayload `json:"pods"`
}

type kubeletPodStatsPayload struct {
	PodRef     kubeletPodRefPayload           `json:"podRef"`
	StartTime  *time.Time                     `json:"startTime"`
	Containers []kubeletContainerStatsPayload `json:"containers"`
}

type kubeletPodRefPayload struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	UID       string `json:"uid"`
}

type kubeletContainerStatsPayload struct {
	StartTime *time.Time                 `json:"startTime"`
	CPU       *kubeletCPUStatsPayload    `json:"cpu"`
	Memory    *kubeletMemoryStatsPayload `json:"memory"`
	Name      string                     `json:"name"`
}

type kubeletCPUStatsPayload struct {
	Time                 time.Time `json:"time"`
	UsageNanoCores       *uint64   `json:"usageNanoCores"`
	UsageCoreNanoSeconds *uint64   `json:"usageCoreNanoSeconds"`
}

type kubeletMemoryStatsPayload struct {
	Time            time.Time `json:"time"`
	WorkingSetBytes *uint64   `json:"workingSetBytes"`
}

type trackedWorkloadPod struct {
	regularContainers  map[string]struct{}
	runningContainers  map[string]struct{}
	uid                string
	namespace          string
	name               string
	nodeName           string
	deploymentTargetID string
}

func runtimeClusterWorkloadPodLabelSelector() string {
	return strings.Join([]string{
		ManagedByLabel + "=" + ManagedByValue,
		DeploymentTargetIDLabel,
		ScopeLabel + "!=build",
		"!" + HookRunIDLabel,
	}, ",")
}

// ObserveClusterRuntimeUsage batch-lists managed workloads and Pods on a cluster
// and scrapes Kubelet /stats/summary once per active Node so Worker runtime
// billing scales as O(nodes) while reading cumulative CPU core-nanoseconds.
func (c *Client) ObserveClusterRuntimeUsage(ctx context.Context) (result ClusterRuntimeUsageSnapshot, err error) {
	ctx, end := telemetry.StartOperationWithKind(ctx, "kubernetes", "observe_cluster_runtime_usage", trace.SpanKindClient)
	defer func() { end(err) }()

	if c.client == nil {
		return result, fmt.Errorf("kubernetes client is required")
	}

	observedAt := time.Now().UTC()
	result = ClusterRuntimeUsageSnapshot{
		ObservedAt:  observedAt,
		Workloads:   make(map[ClusterWorkloadKey]DeploymentSnapshot),
		TargetStats: make(map[ClusterTargetKey]TargetWorkloadStatsSnapshot),
	}

	managedSelector := ManagedByLabel + "=" + ManagedByValue
	deployments, err := c.client.AppsV1().Deployments(corev1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: managedSelector})
	if err != nil {
		return result, fmt.Errorf("list managed deployments: %w", err)
	}
	for i := range deployments.Items {
		item := &deployments.Items[i]
		snap := deploymentStatusSnapshot(item)
		snap.ObservedAt = observedAt
		result.Workloads[ClusterWorkloadKey{
			Namespace:    item.Namespace,
			Name:         item.Name,
			WorkloadType: "Deployment",
		}] = snap
	}

	statefulSets, err := c.client.AppsV1().StatefulSets(corev1.NamespaceAll).List(ctx, metav1.ListOptions{LabelSelector: managedSelector})
	if err != nil {
		return result, fmt.Errorf("list managed statefulsets: %w", err)
	}
	for i := range statefulSets.Items {
		item := &statefulSets.Items[i]
		snap := statefulSetStatusSnapshot(item)
		snap.ObservedAt = observedAt
		result.Workloads[ClusterWorkloadKey{
			Namespace:    item.Namespace,
			Name:         item.Name,
			WorkloadType: "StatefulSet",
		}] = snap
	}

	pods, err := c.client.CoreV1().Pods(corev1.NamespaceAll).List(ctx, metav1.ListOptions{
		LabelSelector: runtimeClusterWorkloadPodLabelSelector(),
	})
	if err != nil {
		return result, fmt.Errorf("list managed workload pods: %w", err)
	}

	podsByTarget := make(map[ClusterTargetKey][]trackedWorkloadPod)
	nodeSet := make(map[string]struct{})
	for i := range pods.Items {
		pod := &pods.Items[i]
		if podTerminal(pod) {
			continue
		}
		targetID := strings.TrimSpace(pod.Labels[DeploymentTargetIDLabel])
		namespace := strings.TrimSpace(pod.Namespace)
		if targetID == "" || namespace == "" {
			continue
		}
		regular := make(map[string]struct{}, len(pod.Spec.Containers))
		for _, container := range pod.Spec.Containers {
			if name := strings.TrimSpace(container.Name); name != "" {
				regular[name] = struct{}{}
			}
		}
		running := make(map[string]struct{}, len(pod.Status.ContainerStatuses))
		for _, status := range pod.Status.ContainerStatuses {
			if _, isRegular := regular[status.Name]; isRegular && status.State.Running != nil {
				running[status.Name] = struct{}{}
			}
		}
		nodeName := strings.TrimSpace(pod.Spec.NodeName)
		if nodeName != "" {
			nodeSet[nodeName] = struct{}{}
		}
		key := ClusterTargetKey{Namespace: namespace, DeploymentTargetID: targetID}
		podsByTarget[key] = append(podsByTarget[key], trackedWorkloadPod{
			uid:                strings.TrimSpace(string(pod.UID)),
			namespace:          namespace,
			name:               pod.Name,
			nodeName:           nodeName,
			deploymentTargetID: targetID,
			regularContainers:  regular,
			runningContainers:  running,
		})
	}

	nodeNames := make([]string, 0, max(len(nodeSet), 1))
	for nodeName := range nodeSet {
		nodeNames = append(nodeNames, nodeName)
	}
	sort.Strings(nodeNames)

	if len(nodeNames) == 0 {
		probeNode, ok, probeErr := c.selectProbeNodeName(ctx)
		if probeErr != nil {
			if ctx.Err() != nil {
				return result, fmt.Errorf("list cluster nodes for runtime probe: %w", probeErr)
			}
			result.NodeErrors = map[string]error{"<nodes-list>": fmt.Errorf("list cluster nodes: %w", probeErr)}
		} else if ok {
			nodeNames = append(nodeNames, probeNode)
		}
	}

	summariesByNode, nodeErrors := c.fetchNodeSummaries(ctx, nodeNames)
	if ctx.Err() != nil {
		return result, fmt.Errorf("observe cluster node summaries: %w", ctx.Err())
	}
	if len(nodeErrors) > 0 {
		if result.NodeErrors == nil {
			result.NodeErrors = nodeErrors
		} else {
			for k, v := range nodeErrors {
				result.NodeErrors[k] = v
			}
		}
	}
	if len(nodeNames) > 0 && len(summariesByNode) > 0 {
		result.NodesReachable = true
	}

	for key, targetPods := range podsByTarget {
		result.TargetStats[key] = buildTargetWorkloadStats(targetPods, summariesByNode, result.NodeErrors, result.NodesReachable, observedAt)
	}

	return result, nil
}

func (c *Client) effectiveNodeSummaryTimeout() time.Duration {
	if c.nodeSummaryTimeout > 0 {
		return c.nodeSummaryTimeout
	}
	return defaultNodeSummaryScrapeTimeout
}

func (c *Client) selectProbeNodeName(ctx context.Context) (string, bool, error) {
	nodes, err := c.client.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return "", false, err
	}
	if len(nodes.Items) == 0 {
		return "", false, nil
	}
	fallback := ""
	for i := range nodes.Items {
		node := &nodes.Items[i]
		name := strings.TrimSpace(node.Name)
		if name == "" {
			continue
		}
		if fallback == "" {
			fallback = name
		}
		for _, cond := range node.Status.Conditions {
			if cond.Type == corev1.NodeReady && cond.Status == corev1.ConditionTrue {
				return name, true, nil
			}
		}
	}
	return fallback, fallback != "", nil
}

type indexedNodeSummary struct {
	byUID     map[string]kubeletPodStatsPayload
	byNameKey map[string]kubeletPodStatsPayload
}

func (c *Client) fetchNodeSummaries(ctx context.Context, nodeNames []string) (map[string]indexedNodeSummary, map[string]error) {
	summaries := make(map[string]indexedNodeSummary, len(nodeNames))
	errs := make(map[string]error)
	if len(nodeNames) == 0 {
		return summaries, errs
	}

	scrapeTimeout := c.effectiveNodeSummaryTimeout()
	var mu sync.Mutex
	sem := make(chan struct{}, maxNodeSummaryConcurrency)
	var wg sync.WaitGroup
	for _, nodeName := range nodeNames {
		wg.Add(1)
		go func(node string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				errs[node] = ctx.Err()
				mu.Unlock()
				return
			}
			nodeCtx, cancel := context.WithTimeout(ctx, scrapeTimeout)
			defer cancel()
			raw, fetchErr := c.fetchSingleNodeSummary(nodeCtx, node)
			if fetchErr != nil {
				mu.Lock()
				errs[node] = fetchErr
				mu.Unlock()
				return
			}
			parsed, parseErr := parseNodeSummaryPayload(raw)
			mu.Lock()
			defer mu.Unlock()
			if parseErr != nil {
				errs[node] = parseErr
				return
			}
			summaries[node] = parsed
		}(nodeName)
	}
	wg.Wait()
	return summaries, errs
}

func (c *Client) fetchSingleNodeSummary(ctx context.Context, nodeName string) ([]byte, error) {
	if c.nodeSummaryFetcher != nil {
		raw, err := c.nodeSummaryFetcher(ctx, nodeName)
		if err != nil {
			return nil, fmt.Errorf("query kubelet stats summary on node %s: %w", nodeName, err)
		}
		if len(raw) > maxNodeSummaryResponseBytes {
			return nil, fmt.Errorf("kubelet summary for node %s exceeds %d bytes", nodeName, maxNodeSummaryResponseBytes)
		}
		return raw, nil
	}
	restClient := c.client.CoreV1().RESTClient()
	if restClient == nil {
		return nil, fmt.Errorf("kubernetes corev1 REST client is unavailable")
	}
	stream, err := restClient.Get().
		Resource("nodes").
		Name(nodeName).
		SubResource("proxy", "stats", "summary").
		Stream(ctx)
	if err != nil {
		return nil, fmt.Errorf("query kubelet stats summary on node %s: %w", nodeName, err)
	}
	defer func() { _ = stream.Close() }()
	raw, err := io.ReadAll(io.LimitReader(stream, maxNodeSummaryResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read kubelet stats summary on node %s: %w", nodeName, err)
	}
	if len(raw) > maxNodeSummaryResponseBytes {
		return nil, fmt.Errorf("kubelet summary for node %s exceeds %d bytes", nodeName, maxNodeSummaryResponseBytes)
	}
	return raw, nil
}

func parseNodeSummaryPayload(raw []byte) (indexedNodeSummary, error) {
	var payload kubeletSummaryPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return indexedNodeSummary{}, fmt.Errorf("decode kubelet stats summary: %w", err)
	}
	indexed := indexedNodeSummary{
		byUID:     make(map[string]kubeletPodStatsPayload, len(payload.Pods)),
		byNameKey: make(map[string]kubeletPodStatsPayload, len(payload.Pods)),
	}
	for _, pod := range payload.Pods {
		if uid := strings.TrimSpace(pod.PodRef.UID); uid != "" {
			indexed.byUID[uid] = pod
		}
		ns := strings.TrimSpace(pod.PodRef.Namespace)
		name := strings.TrimSpace(pod.PodRef.Name)
		if ns != "" && name != "" {
			indexed.byNameKey[ns+"/"+name] = pod
		}
	}
	return indexed, nil
}

func buildTargetWorkloadStats(
	pods []trackedWorkloadPod,
	summariesByNode map[string]indexedNodeSummary,
	nodeErrors map[string]error,
	nodesReachable bool,
	observedAt time.Time,
) TargetWorkloadStatsSnapshot {
	scheduledPods := 0
	for _, pod := range pods {
		if pod.nodeName != "" {
			scheduledPods++
		}
	}
	if scheduledPods == 0 {
		if !nodesReachable {
			return TargetWorkloadStatsSnapshot{
				Available:  false,
				Reason:     "metrics_unavailable",
				ObservedAt: observedAt,
			}
		}
		return TargetWorkloadStatsSnapshot{
			Available:  true,
			ObservedAt: observedAt,
		}
	}

	snapshot := TargetWorkloadStatsSnapshot{
		Available:  true,
		ObservedAt: observedAt,
	}

	sort.Slice(pods, func(i, j int) bool {
		if pods[i].name != pods[j].name {
			return pods[i].name < pods[j].name
		}
		return pods[i].uid < pods[j].uid
	})

	for _, pod := range pods {
		if pod.nodeName == "" {
			continue
		}
		if _, failed := nodeErrors[pod.nodeName]; failed {
			return TargetWorkloadStatsSnapshot{
				Available:  false,
				Reason:     "metrics_unavailable",
				ObservedAt: observedAt,
			}
		}
		nodeSummary, ok := summariesByNode[pod.nodeName]
		if !ok {
			return TargetWorkloadStatsSnapshot{
				Available:  false,
				Reason:     "metrics_unavailable",
				ObservedAt: observedAt,
			}
		}
		podStats, found := lookupPodSummary(nodeSummary, pod)
		if !found {
			if len(pod.runningContainers) > 0 {
				return TargetWorkloadStatsSnapshot{
					Available:  false,
					Reason:     "metrics_unavailable",
					ObservedAt: observedAt,
				}
			}
			continue
		}

		dedupedContainers := deduplicatePodSummaryContainers(podStats.Containers)
		observedRunningContainers := make(map[string]struct{}, len(pod.runningContainers))
		podHasMeasuredContainer := false
		for _, container := range dedupedContainers {
			containerName := strings.TrimSpace(container.Name)
			if _, isRunning := pod.runningContainers[containerName]; !isRunning {
				continue
			}
			hasCPU := container.CPU != nil && (container.CPU.UsageCoreNanoSeconds != nil || container.CPU.UsageNanoCores != nil)
			hasMemory := container.Memory != nil && container.Memory.WorkingSetBytes != nil
			if !hasCPU || !hasMemory {
				return TargetWorkloadStatsSnapshot{
					Available:  false,
					Reason:     "metrics_unavailable",
					ObservedAt: observedAt,
				}
			}
			podHasMeasuredContainer = true
			snapshot.ContainerCount++
			observedRunningContainers[containerName] = struct{}{}
			snapshot.MemoryUsageBytes = addClampedInt64(snapshot.MemoryUsageBytes, clampUint64ToInt64(*container.Memory.WorkingSetBytes))
			sample := ContainerRuntimeStatsSample{
				PodUID:                firstNonEmpty(pod.uid, strings.TrimSpace(podStats.PodRef.UID)),
				PodName:               pod.name,
				ContainerName:         containerName,
				ContainerStartAt:      normalizeSummaryTimestamp(container.StartTime),
				CPUTime:               container.CPU.Time.UTC(),
				UsageNanoCores:        container.CPU.UsageNanoCores,
				UsageCoreNanoSeconds:  container.CPU.UsageCoreNanoSeconds,
				MemoryWorkingSetBytes: container.Memory.WorkingSetBytes,
			}
			snapshot.Containers = append(snapshot.Containers, sample)
		}

		if len(observedRunningContainers) < len(pod.runningContainers) {
			return TargetWorkloadStatsSnapshot{
				Available:  false,
				Reason:     "metrics_unavailable",
				ObservedAt: observedAt,
			}
		}
		if podHasMeasuredContainer {
			snapshot.PodCount++
		}
	}

	return snapshot
}

func deduplicatePodSummaryContainers(containers []kubeletContainerStatsPayload) []kubeletContainerStatsPayload {
	if len(containers) <= 1 {
		return containers
	}
	byName := make(map[string]int, len(containers))
	deduped := make([]kubeletContainerStatsPayload, 0, len(containers))
	for _, candidate := range containers {
		name := strings.TrimSpace(candidate.Name)
		if name == "" {
			continue
		}
		if idx, exists := byName[name]; exists {
			if preferNewerContainerSummary(deduped[idx], candidate) {
				deduped[idx] = candidate
			}
			continue
		}
		byName[name] = len(deduped)
		deduped = append(deduped, candidate)
	}
	return deduped
}

func preferNewerContainerSummary(current, candidate kubeletContainerStatsPayload) bool {
	curStart := normalizeSummaryTimestamp(current.StartTime)
	candStart := normalizeSummaryTimestamp(candidate.StartTime)
	switch {
	case curStart == nil && candStart != nil:
		return true
	case curStart != nil && candStart == nil:
		return false
	case curStart != nil && candStart != nil && !curStart.Equal(*candStart):
		return candStart.After(*curStart)
	}
	return containerSampleTimestamp(candidate).After(containerSampleTimestamp(current))
}

func containerSampleTimestamp(item kubeletContainerStatsPayload) time.Time {
	var latest time.Time
	if item.CPU != nil && item.CPU.Time.After(latest) {
		latest = item.CPU.Time
	}
	if item.Memory != nil && item.Memory.Time.After(latest) {
		latest = item.Memory.Time
	}
	return latest.UTC()
}

func lookupPodSummary(nodeSummary indexedNodeSummary, pod trackedWorkloadPod) (kubeletPodStatsPayload, bool) {
	if pod.uid != "" {
		item, ok := nodeSummary.byUID[pod.uid]
		return item, ok
	}
	item, ok := nodeSummary.byNameKey[pod.namespace+"/"+pod.name]
	return item, ok
}

func normalizeSummaryTimestamp(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	utc := value.UTC()
	return &utc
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
