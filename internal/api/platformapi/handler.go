package platformapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	sharedconfig "github.com/LiteyukiStudio/devops/internal/config"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
)

type Host interface {
	apihost.Core
	Config() sharedconfig.APIConfig
	RequestAllowsScope(ctx *gin.Context, required string) bool
	AIConversationProjectID(ctx *gin.Context) string
	AuthorizeProjectByID(ctx *gin.Context, projectID string, action authz.Action) (model.User, model.Project, bool)
	AuthorizeProjectRef(ctx *gin.Context, projectRef string, action authz.Action) (model.User, model.Project, bool)
	ResolveListVisibility(ctx *gin.Context, user model.User) (projectservice.ListVisibility, bool)
	ProjectIDsForUser(ctx context.Context, userID string) []string
	EnsurePlatformSystemProject(user model.User, ctx context.Context) (model.Project, error)
	ObserveRuntimeClusters(ctx context.Context, clusters []model.RuntimeCluster)
	DashboardRegistryAvailable(ctx context.Context, user model.User, registry model.ArtifactRegistry) bool
	RequirePlatformAdmin(ctx *gin.Context) bool
	AllowRate(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
}

type Handler struct {
	host Host
}

// Handlers keeps migrated receivers unchanged while Handler remains the
// platform-domain entry point used by the root API bridge.
type Handlers = Handler

func New(host Host) *Handler { return &Handler{host: host} }

func paginatedResponse[T any](items []T, total int64, pagination transportapi.PaginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

var (
	bindJSON            = transportapi.BindJSON
	paginationFromQuery = transportapi.PaginationFromQuery
	orderByClause       = transportapi.OrderByClause
	applySearch         = transportapi.ApplySearch
	writeError          = transportapi.WriteError
	writeErrorCode      = transportapi.WriteErrorCode
)
