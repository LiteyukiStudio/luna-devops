package model

import "time"

type PlatformMailSettings struct {
	CreatedAt                    time.Time `json:"createdAt"`
	UpdatedAt                    time.Time `json:"updatedAt"`
	ID                           string    `gorm:"primaryKey" json:"id"`
	Host                         string    `gorm:"not null;default:''" json:"host"`
	Security                     string    `gorm:"not null;default:starttls" json:"security"`
	Username                     string    `gorm:"not null;default:''" json:"username"`
	PasswordRef                  string    `gorm:"not null;default:''" json:"-"`
	FromAddress                  string    `gorm:"not null;default:''" json:"fromAddress"`
	FromName                     string    `gorm:"not null;default:'Luna DevOps'" json:"fromName"`
	Port                         int       `gorm:"not null;default:587" json:"port"`
	PersonalEmailCooldownSeconds int       `gorm:"not null;default:60" json:"personalEmailCooldownSeconds"`
}
