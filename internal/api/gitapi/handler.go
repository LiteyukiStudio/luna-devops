package gitapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"sort"
	"strings"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	gitprovider "github.com/LiteyukiStudio/devops/internal/provider/git"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

const (
	scopedResourceGitProvider = "git_provider"
	scopedResourceGitAccount  = "git_account"
)

type GitOAuthStateValue struct {
	ProviderID     string `json:"providerId"`
	UserID         string `json:"userId"`
	RedirectPath   string `json:"redirectPath"`
	FrontendOrigin string `json:"frontendOrigin"`
	CallbackOrigin string `json:"callbackOrigin"`
}

type gitOAuthStateValue = GitOAuthStateValue

type OAuthStateStore interface {
	SaveGit(ctx context.Context, state string, value GitOAuthStateValue, ttl time.Duration) error
	ConsumeGit(ctx context.Context, state string) (GitOAuthStateValue, bool, error)
}

type Host interface {
	apihost.Core
	apihost.ProjectAuth
	apihost.ScopedResources
	RequirePlatformAdmin(ctx *gin.Context) bool
	ApplyScopedResourceVisibilityForProject(query *gorm.DB, resourceType string, user model.User, projectID string, ctx context.Context) *gorm.DB
	NormalizeCredentialScopeWithinParent(ctx *gin.Context, user model.User, scope string, projectIDs []string, parentScope string, parentProjectIDs []string, globalError string) (string, string, []string, bool)
	FindProjectForCurrentUserByID(ctx *gin.Context, projectID string) (model.Project, bool)
	WriteProjectAuthorizationError(ctx *gin.Context, err error)
	SecretStore() secret.Store
	OAuthStateStore() OAuthStateStore
	PublicBaseURL() string
	DebugLog(format string, args ...any)
	EgressPolicyForUser(user model.User, ctx context.Context) security.EgressPolicy
	EgressContextForUser(ctx context.Context, user model.User, timeout time.Duration) context.Context
	PrepareBuildRunRequest(user model.User, run *model.BuildRun, ctx context.Context) error
	QueueBuildRun(ctx context.Context, user model.User, run model.BuildRun) (model.BuildRun, error)
	DeploymentTargetMatchesBuildRun(target model.DeploymentTarget, run model.BuildRun) bool
	BuildRunActorName(user model.User) string
	ProjectRoleActionAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) (bool, error)
	NewBuildBillingDenialCode(ctx context.Context, projectID string) (string, error)
	DeliveryEnqueuer() notification.DeliveryEnqueuer
}

type Handler struct {
	host        Host
	oauthStates OAuthStateStore
	secrets     secret.Store
}

// Handlers keeps the migrated receivers compact while exposing Handler as the
// domain entry point used by the root API bridge.
type Handlers = Handler

func New(host Host) *Handler {
	return &Handler{
		host:        host,
		secrets:     host.SecretStore(),
		oauthStates: host.OAuthStateStore(),
	}
}

// egressUserForProvider elevates private-network egress for GitProvider records
// because all GitProvider records (regardless of global/project/user scope) can
// only be created and edited by Platform Administrators. Redirect and same-origin
// guards ensure requests never leave the configured provider origin.
func egressUserForProvider(user model.User, provider model.GitProvider) model.User {
	if strings.TrimSpace(provider.ID) != "" {
		return model.User{ID: user.ID, Role: authz.PlatformRoleAdmin}
	}
	return user
}
func (h *Handler) egressPolicyForProvider(user model.User, provider model.GitProvider, ctx context.Context) security.EgressPolicy {
	return h.host.EgressPolicyForUser(egressUserForProvider(user, provider), ctx)
}
func (h *Handler) egressContextForProvider(ctx context.Context, user model.User, provider model.GitProvider, timeout time.Duration) context.Context {
	policy := h.egressPolicyForProvider(user, provider, ctx)
	return context.WithValue(ctx, oauth2.HTTPClient, gitprovider.NewHTTPClientForPolicy(policy, timeout))
}

func (h *Handler) canManageScopedResourceWithProjects(ctx context.Context, user model.User, scope, ownerRef string, projectIDs []string) (bool, error) {
	switch normalizeGitScope(scope) {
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

type paginationParams = transportapi.PaginationParams

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

func requestContext(ctx *gin.Context) context.Context { return ctx.Request.Context() }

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

func sanitizeRedirectPath(path string) string {
	if strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") {
		return path
	}
	return "/projects"
}

func shortDebugHash(value string) string {
	if value == "" {
		return ""
	}
	hashed := transportapi.HashToken(value)
	if len(hashed) <= 12 {
		return hashed
	}
	return hashed[:12]
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	writeErrorKey               = transportapi.WriteErrorKey
	requestLanguage             = transportapi.RequestLanguage
	fallback                    = transportapi.Fallback
	randomHex                   = transportapi.RandomHex
	paginationFromQueryWithSort = transportapi.PaginationFromQueryWithSort
	orderByClause               = transportapi.OrderByClause
	applySearch                 = transportapi.ApplySearch
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	normalizeStringList         = transportapi.NormalizeStringList
)
