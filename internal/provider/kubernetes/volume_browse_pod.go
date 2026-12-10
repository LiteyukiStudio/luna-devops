package kubernetes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
)

const (
	volumeBrowseScope             = "volume-browse"
	volumeBrowseContainerName     = "browse"
	volumeBrowseVolumeName        = "project-volume"
	volumeBrowseTmpVolumeName     = "tmp"
	volumeBrowseFilesystemPath    = "/volume"
	volumeBrowseTmpPath           = "/tmp"
	volumeBrowseIdleTimeout       = 5 * time.Minute
	volumeBrowseActiveDeadline    = int64(1800)
	volumeBrowseReadyTimeout      = 25 * time.Second
	volumeBrowseReadyPollInterval = 250 * time.Millisecond
	volumeBrowseCleanupTimeout    = 15 * time.Second
	volumeBrowseStdoutMaxBytes    = 2 * 1024 * 1024
	volumeBrowseControlMaxBytes   = 64 * 1024
)

var (
	ErrInvalidVolumeBrowseSpec      = errors.New("volume browse specification is invalid")
	ErrVolumeBrowseConflict         = errors.New("volume browse resources conflict with an existing resource")
	ErrVolumeBrowseNotReady         = errors.New("volume browse pod is not ready")
	ErrVolumeBrowseExclusiveMount   = errors.New("volume is exclusively mounted by an active pod")
	ErrVolumeBrowseBlockUnsupported = errors.New("block mode volumes cannot be browsed")

	volumeBrowseMetricsOnce sync.Once
	volumeBrowseOpsTotal    metric.Int64Counter
)

// VolumeBrowseProvider manages short-lived read-only helper Pods for browsing,
// previewing, and downloading files from Filesystem project volumes.
type VolumeBrowseProvider interface {
	EnsureVolumeBrowsePod(context.Context, VolumeBrowseSpec) (VolumeBrowseReference, error)
	BrowseVolumeDirectory(context.Context, VolumeBrowseTarget, string, int) (volumebrowse.BrowseResult, error)
	PreviewVolumeFile(context.Context, VolumeBrowseTarget, string, int64) (volumebrowse.PreviewResult, error)
	OpenVolumeFileDownload(context.Context, VolumeBrowseTarget, string, int64) (*VolumeBrowseDownloadStream, error)
	CleanupVolumeBrowsePod(context.Context, string, string) error
	CleanupTerminatedVolumeBrowsePods(context.Context) (int, error)
}

type VolumeBrowseSpec struct {
	ProjectID       string
	ProjectVolumeID string
	Namespace       string
	ClaimName       string
	AccessMode      string
	VolumeMode      string
	Image           string
	ImagePullPolicy corev1.PullPolicy
}

type VolumeBrowseReference struct {
	PodName           string
	Namespace         string
	ContainerName     string
	NetworkPolicyName string
}

type VolumeBrowseTarget struct {
	Namespace       string
	ProjectID       string
	ProjectVolumeID string
}

type volumeBrowseDownloadOutcome struct {
	err    error
	result volumebrowse.DownloadResult
}

type VolumeBrowseDownloadStream struct {
	Reader io.ReadCloser
	err    error
	cancel context.CancelFunc
	done   <-chan volumeBrowseDownloadOutcome
	result volumebrowse.DownloadResult
	once   sync.Once
}

func (stream *VolumeBrowseDownloadStream) Wait() (volumebrowse.DownloadResult, error) {
	if stream == nil || stream.done == nil {
		return volumebrowse.DownloadResult{}, ErrVolumeBrowseNotReady
	}
	stream.once.Do(func() {
		outcome := <-stream.done
		stream.result, stream.err = outcome.result, outcome.err
	})
	return stream.result, stream.err
}

func (stream *VolumeBrowseDownloadStream) Close() error {
	if stream == nil {
		return nil
	}
	if stream.cancel != nil {
		stream.cancel()
	}
	if stream.Reader != nil {
		return stream.Reader.Close()
	}
	return nil
}

