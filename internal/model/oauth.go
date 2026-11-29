package model

import (
	"strings"
	"time"
)

const (
	OAuthTokenEndpointAuthMethodNone              = "none"
	OAuthTokenEndpointAuthMethodClientSecretBasic = "client_secret_basic"
	OAuthTokenEndpointAuthMethodClientSecretPost  = "client_secret_post"

	OAuthRegistrationSourceManual  = "manual"
	OAuthRegistrationSourceDynamic = "dynamic"

	OAuthDefaultGrantTypesJSON = `["authorization_code","refresh_token"]`
)

type OAuthApplication struct {
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
	OwnerUserID             *string    `gorm:"index" json:"ownerUserId,omitempty"`
	RevokedAt               *time.Time `gorm:"index" json:"revokedAt"`
	ID                      string     `gorm:"primaryKey" json:"id"`
	Name                    string     `gorm:"not null" json:"name"`
	Description             string     `json:"description"`
	HomepageURL             string     `json:"homepageUrl"`
	LogoURL                 string     `json:"logoUrl"`
	ClientID                string     `gorm:"uniqueIndex;not null" json:"clientId"`
	ClientSecretHash        string     `gorm:"not null" json:"-"`
	TokenEndpointAuthMethod string     `gorm:"not null;default:client_secret_basic" json:"tokenEndpointAuthMethod"`
	RegistrationSource      string     `gorm:"not null;default:manual" json:"registrationSource"`
	GrantTypes              string     `gorm:"type:text;not null" json:"-"`
	RedirectURIs            string     `gorm:"type:text;not null" json:"-"`
	AllowedScopes           string     `gorm:"type:text;not null" json:"allowedScopes"`
	AccessTokenLifetimeDays int        `gorm:"not null;default:30" json:"accessTokenLifetimeDays"`
}

func (a OAuthApplication) EffectiveTokenEndpointAuthMethod() string {
	method := strings.TrimSpace(a.TokenEndpointAuthMethod)
	if method == "" {
		return OAuthTokenEndpointAuthMethodClientSecretBasic
	}
	return method
}

func (a OAuthApplication) IsPublicClient() bool {
	return a.EffectiveTokenEndpointAuthMethod() == OAuthTokenEndpointAuthMethodNone
}

func (OAuthApplication) TableName() string { return "oauth_applications" }

type OAuthGrant struct {
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	RevokedAt     *time.Time `gorm:"index" json:"revokedAt"`
	ID            string     `gorm:"primaryKey" json:"id"`
	ApplicationID string     `gorm:"index;not null" json:"applicationId"`
	UserID        string     `gorm:"index;not null" json:"userId"`
	Scope         string     `gorm:"type:text;not null" json:"scope"`
}

func (OAuthGrant) TableName() string { return "oauth_grants" }

type OAuthAuthorizationCode struct {
	ExpiresAt           time.Time  `gorm:"index;not null" json:"expiresAt"`
	CreatedAt           time.Time  `json:"createdAt"`
	GrantID             *string    `gorm:"index" json:"grantId,omitempty"`
	ConsumedAt          *time.Time `gorm:"index" json:"-"`
	ID                  string     `gorm:"primaryKey" json:"id"`
	ApplicationID       string     `gorm:"index;not null" json:"applicationId"`
	UserID              string     `gorm:"index;not null" json:"userId"`
	CodeHash            string     `gorm:"uniqueIndex;not null" json:"-"`
	RedirectURI         string     `gorm:"type:text;not null" json:"-"`
	Scope               string     `gorm:"type:text;not null" json:"scope"`
	CodeChallenge       string     `gorm:"not null" json:"-"`
	CodeChallengeMethod string     `gorm:"not null" json:"-"`
}

func (OAuthAuthorizationCode) TableName() string { return "oauth_authorization_codes" }

type OAuthRefreshToken struct {
	ExpiresAt     time.Time  `gorm:"index;not null" json:"expiresAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	ConsumedAt    *time.Time `gorm:"index" json:"-"`
	RevokedAt     *time.Time `gorm:"index" json:"-"`
	ID            string     `gorm:"primaryKey" json:"id"`
	ApplicationID string     `gorm:"index;not null" json:"applicationId"`
	GrantID       string     `gorm:"index;not null" json:"grantId"`
	FamilyID      string     `gorm:"index;not null;default:''" json:"-"`
	UserID        string     `gorm:"index;not null" json:"userId"`
	TokenHash     string     `gorm:"uniqueIndex;not null" json:"-"`
	Scope         string     `gorm:"type:text;not null" json:"scope"`
}

func (OAuthRefreshToken) TableName() string { return "oauth_refresh_tokens" }
