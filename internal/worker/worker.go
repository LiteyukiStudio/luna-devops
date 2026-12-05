package worker

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/LiteyukiStudio/devops/internal/aiagent"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	"github.com/LiteyukiStudio/devops/internal/observability"
	dnsprovider "github.com/LiteyukiStudio/devops/internal/provider/dns"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/redisconfig"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"github.com/hibiken/asynq"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"gorm.io/gorm"
)

type Runner struct {
	dnsResolver                    dnsprovider.Resolver
	volumeService                  volumeWorkerService
	volumeTaskEnqueuer             volumeTaskEnqueuer
	networkPolicyProbeEnqueuer     networkPolicyProbeEnqueuer
	networkPolicyReconcileEnqueuer networkPolicyReconcileEnqueuer
	notificationDeliveryEnqueuer   notification.DeliveryEnqueuer
	aiAgent                        aiagent.Client
	aiDeliveryDiagnosisEnqueuer    aiDeliveryDiagnosisEnqueuer
	db                             *gorm.DB
	taskClient                     *tasks.Client
	runAutomaticRetention          func(context.Context, time.Time) error
	namespaceFactory               func(kubeconfig string) (kubeprovider.NamespaceManager, error)
	kubernetesManagerFactory       func(target model.DeploymentTarget) (kubeprovider.NamespaceManager, error)
	runtimeObserverFactory         func(ctx context.Context, target model.DeploymentTarget) (runtimeWorkloadObserver, error)
	projectVolumeProviderFactory   func(context.Context, string) (kubeprovider.ProjectVolumeProvider, error)
	volumeTransferProviderFactory  func(context.Context, string) (kubeprovider.VolumeTransferProvider, error)
	workerMetrics                  *observability.WorkerMetrics
	personalEmailSender            func(context.Context, string, notification.RenderedMessage) (notification.SendResult, error)
	personalEmailCooldown          func(context.Context, *gorm.DB) (time.Duration, error)
	enqueueEmailDigest             func(context.Context, tasks.NotificationEmailDigestPayload) (*asynq.TaskInfo, error)
	internalAutoHealHTTPClient     *http.Client
	runtimeDiagnosisAsyncWG        *sync.WaitGroup
	certManagerClusterIssuer       string
	publicBaseURL                  string
	buildExecutorImage             string
	volumeTransferJobImage         string
	internalAPIBaseURL             string
	aiServiceToken                 string
	aiCallbackServiceToken         string
	aiActorSigningKey              string
	secrets                        secret.Store
	deployRolloutTimeoutSeconds    int64
	buildJobTimeoutSeconds         int64
	buildJobTTLSeconds             int64
	volumeTransferMaxBytes         int64
	runtimeDiagnosisInlineTimeout  time.Duration
	buildCacheEnabled              bool
	aiAgentAvailable               bool
}

const (
	hookPhasePreDeployment  = "preDeployment"
	hookPhasePostDeployment = "postDeployment"
)

type Options struct {
	WorkerMetrics               *observability.WorkerMetrics
	CertManagerClusterIssuer    string
	PublicBaseURL               string
	BuildExecutorImage          string
	VolumeTransferJobImage      string
	InternalAPIBaseURL          string
	SecretCodec                 secret.Codec
	AIAgent                     aiagent.Config
	DeployRolloutTimeoutSeconds int64
	BuildJobTimeoutSeconds      int64
	BuildJobTTLSeconds          int64
	VolumeTransferMaxBytes      int64
	BuildCacheEnabled           bool
}

func Run(redisAddr string, db *gorm.DB, options Options) error {
	return RunWithRedis(redisconfig.Options{Addr: redisAddr}, db, options)
}