func (c *Client) EnsureVolumeBrowsePod(ctx context.Context, spec VolumeBrowseSpec) (reference VolumeBrowseReference, err error) {
	ctx, end := telemetry.StartOperation(ctx, "volume", "browse_pod.ensure")
	defer func() {
		recordVolumeBrowseMetric(ctx, "ensure_pod", err)
		end(err)
	}()
	if c == nil || c.client == nil {
		return VolumeBrowseReference{}, fmt.Errorf("%w: Kubernetes client is unavailable", ErrInvalidVolumeBrowseSpec)
	}
	validated, err := validateVolumeBrowseSpec(ctx, spec)
	if err != nil {
		return VolumeBrowseReference{}, err
	}
	spec = validated
	reference, err = volumeBrowseReference(spec.Namespace, spec.ProjectVolumeID)
	if err != nil {
		return VolumeBrowseReference{}, err
	}

	pinnedNode, err := c.resolveVolumeBrowseScheduling(ctx, spec, reference.PodName)
	if err != nil {
		return VolumeBrowseReference{}, err
	}

	labels := volumeBrowseLabels(spec, reference.PodName)
	policy := volumeBrowseDenyAllPolicy(spec.Namespace, reference.NetworkPolicyName, labels)

	pods := c.client.CoreV1().Pods(reference.Namespace)
	existing, getErr := pods.Get(ctx, reference.PodName, metav1.GetOptions{})
	if getErr == nil {
		if !volumeBrowsePodOwnedBy(existing, spec.ProjectID, spec.ProjectVolumeID, reference.PodName, spec.ClaimName) {
			return VolumeBrowseReference{}, ErrVolumeBrowseConflict
		}
		if existing.DeletionTimestamp == nil &&
			existing.Status.Phase != corev1.PodSucceeded &&
			existing.Status.Phase != corev1.PodFailed &&
			volumeBrowsePodMatchesDesired(existing, spec.Image, pinnedNode) {
			if err := c.ensureVolumeBrowsePolicyOwnedBy(ctx, reference, policy, existing); err != nil {
				return VolumeBrowseReference{}, err
			}
			if isVolumeBrowsePodReady(existing) {
				return reference, nil
			}
			if err := c.waitForVolumeBrowsePodReady(ctx, reference, spec.ProjectID, spec.ProjectVolumeID, spec.ClaimName); err != nil {
				return VolumeBrowseReference{}, err
			}
			return reference, nil
		}
		// Existing Pod is terminated, deleting, outdated image, or pinned to a stale node: recycle by UID.
		if err := c.recycleVolumeBrowsePod(ctx, reference, spec.ProjectVolumeID, existing.UID); err != nil {
			return VolumeBrowseReference{}, err
		}
	} else if !apierrors.IsNotFound(getErr) {
		return VolumeBrowseReference{}, getErr
	}

	pod := volumeBrowsePod(spec, reference.PodName, labels, pinnedNode)
	if err := ValidatePodIsolation(pod.Spec); err != nil {
		return VolumeBrowseReference{}, err
	}
	policyCreated, err := c.ensureVolumeBrowsePolicy(ctx, policy)
	if err != nil {
		return VolumeBrowseReference{}, err
	}

	created, err := pods.Create(ctx, pod, metav1.CreateOptions{})
	if err != nil {
		if apierrors.IsAlreadyExists(err) {
			existing, getErr = pods.Get(ctx, reference.PodName, metav1.GetOptions{})
			if getErr != nil {
				return VolumeBrowseReference{}, getErr
			}
			if !volumeBrowsePodOwnedBy(existing, spec.ProjectID, spec.ProjectVolumeID, reference.PodName, spec.ClaimName) {
				return VolumeBrowseReference{}, ErrVolumeBrowseConflict
			}
			if existing.DeletionTimestamp != nil ||
				existing.Status.Phase == corev1.PodSucceeded ||
				existing.Status.Phase == corev1.PodFailed {
				return VolumeBrowseReference{}, ErrVolumeBrowseNotReady
			}
			if err := c.ensureVolumeBrowsePolicyOwnedBy(ctx, reference, policy, existing); err != nil {
				return VolumeBrowseReference{}, err
			}
			if err := c.waitForVolumeBrowsePodReady(ctx, reference, spec.ProjectID, spec.ProjectVolumeID, spec.ClaimName); err != nil {
				return VolumeBrowseReference{}, err
			}
			return reference, nil
		}
		if policyCreated {
			rollbackCtx, cancelRollback := context.WithTimeout(context.WithoutCancel(ctx), volumeBrowseCleanupTimeout)
			_ = c.deleteVolumeBrowsePolicyIfOrphaned(rollbackCtx, reference, spec.ProjectVolumeID)
			cancelRollback()
		}
		return VolumeBrowseReference{}, err
	}
	if err := c.ensureVolumeBrowsePolicyOwnedBy(ctx, reference, policy, created); err != nil {
		rollbackCtx, cancelRollback := context.WithTimeout(context.WithoutCancel(ctx), volumeBrowseCleanupTimeout)
		gracePeriod := int64(0)
		delOpts := metav1.DeleteOptions{GracePeriodSeconds: &gracePeriod}
		if created.UID != "" {
			uid := created.UID
			delOpts.Preconditions = &metav1.Preconditions{UID: &uid}
		}
		_ = pods.Delete(rollbackCtx, created.Name, delOpts)
		_ = c.deleteVolumeBrowsePolicyIfOrphaned(rollbackCtx, reference, spec.ProjectVolumeID)
		cancelRollback()
		return VolumeBrowseReference{}, err
	}
	if err := c.waitForVolumeBrowsePodReady(ctx, reference, spec.ProjectID, spec.ProjectVolumeID, spec.ClaimName); err != nil {
		return VolumeBrowseReference{}, err
	}
	return reference, nil
}

func (c *Client) BrowseVolumeDirectory(ctx context.Context, target VolumeBrowseTarget, rawPath string, limit int) (result volumebrowse.BrowseResult, err error) {
	ctx, end := telemetry.StartOperationWithKind(ctx, "volume", "browse.list", trace.SpanKindClient)
	defer func() {
		recordVolumeBrowseMetric(ctx, "list", err)
		end(err)
	}()
	displayPath, _, err := volumebrowse.NormalizePath(rawPath)
	if err != nil {
		return volumebrowse.BrowseResult{}, err
	}
	if limit <= 0 {
		limit = volumebrowse.DefaultBrowseLimit
	}
	if limit > volumebrowse.MaxBrowseLimit {
		limit = volumebrowse.MaxBrowseLimit
	}
	stdout := &limitedBuffer{limit: volumeBrowseStdoutMaxBytes}
	stderr := &limitedBuffer{limit: volumeBrowseControlMaxBytes}
	cmd := volumeBrowseExecCommand(ctx, "browse", "--path="+displayPath, "--limit="+strconv.Itoa(limit))
	execErr := c.execVolumeBrowse(ctx, target, cmd, stdout, stderr)
	record, parseErr := parseVolumeBrowseControl(stdout.Bytes())
	if parseErr == nil {
		if record.ErrorCode != "" {
			return volumebrowse.BrowseResult{}, &volumebrowse.Error{Code: record.ErrorCode, Message: record.ErrorCode}
		}
		if record.Browse != nil && execErr == nil {
			return *record.Browse, nil
		}
	}
	if execErr != nil {
		return volumebrowse.BrowseResult{}, execErr
	}
	return volumebrowse.BrowseResult{}, parseErr
}

