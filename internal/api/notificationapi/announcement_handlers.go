package notificationapi

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/announcement"
	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	announcementMaxTitleRunes   = 160
	announcementMaxSummaryRunes = 400
	announcementMaxContentBytes = 100 * 1024
	announcementMaxBannerRunes  = 240
	announcementMaxBanners      = 10
)

type announcementCreateInput struct {
	StartsAt          *time.Time `json:"startsAt"`
	EndsAt            *time.Time `json:"endsAt"`
	BannerDismissible *bool      `json:"bannerDismissible"`
	Title             string     `json:"title"`
	Summary           string     `json:"summary"`
	ContentMarkdown   string     `json:"contentMarkdown"`
	Tone              string     `json:"tone"`
	Status            string     `json:"status"`
	BannerText        string     `json:"bannerText"`
	BannerLinkURL     string     `json:"bannerLinkUrl"`
	Pinned            bool       `json:"pinned"`
	BannerEnabled     bool       `json:"bannerEnabled"`
}

type announcementUpdateInput struct {
	StartsAt          *time.Time `json:"startsAt"`
	EndsAt            *time.Time `json:"endsAt"`
	Title             *string    `json:"title"`
	Summary           *string    `json:"summary"`
	ContentMarkdown   *string    `json:"contentMarkdown"`
	Tone              *string    `json:"tone"`
	Status            *string    `json:"status"`
	BannerText        *string    `json:"bannerText"`
	BannerLinkURL     *string    `json:"bannerLinkUrl"`
	Pinned            *bool      `json:"pinned"`
	BannerEnabled     *bool      `json:"bannerEnabled"`
	BannerDismissible *bool      `json:"bannerDismissible"`
	ClearStartsAt     bool       `json:"clearStartsAt"`
	ClearEndsAt       bool       `json:"clearEndsAt"`
}

type announcementDeliverInput struct {
	DeliverInbox *bool    `json:"deliverInbox"`
	AudienceType string   `json:"audienceType"`
	UserIDs      []string `json:"userIds"`
	ChannelIDs   []string `json:"channelIds"`
}

func (h *Handler) ListAnnouncements(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	isAdmin := user.Role == authz.PlatformRoleAdmin
	pagination := transportapi.PaginationFromQueryWithSort(ctx, map[string]string{
		"publishedAt": "published_at",
		"updatedAt":   "updated_at",
		"createdAt":   "created_at",
	}, "publishedAt")
	query := h.host.DBFor(ctx).Model(&model.Announcement{})

	now := time.Now().UTC()
	if !isAdmin {
		query = query.Where("status = ? AND (starts_at IS NULL OR starts_at <= ?) AND (ends_at IS NULL OR ends_at >= ?)",
			model.AnnouncementStatusPublished, now, now)
	} else if status := strings.TrimSpace(ctx.Query("status")); status != "" && status != "all" {
		if !announcement.ValidStatus(status) {
			writeErrorCode(ctx, http.StatusBadRequest, "announcement.status_invalid", "invalid announcement status")
			return
		}
		query = query.Where("status = ?", status)
	}

	if tone := strings.TrimSpace(ctx.Query("tone")); tone != "" && tone != "all" {
		if !announcement.ValidTone(tone) {
			writeErrorCode(ctx, http.StatusBadRequest, "announcement.tone_invalid", "invalid announcement tone")
			return
		}
		query = query.Where("tone = ?", tone)
	}
	if search := strings.TrimSpace(ctx.Query("search")); search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(title) LIKE ? OR LOWER(summary) LIKE ? OR LOWER(banner_text) LIKE ?", pattern, pattern, pattern)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.list_failed", "failed to count announcements")
		return
	}

	orderClause := announcementSortOrder(pagination.SortBy, pagination.SortOrder)
	var items []model.Announcement
	if err := query.
		Order(orderClause).
		Offset(pagination.Offset()).
		Limit(pagination.PageSize).
		Find(&items).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.list_failed", "failed to list announcements")
		return
	}
	if items == nil {
		items = []model.Announcement{}
	}
	ctx.JSON(http.StatusOK, transportapi.PaginatedResponse(items, total, pagination))
}

