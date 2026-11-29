package model

import (
	"time"

	"gorm.io/gorm"
)

type Project struct {
	CreatedAt              time.Time      `json:"createdAt"`
	UpdatedAt              time.Time      `json:"updatedAt"`
	DeleteStartedAt        *time.Time     `json:"deleteStartedAt"`
	DeleteFinishedAt       *time.Time     `json:"deleteFinishedAt"`
	LastUsedAt             *time.Time     `gorm:"->;column:last_used_at;-:migration" json:"lastUsedAt"`
	DeletedAt              gorm.DeletedAt `gorm:"index" json:"-"`
	ID                     string         `gorm:"primaryKey" json:"id"`
	Identifier             string         `gorm:"column:identifier;uniqueIndex:idx_projects_identifier_active,where:deleted_at IS NULL;not null" json:"identifier"`
	KubernetesNamespace    string         `gorm:"not null;default:''" json:"kubernetesNamespace"`
	Name                   string         `gorm:"not null" json:"name"`
	Description            string         `json:"description"`
	BillingOwnerUserID     string         `gorm:"index;not null;default:''" json:"billingOwnerUserId"`
	SystemKey              string         `gorm:"index;not null;default:''" json:"systemKey"`
	NetworkIngressMode     string         `gorm:"not null;default:isolated" json:"networkIngressMode"`
	NetworkEgressMode      string         `gorm:"not null;default:internet" json:"networkEgressMode"`
	NetworkEgressAllowlist string         `gorm:"type:text;not null;default:''" json:"networkEgressAllowlist"`
	DeleteStatus           string         `gorm:"index;not null;default:active" json:"deleteStatus"`
	DeleteMessage          string         `gorm:"type:text;not null;default:''" json:"deleteMessage"`
	MaxConcurrentBuilds    int            `gorm:"not null;default:2" json:"maxConcurrentBuilds"`
	DashboardOrder         int            `gorm:"->;column:dashboard_order;-:migration" json:"dashboardOrder"`
	UseCount               int            `gorm:"->;column:use_count;-:migration" json:"useCount"`
	WebConsoleEnabled      bool           `gorm:"not null;default:true" json:"webConsoleEnabled"`
}

type ProjectMember struct {
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	LastUsedAt     *time.Time `gorm:"index" json:"lastUsedAt"`
	ID             string     `gorm:"primaryKey" json:"id"`
	ProjectID      string     `gorm:"index;not null" json:"projectId"`
	UserID         string     `gorm:"index;not null" json:"userId"`
	Role           string     `gorm:"not null" json:"role"`
	DashboardOrder int        `gorm:"not null;default:0" json:"dashboardOrder"`
	UseCount       int        `gorm:"not null;default:0" json:"useCount"`
}

type ProjectPin struct {
	PinnedAt  time.Time `gorm:"index;not null" json:"pinnedAt"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ID        string    `gorm:"primaryKey" json:"id"`
	UserID    string    `gorm:"uniqueIndex:idx_project_pins_user_project;index;not null" json:"userId"`
	ProjectID string    `gorm:"uniqueIndex:idx_project_pins_user_project;index;not null" json:"projectId"`
}

type ProjectHookConfig struct {
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
	ID             string         `gorm:"primaryKey" json:"id"`
	ProjectID      string         `gorm:"index;not null" json:"projectId"`
	Name           string         `gorm:"not null" json:"name"`
	Script         string         `gorm:"type:text;not null" json:"script"`
	Shell          string         `gorm:"not null;default:sh" json:"shell"`
	FailurePolicy  string         `gorm:"not null;default:fail" json:"failurePolicy"`
	CreatedBy      string         `gorm:"index" json:"createdBy"`
	TimeoutSeconds int            `gorm:"not null;default:300" json:"timeoutSeconds"`
}

type HookRun struct {
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	StartedAt          *time.Time `json:"startedAt"`
	FinishedAt         *time.Time `json:"finishedAt"`
	ID                 string     `gorm:"primaryKey" json:"id"`
	ProjectID          string     `gorm:"index;not null" json:"projectId"`
	HookConfigID       string     `gorm:"index" json:"hookConfigId"`
	BuildRunID         string     `gorm:"index" json:"buildRunId"`
	BuildJobID         string     `gorm:"index" json:"buildJobId"`
	ReleaseID          string     `gorm:"index" json:"releaseId"`
	ApplicationID      string     `gorm:"index" json:"applicationId"`
	DeploymentTargetID string     `gorm:"index" json:"deploymentTargetId"`
	Name               string     `gorm:"not null" json:"name"`
	Phase              string     `gorm:"index;not null" json:"phase"`
	Status             string     `gorm:"index;not null;default:queued" json:"status"`
	ScriptSnapshot     string     `gorm:"type:text;not null" json:"scriptSnapshot"`
	Shell              string     `gorm:"not null;default:sh" json:"shell"`
	ImageRef           string     `json:"imageRef"`
	FailurePolicy      string     `gorm:"not null;default:fail" json:"failurePolicy"`
	Message            string     `json:"message"`
	TimeoutSeconds     int        `gorm:"not null;default:300" json:"timeoutSeconds"`
	ExitCode           int        `json:"exitCode"`
}

type HookRunLog struct {
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ID        string    `gorm:"primaryKey" json:"id"`
	HookRunID string    `gorm:"uniqueIndex;not null" json:"hookRunId"`
	ProjectID string    `gorm:"index;not null" json:"projectId"`
	Content   string    `gorm:"type:text" json:"content"`
}