func (c *Client) PreviewVolumeFile(ctx context.Context, target VolumeBrowseTarget, rawPath string, maxBytes int64) (result volumebrowse.PreviewResult, err error) {
	ctx, end := telemetry.StartOperationWithKind(ctx, "volume", "browse.preview", trace.SpanKindClient)
	defer func() {
		recordVolumeBrowseMetric(ctx, "preview", err)
		end(err)
	}()
	displayPath, _, err := volumebrowse.NormalizePath(rawPath)
	if err != nil {
		return volumebrowse.PreviewResult{}, err
	}
	if maxBytes <= 0 {
		maxBytes = volumebrowse.DefaultPreviewMaxBytes
	}
	if maxBytes > volumebrowse.MaxPreviewBytes {
		maxBytes = volumebrowse.MaxPreviewBytes
	}
	stdout := &limitedBuffer{limit: volumeBrowseStdoutMaxBytes}
	stderr := &limitedBuffer{limit: volumeBrowseControlMaxBytes}
	cmd := volumeBrowseExecCommand(ctx, "preview", "--path="+displayPath, "--max-bytes="+strconv.FormatInt(maxBytes, 10))
	execErr := c.execVolumeBrowse(ctx, target, cmd, stdout, stderr)
	record, parseErr := parseVolumeBrowseControl(stdout.Bytes())
	if parseErr == nil {
		if record.ErrorCode != "" {
			return volumebrowse.PreviewResult{}, &volumebrowse.Error{Code: record.ErrorCode, Message: record.ErrorCode}
		}
		if record.Preview != nil && execErr == nil {
			return *record.Preview, nil
		}
	}
	if execErr != nil {
		return volumebrowse.PreviewResult{}, execErr
	}
	return volumebrowse.PreviewResult{}, parseErr
}

func (c *Client) OpenVolumeFileDownload(ctx context.Context, target VolumeBrowseTarget, rawPath string, maxBytes int64) (*VolumeBrowseDownloadStream, error) {
	operationCtx, end := telemetry.StartOperationWithKind(ctx, "volume", "browse.download", trace.SpanKindClient)
	displayPath, _, err := volumebrowse.NormalizePath(rawPath)
	if err != nil {
		recordVolumeBrowseMetric(operationCtx, "download", err)
		end(err)
		return nil, err
	}
	if maxBytes <= 0 {
		maxBytes = volumebrowse.DefaultDownloadMaxBytes
	}
	if c == nil || c.restConfig == nil {
		err := fmt.Errorf("%w: Kubernetes REST config is unavailable", ErrInvalidVolumeBrowseSpec)
		recordVolumeBrowseMetric(operationCtx, "download", err)
		end(err)
		return nil, err
	}
	if _, err := c.readyVolumeBrowsePod(operationCtx, target); err != nil {
		recordVolumeBrowseMetric(operationCtx, "download", err)
		end(err)
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(operationCtx)
	reader, writer := io.Pipe()
	done := make(chan volumeBrowseDownloadOutcome, 1)
	stream := &VolumeBrowseDownloadStream{Reader: reader, cancel: cancel, done: done}
	cmd := volumeBrowseExecCommand(operationCtx, "download", "--path="+displayPath, "--max-bytes="+strconv.FormatInt(maxBytes, 10))
	go func() {
		stderr := &limitedBuffer{limit: volumeBrowseControlMaxBytes}
		execErr := c.execVolumeBrowse(streamCtx, target, cmd, writer, stderr)
		record, parseErr := parseVolumeBrowseControl(stderr.Bytes())
		var finalErr error
		var dlResult volumebrowse.DownloadResult
		switch {
		case parseErr == nil && record.ErrorCode != "":
			finalErr = &volumebrowse.Error{Code: record.ErrorCode, Message: record.ErrorCode}
		case parseErr == nil && record.Download != nil && execErr == nil:
			dlResult = *record.Download
		case execErr != nil:
			finalErr = execErr
		default:
			finalErr = parseErr
		}
		_ = writer.CloseWithError(finalErr)
		done <- volumeBrowseDownloadOutcome{result: dlResult, err: finalErr}
		close(done)
		recordVolumeBrowseMetric(operationCtx, "download", finalErr)
		end(finalErr)
	}()
	return stream, nil
}

func (c *Client) CleanupVolumeBrowsePod(ctx context.Context, namespace, projectVolumeID string) (err error) {
	ctx, end := telemetry.StartOperation(ctx, "volume", "browse_pod.cleanup")
	defer func() {
		recordVolumeBrowseMetric(ctx, "cleanup", err)
		end(err)
	}()
	if c == nil || c.client == nil {
		return fmt.Errorf("%w: Kubernetes client is unavailable", ErrInvalidVolumeBrowseSpec)
	}
	reference, err := volumeBrowseReference(namespace, projectVolumeID)
	if err != nil {
		return err
	}
	cleanupCtx, cancel := context.WithTimeout(ctx, volumeBrowseCleanupTimeout)
	defer cancel()
	pods := c.client.CoreV1().Pods(reference.Namespace)
	existing, getErr := pods.Get(cleanupCtx, reference.PodName, metav1.GetOptions{})
	if getErr != nil && !apierrors.IsNotFound(getErr) {
		return getErr
	}
	if getErr == nil {
		if existing.Labels[ManagedByLabel] != ManagedByValue ||
			existing.Labels[ScopeLabel] != volumeBrowseScope ||
			existing.Labels[ProjectVolumeIDLabel] != strings.TrimSpace(projectVolumeID) {
			return ErrVolumeBrowseConflict
		}
		gracePeriod := int64(0)
		delErr := pods.Delete(cleanupCtx, reference.PodName, metav1.DeleteOptions{GracePeriodSeconds: &gracePeriod})
		if delErr != nil && !apierrors.IsNotFound(delErr) {
			return delErr
		}
		ticker := time.NewTicker(volumeTransferCleanupPollInterval)
		defer ticker.Stop()
		for {
			_, pollErr := pods.Get(cleanupCtx, reference.PodName, metav1.GetOptions{})
			if apierrors.IsNotFound(pollErr) {
				break
			}
			if pollErr != nil {
				return pollErr
			}
			select {
			case <-cleanupCtx.Done():
				return cleanupCtx.Err()
			case <-ticker.C:
			}
		}
	}
	return c.deleteVolumeBrowsePolicyIfOrphaned(cleanupCtx, reference, strings.TrimSpace(projectVolumeID))
}

// CleanupTerminatedVolumeBrowsePods sweeps idle-exited (Succeeded) or failed (Failed)
// volume browse helper Pods and their orphaned NetworkPolicies across all namespaces.
func (c *Client) CleanupTerminatedVolumeBrowsePods(ctx context.Context) (cleaned int, err error) {
	ctx, end := telemetry.StartOperation(ctx, "volume", "browse_pod.cleanup_terminated")
	defer func() {
		recordVolumeBrowseMetric(ctx, "cleanup_terminated", err)
		end(err)
	}()
	if c == nil || c.client == nil {
		return 0, fmt.Errorf("%w: Kubernetes client is unavailable", ErrInvalidVolumeBrowseSpec)
	}
	selector := fmt.Sprintf("%s=%s,%s=%s", ManagedByLabel, ManagedByValue, ScopeLabel, volumeBrowseScope)
	list, listErr := c.client.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
		LabelSelector: selector,
	})
	if listErr != nil {
		return 0, listErr
	}
	var errs []error
	for i := range list.Items {
		if ctxErr := ctx.Err(); ctxErr != nil {
			errs = append(errs, ctxErr)
			break
		}
		pod := &list.Items[i]
		if pod.DeletionTimestamp != nil {
			continue
		}
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			continue
		}
		if pod.Labels[ManagedByLabel] != ManagedByValue || pod.Labels[ScopeLabel] != volumeBrowseScope {
			continue
		}
		projectVolumeID := strings.TrimSpace(pod.Labels[ProjectVolumeIDLabel])
		if projectVolumeID == "" {
			continue
		}
		reference, refErr := volumeBrowseReference(pod.Namespace, projectVolumeID)
		if refErr != nil || pod.Name != reference.PodName {
			continue
		}
		if recycleErr := c.recycleVolumeBrowsePod(ctx, reference, projectVolumeID, pod.UID); recycleErr != nil {
			errs = append(errs, recycleErr)
			continue
		}
		cleaned++
	}
	if ctxErr := ctx.Err(); ctxErr == nil {
		policyList, policyListErr := c.client.NetworkingV1().NetworkPolicies(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
			LabelSelector: selector,
		})
		if policyListErr != nil {
			errs = append(errs, policyListErr)
		} else {
			for i := range policyList.Items {
				if loopCtxErr := ctx.Err(); loopCtxErr != nil {
					errs = append(errs, loopCtxErr)
					break
				}
				policy := &policyList.Items[i]
				if policy.DeletionTimestamp != nil {
					continue
				}
				if policy.Labels[ManagedByLabel] != ManagedByValue || policy.Labels[ScopeLabel] != volumeBrowseScope {
					continue
				}
				projectVolumeID := strings.TrimSpace(policy.Labels[ProjectVolumeIDLabel])
				if projectVolumeID == "" {
					continue
				}
				reference, refErr := volumeBrowseReference(policy.Namespace, projectVolumeID)
				if refErr != nil || policy.Name != reference.NetworkPolicyName {
					continue
				}
				if !policy.CreationTimestamp.IsZero() && time.Since(policy.CreationTimestamp.Time) < volumeBrowseCleanupTimeout {
					continue
				}
				cleanupCtx, cancel := context.WithTimeout(ctx, volumeBrowseCleanupTimeout)
				delErr := c.deleteVolumeBrowsePolicyIfOrphaned(cleanupCtx, reference, projectVolumeID)
				cancel()
				if delErr != nil {
					errs = append(errs, delErr)
				}
			}
		}
	}
	return cleaned, errors.Join(errs...)
}

