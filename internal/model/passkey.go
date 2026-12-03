package model

import "time"

type UserPasskey struct {
	CreatedAt       time.Time  `json:"createdAt"`
	UpdatedAt       time.Time  `json:"updatedAt"`
	LastUsedAt      *time.Time `json:"lastUsedAt"`
	ID              string     `gorm:"primaryKey" json:"id"`
	UserID          string     `gorm:"index;not null" json:"userId"`
	Name            string     `gorm:"not null" json:"name"`
	AttestationType string     `gorm:"not null;default:none" json:"-"`
	TransportsJSON  string     `gorm:"type:jsonb;not null;default:'[]'" json:"-"`
	CredentialID    []byte     `gorm:"uniqueIndex;not null" json:"-"`
	PublicKey       []byte     `gorm:"not null" json:"-"`
	AAGUID          []byte     `gorm:"column:aaguid" json:"-"`
	SignCount       uint32     `gorm:"not null;default:0" json:"-"`
	BackupEligible  bool       `gorm:"not null;default:false" json:"backupEligible"`
	BackupState     bool       `gorm:"not null;default:false" json:"backupState"`
}