func (h *Handler) ListActiveAnnouncementBanners(ctx *gin.Context) {
	if _, ok := h.host.CurrentUser(ctx); !ok {
		return
	}
	ctx.Header("Cache-Control", "no-store")
	now := time.Now().UTC()
	var items []model.Announcement
	if err := h.host.DBFor(ctx).
		Where("status = ? AND banner_enabled = ? AND (starts_at IS NULL OR starts_at <= ?) AND (ends_at IS NULL OR ends_at >= ?)",
			model.AnnouncementStatusPublished, true, now, now).
		Order("pinned DESC, published_at DESC NULLS LAST, created_at DESC, id DESC").
		Limit(announcementMaxBanners).
		Find(&items).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.banners_failed", "failed to list active banners")
		return
	}
	if items == nil {
		items = []model.Announcement{}
	}
	ctx.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) GetAnnouncement(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	isAdmin := user.Role == authz.PlatformRoleAdmin
	var item model.Announcement
	if err := h.host.DBFor(ctx).First(&item, "id = ?", strings.TrimSpace(ctx.Param("announcementId"))).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "announcement.not_found", "announcement not found")
			return
		}
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.load_failed", "failed to load announcement")
		return
	}
	if !isAdmin && !announcementVisibleAt(item, time.Now().UTC()) {
		writeErrorCode(ctx, http.StatusNotFound, "announcement.not_found", "announcement not found")
		return
	}
	ctx.JSON(http.StatusOK, item)
}

func (h *Handler) CreateAnnouncement(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	var input announcementCreateInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "announcement.invalid_payload", "invalid announcement payload")
		return
	}
	tone := strings.TrimSpace(input.Tone)
	if tone == "" {
		tone = model.AnnouncementToneInfo
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = model.AnnouncementStatusDraft
	}
	dismissible := true
	if input.BannerDismissible != nil {
		dismissible = *input.BannerDismissible
	}
	item := model.Announcement{
		ID:                id.New("ann"),
		Title:             strings.TrimSpace(input.Title),
		Summary:           strings.TrimSpace(input.Summary),
		ContentMarkdown:   strings.TrimSpace(input.ContentMarkdown),
		Tone:              tone,
		Status:            status,
		Pinned:            input.Pinned,
		BannerEnabled:     input.BannerEnabled,
		BannerText:        strings.TrimSpace(input.BannerText),
		BannerDismissible: dismissible,
		BannerLinkURL:     strings.TrimSpace(input.BannerLinkURL),
		StartsAt:          input.StartsAt,
		EndsAt:            input.EndsAt,
		CreatedBy:         user.ID,
		UpdatedBy:         user.ID,
	}
	if code, msg := validateAnnouncementModel(item); code != "" {
		writeErrorCode(ctx, http.StatusBadRequest, code, msg)
		return
	}
	if item.Status == model.AnnouncementStatusPublished {
		now := time.Now().UTC()
		item.PublishedAt = &now
	}
	if err := h.host.DBFor(ctx).Create(&item).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.create_failed", "failed to create announcement")
		return
	}
	h.host.AuditWithContext(user.ID, "announcement.create", item.ID, true, item.Status, ctx.Request.Context())
	ctx.JSON(http.StatusCreated, item)
}

func (h *Handler) UpdateAnnouncement(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	var item model.Announcement
	if err := h.host.DBFor(ctx).First(&item, "id = ?", strings.TrimSpace(ctx.Param("announcementId"))).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "announcement.not_found", "announcement not found")
			return
		}
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.load_failed", "failed to load announcement")
		return
	}
	var input announcementUpdateInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "announcement.invalid_payload", "invalid announcement payload")
		return
	}
	if input.Title != nil {
		item.Title = strings.TrimSpace(*input.Title)
	}
	if input.Summary != nil {
		item.Summary = strings.TrimSpace(*input.Summary)
	}
	if input.ContentMarkdown != nil {
		item.ContentMarkdown = strings.TrimSpace(*input.ContentMarkdown)
	}
	if input.Tone != nil {
		item.Tone = strings.TrimSpace(*input.Tone)
	}
	if input.Status != nil {
		nextStatus := strings.TrimSpace(*input.Status)
		if nextStatus == model.AnnouncementStatusPublished && item.PublishedAt == nil {
			now := time.Now().UTC()
			item.PublishedAt = &now
		}
		item.Status = nextStatus
	}
	if input.Pinned != nil {
		item.Pinned = *input.Pinned
	}
	if input.BannerEnabled != nil {
		item.BannerEnabled = *input.BannerEnabled
	}
	if input.BannerText != nil {
		item.BannerText = strings.TrimSpace(*input.BannerText)
	}
	if input.BannerDismissible != nil {
		item.BannerDismissible = *input.BannerDismissible
	}
	if input.BannerLinkURL != nil {
		item.BannerLinkURL = strings.TrimSpace(*input.BannerLinkURL)
	}
	if input.ClearStartsAt {
		item.StartsAt = nil
	} else if input.StartsAt != nil {
		item.StartsAt = input.StartsAt
	}
	if input.ClearEndsAt {
		item.EndsAt = nil
	} else if input.EndsAt != nil {
		item.EndsAt = input.EndsAt
	}
	item.UpdatedBy = user.ID

	if code, msg := validateAnnouncementModel(item); code != "" {
		writeErrorCode(ctx, http.StatusBadRequest, code, msg)
		return
	}
	if err := h.host.DBFor(ctx).Save(&item).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.update_failed", "failed to update announcement")
		return
	}
	h.host.AuditWithContext(user.ID, "announcement.update", item.ID, true, item.Status, ctx.Request.Context())
	ctx.JSON(http.StatusOK, item)
}