// recycleVolumeBrowsePod deletes a specific stale/terminal browse Pod instance by UID
// so concurrent API replicas recycling the same idle Pod cannot kill a freshly created
// replacement Pod or stall waiting for NotFound after another replica recreates it.
func (c *Client) recycleVolumeBrowsePod(ctx context.Context, reference VolumeBrowseReference, projectVolumeID string, expectedUID types.UID) error {
	if expectedUID == "" {
		return c.CleanupVolumeBrowsePod(ctx, reference.Namespace, projectVolumeID)
	}
	cleanupCtx, cancel := context.WithTimeout(ctx, volumeBrowseCleanupTimeout)
	defer cancel()
	pods := c.client.CoreV1().Pods(reference.Namespace)
	gracePeriod := int64(0)
	uid := expectedUID
	delErr := pods.Delete(cleanupCtx, reference.PodName, metav1.DeleteOptions{
		GracePeriodSeconds: &gracePeriod,
		Preconditions:      &metav1.Preconditions{UID: &uid},
	})
	if delErr != nil {
		if apierrors.IsNotFound(delErr) || apierrors.IsConflict(delErr) {
			return nil
		}
		return delErr
	}
	ticker := time.NewTicker(volumeTransferCleanupPollInterval)
	defer ticker.Stop()
	for {
		polled, pollErr := pods.Get(cleanupCtx, reference.PodName, metav1.GetOptions{})
		if apierrors.IsNotFound(pollErr) {
			break
		}
		if pollErr != nil {
			return pollErr
		}
		if polled.UID != expectedUID {
			return nil
		}
		select {
		case <-cleanupCtx.Done():
			return cleanupCtx.Err()
		case <-ticker.C:
		}
	}
	return c.deleteVolumeBrowsePolicyIfOrphaned(cleanupCtx, reference, strings.TrimSpace(projectVolumeID))
}

