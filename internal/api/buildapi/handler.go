package buildapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"sort"

	"github.com/LiteyukiStudio/devops/internal/api/projectapi"
	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/gin-gonic/gin"
)

const scopedResourceBuildVariableSet = "build_variable_set"

type Host interface {
	apihost.Core
	apihost.ProjectAuth
	apihost.ScopedResources
	apihost.SecretOps
	RequirePlatformAdmin(ctx *gin.Context) bool
	FindProjectForCurrentUserByID(ctx *gin.Context, projectID string) (model.Project, bool)
	ProjectRoleActionAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) (bool, error)
	WriteProjectAuthorizationError(ctx *gin.Context, err error)
	EnsureProjectCanMutate(ctx *gin.Context, project model.Project) bool
	EnsureBillingAllowsNewBuild(ctx *gin.Context, projectID string) bool
	RequireContinuousAuthorizationBinding(ctx *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool)
	MonitorContinuousAuthorization(ctx context.Context, binding projectapi.ContinuousAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool, revoke func()) (<-chan struct{}, bool)
	ProjectContinuousAuthorizationAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) bool
	RegistryPushCredentialForProject(user model.User, registry model.ArtifactRegistry, projectID string, ctx context.Context) (model.RegistryCredential, bool)
	BuildQueueAvailable() bool
	EnqueueBuildRun(ctx context.Context, payload tasks.BuildRunPayload) error
	ApplicationCanMutate(app model.Application) bool
	NormalizeDeploymentSourceType(value string) string
	NormalizeBuildResourceQuantityValue(value, fallbackValue, label string) (string, error)
	NormalizeBuildTimeoutSecondsValue(value int) int
}

type Handler struct {
	host Host
}

// Handlers keeps the migrated receiver declarations compact while Handler is
// the domain entry point used by the root API bridge.
type Handlers = Handler

func New(host Host) *Handler {
	return &Handler{host: host}
}

func (h *Handler) monitorContinuousAuthorization(ctx context.Context, binding projectapi.ContinuousAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool, revoke func()) (<-chan struct{}, bool) {
	return h.host.MonitorContinuousAuthorization(ctx, binding, authorizationAllowed, revoke)
}

type paginationParams = transportapi.PaginationParams

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

func jsonList(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func sortedProjectIDs(projectIDs []string) []string {
	result := normalizeStringList(projectIDs)
	sort.Strings(result)
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func writeContinuousAuthorizationRevoked(ctx *gin.Context) {
	projectapi.WriteContinuousAuthorizationRevoked(ctx)
}

func replaceRequestContext(ctx *gin.Context, requestCtx context.Context) func() {
	return projectapi.ReplaceRequestContext(ctx, requestCtx)
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	writeLocalizedErrorCode     = transportapi.WriteLocalizedErrorCode
	fallback                    = transportapi.Fallback
	paginationFromQueryWithSort = transportapi.PaginationFromQueryWithSort
	orderByClause               = transportapi.OrderByClause
	applySearch                 = transportapi.ApplySearch
	normalizeStringList         = transportapi.NormalizeStringList
)