func RunWithRedis(redisOptions redisconfig.Options, db *gorm.DB, options Options) error {
	if db == nil {
		return errors.New("worker database is required")
	}
	runner := newRunner(db, options)
	scheduler, err := startSchedulerWithRedis(redisOptions)
	if err != nil {
		return err
	}
	defer scheduler.Shutdown()

	server := asynq.NewServer(
		redisOptions.Asynq(),
		asynq.Config{
			Concurrency: 4,
			Logger:      asynqTelemetryLogger{},
			LogLevel:    asynq.WarnLevel,
			Queues: map[string]int{
				tasks.QueueDeploy: 3,
				tasks.QueueBuild:  2,
				tasks.QueueLight:  1,
			},
		},
	)

	mux := asynq.NewServeMux()
	mux.Use(taskTelemetryMiddleware)
	if options.WorkerMetrics != nil {
		mux.Use(options.WorkerMetrics.Middleware)
	}
	registerTaskHandlers(mux, runner)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner.taskClient = tasks.NewClientWithRedis(redisOptions)
	runner.notificationDeliveryEnqueuer = runner.taskClient
	runner.volumeTaskEnqueuer = runner.taskClient
	runner.networkPolicyProbeEnqueuer = runner.taskClient
	runner.networkPolicyReconcileEnqueuer = runner.taskClient
	runner.aiDeliveryDiagnosisEnqueuer = runner.taskClient
	defer runner.taskClient.Close()
	defer runner.WaitRuntimeDiagnosisAsync()
	go runner.syncBuildJobStatus(ctx)

	return server.Run(mux)
}

func registerTaskHandlers(mux *asynq.ServeMux, runner *Runner) {
	mux.HandleFunc(tasks.TypeBuildRun, runner.withTaskContext((*Runner).handleBuildRun))
	mux.HandleFunc(tasks.TypeDeployRun, runner.withTaskContext((*Runner).handleDeployRun))
	mux.HandleFunc(tasks.TypeGatewayApply, runner.withTaskContext((*Runner).handleGatewayApply))
	mux.HandleFunc(tasks.TypeApplicationDelete, runner.withTaskContext((*Runner).handleApplicationDelete))
	mux.HandleFunc(tasks.TypeResourceCleanup, runner.withTaskContext((*Runner).handleResourceCleanup))
	mux.HandleFunc(tasks.TypeNotificationDeliver, runner.withTaskContext((*Runner).handleNotificationDeliver))
	mux.HandleFunc(tasks.TypeAnnouncementDeliver, runner.withTaskContext((*Runner).handleAnnouncementDeliver))
	mux.HandleFunc(tasks.TypeNotificationEmailDigest, runner.withTaskContext((*Runner).handleNotificationEmailDigest))
	mux.HandleFunc(tasks.TypeNotificationReconcile, runner.withTaskContext((*Runner).handleNotificationReconcile))
	mux.HandleFunc(tasks.TypeGitAccountRefresh, runner.withTaskContext((*Runner).handleGitAccountRefresh))
	mux.HandleFunc(tasks.TypeSyncStatus, runner.withTaskContext((*Runner).handleSyncStatus))
	mux.HandleFunc(tasks.TypeBillingAI, runner.withTaskContext((*Runner).handleBillingAI))
	mux.HandleFunc(tasks.TypeBillingRuntime, runner.withTaskContext((*Runner).handleBillingRuntime))
	mux.HandleFunc(tasks.TypeRetentionRun, runner.withTaskContext((*Runner).handleRetentionRun))
	mux.HandleFunc(tasks.TypeVolumeProvision, runner.withTaskContext((*Runner).handleVolumeProvision))
	mux.HandleFunc(tasks.TypeVolumeImport, runner.withTaskContext((*Runner).handleVolumeImport))
	mux.HandleFunc(tasks.TypeVolumeExport, runner.withTaskContext((*Runner).handleVolumeExport))
	mux.HandleFunc(tasks.TypeVolumeDelete, runner.withTaskContext((*Runner).handleVolumeDelete))
	mux.HandleFunc(tasks.TypeVolumeReconcile, runner.withTaskContext((*Runner).handleVolumeReconcile))
	mux.HandleFunc(tasks.TypeVolumeTransferCleanup, runner.withTaskContext((*Runner).handleVolumeTransferCleanup))
	mux.HandleFunc(tasks.TypeNetworkPolicyReconcile, runner.withTaskContext((*Runner).handleNetworkPolicyReconcile))
	mux.HandleFunc(tasks.TypeNetworkPolicyProbe, runner.withTaskContext((*Runner).handleNetworkPolicyProbe))
	mux.HandleFunc(tasks.TypeAIDeliveryDiagnosis, runner.withTaskContext((*Runner).handleAIDeliveryDiagnosis))
	mux.HandleFunc(tasks.TypeScheduledJobScan, runner.withTaskContext((*Runner).handleScheduledJobScan))
	mux.HandleFunc(tasks.TypeScheduledJobRun, runner.withTaskContext((*Runner).handleScheduledJobRun))
}