func (c *Client) cleanupVolumeBrowsePodIfClaimMatches(ctx context.Context, namespace, projectVolumeID, claimName string) error {
	if c == nil || c.client == nil || strings.TrimSpace(projectVolumeID) == "" || strings.TrimSpace(claimName) == "" {
		return nil
	}
	reference, err := volumeBrowseReference(namespace, projectVolumeID)
	if err != nil {
		return nil
	}
	existing, getErr := c.client.CoreV1().Pods(reference.Namespace).Get(ctx, reference.PodName, metav1.GetOptions{})
	if apierrors.IsNotFound(getErr) {
		return nil
	}
	if getErr != nil {
		return getErr
	}
	if existing.Labels[ManagedByLabel] != ManagedByValue ||
		existing.Labels[ScopeLabel] != volumeBrowseScope ||
		existing.Labels[ProjectVolumeIDLabel] != strings.TrimSpace(projectVolumeID) ||
		!podReferencesClaim(existing, claimName) {
		return nil
	}
	return c.CleanupVolumeBrowsePod(ctx, namespace, projectVolumeID)
}

func (c *Client) execVolumeBrowse(ctx context.Context, target VolumeBrowseTarget, command []string, stdout, stderr io.Writer) error {
	if c == nil || c.restConfig == nil {
		return fmt.Errorf("%w: Kubernetes REST config is unavailable", ErrInvalidVolumeBrowseSpec)
	}
	pod, err := c.readyVolumeBrowsePod(ctx, target)
	if err != nil {
		return err
	}
	req := c.client.CoreV1().RESTClient().Post().Resource("pods").Name(pod.Name).Namespace(pod.Namespace).
		SubResource("exec").VersionedParams(&corev1.PodExecOptions{
		Container: volumeBrowseContainerName,
		Command:   command,
		Stdin:     false,
		Stdout:    stdout != nil,
		Stderr:    stderr != nil,
		TTY:       false,
	}, scheme.ParameterCodec)
	executor, err := remotecommand.NewSPDYExecutor(c.restConfig, "POST", req.URL())
	if err != nil {
		return err
	}
	return executor.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: stdout,
		Stderr: stderr,
		Tty:    false,
	})
}

func (c *Client) readyVolumeBrowsePod(ctx context.Context, target VolumeBrowseTarget) (*corev1.Pod, error) {
	target.Namespace = strings.TrimSpace(target.Namespace)
	target.ProjectID = strings.TrimSpace(target.ProjectID)
	target.ProjectVolumeID = strings.TrimSpace(target.ProjectVolumeID)
	reference, err := volumeBrowseReference(target.Namespace, target.ProjectVolumeID)
	if err != nil {
		return nil, err
	}
	if target.ProjectID == "" || len(validation.IsValidLabelValue(target.ProjectID)) > 0 {
		return nil, ErrInvalidVolumeBrowseSpec
	}
	pod, err := c.client.CoreV1().Pods(reference.Namespace).Get(ctx, reference.PodName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, ErrVolumeBrowseNotReady
		}
		return nil, err
	}
	if pod.Labels[ManagedByLabel] != ManagedByValue ||
		pod.Labels[ScopeLabel] != volumeBrowseScope ||
		pod.Labels[ApplicationNameKey] != reference.PodName ||
		pod.Labels[ProjectIDLabel] != target.ProjectID ||
		pod.Labels[ProjectVolumeIDLabel] != target.ProjectVolumeID ||
		!isVolumeBrowsePodReady(pod) {
		return nil, ErrVolumeBrowseNotReady
	}
	return pod, nil
}

func (c *Client) resolveVolumeBrowseScheduling(ctx context.Context, spec VolumeBrowseSpec, ownPodName string) (string, error) {
	if spec.AccessMode != "ReadWriteOnce" && spec.AccessMode != "ReadWriteOncePod" {
		return "", nil
	}
	listOptions := metav1.ListOptions{Limit: projectVolumeListLimit}
	for {
		podList, err := c.client.CoreV1().Pods(spec.Namespace).List(ctx, listOptions)
		if err != nil {
			return "", err
		}
		for index := range podList.Items {
			pod := &podList.Items[index]
			if pod.Name == ownPodName || pod.DeletionTimestamp != nil {
				continue
			}
			if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
				continue
			}
			if !podReferencesClaim(pod, spec.ClaimName) {
				continue
			}
			if spec.AccessMode == "ReadWriteOncePod" {
				return "", ErrVolumeBrowseExclusiveMount
			}
			if node := strings.TrimSpace(pod.Spec.NodeName); node != "" {
				return node, nil
			}
		}
		if podList.Continue == "" {
			break
		}
		listOptions.Continue = podList.Continue
	}
	return "", nil
}

func (c *Client) waitForVolumeBrowsePodReady(ctx context.Context, reference VolumeBrowseReference, projectID, volumeID, claimName string) error {
	waitCtx, cancel := context.WithTimeout(ctx, volumeBrowseReadyTimeout)
	defer cancel()
	ticker := time.NewTicker(volumeBrowseReadyPollInterval)
	defer ticker.Stop()
	for {
		pod, err := c.client.CoreV1().Pods(reference.Namespace).Get(waitCtx, reference.PodName, metav1.GetOptions{})
		if err != nil {
			if apierrors.IsNotFound(err) {
				return ErrVolumeBrowseNotReady
			}
			return err
		}
		if !volumeBrowsePodOwnedBy(pod, projectID, volumeID, reference.PodName, claimName) {
			return ErrVolumeBrowseConflict
		}
		if isVolumeBrowsePodReady(pod) {
			return nil
		}
		if pod.Status.Phase == corev1.PodFailed || pod.Status.Phase == corev1.PodSucceeded {
			return ErrVolumeBrowseNotReady
		}
		select {
		case <-waitCtx.Done():
			return ErrVolumeBrowseNotReady
		case <-ticker.C:
		}
	}
}

