package gatewayapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"strings"
	"sync"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
)

// Host exposes the composition capabilities required by the gateway HTTP
// domain without creating a dependency on the root api package.
type Host interface {
	apihost.Core
	apihost.ProjectAuth
	apihost.ResourceDelete
	EnsureProjectCanMutate(ctx *gin.Context, project model.Project) bool
	EnsureGatewayRouteCanMutate(ctx *gin.Context, route model.GatewayRoute) bool
	ResourceDeleteAlreadyStarted(err error) bool
	EnqueueNetworkPolicyProjectReconcile(ctx context.Context, projectID string) bool
	EnqueueGatewayApply(ctx context.Context, route model.GatewayRoute, actorID string) bool
	ProjectMemberActionAllowed(ctx *gin.Context, projectID, userID string, action authz.Action) (bool, bool)
	SecretStore() secret.Store
	EgressPolicyForUser(user model.User, ctx context.Context) security.EgressPolicy
	NormalizeStage(value string) string
	NormalizeGatewayPublicScheme(value string) string
	NormalizePort(value, fallbackValue int) int
	ApplicationCanMutate(application model.Application) bool
	RuntimeProjectNamespace(project model.Project) string
	DeploymentTargetResourceName(target model.DeploymentTarget) string
	RuntimeClusterForDeploymentTarget(ctx context.Context, target model.DeploymentTarget) (model.RuntimeCluster, error)
	PublicBaseURL() string
	CurrentSessionFromCookie(ctx *gin.Context) (model.UserSession, bool)
	AllowGatewayForwardAuthAttempt(ctx *gin.Context, key string, limit int, window time.Duration) (bool, error)
	PeekGatewayForwardAuthRateLimit(ctx *gin.Context, key string, limit int) (bool, error)
}

type Handler struct {
	host                   Host
	externalCertCooldown   map[string]time.Time
	oidcProviderCache      *gatewayOIDCProviderCache
	secrets                secret.Store
	externalCertCooldownMu sync.Mutex
}

// Handlers keeps the migrated receiver names compact while Handler remains the
// public domain entry point used by the root API bridge.
type Handlers = Handler

func New(host Host) *Handler {
	return &Handler{
		host:                 host,
		secrets:              host.SecretStore(),
		externalCertCooldown: make(map[string]time.Time),
		oidcProviderCache:    newGatewayOIDCProviderCache(),
	}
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

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	paginationFromQueryWithSort = transportapi.PaginationFromQueryWithSort
	orderByClause               = transportapi.OrderByClause
	applySearch                 = transportapi.ApplySearch
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	fallback                    = transportapi.Fallback
	fallbackInt                 = transportapi.FallbackInt
)
