package volumeapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/api/projectapi"
	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"github.com/LiteyukiStudio/devops/internal/volumetransferapi"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Host interface {
	apihost.ProjectAuth
	DBWithContext(ctx context.Context) *gorm.DB
	CurrentUser(ctx *gin.Context) (model.User, bool)
	ApplyScopedResourceVisibilityForProject(query *gorm.DB, resourceType string, user model.User, projectID string, ctx context.Context) *gorm.DB
	ProjectMemberActionAllowed(ctx *gin.Context, projectID, userID string, action authz.Action) (bool, bool)
	ProjectRoleActionAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) (bool, error)
	ProjectAuthorizer(ctx context.Context) authz.ProjectAuthorizer
	RuntimeClusterForProjectUse(ctx *gin.Context, user model.User, projectID, clusterID string) (model.RuntimeCluster, bool)
	EnsureBillingAllowsDeployChange(ctx *gin.Context, projectID string) bool
	EnsureBillingAllowsManagedVolumeChange(ctx *gin.Context, projectID string) bool
	AuditWithContext(userID, action, resource string, success bool, message string, ctx context.Context)
	CurrentAccessTokenFromContext(ctx *gin.Context) (model.AccessToken, bool)
	AccessTokenAllows(scopeText, required string) bool
	RequestUsesBearerToken(ctx *gin.Context) bool
	RequireContinuousAuthorizationBinding(ctx *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool)
	CurrentInteractiveAuthorizationBinding(ctx *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool)
	MonitorContinuousAuthorization(ctx context.Context, binding projectapi.ContinuousAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool, revoke func()) (<-chan struct{}, bool)
	ProjectContinuousAuthorizationAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) bool
	ResourceCanMutateDuringDelete(status string) bool
}

type Dependencies struct {
	Volumes          *volume.Service
	Clusters         ProjectVolumeClusterService
	Content          VolumeTransferContentService
	Browse           VolumeBrowseService
	BrowseTickets    volumetransferapi.TicketStore
	TransferMaxBytes int64
	TransferEnabled  bool
}

type Handler struct {
	host                   Host
	volumes                *volume.Service
	volumeClusters         ProjectVolumeClusterService
	volumeContent          VolumeTransferContentService
	volumeBrowse           VolumeBrowseService
	volumeBrowseTickets    volumetransferapi.TicketStore
	volumeTransferMaxBytes int64
	volumeTransferEnabled  bool
}

// Handlers keeps the migrated receiver declarations compact while Handler is
// the domain entry point used by the root API bridge.
type Handlers = Handler

func New(host Host, dependencies Dependencies) *Handler {
	return &Handler{
		host:                   host,
		volumes:                dependencies.Volumes,
		volumeClusters:         dependencies.Clusters,
		volumeContent:          dependencies.Content,
		volumeBrowse:           dependencies.Browse,
		volumeBrowseTickets:    dependencies.BrowseTickets,
		volumeTransferMaxBytes: dependencies.TransferMaxBytes,
		volumeTransferEnabled:  dependencies.TransferEnabled,
	}
}

func (h *Handler) monitorContinuousAuthorization(ctx context.Context, binding projectapi.ContinuousAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool, revoke func()) (<-chan struct{}, bool) {
	return h.host.MonitorContinuousAuthorization(ctx, binding, authorizationAllowed, revoke)
}

type paginationParams = transportapi.PaginationParams

func paginateSlice[T any](items []T, pagination paginationParams) []T {
	return transportapi.PaginateSlice(items, pagination)
}
func paginatedResponse[T any](items []T, total int64, pagination paginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

func runtimeProjectNamespace(project model.Project) string {
	return strings.TrimSpace(project.KubernetesNamespace)
}

func replaceRequestContext(ctx *gin.Context, requestCtx context.Context) func() {
	return projectapi.ReplaceRequestContext(ctx, requestCtx)
}

func writeContinuousAuthorizationRevoked(ctx *gin.Context) {
	projectapi.WriteContinuousAuthorizationRevoked(ctx)
}

func writeProjectAuthorizationError(ctx *gin.Context, err error) {
	projectapi.WriteProjectAuthorizationError(ctx, err)
}

var (
	bindJSON                    = transportapi.BindJSON
	writeErrorCode              = transportapi.WriteErrorCode
	writeErrorKey               = transportapi.WriteErrorKey
	requestLanguage             = transportapi.RequestLanguage
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	paginationFromQuery         = transportapi.PaginationFromQuery
	parsePositiveInt            = transportapi.ParsePositiveInt
)
