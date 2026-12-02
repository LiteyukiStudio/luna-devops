package platformapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/platformevent"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type platformEventResponse struct {
	Detail any               `json:"detail"`
	Links  map[string]string `json:"links"`
	model.PlatformEvent
	// ResourceName is the current display name of the primary resource; empty
	// when the resource is gone or outside the caller's project scope.
	ResourceName  string `json:"resourceName"`
	DeliveryCount int64  `json:"deliveryCount"`
}

func (h *Handlers) ListPlatformEvents(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	visibility, ok := h.host.ResolveListVisibility(ctx, user)
	if !ok {
		return
	}
	pagination := paginationFromQuery(ctx)
	query := h.platformEventsVisibleTo(user, visibility, ctx.Request.Context())
	query = applySearch(ctx, query, "platform_events.type", "platform_events.message", "platform_events.resource_id")
	query = applyPlatformEventFilters(ctx, query)

	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var events []model.PlatformEvent
	if err := query.Session(&gorm.Session{}).
		Order(orderByClause(pagination, map[string]string{
			"occurredAt": "occurred_at",
			"createdAt":  "created_at",
			"severity":   "severity",
			"type":       "type",
			"category":   "category",
		}, "occurred_at")).
		Limit(pagination.PageSize).
		Offset(pagination.Offset()).
		Find(&events).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}

	resourceNames, err := h.platformEventResourceNames(ctx.Request.Context(), user, events)
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	responses := make([]platformEventResponse, 0, len(events))
	for _, event := range events {
		response := platformEventResponseFor(event, 0)
		response.ResourceName = resourceNames[event.ID]
		responses = append(responses, response)
	}
	ctx.JSON(http.StatusOK, paginatedResponse(responses, total, pagination))
}

func (h *Handlers) GetPlatformEvent(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	var event model.PlatformEvent
	if err := h.host.DBFor(ctx).First(&event, "id = ?", ctx.Param("eventId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "event not found")
		return
	}
	if !h.canReadPlatformEvent(ctx.Request.Context(), user, event) {
		writeError(ctx, http.StatusForbidden, "you cannot access this event")
		return
	}
	var deliveryCount int64
	if authz.IsPlatformAdmin(user.Role) {
		if err := h.host.DBFor(ctx).Model(&model.NotificationDelivery{}).Where("event_id = ?", event.ID).Count(&deliveryCount).Error; err != nil {
			writeError(ctx, http.StatusInternalServerError, err.Error())
			return
		}
	}
	resourceNames, err := h.platformEventResourceNames(ctx.Request.Context(), user, []model.PlatformEvent{event})
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	response := platformEventResponseFor(event, deliveryCount)
	response.ResourceName = resourceNames[event.ID]
	ctx.JSON(http.StatusOK, response)
}

func (h *Handlers) ListPlatformEventCatalog(ctx *gin.Context) {
	if _, ok := h.host.CurrentUser(ctx); !ok {
		return
	}
	ctx.JSON(http.StatusOK, platformevent.Catalog())
}

func (h *Handlers) platformEventsVisibleTo(user model.User, visibility projectservice.ListVisibility, ctx context.Context) *gorm.DB {
	query := h.host.DBWithContext(ctx).Model(&model.PlatformEvent{})
	if visibility == projectservice.ListVisibilityAll {
		return query
	}
	projectIDs := h.host.ProjectIDsForUser(ctx, user.ID)
	if len(projectIDs) == 0 {
		return query.Where("actor_id = ?", user.ID)
	}
	return query.Where("project_id in ? or actor_id = ?", projectIDs, user.ID)
}

// platformEventResourceNames resolves resource names only for events whose
// project the caller can currently access. Events visible solely because the
// caller was the actor keep their raw resource ID, so current names from
// projects the caller has left are not disclosed.
func (h *Handlers) platformEventResourceNames(ctx context.Context, user model.User, events []model.PlatformEvent) (map[string]string, error) {
	if !authz.IsPlatformAdmin(user.Role) {
		events = platformEventsInProjects(events, h.host.ProjectIDsForUser(ctx, user.ID))
	}
	return (platformevent.Service{DB: h.host.DBWithContext(ctx)}).ResourceNames(ctx, events)
}

func platformEventsInProjects(events []model.PlatformEvent, projectIDs []string) []model.PlatformEvent {
	allowed := make(map[string]struct{}, len(projectIDs))
	for _, projectID := range projectIDs {
		allowed[projectID] = struct{}{}
	}
	scoped := make([]model.PlatformEvent, 0, len(events))
	for _, event := range events {
		if _, ok := allowed[event.ProjectID]; ok && event.ProjectID != "" {
			scoped = append(scoped, event)
		}
	}
	return scoped
}

func (h *Handlers) canReadPlatformEvent(ctx context.Context, user model.User, event model.PlatformEvent) bool {
	return canReadPlatformEventForUser(user, event, h.host.ProjectIDsForUser(ctx, user.ID))
}

func canReadPlatformEventForUser(user model.User, event model.PlatformEvent, projectIDs []string) bool {
	if authz.IsPlatformAdmin(user.Role) {
		return true
	}
	if event.ActorID != "" && event.ActorID == user.ID {
		return true
	}
	for _, projectID := range projectIDs {
		if event.ProjectID != "" && event.ProjectID == projectID {
			return true
		}
	}
	return false
}

func applyPlatformEventFilters(ctx *gin.Context, query *gorm.DB) *gorm.DB {
	filters := []struct {
		singular string
		plural   string
		column   string
	}{
		{singular: "projectId", plural: "projectIds", column: "project_id"},
		{singular: "applicationId", plural: "applicationIds", column: "application_id"},
		{singular: "deploymentTargetId", plural: "deploymentTargetIds", column: "deployment_target_id"},
		{singular: "category", plural: "categories", column: "category"},
		{singular: "type", plural: "types", column: "type"},
		{singular: "severity", plural: "severities", column: "severity"},
		{singular: "status", plural: "statuses", column: "status"},
	}
	for _, filter := range filters {
		values := platformEventFilterValues(ctx, filter.singular, filter.plural)
		if len(values) == 1 {
			query = query.Where(filter.column+" = ?", values[0])
		} else if len(values) > 1 {
			query = query.Where(filter.column+" in ?", values)
		}
	}
	if value, ok := parsePlatformEventTime(ctx.Query("dateFrom"), false); ok {
		query = query.Where("occurred_at >= ?", value)
	}
	if value, ok := parsePlatformEventTime(ctx.Query("dateTo"), true); ok {
		query = query.Where("occurred_at <= ?", value)
	}
	return query
}

func platformEventFilterValues(ctx *gin.Context, singular, plural string) []string {
	rawValues := append([]string{}, ctx.QueryArray(plural)...)
	rawValues = append(rawValues, ctx.QueryArray(singular)...)
	values := make([]string, 0, len(rawValues))
	seen := make(map[string]struct{}, len(rawValues))
	for _, rawValue := range rawValues {
		for value := range strings.SplitSeq(rawValue, ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			if _, exists := seen[value]; exists {
				continue
			}
			seen[value] = struct{}{}
			values = append(values, value)
		}
	}
	return values
}

func parsePlatformEventTime(raw string, endOfDay bool) (time.Time, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, true
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, false
	}
	if endOfDay {
		parsed = parsed.Add(24*time.Hour - time.Nanosecond)
	}
	return parsed, true
}

