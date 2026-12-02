package registryapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"sort"
	"strings"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	scopedResourceArtifactRegistry   = "artifact_registry"
	scopedResourceRegistryCredential = "registry_credential"
)

// Host exposes the platform capabilities required by the registry HTTP domain.
// It intentionally contains no dependency on the root api package.
type Host interface {
	apihost.Core
	apihost.SecretOps
	ResolveListVisibility(ctx *gin.Context, user model.User) (projectservice.ListVisibility, bool)
	ApplyScopedResourceListVisibility(ctx *gin.Context, query *gorm.DB, resourceType string, user model.User, projectID string, visibility projectservice.ListVisibility) (*gorm.DB, bool)
	ApplyScopedResourceVisibilityForUser(query *gorm.DB, resourceType string, user model.User, ctx context.Context) *gorm.DB
	ApplyScopedResourceVisibilityForProject(query *gorm.DB, resourceType string, user model.User, projectID string, ctx context.Context) *gorm.DB
	NormalizeScopedOwnerWithProjects(ctx *gin.Context, user model.User, rawScope, rawOwnerRef string, rawProjectIDs []string, globalError string) (string, string, []string, bool)
	NormalizeCredentialScopeWithinParent(ctx *gin.Context, user model.User, rawScope string, rawProjectIDs []string, parentScope string, parentProjectIDs []string, globalError string) (string, string, []string, bool)
	CanManageScopedResourceByID(ctx *gin.Context, user model.User, scope, ownerRef, resourceType, resourceID, errorMessage string) bool
	CanInspectScopedResourceConfigByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) (bool, error)
	CanUseScopedResourceByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) bool
	ReplaceScopedResourceProjectBindings(tx *gorm.DB, resourceType, resourceID string, projectIDs, defaultProjectIDs []string) error
	ScopedResourceProjectIDs(resourceType, resourceID string, ctx context.Context) []string
	ScopedResourceProjectIDMap(resourceType string, resourceIDs []string, ctx context.Context) map[string][]string
	ScopedResourceDefaultProjectIDMap(resourceType string, resourceIDs []string, ctx context.Context) map[string][]string
	FindProjectForCurrentUserByID(ctx *gin.Context, projectID string) (model.Project, bool)
	ProjectIDsForUser(ctx context.Context, userID string) []string
	ProjectRoleActionAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) (bool, error)
	AuthorizeProjectByID(ctx *gin.Context, projectID string, action authz.Action) (model.User, model.Project, bool)
	AuthorizeProjectRef(ctx *gin.Context, projectRef string, action authz.Action) (model.User, model.Project, bool)
	WriteProjectAuthorizationError(ctx *gin.Context, err error)
	EgressPolicyForUser(user model.User, ctx context.Context) security.EgressPolicy
	AllowRegistrySearch(ctx *gin.Context, userID string) bool
}

type Handler struct {
	host Host
}

func New(host Host) *Handler {
	return &Handler{host: host}
}

func (h *Handler) canManageScopedResourceWithProjects(ctx context.Context, user model.User, scope, ownerRef string, projectIDs []string) (bool, error) {
	switch normalizeRegistryScope(scope) {
	case "global":
		return authz.IsPlatformAdmin(user.Role), nil
	case "user":
		return ownerRef == user.ID, nil
	case "project":
		if authz.IsPlatformAdmin(user.Role) {
			return true, nil
		}
		if len(projectIDs) == 0 {
			return false, nil
		}
		for _, projectID := range projectIDs {
			allowed, err := h.host.ProjectRoleActionAllowed(ctx, user, projectID, authz.ActionProjectManage)
			if err != nil {
				return false, err
			}
			if !allowed {
				return false, nil
			}
		}
		return true, nil
	default:
		return false, nil
	}
}

func (h *Handler) egressPolicyForRegistry(user model.User, registry model.ArtifactRegistry, ctx context.Context) security.EgressPolicy {
	if normalizeRegistryScope(registry.Scope) == "global" {
		user = model.User{ID: user.ID, Role: authz.PlatformRoleAdmin}
	}
	return h.host.EgressPolicyForUser(user, ctx)
}

type paginationParams = transportapi.PaginationParams
type paginatedResponseBody[T any] = transportapi.PaginatedResponseBody[T]

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) paginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}
func requestContext(ctx *gin.Context) context.Context {
	if ctx == nil || ctx.Request == nil {
		panic("request context is required")
	}
	return ctx.Request.Context()
}

func normalizeList(values []string, preserveCase bool) []string {
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		normalized := strings.TrimSpace(value)
		if normalized == "" {
			continue
		}
		if !preserveCase {
			normalized = strings.ToLower(normalized)
		}
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		result = append(result, normalized)
	}
	return result
}

func splitCSV(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return normalizeList(strings.Split(value, ","), false)
}

func jsonList(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func sortedProjectIDs(projectIDs []string) []string {
	result := transportapi.NormalizeStringList(projectIDs)
	sort.Strings(result)
	return result
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorKey               = transportapi.WriteErrorKey
	writeErrorCode              = transportapi.WriteErrorCode
	paginationFromQueryWithSort = transportapi.PaginationFromQueryWithSort
	orderByClause               = transportapi.OrderByClause
	applySearch                 = transportapi.ApplySearch
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	fallback                    = transportapi.Fallback
	requestLanguage             = transportapi.RequestLanguage
	positiveInt                 = transportapi.ParsePositiveInt
)
