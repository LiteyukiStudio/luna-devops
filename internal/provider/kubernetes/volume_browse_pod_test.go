package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
	"go.opentelemetry.io/otel/trace"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func testVolumeBrowseSpec() VolumeBrowseSpec {
	return VolumeBrowseSpec{
		ProjectID:       "proj_1",
		ProjectVolumeID: "vol_1",
		Namespace:       "proj-demo",
		ClaimName:       "data-pvc",
		AccessMode:      "ReadWriteOnce",
		VolumeMode:      "Filesystem",
		Image:           "ghcr.io/liteyuki-studio/devops-worker:latest",
	}
}

func makeBrowsePodsReadyOnCreate(clientset *fake.Clientset) {
	clientset.PrependReactor("create", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		createAction, ok := action.(k8stesting.CreateAction)
		if !ok {
			return false, nil, nil
		}
		pod, ok := createAction.GetObject().(*corev1.Pod)
		if !ok {
			return false, nil, nil
		}
		if pod.Labels[ScopeLabel] == volumeBrowseScope {
			pod.UID = types.UID("pod-uid-1234")
			pod.Status.Phase = corev1.PodRunning
			pod.Status.Conditions = []corev1.PodCondition{
				{Type: corev1.PodReady, Status: corev1.ConditionTrue},
			}
		}
		return false, pod, nil
	})
}

func TestEnsureVolumeBrowsePodSecurityAndSameNodeAffinity(t *testing.T) {
	// Existing app pod mounting the RWO PVC on worker-node-2.
	appPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "app-0", Namespace: "proj-demo"},
		Spec: corev1.PodSpec{
			NodeName: "worker-node-2",
			Volumes: []corev1.Volume{{
				Name: "data",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data-pvc"},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	clientset := fake.NewSimpleClientset(appPod)
	makeBrowsePodsReadyOnCreate(clientset)
	client := NewClientForInterface(clientset)

	spec := testVolumeBrowseSpec()
	ref, err := client.EnsureVolumeBrowsePod(context.Background(), spec)
	if err != nil {
		t.Fatalf("EnsureVolumeBrowsePod failed: %v", err)
	}
	pod, err := clientset.CoreV1().Pods(spec.Namespace).Get(context.Background(), ref.PodName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get browse pod failed: %v", err)
	}

	// Verify read-only non-root hardening.
	if pod.Spec.AutomountServiceAccountToken == nil || *pod.Spec.AutomountServiceAccountToken {
		t.Fatal("AutomountServiceAccountToken must be false")
	}
	if pod.Spec.ActiveDeadlineSeconds == nil || *pod.Spec.ActiveDeadlineSeconds != volumeBrowseActiveDeadline {
		t.Fatalf("ActiveDeadlineSeconds = %v", pod.Spec.ActiveDeadlineSeconds)
	}
	container := pod.Spec.Containers[0]
	if len(container.Command) < 2 || container.Command[0] != volumeTransferBinaryPath || container.Command[1] != "browse-serve" {
		t.Fatalf("unexpected command: %#v", container.Command)
	}
	sc := container.SecurityContext
	if sc == nil || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot || sc.RunAsUser == nil || *sc.RunAsUser != 65532 ||
		sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem ||
		sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
		t.Fatalf("unexpected container security context: %#v", sc)
	}
	if len(container.VolumeMounts) != 2 || !container.VolumeMounts[0].ReadOnly || container.VolumeMounts[0].MountPath != "/volume" {
		t.Fatalf("unexpected volume mounts: %#v", container.VolumeMounts)
	}
	if pod.Spec.Volumes[0].PersistentVolumeClaim == nil || !pod.Spec.Volumes[0].PersistentVolumeClaim.ReadOnly {
		t.Fatalf("PVC volume source must be ReadOnly: %#v", pod.Spec.Volumes[0])
	}

	// Verify RWO same-node affinity.
	if pod.Spec.Affinity == nil || pod.Spec.Affinity.NodeAffinity == nil ||
		pod.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		t.Fatal("expected required NodeAffinity for mounted RWO PVC")
	}
	terms := pod.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	if len(terms) != 1 || len(terms[0].MatchExpressions) != 1 ||
		terms[0].MatchExpressions[0].Key != "kubernetes.io/hostname" ||
		!slices.Equal(terms[0].MatchExpressions[0].Values, []string{"worker-node-2"}) {
		t.Fatalf("unexpected NodeAffinity terms: %#v", terms)
	}

	// Verify deny-all Ingress+Egress NetworkPolicy owned by the Pod.
	policy, err := clientset.NetworkingV1().NetworkPolicies(spec.Namespace).Get(context.Background(), ref.NetworkPolicyName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get network policy failed: %v", err)
	}
	if !slices.Contains(policy.Spec.PolicyTypes, networkingv1.PolicyTypeIngress) ||
		!slices.Contains(policy.Spec.PolicyTypes, networkingv1.PolicyTypeEgress) ||
		len(policy.Spec.Ingress) != 0 || len(policy.Spec.Egress) != 0 {
		t.Fatalf("network policy must deny all ingress and egress: %#v", policy.Spec)
	}
	if len(policy.OwnerReferences) != 1 || policy.OwnerReferences[0].Name != pod.Name {
		t.Fatalf("network policy must be owned by browse pod: %#v", policy.OwnerReferences)
	}

	// Calling EnsureVolumeBrowsePod again reuses the existing Ready pod without recreating.
	pod.Spec.NodeName = "worker-node-2"
	_, _ = clientset.CoreV1().Pods(spec.Namespace).Update(context.Background(), pod, metav1.UpdateOptions{})
	reused, err := client.EnsureVolumeBrowsePod(context.Background(), spec)
	if err != nil || reused.PodName != ref.PodName {
		t.Fatalf("expected pod reuse, got ref=%+v err=%v", reused, err)
	}
}