func validateVolumeBrowseSpec(ctx context.Context, spec VolumeBrowseSpec) (VolumeBrowseSpec, error) {
	if err := ctx.Err(); err != nil {
		return VolumeBrowseSpec{}, err
	}
	spec.ProjectID = strings.TrimSpace(spec.ProjectID)
	spec.ProjectVolumeID = strings.TrimSpace(spec.ProjectVolumeID)
	spec.Namespace = strings.TrimSpace(spec.Namespace)
	spec.ClaimName = strings.TrimSpace(spec.ClaimName)
	spec.AccessMode = strings.TrimSpace(spec.AccessMode)
	spec.VolumeMode = strings.TrimSpace(spec.VolumeMode)
	spec.Image = strings.TrimSpace(spec.Image)
	if spec.VolumeMode == "Block" {
		return VolumeBrowseSpec{}, ErrVolumeBrowseBlockUnsupported
	}
	if spec.VolumeMode == "" {
		spec.VolumeMode = "Filesystem"
	}
	if spec.VolumeMode != "Filesystem" {
		return VolumeBrowseSpec{}, fmt.Errorf("%w: unsupported volume mode", ErrInvalidVolumeBrowseSpec)
	}
	for name, value := range map[string]string{
		"project id":        spec.ProjectID,
		"project volume id": spec.ProjectVolumeID,
		"namespace":         spec.Namespace,
		"claim name":        spec.ClaimName,
		"image":             spec.Image,
	} {
		if value == "" {
			return VolumeBrowseSpec{}, fmt.Errorf("%w: %s is required", ErrInvalidVolumeBrowseSpec, name)
		}
	}
	for _, value := range []string{spec.ProjectID, spec.ProjectVolumeID} {
		if len(validation.IsValidLabelValue(value)) > 0 {
			return VolumeBrowseSpec{}, fmt.Errorf("%w: identity is invalid", ErrInvalidVolumeBrowseSpec)
		}
	}
	if len(validation.IsDNS1123Label(spec.Namespace)) > 0 || len(validation.IsDNS1123Subdomain(spec.ClaimName)) > 0 {
		return VolumeBrowseSpec{}, fmt.Errorf("%w: namespace or claim is invalid", ErrInvalidVolumeBrowseSpec)
	}
	if spec.ImagePullPolicy == "" {
		spec.ImagePullPolicy = corev1.PullIfNotPresent
	}
	return spec, nil
}

func volumeBrowseReference(namespace, projectVolumeID string) (VolumeBrowseReference, error) {
	namespace = strings.TrimSpace(namespace)
	projectVolumeID = strings.TrimSpace(projectVolumeID)
	if len(validation.IsDNS1123Label(namespace)) > 0 || len(validation.IsValidLabelValue(projectVolumeID)) > 0 || projectVolumeID == "" {
		return VolumeBrowseReference{}, ErrInvalidVolumeBrowseSpec
	}
	digest := sha256.Sum256([]byte(projectVolumeID))
	suffix := hex.EncodeToString(digest[:8])
	name := "luna-vbr-" + suffix
	return VolumeBrowseReference{
		PodName:           name,
		Namespace:         namespace,
		ContainerName:     volumeBrowseContainerName,
		NetworkPolicyName: "luna-vbr-net-" + suffix,
	}, nil
}

func volumeBrowseLabels(spec VolumeBrowseSpec, podName string) map[string]string {
	return map[string]string{
		ManagedByLabel:       ManagedByValue,
		ScopeLabel:           volumeBrowseScope,
		ApplicationNameKey:   podName,
		ProjectIDLabel:       spec.ProjectID,
		ProjectVolumeIDLabel: spec.ProjectVolumeID,
	}
}

func volumeBrowsePod(spec VolumeBrowseSpec, name string, labels map[string]string, pinnedNode string) *corev1.Pod {
	terminationGrace := int64(5)
	activeDeadline := volumeBrowseActiveDeadline
	readOnlyRootFilesystem := true
	allowPrivilegeEscalation := false
	runAsNonRoot := true
	nonRootUser := int64(65532)
	fsGroup := int64(65532)
	fsGroupPolicy := corev1.FSGroupChangeOnRootMismatch
	tmpLimit := resource.MustParse("1Mi")

	podSpec := corev1.PodSpec{
		AutomountServiceAccountToken:  boolPtr(false),
		RestartPolicy:                 corev1.RestartPolicyNever,
		ActiveDeadlineSeconds:         &activeDeadline,
		TerminationGracePeriodSeconds: &terminationGrace,
		SecurityContext: &corev1.PodSecurityContext{
			SeccompProfile:      &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
			FSGroup:             &fsGroup,
			FSGroupChangePolicy: &fsGroupPolicy,
		},
		Containers: []corev1.Container{
			{
				Name:            volumeBrowseContainerName,
				Image:           spec.Image,
				ImagePullPolicy: spec.ImagePullPolicy,
				Command: []string{
					volumeTransferBinaryPath,
					"browse-serve",
					"--idle-timeout=" + volumeBrowseIdleTimeout.String(),
					"--heartbeat-path=" + volumebrowse.DefaultHeartbeatPath,
				},
				Resources: corev1.ResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("50m"),
						corev1.ResourceMemory: resource.MustParse("64Mi"),
					},
					Limits: corev1.ResourceList{
						corev1.ResourceCPU:    resource.MustParse("250m"),
						corev1.ResourceMemory: resource.MustParse("256Mi"),
					},
				},
				SecurityContext: &corev1.SecurityContext{
					AllowPrivilegeEscalation: &allowPrivilegeEscalation,
					ReadOnlyRootFilesystem:   &readOnlyRootFilesystem,
					RunAsNonRoot:             &runAsNonRoot,
					RunAsUser:                &nonRootUser,
					Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
					SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
				},
				VolumeMounts: []corev1.VolumeMount{
					{Name: volumeBrowseVolumeName, MountPath: volumeBrowseFilesystemPath, ReadOnly: true},
					{Name: volumeBrowseTmpVolumeName, MountPath: volumeBrowseTmpPath, ReadOnly: false},
				},
			},
		},
		Volumes: []corev1.Volume{
			{
				Name: volumeBrowseVolumeName,
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: spec.ClaimName,
						ReadOnly:  true,
					},
				},
			},
			{
				Name: volumeBrowseTmpVolumeName,
				VolumeSource: corev1.VolumeSource{
					EmptyDir: &corev1.EmptyDirVolumeSource{
						SizeLimit: &tmpLimit,
					},
				},
			},
		},
	}

	if pinnedNode != "" {
		podSpec.Affinity = &corev1.Affinity{
			NodeAffinity: &corev1.NodeAffinity{
				RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
					NodeSelectorTerms: []corev1.NodeSelectorTerm{
						{
							MatchExpressions: []corev1.NodeSelectorRequirement{
								{
									Key:      "kubernetes.io/hostname",
									Operator: corev1.NodeSelectorOpIn,
									Values:   []string{pinnedNode},
								},
							},
						},
					},
				},
			},
		}
	}

	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: spec.Namespace,
			Labels:    cloneStringMap(labels),
		},
		Spec: podSpec,
	}
}

