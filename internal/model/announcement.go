package model

import "time"

const (
	AnnouncementToneInfo    = "info"
	AnnouncementToneWarning = "warning"
	AnnouncementToneDanger  = "danger"
	AnnouncementTonePromo   = "promo"

	AnnouncementStatusDraft     = "draft"
	AnnouncementStatusPublished = "published"
	AnnouncementStatusArchived  = "archived"

	AnnouncementAudienceAllUsers      = "all_users"
	AnnouncementAudienceSelectedUsers = "selected_users"
	AnnouncementAudienceChannelsOnly  = "channels_only"

	AnnouncementDeliveryStatusQueued        = "queued"
	AnnouncementDeliveryStatusSending       = "sending"
	AnnouncementDeliveryStatusSucceeded     = "succeeded"
	AnnouncementDeliveryStatusPartialFailed = "partial_failed"
	AnnouncementDeliveryStatusFailed        = "failed"
)

type Announcement struct {
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	StartsAt          *time.Time `json:"startsAt"`
	EndsAt            *time.Time `json:"endsAt"`
	PublishedAt       *time.Time `json:"publishedAt"`
	ID                string     `gorm:"primaryKey" json:"id"`
	Title             string     `gorm:"not null" json:"title"`
	Summary           string     `gorm:"not null;default:''" json:"summary"`
	ContentMarkdown   string     `gorm:"not null;default:''" json:"contentMarkdown"`
	Tone              string     `gorm:"not null;default:info" json:"tone"`
	Status            string     `gorm:"not null;default:draft" json:"status"`
	BannerText        string     `gorm:"not null;default:''" json:"bannerText"`
	BannerLinkURL     string     `gorm:"not null;default:''" json:"bannerLinkUrl"`
	CreatedBy         string     `gorm:"not null;default:''" json:"createdBy"`
	UpdatedBy         string     `gorm:"not null;default:''" json:"updatedBy"`
	Pinned            bool       `gorm:"not null;default:false" json:"pinned"`
	BannerEnabled     bool       `gorm:"not null;default:false" json:"bannerEnabled"`
	BannerDismissible bool       `gorm:"not null;default:true" json:"bannerDismissible"`
}

type AnnouncementDelivery struct {
	CreatedAt             time.Time  `json:"createdAt"`
	CompletedAt           *time.Time `json:"completedAt"`
	ID                    string     `gorm:"primaryKey" json:"id"`
	AnnouncementID        string     `gorm:"index;not null" json:"announcementId"`
	AudienceType          string     `gorm:"not null" json:"audienceType"`
	TargetUserIDsJSON     string     `gorm:"type:jsonb;not null;default:'[]'" json:"targetUserIdsJson"`
	ChannelIDsJSON        string     `gorm:"type:jsonb;not null;default:'[]'" json:"channelIdsJson"`
	Status                string     `gorm:"not null;default:queued" json:"status"`
	ErrorMessage          string     `gorm:"not null;default:''" json:"errorMessage"`
	TriggeredBy           string     `gorm:"not null;default:''" json:"triggeredBy"`
	InboxRecipientCount   int        `gorm:"not null;default:0" json:"inboxRecipientCount"`
	InboxDeliveredCount   int        `gorm:"not null;default:0" json:"inboxDeliveredCount"`
	ChannelTotalCount     int        `gorm:"not null;default:0" json:"channelTotalCount"`
	ChannelDeliveredCount int        `gorm:"not null;default:0" json:"channelDeliveredCount"`
	DeliverInbox          bool       `gorm:"not null;default:true" json:"deliverInbox"`
}