func TestEnsureVolumeBrowsePodRejectsBlockAndRWOPMounted(t *testing.T) {
	appPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "app-rwop", Namespace: "proj-demo"},
		Spec: corev1.PodSpec{
			NodeName: "worker-1",
			Volumes: []corev1.Volume{{
				Name: "data",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "data-pvc"},
				},
			}},
		},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	clientset := fake.NewSimpleClientset(appPod)
	client := NewClientForInterface(clientset)

	// Block mode rejected.
	blockSpec := testVolumeBrowseSpec()
	blockSpec.VolumeMode = "Block"
	if _, err := client.EnsureVolumeBrowsePod(context.Background(), blockSpec); !errors.Is(err, ErrVolumeBrowseBlockUnsupported) {
		t.Fatalf("expected ErrVolumeBrowseBlockUnsupported, got %v", err)
	}

	// ReadWriteOncePod mounted by an active pod rejected.
	rwopSpec := testVolumeBrowseSpec()
	rwopSpec.AccessMode = "ReadWriteOncePod"
	if _, err := client.EnsureVolumeBrowsePod(context.Background(), rwopSpec); !errors.Is(err, ErrVolumeBrowseExclusiveMount) {
		t.Fatalf("expected ErrVolumeBrowseExclusiveMount, got %v", err)
	}
}

func TestEnsureVolumeBrowsePodRecyclesSucceededPod(t *testing.T) {
	spec := testVolumeBrowseSpec()
	ref, err := volumeBrowseReference(spec.Namespace, spec.ProjectVolumeID)
	if err != nil {
		t.Fatal(err)
	}
	stalePod := volumeBrowsePod(spec, ref.PodName, volumeBrowseLabels(spec, ref.PodName), "")
	stalePod.Status.Phase = corev1.PodSucceeded

	clientset := fake.NewSimpleClientset(stalePod)
	makeBrowsePodsReadyOnCreate(clientset)
	client := NewClientForInterface(clientset)

	freshRef, err := client.EnsureVolumeBrowsePod(context.Background(), spec)
	if err != nil {
		t.Fatalf("expected stale succeeded pod to be recycled, got %v", err)
	}
	pod, err := clientset.CoreV1().Pods(spec.Namespace).Get(context.Background(), freshRef.PodName, metav1.GetOptions{})
	if err != nil || pod.Status.Phase != corev1.PodRunning {
		t.Fatalf("expected fresh running pod, got pod=%+v err=%v", pod, err)
	}
}