func (r *Runner) withTaskContext(handler func(*Runner, context.Context, *asynq.Task) error) func(context.Context, *asynq.Task) error {
	return func(ctx context.Context, task *asynq.Task) error {
		return handler(r.scoped(ctx), ctx, task)
	}
}

func (r *Runner) scoped(ctx context.Context) *Runner {
	copy := *r
	copy.db = r.db.WithContext(ctx)
	copy.secrets = r.secrets.WithDB(copy.db)
	return &copy
}

func newRunner(db *gorm.DB, options Options) *Runner {
	var aiClient aiagent.Client
	if options.AIAgent.Available &&
		strings.TrimSpace(options.AIAgent.BaseURL) != "" &&
		strings.TrimSpace(options.AIAgent.ServiceToken) != "" &&
		strings.TrimSpace(options.AIAgent.ActorSigningKey) != "" {
		if c, err := aiagent.NewHTTPClientWithTimeout(
			options.AIAgent.BaseURL,
			options.AIAgent.ServiceToken,
			options.AIAgent.ActorSigningKey,
			options.AIAgent.Timeout,
		); err == nil {
			aiClient = c
		}
	}
	return &Runner{
		db:                          db,
		secrets:                     secret.NewStore(db, nil, options.SecretCodec),
		deployRolloutTimeoutSeconds: options.DeployRolloutTimeoutSeconds,
		certManagerClusterIssuer:    options.CertManagerClusterIssuer,
		publicBaseURL:               strings.TrimRight(strings.TrimSpace(options.PublicBaseURL), "/"),
		buildExecutorImage:          options.BuildExecutorImage,
		buildCacheEnabled:           options.BuildCacheEnabled,
		buildJobTimeoutSeconds:      options.BuildJobTimeoutSeconds,
		buildJobTTLSeconds:          options.BuildJobTTLSeconds,
		dnsResolver:                 dnsprovider.NewNetResolver(),
		workerMetrics:               options.WorkerMetrics,
		runAutomaticRetention:       newAutomaticRetentionRunner(db),
		volumeService:               volume.NewGormService(db),
		volumeTransferJobImage:      strings.TrimSpace(options.VolumeTransferJobImage),
		volumeTransferMaxBytes:      options.VolumeTransferMaxBytes,
		aiAgent:                     aiClient,
		aiAgentAvailable:            options.AIAgent.Available && aiClient != nil,
		internalAPIBaseURL:          strings.TrimRight(strings.TrimSpace(options.InternalAPIBaseURL), "/"),
		aiServiceToken:              strings.TrimSpace(options.AIAgent.ServiceToken),
		aiCallbackServiceToken:      strings.TrimSpace(options.AIAgent.CallbackServiceToken),
		aiActorSigningKey:           strings.TrimSpace(options.AIAgent.ActorSigningKey),
		internalAutoHealHTTPClient: &http.Client{
			Timeout:   runtimeAutoHealRequestTimeout,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		runtimeDiagnosisAsyncWG: &sync.WaitGroup{},
		namespaceFactory: func(kubeconfig string) (kubeprovider.NamespaceManager, error) {
			return kubeprovider.NewClientFromKubeconfig(kubeconfig)
		},
	}
}
