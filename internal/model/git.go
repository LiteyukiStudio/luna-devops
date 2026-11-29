package model

import (
	"gorm.io/gorm"
	"time"
)

type GitProvider struct {
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
	ID              string         `gorm:"primaryKey" json:"id"`
	Type            string         `gorm:"not null" json:"type"`
	Name            string         `gorm:"not null" json:"name"`
	BaseURL         string         `gorm:"not null" json:"baseUrl"`
	Scope           string         `gorm:"not null;default:user" json:"scope"`
	OwnerRef        string         `gorm:"index" json:"ownerRef"`
	AuthType        string         `gorm:"not null;default:oauth" json:"authType"`
	ClientID        string         `json:"clientId"`
	ClientSecretRef string         `json:"clientSecretRef"`
	ProjectIDs      []string       `gorm:"-" json:"projectIds"`
	Enabled         bool           `gorm:"not null;default:true" json:"enabled"`
}

type GitAccount struct {
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
	ExpiresAt       *time.Time     `json:"expiresAt"`
	ObservedAt      *time.Time     `gorm:"-" json:"observedAt,omitempty"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
	ID              string         `gorm:"primaryKey" json:"id"`
	UserID          string         `gorm:"index;not null" json:"userId"`
	ProviderID      string         `gorm:"index;not null" json:"providerId"`
	Scope           string         `gorm:"not null;default:user" json:"scope"`
	OwnerRef        string         `gorm:"index" json:"ownerRef"`
	ExternalUserID  string         `json:"externalUserId"`
	Username        string         `gorm:"not null" json:"username"`
	AvatarURL       string         `json:"avatarUrl"`
	AccessTokenRef  string         `json:"accessTokenRef"`
	RefreshTokenRef string         `json:"refreshTokenRef"`
	Scopes          string         `json:"scopes"`
	Status          string         `gorm:"-" json:"status"`
	ObservationCode string         `gorm:"-" json:"observationCode,omitempty"`
	ProjectIDs      []string       `gorm:"-" json:"projectIds"`
}

type RepositoryBinding struct {
	CreatedAt              time.Time      `json:"createdAt"`
	UpdatedAt              time.Time      `json:"updatedAt"`
	WebhookObservedAt      *time.Time     `gorm:"-" json:"webhookObservedAt,omitempty"`
	LastWebhookAt          *time.Time     `json:"lastWebhookAt"`
	DeletedAt              gorm.DeletedAt `gorm:"index" json:"-"`
	ID                     string         `gorm:"primaryKey" json:"id"`
	ProjectID              string         `gorm:"index;not null" json:"projectId"`
	ApplicationID          string         `gorm:"index;not null" json:"applicationId"`
	GitProviderID          string         `gorm:"index;not null" json:"gitProviderId"`
	GitAccountID           string         `gorm:"index;not null" json:"gitAccountId"`
	Owner                  string         `gorm:"not null" json:"owner"`
	Repo                   string         `gorm:"not null" json:"repo"`
	CloneURL               string         `gorm:"not null" json:"cloneUrl"`
	DefaultBranch          string         `gorm:"not null;default:main" json:"defaultBranch"`
	WebhookStatus          string         `gorm:"-" json:"webhookStatus"`
	WebhookObservationCode string         `gorm:"-" json:"webhookObservationCode,omitempty"`
	WebhookID              string         `json:"webhookId"`
	WebhookSecret          string         `json:"-"`
	CredentialRef          string         `json:"credentialRef"`
	LastEvent              string         `json:"lastEvent"`
	LastCommitSHA          string         `json:"lastCommitSha"`
	WebhookEnabled         bool           `gorm:"not null;default:true" json:"webhookEnabled"`
}
