package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/runtimeapi"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/hibiken/asynq"
)

func TestEnqueueDeployRunPassesStablePayload(t *testing.T) {
	fake := &fakeBuildTaskEnqueuer{}
	h := &Handlers{taskClient: fake}
	h.domains = newDomainHandlers(h)
	release := model.Release{ID: "rel_1", ProjectID: "prj_1", CreatedBy: "usr_1"}

	if !h.enqueueDeployRun(context.Background(), release) {
		t.Fatal("expected enqueueDeployRun to succeed")
	}

	want := tasks.DeployRunPayload{
		ReleaseID: "rel_1",
		ProjectID: "prj_1",
		ActorID:   "usr_1",
	}
	if fake.deployPayload != want {
		t.Fatalf("payload = %#v", fake.deployPayload)
	}
}

func TestEnqueueGatewayApplyPassesStablePayload(t *testing.T) {
	fake := &fakeBuildTaskEnqueuer{}
	h := &Handlers{taskClient: fake}
	h.domains = newDomainHandlers(h)
	updatedAt := time.Date(2026, time.August, 28, 7, 8, 9, 123456000, time.FixedZone("test", 8*60*60))
	route := model.GatewayRoute{ID: "gwr_1", ProjectID: "prj_1", CreatedBy: "usr_owner", UpdatedAt: updatedAt}

	if !h.domains.gateway.EnqueueGatewayApply(context.Background(), route, "usr_operator") {
		t.Fatal("expected gateway handler to enqueue the apply task")
	}

	want := tasks.GatewayApplyPayload{
		GatewayRouteID:          "gwr_1",
		ProjectID:               "prj_1",
		ActorID:                 "usr_operator",
		RouteUpdatedAtUnixMicro: updatedAt.UTC().UnixMicro(),
	}
	if fake.gatewayPayload != want {
		t.Fatalf("payload = %#v", fake.gatewayPayload)
	}
}

func TestEnqueueResourceCleanupPassesActor(t *testing.T) {
	fake := &fakeBuildTaskEnqueuer{}
	h := &Handlers{taskClient: fake}
	h.domains = newDomainHandlers(h)

	if !h.enqueueResourceCleanup(context.Background(), "deployment_target", "dplt_1", "prj_1", "usr_operator") {
		t.Fatal("expected enqueueResourceCleanup to succeed")
	}

	want := tasks.ResourceCleanupPayload{
		ResourceType: "deployment_target",
		ResourceID:   "dplt_1",
		ProjectID:    "prj_1",
		ActorID:      "usr_operator",
	}
	if fake.resourceCleanupPayload != want {
		t.Fatalf("payload = %#v", fake.resourceCleanupPayload)
	}
}

func TestEnqueueApplicationDeleteTreatsExistingTaskAsQueued(t *testing.T) {
	fake := &fakeBuildTaskEnqueuer{applicationDeleteError: asynq.ErrDuplicateTask}
	h := &Handlers{taskClient: fake}

	app := model.Application{ID: "app_1", ProjectID: "prj_1"}
	if !((applicationHost{domainHost{handlers: h}}).EnqueueApplicationDelete(context.Background(), app, "usr_operator", false)) {
		t.Fatal("existing application deletion task must be treated as queued")
	}
	if fake.applicationDeletePayload.ApplicationID != app.ID || fake.applicationDeletePayload.ProjectID != app.ProjectID {
		t.Fatalf("application deletion payload = %#v", fake.applicationDeletePayload)
	}
}

func TestRollbackReleaseFromTargetUsesPreviousSuccessfulRelease(t *testing.T) {
	source := model.Release{
		ID:            "rel_current",
		ProjectID:     "prj_1",
		ApplicationID: "app_1",
		ImageRef:      "registry.example.com/acme/api:v3",
		Revision:      3,
	}
	target := model.Release{
		ID:       "rel_previous",
		ImageRef: "registry.example.com/acme/api:v2",
		Revision: 2,
	}

	release := rollbackReleaseFromTarget(source, target, "usr_1", 4)
	if release.ImageRef != target.ImageRef || release.RollbackFromID != target.ID {
		t.Fatalf("release = %#v", release)
	}
	if release.Type != "rollback" || release.Status != "pending" || release.Revision != 4 {
		t.Fatalf("rollback metadata = %#v", release)
	}
}

func TestReleaseFromInputKeepsWorkflowStatusServerOwned(t *testing.T) {
	release := releaseFromInput("prj_1", "usr_1", releaseInput{
		ApplicationID: "app_1", DeploymentTargetID: "target_1", ImageRef: "example.test/app:v1", Revision: 2,
	}, "")
	if release.Status != "pending" || release.Revision != 2 {
		t.Fatalf("release workflow fields = %#v", release)
	}
}

