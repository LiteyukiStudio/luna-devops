package announcement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LiteyukiStudio/devops/internal/inbox"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"gorm.io/gorm"
)

const (
	InboxAnnouncementTitleKey   = "inbox.system.announcement.title"
	InboxAnnouncementContentKey = "inbox.system.announcement.content"
	AnnouncementEventType       = "announcement.published"
	maxSummaryExcerptRunes      = 180
)

type InboxNotifier func(userID, messageID string)

func ValidTone(tone string) bool {
	switch strings.TrimSpace(tone) {
	case model.AnnouncementToneInfo, model.AnnouncementToneWarning, model.AnnouncementToneDanger, model.AnnouncementTonePromo:
		return true
	default:
		return false
	}
}

func ValidStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case model.AnnouncementStatusDraft, model.AnnouncementStatusPublished, model.AnnouncementStatusArchived:
		return true
	default:
		return false
	}
}

func SummaryExcerpt(summary, contentMarkdown string) string {
	trimmed := strings.TrimSpace(summary)
	if trimmed != "" {
		return truncateRunes(trimmed, maxSummaryExcerptRunes)
	}
	plain := strings.TrimSpace(contentMarkdown)
	plain = strings.ReplaceAll(plain, "\r\n", "\n")
	lines := strings.Split(plain, "\n")
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		cleaned := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#>*- "))
		if cleaned != "" {
			parts = append(parts, cleaned)
		}
		if len(parts) >= 2 {
			break
		}
	}
	return truncateRunes(strings.Join(parts, " "), maxSummaryExcerptRunes)
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:limit])) + "…"
}

func toneToInboxPriority(tone string) string {
	switch strings.TrimSpace(tone) {
	case model.AnnouncementToneDanger:
		return inbox.PriorityCritical
	case model.AnnouncementToneWarning:
		return inbox.PriorityHigh
	default:
		return inbox.PriorityNormal
	}
}

func toneToNotificationSeverity(tone string) string {
	switch strings.TrimSpace(tone) {
	case model.AnnouncementToneDanger:
		return notification.SeverityError
	case model.AnnouncementToneWarning:
		return notification.SeverityWarning
	default:
		return notification.SeverityInfo
	}
}

