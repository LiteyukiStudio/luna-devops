package billingapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/model"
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
