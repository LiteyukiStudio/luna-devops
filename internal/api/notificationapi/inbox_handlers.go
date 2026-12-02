package notificationapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/inbox"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
)

const (
	inboxFilterAll    = "all"
	inboxFilterUnread = "unread"
	inboxFilterAction = "action"
)

var inboxCategories = map[string]struct{}{
	"action":   {},
	"project":  {},
	"billing":  {},
	"security": {},
	"delivery": {},
	"system":   {},
}

type InboxSelfHealProposalView struct {
	IncidentID         string         `json:"incidentId,omitempty"`
	ApplicationID      string         `json:"applicationId,omitempty"`
	DeploymentTargetID string         `json:"deploymentTargetId,omitempty"`
	ToolName           string         `json:"toolName"`
	Arguments          map[string]any `json:"arguments"`
	ExpectedSummary    string         `json:"expectedSummary"`
	CreatedAt          string         `json:"createdAt,omitempty"`
}

type InboxActionRequestResponse struct {
	ExpiresAt        *time.Time                 `json:"expiresAt"`
	Proposal         *InboxSelfHealProposalView `json:"proposal,omitempty"`
	ID               string                     `json:"id"`
	Type             string                     `json:"type"`
	Status           string                     `json:"status"`
	AllowedDecisions []string                   `json:"allowedDecisions"`
	RowVersion       int64                      `json:"rowVersion"`
}

type InboxMessageResponse struct {
	CreatedAt       time.Time                   `json:"createdAt"`
	UpdatedAt       time.Time                   `json:"updatedAt"`
	Params          map[string]any              `json:"params"`
	ReadAt          *time.Time                  `json:"readAt"`
	ExpiresAt       *time.Time                  `json:"expiresAt"`
	ActionRequest   *InboxActionRequestResponse `json:"actionRequest,omitempty"`
	ID              string                      `json:"id"`
	Type            string                      `json:"type"`
	Category        string                      `json:"category"`
	Priority        string                      `json:"priority"`
	ActorID         string                      `json:"actorId"`
	ProjectID       string                      `json:"projectId"`
	ResourceType    string                      `json:"resourceType"`
	ResourceID      string                      `json:"resourceId"`
	TitleKey        string                      `json:"titleKey"`
	ContentKey      string                      `json:"contentKey"`
	ActionRequestID string                      `json:"actionRequestId"`
	DeepLink        string                      `json:"deepLink"`
	GroupKey        string                      `json:"groupKey"`
}

