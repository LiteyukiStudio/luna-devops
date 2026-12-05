package applicationapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"strings"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/resourceidentifier"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type DeploymentTargetEmptyDirInput struct {
	Medium    string `json:"medium"`
	SizeLimit string `json:"sizeLimit"`
}

type DeploymentTargetDataVolumeInput struct {
	EmptyDir        *DeploymentTargetEmptyDirInput `json:"emptyDir,omitempty"`
	LogicalName     string                         `json:"logicalName"`
	SourceType      string                         `json:"sourceType"`
	ProjectVolumeID string                         `json:"projectVolumeId,omitempty"`
	MountPath       string                         `json:"mountPath,omitempty"`
	DevicePath      string                         `json:"devicePath,omitempty"`
	ReadOnly        bool                           `json:"readOnly,omitempty"`
}

type DeploymentVolumeAuditRecord struct {
	Action   string
	Resource string
	Message  string
}

type DeploymentVolumeMountChanges struct {
	Bound        []model.DeploymentVolumeMount
	Unbound      []model.DeploymentVolumeMount
	HookBindings []model.DeploymentTargetHookBinding
	Attempted    []DeploymentVolumeAuditRecord
}

type deploymentTargetEmptyDirInput = DeploymentTargetEmptyDirInput
type deploymentTargetDataVolumeInput = DeploymentTargetDataVolumeInput
type deploymentVolumeAuditRecord = DeploymentVolumeAuditRecord
type deploymentVolumeMountChanges = DeploymentVolumeMountChanges

const (
	applicationIdentifierMinLength = resourceidentifier.ApplicationMinLength
	applicationIdentifierMaxLength = resourceidentifier.ApplicationMaxLength
	stageIdentifierMinLength       = resourceidentifier.StageMinLength
	stageIdentifierMaxLength       = resourceidentifier.StageMaxLength
	defaultBuildCPURequest         = model.DefaultBuildCPURequest
	defaultBuildMemoryRequest      = model.DefaultBuildMemoryRequest
	defaultBuildTimeoutSeconds     = 1800
)

type Host interface {
	apihost.Core
	apihost.ProjectAuth
	EnqueueNetworkPolicyProjectReconcile(ctx context.Context, projectID string) bool
	RequirePlatformAdmin(ctx *gin.Context) bool
	EnsureProjectCanMutate(ctx *gin.Context, project model.Project) bool
	EnsureBillingAllowsDeployChange(ctx *gin.Context, projectID string) bool
	SecretStore() secret.Store
	PublicBaseURL() string
	NotificationEnqueuer() notification.DeliveryEnqueuer
	SyncDeploymentTargetVolumeMounts(ctx context.Context, tx *gorm.DB, target model.DeploymentTarget, inputs []DeploymentTargetDataVolumeInput) (DeploymentVolumeMountChanges, error)
	NextReleaseRevisionFor(tx *gorm.DB, projectID, applicationID, deploymentTargetID string) (int, error)
	AuditDeploymentVolumeMountFailure(ctx context.Context, userID string, changes DeploymentVolumeMountChanges, err error)
	AuditDeploymentVolumeMountChanges(ctx context.Context, userID string, target model.DeploymentTarget, changes DeploymentVolumeMountChanges)
	WriteVolumeError(ctx *gin.Context, err error)
	EnqueueDeployRun(ctx context.Context, release model.Release) bool
	DeploymentTargetVolumeMountsByTarget(ctx context.Context, targets []model.DeploymentTarget) (map[string][]model.DeploymentVolumeMount, error)
	DeploymentTargetResponseFromModel(target model.DeploymentTarget, mounts []model.DeploymentVolumeMount) any
	NormalizePublicStage(value string) (string, bool)
	WriteDeploymentStageInvalid(ctx *gin.Context, path, detail string)
	NormalizeBuildResourceQuantity(ctx *gin.Context, value, fallbackValue, label string) (string, bool)
	RuntimeClusterForProjectUse(ctx *gin.Context, user model.User, projectID, clusterID string) (model.RuntimeCluster, bool)
	RuntimeProjectNamespace(project model.Project) string
	NormalizeDataVolumes(ctx *gin.Context, inputs []DeploymentTargetDataVolumeInput) ([]DeploymentTargetDataVolumeInput, bool)
	NormalizeRuntimeConfigFilesInput(ctx *gin.Context, value string) (string, bool)
	NormalizeRuntimeConfigFilePathInput(ctx *gin.Context, value string) (string, bool)
	IsBuildEnvKey(value string) bool
	ObserveDeploymentTargets(ctx context.Context, project model.Project, targets []model.DeploymentTarget)
	GatewayRouteAccessURLs(ctx context.Context, routes map[string]model.GatewayRoute, targetsByID map[string]model.DeploymentTarget) (map[string]string, error)
	RuntimeClusterForDeploymentTarget(ctx *gin.Context, target model.DeploymentTarget) (model.RuntimeCluster, bool)
	DeploymentTargetNamespace(project model.Project, target model.DeploymentTarget) string
	KubernetesClientForDeploymentTargetObservation(project model.Project, target model.DeploymentTarget, ctx context.Context) (*kubeprovider.Client, string, string)
	DeploymentTargetResourceName(target model.DeploymentTarget) string
	EnqueueApplicationDelete(ctx context.Context, app model.Application, actorID string, deleteData bool) bool
}

type Handler struct {
	host    Host
	secrets secret.Store
}

type Handlers = Handler

func New(host Host) *Handler {
	return &Handler{host: host, secrets: host.SecretStore()}
}

type paginationParams = transportapi.PaginationParams

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func optionalStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	paginationFromQueryWithSort = transportapi.PaginationFromQueryWithSort
	paginationFromQuery         = transportapi.PaginationFromQuery
	orderByClause               = transportapi.OrderByClause
	applySearch                 = transportapi.ApplySearch
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	errorEnvelope               = transportapi.ErrorEnvelope
	isDevelopmentRequest        = transportapi.IsDevelopmentRequest
	fallbackInt                 = transportapi.FallbackInt
)