func TestDeleteProjectVolumeClaimCleansUpBrowsePodFirst(t *testing.T) {
	spec := testVolumeBrowseSpec()
	ref, err := volumeBrowseReference(spec.Namespace, spec.ProjectVolumeID)
	if err != nil {
		t.Fatal(err)
	}
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      spec.ClaimName,
			Namespace: spec.Namespace,
			Labels: map[string]string{
				ManagedByLabel:       ManagedByValue,
				ProjectIDLabel:       spec.ProjectID,
				ProjectVolumeIDLabel: spec.ProjectVolumeID,
			},
		},
	}
	browsePod := volumeBrowsePod(spec, ref.PodName, volumeBrowseLabels(spec, ref.PodName), "")
	browsePod.Status.Phase = corev1.PodRunning

	clientset := fake.NewSimpleClientset(pvc, browsePod)
	client := NewClientForInterface(clientset)

	if err := client.DeleteProjectVolumeClaim(context.Background(), spec.Namespace, spec.ClaimName, spec.ProjectID, spec.ProjectVolumeID); err != nil {
		t.Fatalf("DeleteProjectVolumeClaim should clean up browse pod and succeed, got %v", err)
	}
	if _, err := clientset.CoreV1().Pods(spec.Namespace).Get(context.Background(), ref.PodName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected browse pod deleted, got err=%v", err)
	}
	if _, err := clientset.CoreV1().PersistentVolumeClaims(spec.Namespace).Get(context.Background(), spec.ClaimName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected PVC deleted, got err=%v", err)
	}
}

func TestDeleteSnapshotClonePVCDoesNotKillPrimaryBrowsePod(t *testing.T) {
	spec := testVolumeBrowseSpec()
	ref, err := volumeBrowseReference(spec.Namespace, spec.ProjectVolumeID)
	if err != nil {
		t.Fatal(err)
	}
	clonePVC := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "vtx-export-clone",
			Namespace: spec.Namespace,
			Labels: map[string]string{
				ManagedByLabel:       ManagedByValue,
				ProjectIDLabel:       spec.ProjectID,
				ProjectVolumeIDLabel: spec.ProjectVolumeID,
			},
		},
	}
	browsePod := volumeBrowsePod(spec, ref.PodName, volumeBrowseLabels(spec, ref.PodName), "")
	browsePod.Status.Phase = corev1.PodRunning

	clientset := fake.NewSimpleClientset(clonePVC, browsePod)
	client := NewClientForInterface(clientset)

	if err := client.DeleteProjectVolumeClaim(context.Background(), spec.Namespace, clonePVC.Name, spec.ProjectID, spec.ProjectVolumeID); err != nil {
		t.Fatalf("DeleteProjectVolumeClaim clone failed: %v", err)
	}
	if _, err := clientset.CoreV1().Pods(spec.Namespace).Get(context.Background(), ref.PodName, metav1.GetOptions{}); err != nil {
		t.Fatalf("expected primary browse pod to remain running after clone cleanup, got err=%v", err)
	}
}