func (h *Handler) DeleteAnnouncement(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	announcementID := strings.TrimSpace(ctx.Param("announcementId"))
	result := h.host.DBFor(ctx).Delete(&model.Announcement{}, "id = ?", announcementID)
	if result.Error != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.delete_failed", "failed to delete announcement")
		return
	}
	if result.RowsAffected == 0 {
		writeErrorCode(ctx, http.StatusNotFound, "announcement.not_found", "announcement not found")
		return
	}
	h.host.AuditWithContext(user.ID, "announcement.delete", announcementID, true, "", ctx.Request.Context())
	ctx.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *Handler) DeliverAnnouncement(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	db := h.host.DBFor(ctx)
	var item model.Announcement
	if err := db.First(&item, "id = ?", strings.TrimSpace(ctx.Param("announcementId"))).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "announcement.not_found", "announcement not found")
			return
		}
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.load_failed", "failed to load announcement")
		return
	}
	if item.Status != model.AnnouncementStatusPublished {
		writeErrorCode(ctx, http.StatusBadRequest, "announcement.not_published", "only published announcements can be delivered")
		return
	}

	var input announcementDeliverInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "announcement.invalid_payload", "invalid delivery payload")
		return
	}
	deliverInbox := true
	if input.DeliverInbox != nil {
		deliverInbox = *input.DeliverInbox
	}
	userIDs := dedupeTrimmedStrings(input.UserIDs)
	channelIDs := dedupeTrimmedStrings(input.ChannelIDs)
	audienceType := strings.TrimSpace(input.AudienceType)
	if !deliverInbox {
		audienceType = model.AnnouncementAudienceChannelsOnly
		userIDs = nil
	} else if audienceType == "" {
		audienceType = model.AnnouncementAudienceAllUsers
	}

	if !deliverInbox && len(channelIDs) == 0 {
		writeErrorCode(ctx, http.StatusBadRequest, "announcement.delivery_target_required", "select inbox recipients or external notification channels")
		return
	}
	if deliverInbox {
		switch audienceType {
		case model.AnnouncementAudienceAllUsers:
			userIDs = nil
		case model.AnnouncementAudienceSelectedUsers:
			if len(userIDs) == 0 {
				writeErrorCode(ctx, http.StatusBadRequest, "announcement.delivery_users_required", "select at least one user")
				return
			}
		default:
			writeErrorCode(ctx, http.StatusBadRequest, "announcement.audience_invalid", "invalid audience type")
			return
		}
	}

	if len(channelIDs) > 0 {
		var validCount int64
		if err := db.Model(&model.NotificationChannel{}).
			Where("id IN ? AND owner_user_id = ? AND scope = ? AND enabled = ?", channelIDs, "", "global", true).
			Count(&validCount).Error; err != nil {
			writeErrorCode(ctx, http.StatusInternalServerError, "announcement.deliver_failed", "failed to validate channels")
			return
		}
		if int(validCount) != len(channelIDs) {
			writeErrorCode(ctx, http.StatusBadRequest, "announcement.channel_invalid", "one or more selected channels are unavailable")
			return
		}
	}

	delivery := model.AnnouncementDelivery{
		ID:                id.New("anndlv"),
		AnnouncementID:    item.ID,
		AudienceType:      audienceType,
		TargetUserIDsJSON: notification.EncodeStringList(userIDs),
		DeliverInbox:      deliverInbox,
		ChannelIDsJSON:    notification.EncodeStringList(channelIDs),
		Status:            model.AnnouncementDeliveryStatusQueued,
		TriggeredBy:       user.ID,
	}
	if err := db.Create(&delivery).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.deliver_failed", "failed to create delivery record")
		return
	}

	if enqueuer := h.host.AnnouncementDeliveryEnqueuer(); enqueuer != nil {
		if _, err := enqueuer.EnqueueAnnouncementDeliver(ctx.Request.Context(), tasks.AnnouncementDeliverPayload{
			DeliveryID: delivery.ID,
			ActorID:    user.ID,
		}); err != nil {
			now := time.Now().UTC()
			_ = db.Model(&model.AnnouncementDelivery{}).
				Where("id = ?", delivery.ID).
				Updates(map[string]any{
					"status":        model.AnnouncementDeliveryStatusFailed,
					"error_message": err.Error(),
					"completed_at":  &now,
				}).Error
			h.host.AuditWithContext(user.ID, "announcement.deliver", item.ID, false, err.Error(), ctx.Request.Context())
			writeErrorCode(ctx, http.StatusInternalServerError, "announcement.deliver_enqueue_failed", "failed to enqueue announcement delivery")
			return
		}
		h.host.AuditWithContext(user.ID, "announcement.deliver", item.ID, true, delivery.ID, ctx.Request.Context())
		ctx.JSON(http.StatusAccepted, delivery)
		return
	}

	executed, err := announcement.Deliver(
		ctx.Request.Context(),
		db,
		h.host.Secrets(),
		h.host.PublicBaseURL(),
		delivery.ID,
		defaultInboxBroker.Notify,
	)
	if err != nil {
		h.host.AuditWithContext(user.ID, "announcement.deliver", item.ID, false, err.Error(), ctx.Request.Context())
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.deliver_failed", err.Error())
		return
	}
	h.host.AuditWithContext(user.ID, "announcement.deliver", item.ID, true, executed.ID, ctx.Request.Context())
	ctx.JSON(http.StatusAccepted, executed)
}

