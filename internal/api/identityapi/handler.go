package identityapi

import (
	"context"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	sharedconfig "github.com/LiteyukiStudio/devops/internal/config"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const sessionCookieName = "lyd_session"

type InitialAdminConfig = sharedconfig.InitialAdminConfig

type Limiter interface {
	Allow(context.Context, string, int, time.Duration) (bool, error)
	Reset(context.Context, string) error
}

type Host interface {
	DBFor(ctx *gin.Context) *gorm.DB
	DBWithContext(ctx context.Context) *gorm.DB
	CurrentAIPlatformUser(ctx *gin.Context) (model.User, bool)
	CurrentAIPlatformSession(ctx *gin.Context) (userID, sessionID string, ok bool)
	ExternalBaseURL(ctx *gin.Context) string
	AdminConfiguredEgressContext(ctx context.Context, timeout time.Duration) context.Context
	NormalizeUserBrandColorPreset(value string) (string, bool)
	Mode() string
	PublicBaseURL() string
	TrustedProxyCIDRs() []string
	RateLimiter() Limiter
	OAuthStateStore() OAuthStateStore
	SecretStore() secret.Store
}

type handlerConfig struct {
	PublicBaseURL     string
	TrustedProxyCIDRs []string
}

type Handler struct {
	host               Host
	rateLimiter        Limiter
	oauthStates        OAuthStateStore
	passkeyFallback    *memoryPasskeyStore
	mode               string
	config             handlerConfig
	secrets            secret.Store
	turnstileVerifyURL string
}

// Handlers keeps the migrated receivers unchanged while Handler remains the
// identity domain entry point used by the root API bridge.
type Handlers = Handler

func New(host Host) *Handler {
	return &Handler{
		host: host,
		mode: host.Mode(),
		config: handlerConfig{
			PublicBaseURL:     host.PublicBaseURL(),
			TrustedProxyCIDRs: append([]string(nil), host.TrustedProxyCIDRs()...),
		},
		rateLimiter:     host.RateLimiter(),
		oauthStates:     host.OAuthStateStore(),
		passkeyFallback: newMemoryPasskeyStore(),
		secrets:         host.SecretStore(),
	}
}

type paginationParams = transportapi.PaginationParams

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

var (
	paginationFromQuery                = transportapi.PaginationFromQuery
	orderByClause                      = transportapi.OrderByClause
	applySearch                        = transportapi.ApplySearch
	bindJSON                           = transportapi.BindJSON
	writeError                         = transportapi.WriteError
	writeErrorCode                     = transportapi.WriteErrorCode
	writeErrorKey                      = transportapi.WriteErrorKey
	writeScopeInsufficientError        = transportapi.WriteScopeInsufficientError
	writeScopeContractUnavailableError = transportapi.WriteScopeContractUnavailableError
	requestLanguage                    = transportapi.RequestLanguage
	normalizeLanguage                  = transportapi.NormalizeLanguage
	fallback                           = transportapi.Fallback
	randomHex                          = transportapi.RandomHex
	hashToken                          = transportapi.HashToken
	requestID                          = transportapi.RequestID
)