func TestEnsureVolumeBrowsePodRecyclesStalePendingPod(t *testing.T) {
	spec := testVolumeBrowseSpec()
	ref, err := volumeBrowseReference(spec.Namespace, spec.ProjectVolumeID)
	if err != nil {
		t.Fatal(err)
	}
	stalePending := volumeBrowsePod(spec, ref.PodName, volumeBrowseLabels(spec, ref.PodName), "old-worker")
	stalePending.Status.Phase = corev1.PodPending
	stalePending.Spec.Containers[0].Image = "ghcr.io/liteyuki-studio/devops-worker:old"

	clientset := fake.NewSimpleClientset(stalePending)
	makeBrowsePodsReadyOnCreate(clientset)
	client := NewClientForInterface(clientset)

	if _, err := client.EnsureVolumeBrowsePod(context.Background(), spec); err != nil {
		t.Fatalf("expected stale pending pod to be recycled, got %v", err)
	}
	pod, err := clientset.CoreV1().Pods(spec.Namespace).Get(context.Background(), ref.PodName, metav1.GetOptions{})
	if err != nil || pod.Spec.Containers[0].Image != spec.Image || podPinnedHostname(pod) != "" {
		t.Fatalf("expected recycled pod with fresh image & affinity, got pod=%+v err=%v", pod, err)
	}
}

func TestEnsureVolumeBrowsePodHandlesJSONRoundTrippedNetworkPolicySlices(t *testing.T) {
	clientset := fake.NewSimpleClientset()
	makeBrowsePodsReadyOnCreate(clientset)
	// Simulate real Kubernetes API server omitempty serialization where empty Ingress/Egress
	// slices come back as nil on NetworkPolicy Get.
	clientset.PrependReactor("create", "networkpolicies", func(action k8stesting.Action) (bool, runtime.Object, error) {
		createAction, ok := action.(k8stesting.CreateAction)
		if !ok {
			return false, nil, nil
		}
		np, ok := createAction.GetObject().(*networkingv1.NetworkPolicy)
		if !ok {
			return false, nil, nil
		}
		raw, err := json.Marshal(np)
		if err != nil {
			return true, nil, err
		}
		var decoded networkingv1.NetworkPolicy
		if err := json.Unmarshal(raw, &decoded); err != nil {
			return true, nil, err
		}
		*np = decoded
		return false, np, nil
	})

	client := NewClientForInterface(clientset)
	spec := testVolumeBrowseSpec()
	ref, err := client.EnsureVolumeBrowsePod(context.Background(), spec)
	if err != nil {
		t.Fatalf("initial EnsureVolumeBrowsePod failed with JSON-round-tripped NetworkPolicy: %v", err)
	}
	if _, err := client.EnsureVolumeBrowsePod(context.Background(), spec); err != nil {
		t.Fatalf("reuse EnsureVolumeBrowsePod failed with JSON-round-tripped NetworkPolicy: %v", err)
	}
	policy, err := clientset.NetworkingV1().NetworkPolicies(spec.Namespace).Get(context.Background(), ref.NetworkPolicyName, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("get policy failed: %v", err)
	}
	if policy.Spec.Ingress != nil || policy.Spec.Egress != nil {
		t.Fatalf("expected JSON round-trip to yield nil empty slices, got ingress=%#v egress=%#v", policy.Spec.Ingress, policy.Spec.Egress)
	}
}

func TestVolumeBrowseExecCommandAndControlParser(t *testing.T) {
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	cmd := volumeBrowseExecCommand(ctx, "preview", "--path=/-weird=name.txt", "--max-bytes=1024")
	if !slices.Contains(cmd, "--path=/-weird=name.txt") {
		t.Fatalf("missing path flag in %#v", cmd)
	}
	hasTrace := false
	for _, arg := range cmd {
		if strings.HasPrefix(arg, "--traceparent=00-4bf92f3577b34da6a3ce929d0e0e4736-") {
			hasTrace = true
		}
	}
	if !hasTrace {
		t.Fatalf("expected traceparent in exec command: %#v", cmd)
	}

	// Valid error control record
	rec, err := parseVolumeBrowseControl([]byte(volumebrowse.ControlRecordPrefix + `{"errorCode":"volume_browse.permission_denied"}` + "\n"))
	if err != nil || rec.ErrorCode != volumebrowse.CodePermissionDenied {
		t.Fatalf("got rec=%+v err=%v", rec, err)
	}

	// Unknown error code sanitized to volume_browse.failed
	rec, err = parseVolumeBrowseControl([]byte(volumebrowse.ControlRecordPrefix + `{"errorCode":"custom.unknown"}` + "\n"))
	if err != nil || rec.ErrorCode != volumebrowse.CodeFailed {
		t.Fatalf("expected sanitized error code, got rec=%+v err=%v", rec, err)
	}
}

