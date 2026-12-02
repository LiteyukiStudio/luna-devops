package model

import "time"

type PlatformExternalCertSettings struct {
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
	ID                   string    `gorm:"primaryKey" json:"id"`
	BaseURL              string    `gorm:"not null;default:''" json:"baseUrl"`
	SigningSecretRef     string    `gorm:"not null;default:''" json:"-"`
	TimeoutSeconds       int       `gorm:"not null;default:5" json:"timeoutSeconds"`
	CooldownSeconds      int       `gorm:"not null;default:60" json:"cooldownSeconds"`
	ForceCooldownSeconds int       `gorm:"not null;default:300" json:"forceCooldownSeconds"`
	Enabled              bool      `gorm:"not null;default:false" json:"enabled"`
}