func TestDeploymentTargetMatchesBuildRunUsesTargetPatterns(t *testing.T) {
	run := model.BuildRun{SourceBranch: "main", SourceTag: "v1.2.3"}
	if !deploymentTargetMatchesBuildRun(model.DeploymentTarget{BranchPattern: "main", TagPattern: "v*"}, run) {
		t.Fatal("expected target patterns to match build run")
	}
	if deploymentTargetMatchesBuildRun(model.DeploymentTarget{BranchPattern: "release-*"}, run) {
		t.Fatal("expected unmatched target branch pattern to skip auto deploy")
	}
}

func TestFlattenKubeconfigRejectsLocalCertificateFiles(t *testing.T) {
	input := `
apiVersion: v1
kind: Config
clusters:
- name: local
  cluster:
    server: https://127.0.0.1:6443
    certificate-authority: /etc/kubernetes/ca.crt
users:
- name: local
  user:
    client-certificate: /etc/kubernetes/client.crt
    client-key: /etc/kubernetes/client.key
contexts:
- name: local
  context:
    cluster: local
    user: local
current-context: local
`

	if _, err := runtimeapi.FlattenKubeconfig(input); err == nil || !strings.Contains(err.Error(), "kubeconfig 不安全") {
		t.Fatalf("runtimeapi.FlattenKubeconfig error = %v, want unsafe kubeconfig error", err)
	}
}

func TestFlattenKubeconfigRejectsExecCredentialPlugin(t *testing.T) {
	input := `
apiVersion: v1
kind: Config
clusters:
- name: local
  cluster:
    server: https://127.0.0.1:6443
users:
- name: local
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1
      command: sh
contexts:
- name: local
  context:
    cluster: local
    user: local
current-context: local
`

	if _, err := runtimeapi.FlattenKubeconfig(input); err == nil || !strings.Contains(err.Error(), "kubeconfig 不安全") {
		t.Fatalf("runtimeapi.FlattenKubeconfig error = %v, want unsafe kubeconfig error", err)
	}
}

func TestFlattenKubeconfigAcceptsInlineTokenAndHTTPSServer(t *testing.T) {
	input := `
apiVersion: v1
kind: Config
clusters:
- name: local
  cluster:
    server: https://kubernetes.example.com:6443
users:
- name: local
  user:
    token: inline-token
contexts:
- name: local
  context:
    cluster: local
    user: local
current-context: local
`

	output, err := runtimeapi.FlattenKubeconfig(input)
	if err != nil {
		t.Fatalf("runtimeapi.FlattenKubeconfig returned error: %v", err)
	}
	if !strings.Contains(output, "https://kubernetes.example.com:6443") || !strings.Contains(output, "inline-token") {
		t.Fatalf("runtimeapi.FlattenKubeconfig output = %s", output)
	}
}

type fakeBuildTaskEnqueuer struct {
	buildPayload               tasks.BuildRunPayload
	deployPayload              tasks.DeployRunPayload
	gatewayPayload             tasks.GatewayApplyPayload
	notificationPayload        tasks.NotificationDeliverPayload
	applicationDeletePayload   tasks.ApplicationDeletePayload
	applicationDeleteError     error
	resourceCleanupPayload     tasks.ResourceCleanupPayload
	networkPolicyPayloads      []tasks.NetworkPolicyReconcilePayload
	networkPolicyProbePayloads []tasks.NetworkPolicyProbePayload
}

func (f *fakeBuildTaskEnqueuer) EnqueueBuildRun(_ context.Context, payload tasks.BuildRunPayload) (*asynq.TaskInfo, error) {
	f.buildPayload = payload
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueDeployRun(_ context.Context, payload tasks.DeployRunPayload) (*asynq.TaskInfo, error) {
	f.deployPayload = payload
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueGatewayApply(_ context.Context, payload tasks.GatewayApplyPayload) (*asynq.TaskInfo, error) {
	f.gatewayPayload = payload
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueNotificationDeliver(_ context.Context, payload tasks.NotificationDeliverPayload) (*asynq.TaskInfo, error) {
	f.notificationPayload = payload
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueApplicationDelete(_ context.Context, payload tasks.ApplicationDeletePayload) (*asynq.TaskInfo, error) {
	f.applicationDeletePayload = payload
	return &asynq.TaskInfo{}, f.applicationDeleteError
}

func (f *fakeBuildTaskEnqueuer) EnqueueResourceCleanup(_ context.Context, payload tasks.ResourceCleanupPayload) (*asynq.TaskInfo, error) {
	f.resourceCleanupPayload = payload
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueNetworkPolicyReconcile(_ context.Context, payload tasks.NetworkPolicyReconcilePayload) (*asynq.TaskInfo, error) {
	f.networkPolicyPayloads = append(f.networkPolicyPayloads, payload)
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueNetworkPolicyProbe(_ context.Context, payload tasks.NetworkPolicyProbePayload) (*asynq.TaskInfo, error) {
	f.networkPolicyProbePayloads = append(f.networkPolicyProbePayloads, payload)
	return &asynq.TaskInfo{}, nil
}

func (f *fakeBuildTaskEnqueuer) EnqueueScheduledJobRun(_ context.Context, _ tasks.ScheduledJobRunPayload) (*asynq.TaskInfo, error) {
	return &asynq.TaskInfo{}, nil
}