func volumeBrowseDenyAllPolicy(namespace, name string, labels map[string]string) *networkingv1.NetworkPolicy {
	return &networkingv1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
			Labels:    cloneStringMap(labels),
		},
		Spec: networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{
				MatchLabels: map[string]string{
					ScopeLabel:           volumeBrowseScope,
					ProjectVolumeIDLabel: labels[ProjectVolumeIDLabel],
				},
			},
			PolicyTypes: []networkingv1.PolicyType{
				networkingv1.PolicyTypeIngress,
				networkingv1.PolicyTypeEgress,
			},
			Ingress: []networkingv1.NetworkPolicyIngressRule{},
			Egress:  []networkingv1.NetworkPolicyEgressRule{},
		},
	}
}

func volumeBrowsePodOwnedBy(pod *corev1.Pod, projectID, volumeID, podName, claimName string) bool {
	if pod == nil {
		return false
	}
	if pod.Labels[ManagedByLabel] != ManagedByValue ||
		pod.Labels[ScopeLabel] != volumeBrowseScope ||
		pod.Labels[ApplicationNameKey] != podName ||
		pod.Labels[ProjectIDLabel] != projectID ||
		pod.Labels[ProjectVolumeIDLabel] != volumeID {
		return false
	}
	return podReferencesClaim(pod, claimName)
}

func isVolumeBrowsePodReady(pod *corev1.Pod) bool {
	if pod == nil || pod.DeletionTimestamp != nil || pod.Status.Phase != corev1.PodRunning {
		return false
	}
	for _, status := range pod.Status.ContainerStatuses {
		if status.Name == volumeBrowseContainerName && status.State.Terminated != nil {
			return false
		}
	}
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

func podReferencesClaim(pod *corev1.Pod, claimName string) bool {
	for _, vol := range pod.Spec.Volumes {
		if vol.PersistentVolumeClaim != nil && vol.PersistentVolumeClaim.ClaimName == claimName {
			return true
		}
	}
	return false
}

func volumeBrowsePodMatchesDesired(pod *corev1.Pod, expectedImage, pinnedNode string) bool {
	if pod == nil || len(pod.Spec.Containers) != 1 || pod.Spec.Containers[0].Image != expectedImage {
		return false
	}
	if pod.Spec.NodeName != "" {
		return pinnedNode == "" || pod.Spec.NodeName == pinnedNode
	}
	return podPinnedHostname(pod) == pinnedNode
}

func podPinnedHostname(pod *corev1.Pod) string {
	if pod == nil || pod.Spec.Affinity == nil || pod.Spec.Affinity.NodeAffinity == nil ||
		pod.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		return ""
	}
	terms := pod.Spec.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	for _, term := range terms {
		for _, expr := range term.MatchExpressions {
			if expr.Key == "kubernetes.io/hostname" && expr.Operator == corev1.NodeSelectorOpIn && len(expr.Values) == 1 {
				return expr.Values[0]
			}
		}
	}
	return ""
}

func (c *Client) ensureVolumeBrowsePolicy(ctx context.Context, expected *networkingv1.NetworkPolicy) (bool, error) {
	policies := c.client.NetworkingV1().NetworkPolicies(expected.Namespace)
	waitCtx, cancel := context.WithTimeout(ctx, volumeBrowseCleanupTimeout)
	defer cancel()
	ticker := time.NewTicker(volumeTransferCleanupPollInterval)
	defer ticker.Stop()

	for {
		_, err := policies.Create(waitCtx, expected, metav1.CreateOptions{})
		if err == nil {
			return true, nil
		}
		if !apierrors.IsAlreadyExists(err) {
			return false, err
		}
		existing, getErr := policies.Get(waitCtx, expected.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(getErr) {
			continue
		}
		if getErr != nil {
			return false, getErr
		}
		if existing.DeletionTimestamp != nil {
			select {
			case <-waitCtx.Done():
				return false, waitCtx.Err()
			case <-ticker.C:
				continue
			}
		}
		if !volumeTransferResourceMatches(existing.Labels, expected.Labels) || !apiequality.Semantic.DeepEqual(existing.Spec, expected.Spec) {
			return false, ErrVolumeBrowseConflict
		}
		return false, nil
	}
}

func (c *Client) ensureVolumeBrowsePolicyOwnedBy(ctx context.Context, reference VolumeBrowseReference, expected *networkingv1.NetworkPolicy, pod *corev1.Pod) error {
	policies := c.client.NetworkingV1().NetworkPolicies(reference.Namespace)
	pods := c.client.CoreV1().Pods(reference.Namespace)
	controller, block := true, true
	ownerRef := metav1.OwnerReference{
		APIVersion:         "v1",
		Kind:               "Pod",
		Name:               pod.Name,
		UID:                pod.UID,
		Controller:         &controller,
		BlockOwnerDeletion: &block,
	}

	for attempt := 0; attempt < 3; attempt++ {
		// Re-verify the target Pod is still live with the exact same UID before mutating
		// OwnerReferences so a delayed replica can never downgrade ownership onto a dead Pod UID.
		currentPod, podErr := pods.Get(ctx, pod.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(podErr) {
			return ErrVolumeBrowseNotReady
		}
		if podErr != nil {
			return podErr
		}
		if currentPod.UID != pod.UID ||
			currentPod.DeletionTimestamp != nil ||
			currentPod.Status.Phase == corev1.PodSucceeded ||
			currentPod.Status.Phase == corev1.PodFailed {
			return ErrVolumeBrowseNotReady
		}

		policy, err := policies.Get(ctx, reference.NetworkPolicyName, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			recreate := expected.DeepCopy()
			recreate.OwnerReferences = []metav1.OwnerReference{ownerRef}
			if _, createErr := policies.Create(ctx, recreate, metav1.CreateOptions{}); createErr == nil {
				return nil
			} else if apierrors.IsAlreadyExists(createErr) {
				continue
			} else {
				return createErr
			}
		}
		if err != nil {
			return err
		}
		if !volumeTransferResourceMatches(policy.Labels, expected.Labels) || !apiequality.Semantic.DeepEqual(policy.Spec, expected.Spec) {
			return ErrVolumeBrowseConflict
		}
		if policy.DeletionTimestamp != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(volumeTransferCleanupPollInterval):
				continue
			}
		}
		if len(policy.OwnerReferences) == 1 &&
			policy.OwnerReferences[0].UID == ownerRef.UID &&
			policy.OwnerReferences[0].Name == ownerRef.Name &&
			policy.OwnerReferences[0].Controller != nil && *policy.OwnerReferences[0].Controller {
			return nil
		}
		updated := policy.DeepCopy()
		updated.OwnerReferences = []metav1.OwnerReference{ownerRef}
		if _, updateErr := policies.Update(ctx, updated, metav1.UpdateOptions{}); updateErr != nil {
			if apierrors.IsConflict(updateErr) || apierrors.IsNotFound(updateErr) {
				continue
			}
			return updateErr
		}
		return nil
	}
	return ErrVolumeBrowseConflict
}