type inboxDecisionInput struct {
	Decision        string `json:"decision"`
	PreviewLock     string `json:"previewLock,omitempty"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

func (h *Handler) ListInboxMessages(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	filter, category, ok := parseInboxFilters(ctx)
	if !ok {
		return
	}
	pagination := normalizedInboxPagination(ctx)
	result, err := h.host.InboxService().List(ctx.Request.Context(), inbox.ListInput{
		UserID:    user.ID,
		Page:      pagination.Page,
		PageSize:  pagination.PageSize,
		SortBy:    pagination.SortBy,
		SortOrder: pagination.SortOrder,
		Filter:    filter,
		Category:  category,
	})
	if err != nil {
		WriteInboxError(ctx, err)
		return
	}

	responses, err := h.inboxMessageResponses(ctx.Request.Context(), user.ID, result.Items)
	if err != nil {
		WriteInboxError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, gin.H{
		"items":      responses,
		"page":       result.Page,
		"pageSize":   result.PageSize,
		"sortBy":     result.SortBy,
		"sortOrder":  result.SortOrder,
		"total":      result.Total,
		"totalPages": result.TotalPages,
	})
}

func (h *Handler) GetInboxUnreadCount(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	count, err := h.host.InboxService().UnreadCount(ctx.Request.Context(), user.ID)
	if err != nil {
		WriteInboxError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, gin.H{"unreadCount": count})
}

func (h *Handler) GetInboxMessage(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	message, err := h.host.InboxService().Get(ctx.Request.Context(), user.ID, strings.TrimSpace(ctx.Param("messageId")))
	if err != nil {
		WriteInboxError(ctx, err)
		return
	}
	if message.ArchivedAt != nil {
		WriteInboxError(ctx, inbox.ErrNotFound)
		return
	}
	response, err := h.inboxMessageResponse(ctx.Request.Context(), user.ID, message)
	if err != nil {
		WriteInboxError(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, response)
}

func (h *Handler) MarkInboxMessageRead(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if err := h.host.InboxService().MarkRead(ctx.Request.Context(), user.ID, strings.TrimSpace(ctx.Param("messageId"))); err != nil {
		WriteInboxError(ctx, err)
		return
	}
	defaultInboxBroker.Notify(user.ID, strings.TrimSpace(ctx.Param("messageId")))
	ctx.Status(http.StatusNoContent)
	ctx.Writer.WriteHeaderNow()
}

func (h *Handler) MarkAllInboxMessagesRead(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if err := h.host.InboxService().MarkAllRead(ctx.Request.Context(), user.ID); err != nil {
		WriteInboxError(ctx, err)
		return
	}
	defaultInboxBroker.Notify(user.ID, "")
	ctx.Status(http.StatusNoContent)
	ctx.Writer.WriteHeaderNow()
}

func (h *Handler) ArchiveInboxMessage(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	messageID := strings.TrimSpace(ctx.Param("messageId"))
	if err := h.host.InboxService().Archive(ctx.Request.Context(), user.ID, messageID); err != nil {
		WriteInboxError(ctx, err)
		return
	}
	defaultInboxBroker.Notify(user.ID, messageID)
	ctx.Status(http.StatusNoContent)
	ctx.Writer.WriteHeaderNow()
}

func (h *Handler) DecideInboxActionRequest(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var input inboxDecisionInput
	if !bindJSON(ctx, &input) {
		return
	}
	input.Decision = strings.ToLower(strings.TrimSpace(input.Decision))
	if (input.Decision != "accept" && input.Decision != "reject") || input.ExpectedVersion < 1 {
		writeErrorCode(ctx, http.StatusBadRequest, "inbox.decision_invalid", "decision or expectedVersion is invalid")
		return
	}
	if !h.host.InboxDecisionAvailable() {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "inbox.decision_unavailable", "inbox decision handler is unavailable")
		return
	}
	requestID := strings.TrimSpace(ctx.Param("requestId"))
	if requestID == "" {
		writeErrorCode(ctx, http.StatusBadRequest, "inbox.request_id_required", "requestId is required")
		return
	}
	decisionCtx := inbox.WithDecisionMeta(ctx.Request.Context(), inbox.DecisionMeta{
		RequestCarrier: ctx,
		PreviewLock:    strings.TrimSpace(input.PreviewLock),
	})
	if err := h.host.DecideInboxAction(decisionCtx, user, requestID, input.Decision, input.ExpectedVersion); err != nil {
		if errors.Is(err, ErrInboxDecisionUnavailable) {
			writeErrorCode(ctx, http.StatusServiceUnavailable, "inbox.decision_unavailable", "inbox decision handler is unavailable")
			return
		}
		WriteInboxError(ctx, err)
		return
	}
	actionRequest, err := h.host.InboxService().GetActionRequest(ctx.Request.Context(), user.ID, requestID)
	if err != nil {
		WriteInboxError(ctx, err)
		return
	}
	defaultInboxBroker.Notify(user.ID, "")
	if actionRequest.RequesterUserID != user.ID {
		defaultInboxBroker.Notify(actionRequest.RequesterUserID, "")
	}
	ctx.JSON(http.StatusOK, InboxActionRequestResponseFor(actionRequest))
}

func (h *Handler) inboxMessageResponse(ctx context.Context, userID string, message model.InboxMessage) (InboxMessageResponse, error) {
	response := InboxMessageResponseFor(message)
	if strings.TrimSpace(message.ActionRequestID) == "" {
		return response, nil
	}
	request, err := h.host.InboxService().GetActionRequest(ctx, userID, message.ActionRequestID)
	if err != nil {
		return InboxMessageResponse{}, err
	}
	actionResponse := InboxActionRequestResponseFor(request)
	response.ActionRequest = &actionResponse
	return response, nil
}

func (h *Handler) inboxMessageResponses(ctx context.Context, userID string, messages []model.InboxMessage) ([]InboxMessageResponse, error) {
	requestIDs := make([]string, 0, len(messages))
	for _, message := range messages {
		if requestID := strings.TrimSpace(message.ActionRequestID); requestID != "" {
			requestIDs = append(requestIDs, requestID)
		}
	}
	requests, err := h.host.InboxService().GetActionRequests(ctx, userID, requestIDs)
	if err != nil {
		return nil, err
	}
	responses := make([]InboxMessageResponse, 0, len(messages))
	for _, message := range messages {
		response := InboxMessageResponseFor(message)
		if request, exists := requests[message.ActionRequestID]; exists {
			actionResponse := InboxActionRequestResponseFor(request)
			response.ActionRequest = &actionResponse
		}
		responses = append(responses, response)
	}
	return responses, nil
}

func InboxMessageResponseFor(message model.InboxMessage) InboxMessageResponse {
	params := map[string]any{}
	if err := json.Unmarshal([]byte(message.ParamsJSON), &params); err != nil || params == nil {
		params = map[string]any{}
	}
	return InboxMessageResponse{
		ID:              message.ID,
		Type:            message.Type,
		Category:        message.Category,
		Priority:        message.Priority,
		ActorID:         message.ActorID,
		ProjectID:       message.ProjectID,
		ResourceType:    message.ResourceType,
		ResourceID:      message.ResourceID,
		TitleKey:        message.TitleKey,
		ContentKey:      message.ContentKey,
		Params:          params,
		ActionRequestID: message.ActionRequestID,
		DeepLink:        message.DeepLink,
		GroupKey:        message.GroupKey,
		ReadAt:          message.ReadAt,
		ExpiresAt:       message.ExpiresAt,
		CreatedAt:       message.CreatedAt,
		UpdatedAt:       message.UpdatedAt,
	}
}

func InboxActionRequestResponseFor(request model.InboxActionRequest) InboxActionRequestResponse {
	allowed := []string{}
	if request.Status == "pending" {
		allowed = []string{"accept", "reject"}
	}
	var proposal *InboxSelfHealProposalView
	if request.Type == inbox.ActionRequestTypeRuntimeSelfHeal && strings.TrimSpace(request.PayloadJSON) != "" {
		var decoded InboxSelfHealProposalView
		if json.Unmarshal([]byte(request.PayloadJSON), &decoded) == nil && strings.TrimSpace(decoded.ToolName) != "" {
			if decoded.Arguments == nil {
				decoded.Arguments = map[string]any{}
			}
			proposal = &decoded
		}
	}
	return InboxActionRequestResponse{
		ID:               request.ID,
		Type:             request.Type,
		Status:           request.Status,
		RowVersion:       request.RowVersion,
		ExpiresAt:        request.ExpiresAt,
		AllowedDecisions: allowed,
		Proposal:         proposal,
	}
}

func parseInboxFilters(ctx *gin.Context) (string, string, bool) {
	filter := strings.ToLower(strings.TrimSpace(ctx.DefaultQuery("filter", inboxFilterAll)))
	if filter != inboxFilterAll && filter != inboxFilterUnread && filter != inboxFilterAction {
		writeErrorCode(ctx, http.StatusBadRequest, "inbox.filter_invalid", "unsupported inbox filter")
		return "", "", false
	}
	category := strings.ToLower(strings.TrimSpace(ctx.Query("category")))
	if category != "" {
		if _, exists := inboxCategories[category]; !exists {
			writeErrorCode(ctx, http.StatusBadRequest, "inbox.category_invalid", "unsupported inbox category")
			return "", "", false
		}
	}
	return filter, category, true
}

func normalizedInboxPagination(ctx *gin.Context) paginationParams {
	pagination := paginationFromQuery(ctx)
	switch strings.TrimSpace(pagination.SortBy) {
	case "createdAt", "updatedAt", "priority":
	default:
		pagination.SortBy = "createdAt"
	}
	return pagination
}

func WriteInboxError(ctx *gin.Context, err error) {
	if te, ok := aitool.AsToolError(err); ok && te != nil {
		status := te.Status
		if status < http.StatusBadRequest || status > 599 {
			status = http.StatusBadRequest
		}
		writeErrorCode(ctx, status, te.Code, te.Message)
		return
	}
	switch {
	case errors.Is(err, inbox.ErrInvalidInput), errors.Is(err, inbox.ErrInvalidDeepLink):
		writeErrorCode(ctx, http.StatusBadRequest, "inbox.request_invalid", "inbox request is invalid")
	case errors.Is(err, inbox.ErrNotFound):
		writeErrorCode(ctx, http.StatusNotFound, "inbox.not_found", "inbox resource was not found")
	case errors.Is(err, inbox.ErrSelfHealSessionRequired):
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.session.missing", "a browser session is required")
	case errors.Is(err, inbox.ErrSelfHealForbidden):
		writeErrorCode(ctx, http.StatusForbidden, "inbox.self_heal_forbidden", "runtime self-heal action is forbidden")
	case errors.Is(err, inbox.ErrSelfHealStateDrifted):
		writeErrorCode(ctx, http.StatusConflict, "inbox.self_heal_state_drifted", "runtime self-heal target state has drifted; re-run preview before confirming")
	case errors.Is(err, inbox.ErrActionRequestStale):
		writeErrorCode(ctx, http.StatusConflict, "inbox.action_request_stale", "inbox action request is stale")
	case errors.Is(err, inbox.ErrActionRequestExpired):
		writeErrorCode(ctx, http.StatusGone, "inbox.action_request_expired", "inbox action request has expired")
	case errors.Is(err, projectservice.ErrBillingOwnerTransferInvalid):
		writeErrorCode(ctx, http.StatusBadRequest, "inbox.billing_owner_transfer_invalid", "billing owner transfer input is invalid")
	case errors.Is(err, projectservice.ErrBillingOwnerTransferForbidden):
		writeErrorCode(ctx, http.StatusForbidden, "inbox.billing_owner_transfer_forbidden", "billing owner transfer is forbidden")
	case errors.Is(err, projectservice.ErrBillingOwnerTransferConflict):
		writeErrorCode(ctx, http.StatusConflict, "inbox.billing_owner_transfer_conflict", "billing owner transfer conflicts with current state")
	case errors.Is(err, projectservice.ErrBillingOwnerTransferStale):
		writeErrorCode(ctx, http.StatusConflict, "inbox.billing_owner_transfer_stale", "billing owner transfer request is stale")
	case errors.Is(err, projectservice.ErrBillingOwnerTransferNotFound):
		writeErrorCode(ctx, http.StatusNotFound, "inbox.billing_owner_transfer_not_found", "billing owner transfer request was not found")
	case errors.Is(err, projectservice.ErrBillingOwnerTransferExpired):
		writeErrorCode(ctx, http.StatusGone, "inbox.billing_owner_transfer_expired", "inbox action request expired")
	default:
		writeErrorCode(ctx, http.StatusInternalServerError, "inbox.operation_failed", "inbox operation failed")
	}
}
