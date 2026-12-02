package notificationapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"strings"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/inbox"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/gin-gonic/gin"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"
)

type AnnouncementDeliveryEnqueuer interface {
	EnqueueAnnouncementDeliver(ctx context.Context, payload tasks.AnnouncementDeliverPayload) (*asynq.TaskInfo, error)
}

var ErrInboxDecisionUnavailable = errors.New("inbox decision handler is unavailable")

type SecretStore interface {
	ResolveContext(ctx context.Context, ref string) string
	StoreContext(ctx context.Context, plaintext, createdBy, resource string) string
	StoreContextWithDB(ctx context.Context, db *gorm.DB, plaintext, createdBy, resource string) (string, error)
	DeleteRefContextWithDB(ctx context.Context, db *gorm.DB, ref, resource string) error
}

type InboxService interface {
	List(ctx context.Context, input inbox.ListInput) (inbox.ListResult, error)
	Get(ctx context.Context, userID, messageID string) (model.InboxMessage, error)
	GetActionRequest(ctx context.Context, userID, requestID string) (model.InboxActionRequest, error)
	GetActionRequests(ctx context.Context, userID string, requestIDs []string) (map[string]model.InboxActionRequest, error)
	UnreadCount(ctx context.Context, userID string) (int64, error)
	MarkRead(ctx context.Context, userID, messageID string) error
	MarkAllRead(ctx context.Context, userID string) error
	Archive(ctx context.Context, userID, messageID string) error
}

type Host interface {
	apihost.Core
	apihost.ProjectAuth
	RequirePlatformAdmin(ctx *gin.Context) bool
	EnsureProjectCanMutate(ctx *gin.Context, project model.Project) bool
	ProjectRoleActionAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) (bool, error)
	ProjectIDsForUser(ctx context.Context, userID string) []string
	ReplaceScopedResourceProjectBindings(tx *gorm.DB, resourceType, resourceID string, projectIDs, defaultProjectIDs []string) error
	ScopedResourceProjectIDs(resourceType, resourceID string, ctx context.Context) []string
	ScopedResourceProjectIDMap(resourceType string, resourceIDs []string, ctx context.Context) map[string][]string
	WriteProjectAuthorizationError(ctx *gin.Context, err error)
	Secrets() SecretStore
	DeliveryEnqueuer() notification.DeliveryEnqueuer
	AnnouncementDeliveryEnqueuer() AnnouncementDeliveryEnqueuer
	PublicBaseURL() string
	NormalizeRegistrationEmail(value string) (string, error)
	AllowPersonalNotificationTest(ctx *gin.Context, userID string) bool
	InboxService() InboxService
	InboxDecisionAvailable() bool
	DecideInboxAction(ctx context.Context, user model.User, requestID, decision string, expectedVersion int64) error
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

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func decodeStringList(value string) []string {
	var values []string
	if json.Unmarshal([]byte(value), &values) != nil {
		return nil
	}
	return values
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	writeErrorKey               = transportapi.WriteErrorKey
	paginationFromQuery         = transportapi.PaginationFromQuery
	orderByClause               = transportapi.OrderByClause
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
)