func Deliver(
	ctx context.Context,
	db *gorm.DB,
	secrets notification.SecretResolver,
	publicBaseURL string,
	deliveryID string,
	notifyInbox InboxNotifier,
) (delivery model.AnnouncementDelivery, err error) {
	ctx, end := telemetry.StartOperation(ctx, "announcement", "deliver",
		attribute.String("announcement.delivery_id", strings.TrimSpace(deliveryID)),
	)
	defer func() {
		end(err)
	}()

	if db == nil {
		return model.AnnouncementDelivery{}, errors.New("database is required")
	}
	db = db.WithContext(ctx)
	if err = db.First(&delivery, "id = ?", strings.TrimSpace(deliveryID)).Error; err != nil {
		return model.AnnouncementDelivery{}, err
	}
	if delivery.Status == model.AnnouncementDeliveryStatusSucceeded ||
		delivery.Status == model.AnnouncementDeliveryStatusPartialFailed ||
		delivery.Status == model.AnnouncementDeliveryStatusFailed {
		return delivery, nil
	}

	var item model.Announcement
	if err = db.First(&item, "id = ?", delivery.AnnouncementID).Error; err != nil {
		return finishDeliveryFailure(db, delivery, err)
	}

	if err = db.Model(&model.AnnouncementDelivery{}).
		Where("id = ?", delivery.ID).
		Update("status", model.AnnouncementDeliveryStatusSending).Error; err != nil {
		return model.AnnouncementDelivery{}, err
	}
	delivery.Status = model.AnnouncementDeliveryStatusSending

	var errMessages []string
	excerpt := SummaryExcerpt(item.Summary, item.ContentMarkdown)

	if delivery.DeliverInbox {
		userIDs, resolveErr := resolveTargetUserIDs(db, delivery)
		if resolveErr != nil {
			errMessages = append(errMessages, "resolve recipients: "+resolveErr.Error())
		} else {
			delivery.InboxRecipientCount = len(userIDs)
			inboxSvc := inbox.NewService(db)
			priority := toneToInboxPriority(item.Tone)
			deepLink := "/announcements/" + item.ID
			for _, userID := range userIDs {
				msg, created, pubErr := inboxSvc.Publish(ctx, inbox.PublishInput{
					RecipientUserID: userID,
					Type:            AnnouncementEventType,
					Category:        inbox.CategorySystem,
					Priority:        priority,
					ActorID:         delivery.TriggeredBy,
					ResourceType:    "announcement",
					ResourceID:      item.ID,
					TitleKey:        InboxAnnouncementTitleKey,
					ContentKey:      InboxAnnouncementContentKey,
					Params: map[string]any{
						"message": strings.TrimSpace(item.Title + "\n" + excerpt),
						"title":   item.Title,
						"summary": excerpt,
					},
					DeepLink: deepLink,
					GroupKey: "announcement:" + item.ID,
					DedupKey: fmt.Sprintf("announcement:%s:delivery:%s:user:%s", item.ID, delivery.ID, userID),
				})
				if pubErr != nil {
					errMessages = append(errMessages, "inbox("+userID+"): "+pubErr.Error())
					continue
				}
				delivery.InboxDeliveredCount++
				if created && notifyInbox != nil {
					notifyInbox(userID, msg.ID)
				}
			}
		}
	}

	channelIDs := decodeStringList(delivery.ChannelIDsJSON)
	if len(channelIDs) > 0 {
		var channels []model.NotificationChannel
		if qErr := db.Where("id IN ? AND owner_user_id = ? AND scope = ? AND enabled = ?", channelIDs, "", "global", true).
			Order("created_at ASC, id ASC").
			Find(&channels).Error; qErr != nil {
			errMessages = append(errMessages, "load channels: "+qErr.Error())
		} else {
			delivery.ChannelTotalCount = len(channels)
			registry := notification.DefaultRegistry()
			announcementURL := "/announcements/" + item.ID
			if base := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/"); base != "" {
				announcementURL = base + announcementURL
			}
			bodyText := strings.TrimSpace(item.ContentMarkdown)
			if bodyText == "" {
				bodyText = excerpt
			}
			event := notification.Event{
				ID:         delivery.ID,
				Type:       AnnouncementEventType,
				Severity:   toneToNotificationSeverity(item.Tone),
				Message:    strings.TrimSpace(item.Title + "\n\n" + excerpt),
				Links:      map[string]string{"announcement": announcementURL},
				OccurredAt: time.Now().UTC(),
			}
			tmpl := notification.Template{
				Subject: item.Title,
				Body:    bodyText,
			}
			for _, channel := range channels {
				adapter, aErr := registry.Adapter(channel.AdapterKind)
				if aErr != nil {
					errMessages = append(errMessages, channel.Name+": "+aErr.Error())
					continue
				}
				rendered, rErr := adapter.Render(ctx, event, tmpl, json.RawMessage(channel.ConfigJSON), json.RawMessage(channel.SecretRefsJSON), secrets, "")
				if rErr != nil {
					errMessages = append(errMessages, channel.Name+": "+rErr.Error())
					continue
				}
				sendCtx := notification.WithEgressPolicy(ctx, notification.EgressPolicyForScope(channel.Scope))
				if _, sErr := adapter.Send(sendCtx, json.RawMessage(channel.ConfigJSON), json.RawMessage(channel.SecretRefsJSON), rendered, secrets); sErr != nil {
					errMessages = append(errMessages, channel.Name+": "+sErr.Error())
					continue
				}
				delivery.ChannelDeliveredCount++
			}
		}
	}

	now := time.Now().UTC()
	delivery.CompletedAt = &now
	totalDelivered := delivery.InboxDeliveredCount + delivery.ChannelDeliveredCount
	if len(errMessages) == 0 {
		delivery.Status = model.AnnouncementDeliveryStatusSucceeded
	} else if totalDelivered > 0 {
		delivery.Status = model.AnnouncementDeliveryStatusPartialFailed
		delivery.ErrorMessage = truncateRunes(strings.Join(errMessages, "; "), 500)
	} else {
		delivery.Status = model.AnnouncementDeliveryStatusFailed
		delivery.ErrorMessage = truncateRunes(strings.Join(errMessages, "; "), 500)
	}

	if err = db.Model(&model.AnnouncementDelivery{}).
		Where("id = ?", delivery.ID).
		Updates(map[string]any{
			"status":                  delivery.Status,
			"inbox_recipient_count":   delivery.InboxRecipientCount,
			"inbox_delivered_count":   delivery.InboxDeliveredCount,
			"channel_total_count":     delivery.ChannelTotalCount,
			"channel_delivered_count": delivery.ChannelDeliveredCount,
			"error_message":           delivery.ErrorMessage,
			"completed_at":            delivery.CompletedAt,
		}).Error; err != nil {
		return model.AnnouncementDelivery{}, err
	}
	return delivery, nil
}

func finishDeliveryFailure(db *gorm.DB, delivery model.AnnouncementDelivery, cause error) (model.AnnouncementDelivery, error) {
	now := time.Now().UTC()
	delivery.Status = model.AnnouncementDeliveryStatusFailed
	delivery.ErrorMessage = truncateRunes(cause.Error(), 500)
	delivery.CompletedAt = &now
	_ = db.Model(&model.AnnouncementDelivery{}).
		Where("id = ?", delivery.ID).
		Updates(map[string]any{
			"status":        delivery.Status,
			"error_message": delivery.ErrorMessage,
			"completed_at":  delivery.CompletedAt,
		}).Error
	return delivery, cause
}

func resolveTargetUserIDs(db *gorm.DB, delivery model.AnnouncementDelivery) ([]string, error) {
	if delivery.AudienceType == model.AnnouncementAudienceSelectedUsers {
		requested := decodeStringList(delivery.TargetUserIDsJSON)
		if len(requested) == 0 {
			return nil, nil
		}
		var ids []string
		if err := db.Model(&model.User{}).
			Where("id IN ? AND disabled = ?", requested, false).
			Order("id ASC").
			Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		return ids, nil
	}
	if delivery.AudienceType == model.AnnouncementAudienceAllUsers {
		var ids []string
		if err := db.Model(&model.User{}).
			Where("disabled = ?", false).
			Order("id ASC").
			Pluck("id", &ids).Error; err != nil {
			return nil, err
		}
		return ids, nil
	}
	return nil, nil
}

func decodeStringList(raw string) []string {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil
	}
	return values
}