func platformEventResponseFor(event model.PlatformEvent, deliveryCount int64) platformEventResponse {
	detail := map[string]any{}
	if err := json.Unmarshal([]byte(event.DetailJSON), &detail); err != nil || detail == nil {
		detail = map[string]any{}
	}
	links := map[string]string{}
	if err := json.Unmarshal([]byte(event.LinksJSON), &links); err != nil || links == nil {
		links = map[string]string{}
	}
	links = platformEventLinks(event, links)
	return platformEventResponse{
		PlatformEvent: event,
		Detail:        detail,
		Links:         links,
		DeliveryCount: deliveryCount,
	}
}

func platformEventLinks(event model.PlatformEvent, links map[string]string) map[string]string {
	if event.Type != "build.failed" || event.ResourceType != "build" {
		return links
	}
	projectID := strings.TrimSpace(event.ProjectID)
	applicationID := strings.TrimSpace(event.ApplicationID)
	buildRunID := strings.TrimSpace(event.ResourceID)
	if projectID == "" || applicationID == "" || buildRunID == "" {
		return links
	}

	detailLink := fmt.Sprintf(
		"/projects/%s/apps/%s?tab=builds#buildRunId=%s",
		url.PathEscape(projectID),
		url.PathEscape(applicationID),
		url.QueryEscape(buildRunID),
	)
	for _, key := range []string{"build", "application"} {
		candidate := strings.TrimSpace(links[key])
		parsed, err := url.Parse(candidate)
		if candidate == "" || err != nil || !parsed.IsAbs() {
			continue
		}
		parsed.RawQuery = "tab=builds"
		parsed.Fragment = "buildRunId=" + url.QueryEscape(buildRunID)
		detailLink = parsed.String()
		break
	}
	links["build"] = detailLink
	links["primary"] = detailLink
	return links
}