func (c *Client) deleteVolumeBrowsePolicyIfOrphaned(ctx context.Context, reference VolumeBrowseReference, projectVolumeID string) error {
	// Fetch policy first to capture its UID and ResourceVersion before checking Pod liveness;
	// precondition-guarded Delete prevents deleting a policy concurrently updated or recreated
	// for a newly spawned browse Pod on another API replica.
	policies := c.client.NetworkingV1().NetworkPolicies(reference.Namespace)
	policy, err := policies.Get(ctx, reference.NetworkPolicyName, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if policy.Labels[ManagedByLabel] != ManagedByValue ||
		policy.Labels[ScopeLabel] != volumeBrowseScope ||
		policy.Labels[ProjectVolumeIDLabel] != projectVolumeID {
		return ErrVolumeBrowseConflict
	}

	if existingPod, podErr := c.client.CoreV1().Pods(reference.Namespace).Get(ctx, reference.PodName, metav1.GetOptions{}); podErr == nil {
		if existingPod.DeletionTimestamp == nil &&
			existingPod.Status.Phase != corev1.PodSucceeded &&
			existingPod.Status.Phase != corev1.PodFailed {
			return nil
		}
	} else if !apierrors.IsNotFound(podErr) {
		return podErr
	}

	delOpts := metav1.DeleteOptions{}
	if policy.UID != "" || policy.ResourceVersion != "" {
		preconditions := &metav1.Preconditions{}
		if policy.UID != "" {
			uid := policy.UID
			preconditions.UID = &uid
		}
		if policy.ResourceVersion != "" {
			rv := policy.ResourceVersion
			preconditions.ResourceVersion = &rv
		}
		delOpts.Preconditions = preconditions
	}
	err = policies.Delete(ctx, reference.NetworkPolicyName, delOpts)
	if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
		return nil
	}
	return err
}

func volumeBrowseExecCommand(ctx context.Context, subcommand string, flags ...string) []string {
	command := []string{volumeTransferBinaryPath, subcommand}
	command = append(command, flags...)
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	if value := strings.TrimSpace(carrier.Get("traceparent")); value != "" {
		command = append(command, "--traceparent="+value)
	}
	if value := strings.TrimSpace(carrier.Get("tracestate")); value != "" {
		command = append(command, "--tracestate="+value)
	}
	return command
}

func parseVolumeBrowseControl(content []byte) (volumebrowse.ControlRecord, error) {
	if len(content) == 0 {
		return volumebrowse.ControlRecord{}, &volumebrowse.Error{Code: volumebrowse.CodeFailed, Message: "volume browse response is missing"}
	}
	lines := bytes.Split(content, []byte{'\n'})
	for index := len(lines) - 1; index >= 0; index-- {
		line := bytes.TrimSpace(lines[index])
		if !bytes.HasPrefix(line, []byte(volumebrowse.ControlRecordPrefix)) {
			continue
		}
		var record volumebrowse.ControlRecord
		if err := json.Unmarshal(bytes.TrimPrefix(line, []byte(volumebrowse.ControlRecordPrefix)), &record); err != nil {
			return volumebrowse.ControlRecord{}, &volumebrowse.Error{Code: volumebrowse.CodeFailed, Message: "volume browse response is invalid"}
		}
		if record.ErrorCode != "" && !volumebrowse.IsValidErrorCode(record.ErrorCode) {
			record.ErrorCode = volumebrowse.CodeFailed
		}
		return record, nil
	}
	return volumebrowse.ControlRecord{}, &volumebrowse.Error{Code: volumebrowse.CodeFailed, Message: "volume browse response is missing"}
}

func recordVolumeBrowseMetric(ctx context.Context, operation string, err error) {
	volumeBrowseMetricsOnce.Do(func() {
		meter := otel.Meter("github.com/LiteyukiStudio/devops/internal/provider/kubernetes")
		volumeBrowseOpsTotal, _ = meter.Int64Counter("luna_devops_volume_browse_operations_total",
			metric.WithDescription("Completed project volume read-only browse operations."))
	})
	if volumeBrowseOpsTotal != nil {
		volumeBrowseOpsTotal.Add(ctx, 1, metric.WithAttributes(
			attribute.String("operation", operation),
			attribute.String("outcome", telemetry.ErrorOutcome(err)),
		))
	}
}
