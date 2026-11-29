package model

import (
	"time"

	"gorm.io/gorm"
)

type AuthProvider struct {
	CreatedAt       time.Time      `json:"createdAt"`
	UpdatedAt       time.Time      `json:"updatedAt"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
	ID              string         `gorm:"primaryKey" json:"id"`
	Type            string         `gorm:"not null" json:"type"`
	Name            string         `gorm:"not null" json:"name"`
	IssuerURL       string         `gorm:"not null" json:"issuerUrl"`
	ClientID        string         `gorm:"not null" json:"clientId"`
	ClientSecretRef string         `json:"clientSecretRef"`
	Scopes          string         `gorm:"not null;default:openid profile email" json:"scopes"`
	GroupClaim      string         `gorm:"not null;default:groups" json:"groupClaim"`
	EmailClaim      string         `gorm:"not null;default:email" json:"emailClaim"`
	UsernameClaim   string         `gorm:"not null;default:preferred_username" json:"usernameClaim"`
	Enabled         bool           `gorm:"not null;default:true" json:"enabled"`
	IsDefault       bool           `gorm:"not null;default:false" json:"isDefault"`
}

type ExternalIdentity struct {
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	LastLoginAt   *time.Time `json:"lastLoginAt"`
	ID            string     `gorm:"primaryKey" json:"id"`
	UserID        string     `gorm:"index:idx_external_identities_user_provider,unique;not null" json:"userId"`
	ProviderID    string     `gorm:"index:idx_external_identities_provider_subject,unique;index:idx_external_identities_user_provider,unique;not null" json:"providerId"`
	Subject       string     `gorm:"index:idx_external_identities_provider_subject,unique;not null" json:"subject"`
	Email         string     `json:"email"`
	Username      string     `json:"username"`
	EmailVerified bool       `gorm:"not null;default:false" json:"emailVerified"`
}

type AuthAdmissionPolicy struct {
	CreatedAt                time.Time `json:"createdAt"`
	UpdatedAt                time.Time `json:"updatedAt"`
	ID                       string    `gorm:"primaryKey" json:"id"`
	AllowedEmailDomains      string    `json:"allowedEmailDomains"`
	AllowedOIDCGroups        string    `gorm:"column:allowed_oidc_groups" json:"allowedOidcGroups"`
	InvitedEmails            string    `json:"invitedEmails"`
	DefaultRole              string    `gorm:"not null;default:user" json:"defaultRole"`
	AllowLocalLogin          bool      `gorm:"not null;default:true" json:"allowLocalLogin"`
	AllowOIDCLogin           bool      `gorm:"column:allow_oidc_login;not null;default:true" json:"allowOidcLogin"`
	RequireVerifiedOIDCEmail bool      `gorm:"column:require_verified_oidc_email;not null;default:true" json:"requireVerifiedOidcEmail"`
}
