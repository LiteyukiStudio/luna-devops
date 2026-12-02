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
	"gorm.io/gorm"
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

func (h *Handler) config() sharedconfig.APIConfig  { return h.host.Config() }
func (h *Handler) dbFor(ctx *gin.Context) *gorm.DB { return h.host.DBFor(ctx) }
func (h *Handler) dbWithContext(ctx context.Context) *gorm.DB {
	return h.host.DBWithContext(ctx)
}
func (h *Handler) currentUser(ctx *gin.Context) (model.User, bool) {
	return h.host.CurrentUser(ctx)
}
func (h *Handler) requestAllowsScope(ctx *gin.Context, required string) bool {
	return h.host.RequestAllowsScope(ctx, required)
}
func (h *Handler) aiConversationProjectID(ctx *gin.Context) string {
	return h.host.AIConversationProjectID(ctx)
}
func (h *Handler) resolveListVisibility(ctx *gin.Context, user model.User) (projectservice.ListVisibility, bool) {
	return h.host.ResolveListVisibility(ctx, user)
}
func (h *Handler) projectIDsForUser(ctx context.Context, userID string) []string {
	return h.host.ProjectIDsForUser(ctx, userID)
}
func (h *Handler) ensurePlatformSystemProject(user model.User, ctx context.Context) (model.Project, error) {
	return h.host.EnsurePlatformSystemProject(user, ctx)
}
func (h *Handler) observeRuntimeClusters(ctx context.Context, clusters []model.RuntimeCluster) {
	h.host.ObserveRuntimeClusters(ctx, clusters)
}
func (h *Handler) requirePlatformAdmin(ctx *gin.Context) bool {
	return h.host.RequirePlatformAdmin(ctx)
}
func (h *Handler) auditWithContext(userID, action, resource string, success bool, message string, ctx context.Context) {
	h.host.AuditWithContext(userID, action, resource, success, message, ctx)
}
func (h *Handler) allowRate(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	return h.host.AllowRate(ctx, key, limit, window)
}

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
