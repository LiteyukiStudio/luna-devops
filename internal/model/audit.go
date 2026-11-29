package model

import "time"

type AuditLog struct {
	CreatedAt time.Time `json:"createdAt"`
	Metadata  *string   `gorm:"type:jsonb" json:"metadata,omitempty"`
	ID        string    `gorm:"primaryKey" json:"id"`
	UserID    string    `gorm:"index" json:"userId"`
	Action    string    `gorm:"index;not null" json:"action"`
	Resource  string    `gorm:"index;not null" json:"resource"`
	Message   string    `json:"message"`
	Success   bool      `gorm:"not null" json:"success"`
}
