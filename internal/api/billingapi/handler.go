package billingapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Host interface {
	apihost.Core
	ConfigValues(keys []string) map[string]string
	DefaultRuntimeClusterID(ctx context.Context) string
	ObserveSystemComponentInstallations(ctx context.Context, items []model.SystemComponentInstallation)
	SystemComponentForBearerToken(token, componentID string, ctx context.Context) (model.SystemComponentInstallation, bool)
}

type Handler struct {
	host Host
}

func New(host Host) *Handler {
	return &Handler{host: host}
}

func (h *Handler) dbFor(ctx *gin.Context) *gorm.DB {
	return h.host.DBFor(ctx)
}

func (h *Handler) dbWithContext(ctx context.Context) *gorm.DB {
	return h.host.DBWithContext(ctx)
}

func (h *Handler) currentUser(ctx *gin.Context) (model.User, bool) {
	return h.host.CurrentUser(ctx)
}

func (h *Handler) auditWithContext(userID, action, resource string, success bool, message string, ctx context.Context) {
	h.host.AuditWithContext(userID, action, resource, success, message, ctx)
}

func (h *Handler) configValues(keys []string) map[string]string {
	return h.host.ConfigValues(keys)
}

func (h *Handler) defaultRuntimeClusterID(ctx context.Context) string {
	return h.host.DefaultRuntimeClusterID(ctx)
}

func (h *Handler) observeSystemComponentInstallations(ctx context.Context, items []model.SystemComponentInstallation) {
	h.host.ObserveSystemComponentInstallations(ctx, items)
}

func (h *Handler) systemComponentForBearerToken(token, componentID string, ctx context.Context) (model.SystemComponentInstallation, bool) {
	return h.host.SystemComponentForBearerToken(token, componentID, ctx)
}

type paginationParams = transportapi.PaginationParams
type paginatedResponseBody[T any] = transportapi.PaginatedResponseBody[T]

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) paginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	writeErrorKey               = transportapi.WriteErrorKey
	paginationFromQuery         = transportapi.PaginationFromQuery
	orderByClause               = transportapi.OrderByClause
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	normalizeStringList         = transportapi.NormalizeStringList
)
