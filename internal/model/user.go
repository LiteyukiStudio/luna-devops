package model

import (
	"time"

	"gorm.io/gorm"
)

type User struct {
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	DeletedAt        gorm.DeletedAt `gorm:"index" json:"-"`
	ID               string         `gorm:"primaryKey" json:"id"`
	Email            string         `gorm:"uniqueIndex;not null" json:"email"`
	Name             string         `gorm:"not null" json:"name"`
	AvatarURL        string         `json:"avatarUrl"`
	Role             string         `gorm:"not null;default:user" json:"role"`
	Language         string         `gorm:"not null;default:zh-CN" json:"language"`
	BrandColorPreset string         `gorm:"not null;default:''" json:"brandColorPreset"`
	Password         string         `json:"-"`
	Disabled         bool           `gorm:"not null;default:false" json:"disabled"`
}

type AuthRegistrationSettings struct {
	CreatedAt                     time.Time `json:"createdAt"`
	UpdatedAt                     time.Time `json:"updatedAt"`
	ID                            string    `gorm:"primaryKey" json:"id"`
	AllowEmailRegistration        bool      `gorm:"not null;default:false" json:"allowEmailRegistration"`
	AllowOIDCRegistration         bool      `gorm:"column:allow_oidc_registration;not null;default:true" json:"allowOidcRegistration"`
	AllowExternalIdentityPassword bool      `gorm:"not null;default:false" json:"allowExternalIdentityPassword"`
}

type EmailRegistrationChallenge struct {
	ExpiresAt  time.Time  `gorm:"index;not null" json:"expiresAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
	ConsumedAt *time.Time `gorm:"index" json:"-"`
	ID         string     `gorm:"primaryKey" json:"id"`
	Email      string     `gorm:"index;not null" json:"email"`
	CodeHash   string     `gorm:"not null" json:"-"`
	Language   string     `gorm:"not null;default:zh-CN" json:"language"`
	Attempts   int        `gorm:"not null;default:0" json:"attempts"`
}

type UserSession struct {
	ExpiresAt              time.Time  `gorm:"index;not null" json:"expiresAt"`
	CreatedAt              time.Time  `json:"createdAt"`
	UpdatedAt              time.Time  `json:"updatedAt"`
	PrimaryAuthenticatedAt *time.Time `gorm:"index" json:"-"`
	ID                     string     `gorm:"primaryKey" json:"id"`
	UserID                 string     `gorm:"index;not null" json:"userId"`
	ImpersonatorID         string     `gorm:"index" json:"impersonatorId"`
	TokenHash              string     `gorm:"uniqueIndex;not null" json:"-"`
}

const (
	AccessTokenSourcePersonal = "personal"
	AccessTokenSourceOAuth    = "oauth"
)

type AccessToken struct {
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	ExpiresAt          *time.Time `json:"expiresAt"`
	RevokedAt          *time.Time `json:"revokedAt"`
	ID                 string     `gorm:"primaryKey" json:"id"`
	UserID             string     `gorm:"index" json:"userId"`
	Name               string     `gorm:"not null" json:"name"`
	Scope              string     `gorm:"not null" json:"scope"`
	TokenHash          string     `gorm:"uniqueIndex;not null" json:"-"`
	Source             string     `gorm:"index;not null;default:personal" json:"source"`
	OAuthApplicationID string     `gorm:"column:oauth_application_id;index" json:"oauthApplicationId,omitempty"`
	OAuthGrantID       string     `gorm:"column:oauth_grant_id;index" json:"oauthGrantId,omitempty"`
	OAuthFamilyID      string     `gorm:"column:oauth_family_id;not null;default:''" json:"-"`
}