func (h *Handler) ListAnnouncementDeliveries(ctx *gin.Context) {
	if _, ok := h.host.CurrentUser(ctx); !ok {
		return
	}
	if !h.host.RequirePlatformAdmin(ctx) {
		return
	}
	announcementID := strings.TrimSpace(ctx.Param("announcementId"))
	var items []model.AnnouncementDelivery
	if err := h.host.DBFor(ctx).
		Where("announcement_id = ?", announcementID).
		Order("created_at DESC, id DESC").
		Limit(50).
		Find(&items).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "announcement.deliveries_failed", "failed to list deliveries")
		return
	}
	if items == nil {
		items = []model.AnnouncementDelivery{}
	}
	ctx.JSON(http.StatusOK, gin.H{"items": items})
}

func validateAnnouncementModel(item model.Announcement) (string, string) {
	if item.Title == "" {
		return "announcement.title_required", "title is required"
	}
	if len([]rune(item.Title)) > announcementMaxTitleRunes {
		return "announcement.title_too_long", "title is too long"
	}
	if len([]rune(item.Summary)) > announcementMaxSummaryRunes {
		return "announcement.summary_too_long", "summary is too long"
	}
	if len(item.ContentMarkdown) > announcementMaxContentBytes {
		return "announcement.content_too_long", "content is too long"
	}
	if len([]rune(item.BannerText)) > announcementMaxBannerRunes {
		return "announcement.banner_text_too_long", "banner text is too long"
	}
	if !announcement.ValidTone(item.Tone) {
		return "announcement.tone_invalid", "invalid announcement tone"
	}
	if !announcement.ValidStatus(item.Status) {
		return "announcement.status_invalid", "invalid announcement status"
	}
	if item.StartsAt != nil && item.EndsAt != nil && item.EndsAt.Before(*item.StartsAt) {
		return "announcement.schedule_invalid", "endsAt must be after startsAt"
	}
	if item.BannerLinkURL != "" && !validBannerLinkURL(item.BannerLinkURL) {
		return "announcement.banner_link_invalid", "banner link must be an internal path or https URL"
	}
	return "", ""
}

func validBannerLinkURL(raw string) bool {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		return true
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return parsed.Scheme == "https" && parsed.Host != ""
}

func announcementVisibleAt(item model.Announcement, now time.Time) bool {
	if item.Status != model.AnnouncementStatusPublished {
		return false
	}
	if item.StartsAt != nil && item.StartsAt.After(now) {
		return false
	}
	if item.EndsAt != nil && item.EndsAt.Before(now) {
		return false
	}
	return true
}

func announcementSortOrder(sortBy, sortOrder string) string {
	dir := "DESC"
	if strings.EqualFold(sortOrder, "asc") {
		dir = "ASC"
	}
	switch sortBy {
	case "updatedAt":
		return "pinned DESC, updated_at " + dir + ", id DESC"
	case "createdAt":
		return "pinned DESC, created_at " + dir + ", id DESC"
	default:
		return "pinned DESC, published_at " + dir + " NULLS LAST, created_at " + dir + ", id DESC"
	}
}

func dedupeTrimmedStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}