func TestCleanupTerminatedVolumeBrowsePods(t *testing.T) {
	succeededSpec := testVolumeBrowseSpec()
	succeededSpec.ProjectVolumeID = "vol_succeeded"
	succeededSpec.Namespace = "proj-a"
	succeededRef, err := volumeBrowseReference(succeededSpec.Namespace, succeededSpec.ProjectVolumeID)
	if err != nil {
		t.Fatalf("volumeBrowseReference(succeeded): %v", err)
	}
	succeededLabels := volumeBrowseLabels(succeededSpec, succeededRef.PodName)
	succeededPod := volumeBrowsePod(succeededSpec, succeededRef.PodName, succeededLabels, "")
	succeededPod.UID = types.UID("uid-succeeded")
	succeededPod.Status.Phase = corev1.PodSucceeded
	succeededPolicy := volumeBrowseDenyAllPolicy(succeededSpec.Namespace, succeededRef.NetworkPolicyName, succeededLabels)

	failedSpec := testVolumeBrowseSpec()
	failedSpec.ProjectVolumeID = "vol_failed"
	failedSpec.Namespace = "proj-b"
	failedRef, err := volumeBrowseReference(failedSpec.Namespace, failedSpec.ProjectVolumeID)
	if err != nil {
		t.Fatalf("volumeBrowseReference(failed): %v", err)
	}
	failedLabels := volumeBrowseLabels(failedSpec, failedRef.PodName)
	failedPod := volumeBrowsePod(failedSpec, failedRef.PodName, failedLabels, "")
	failedPod.UID = types.UID("uid-failed")
	failedPod.Status.Phase = corev1.PodFailed
	failedPolicy := volumeBrowseDenyAllPolicy(failedSpec.Namespace, failedRef.NetworkPolicyName, failedLabels)

	runningSpec := testVolumeBrowseSpec()
	runningSpec.ProjectVolumeID = "vol_running"
	runningSpec.Namespace = "proj-a"
	runningRef, err := volumeBrowseReference(runningSpec.Namespace, runningSpec.ProjectVolumeID)
	if err != nil {
		t.Fatalf("volumeBrowseReference(running): %v", err)
	}
	runningLabels := volumeBrowseLabels(runningSpec, runningRef.PodName)
	runningPod := volumeBrowsePod(runningSpec, runningRef.PodName, runningLabels, "")
	runningPod.UID = types.UID("uid-running")
	runningPod.Status.Phase = corev1.PodRunning
	runningPolicy := volumeBrowseDenyAllPolicy(runningSpec.Namespace, runningRef.NetworkPolicyName, runningLabels)

	// Pod with matching labels but non-deterministic name must be ignored.
	mismatchedNamePod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "unrelated-pod",
			Namespace: "proj-a",
			UID:       types.UID("uid-unrelated"),
			Labels: map[string]string{
				ManagedByLabel:       ManagedByValue,
				ScopeLabel:           volumeBrowseScope,
				ProjectVolumeIDLabel: "vol_other",
			},
		},
		Status: corev1.PodStatus{Phase: corev1.PodSucceeded},
	}

	// Aged orphaned NetworkPolicy (Pod already gone) must be cleaned up.
	orphanSpec := testVolumeBrowseSpec()
	orphanSpec.ProjectVolumeID = "vol_orphan_netpol"
	orphanSpec.Namespace = "proj-b"
	orphanRef, err := volumeBrowseReference(orphanSpec.Namespace, orphanSpec.ProjectVolumeID)
	if err != nil {
		t.Fatalf("volumeBrowseReference(orphan): %v", err)
	}
	orphanPolicy := volumeBrowseDenyAllPolicy(orphanSpec.Namespace, orphanRef.NetworkPolicyName, volumeBrowseLabels(orphanSpec, orphanRef.PodName))
	orphanPolicy.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Minute))

	// Fresh NetworkPolicy (within grace window for in-flight EnsureVolumeBrowsePod) must be preserved.
	freshSpec := testVolumeBrowseSpec()
	freshSpec.ProjectVolumeID = "vol_fresh_netpol"
	freshSpec.Namespace = "proj-b"
	freshRef, err := volumeBrowseReference(freshSpec.Namespace, freshSpec.ProjectVolumeID)
	if err != nil {
		t.Fatalf("volumeBrowseReference(fresh): %v", err)
	}
	freshPolicy := volumeBrowseDenyAllPolicy(freshSpec.Namespace, freshRef.NetworkPolicyName, volumeBrowseLabels(freshSpec, freshRef.PodName))
	freshPolicy.CreationTimestamp = metav1.NewTime(time.Now())

	clientset := fake.NewSimpleClientset(
		succeededPod, succeededPolicy,
		failedPod, failedPolicy,
		runningPod, runningPolicy,
		mismatchedNamePod,
		orphanPolicy,
		freshPolicy,
	)
	client := NewClientForInterface(clientset)

	cleaned, err := client.CleanupTerminatedVolumeBrowsePods(context.Background())
	if err != nil {
		t.Fatalf("CleanupTerminatedVolumeBrowsePods() error = %v", err)
	}
	if cleaned != 2 {
		t.Fatalf("cleaned = %d, want 2", cleaned)
	}

	for _, deleted := range []VolumeBrowseReference{succeededRef, failedRef} {
		if _, err := clientset.CoreV1().Pods(deleted.Namespace).Get(context.Background(), deleted.PodName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			t.Fatalf("expected terminated pod %s/%s to be deleted, got err=%v", deleted.Namespace, deleted.PodName, err)
		}
		if _, err := clientset.NetworkingV1().NetworkPolicies(deleted.Namespace).Get(context.Background(), deleted.NetworkPolicyName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
			t.Fatalf("expected orphaned policy %s/%s to be deleted, got err=%v", deleted.Namespace, deleted.NetworkPolicyName, err)
		}
	}
	if _, err := clientset.NetworkingV1().NetworkPolicies(orphanRef.Namespace).Get(context.Background(), orphanRef.NetworkPolicyName, metav1.GetOptions{}); !apierrors.IsNotFound(err) {
		t.Fatalf("expected aged orphaned policy %s/%s to be deleted, got err=%v", orphanRef.Namespace, orphanRef.NetworkPolicyName, err)
	}
	if _, err := clientset.NetworkingV1().NetworkPolicies(freshRef.Namespace).Get(context.Background(), freshRef.NetworkPolicyName, metav1.GetOptions{}); err != nil {
		t.Fatalf("expected fresh policy %s/%s within grace window to remain, got err=%v", freshRef.Namespace, freshRef.NetworkPolicyName, err)
	}

	if _, err := clientset.CoreV1().Pods(runningRef.Namespace).Get(context.Background(), runningRef.PodName, metav1.GetOptions{}); err != nil {
		t.Fatalf("expected running browse pod to remain, got err=%v", err)
	}
	if _, err := clientset.NetworkingV1().NetworkPolicies(runningRef.Namespace).Get(context.Background(), runningRef.NetworkPolicyName, metav1.GetOptions{}); err != nil {
		t.Fatalf("expected running browse policy to remain, got err=%v", err)
	}
	if _, err := clientset.CoreV1().Pods("proj-a").Get(context.Background(), "unrelated-pod", metav1.GetOptions{}); err != nil {
		t.Fatalf("expected mismatched pod to remain, got err=%v", err)
	}
}
