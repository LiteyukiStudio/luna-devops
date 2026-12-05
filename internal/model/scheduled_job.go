package model

import (
	"time"

	"gorm.io/gorm"
)

const (
	ScheduledJobTypeScriptJob     = "script_job"
	ScheduledJobTypeContainerExec = "container_exec"

	ScheduledJobConcurrencyForbid = "forbid"
	ScheduledJobConcurrencyAllow  = "allow"

	ScheduledJobImageSourceTarget = "target"
	ScheduledJobImageSourceCustom = "custom"

	ScheduledJobScriptSourceInline = "inline"
	ScheduledJobScriptSourceHook   = "hook"

	ScheduledJobTriggerCron   = "cron"
	ScheduledJobTriggerManual = "manual"

	ScheduledJobRunStatusQueued    = "queued"
	ScheduledJobRunStatusRunning   = "running"
	ScheduledJobRunStatusSucceeded = "succeeded"
	ScheduledJobRunStatusFailed    = "failed"
	ScheduledJobRunStatusTimedOut  = "timed_out"
	ScheduledJobRunStatusSkipped   = "skipped"
)

type ScheduledJob struct {
	CreatedAt            time.Time      `json:"createdAt"`
	UpdatedAt            time.Time      `json:"updatedAt"`
	NextRunAt            *time.Time     `json:"nextRunAt,omitempty"`
	LastRunAt            *time.Time     `json:"lastRunAt,omitempty"`
	DeletedAt            gorm.DeletedAt `gorm:"index" json:"-"`
	ID                   string         `gorm:"primaryKey" json:"id"`
	ProjectID            string         `gorm:"index;not null" json:"projectId"`
	Name                 string         `gorm:"not null" json:"name"`
	Description          string         `gorm:"type:text;not null;default:''" json:"description"`
	JobType              string         `gorm:"not null;default:script_job" json:"jobType"`
	CronExpr             string         `gorm:"not null" json:"cronExpr"`
	Timezone             string         `gorm:"not null;default:UTC" json:"timezone"`
	ConcurrencyPolicy    string         `gorm:"not null;default:forbid" json:"concurrencyPolicy"`
	ClusterID            string         `gorm:"not null;default:''" json:"clusterId"`
	ApplicationID        string         `gorm:"not null;default:''" json:"applicationId"`
	DeploymentTargetID   string         `gorm:"not null;default:''" json:"deploymentTargetId"`
	ContainerName        string         `gorm:"not null;default:''" json:"containerName"`
	Command              string         `gorm:"type:text;not null;default:''" json:"command"`
	ImageSource          string         `gorm:"not null;default:custom" json:"imageSource"`
	ImageRef             string         `gorm:"not null;default:''" json:"imageRef"`
	RegistryCredentialID string         `gorm:"not null;default:''" json:"registryCredentialId"`
	ScriptSource         string         `gorm:"not null;default:inline" json:"scriptSource"`
	HookConfigID         string         `gorm:"not null;default:''" json:"hookConfigId"`
	Shell                string         `gorm:"not null;default:sh" json:"shell"`
	Script               string         `gorm:"type:text;not null;default:''" json:"script"`
	RuntimeConfigSetIDs  string         `gorm:"type:text;not null;default:'[]'" json:"runtimeConfigSetIds"`
	EnvVars              string         `gorm:"type:text;not null;default:'{}'" json:"envVars"`
	SecretRefs           string         `gorm:"type:text;not null;default:'{}'" json:"secretRefs"`
	CPURequest           string         `gorm:"column:cpu_request;not null;default:''" json:"cpuRequest"`
	MemoryRequest        string         `gorm:"column:memory_request;not null;default:''" json:"memoryRequest"`
	DataVolumes          string         `gorm:"type:text;not null;default:'[]'" json:"dataVolumes"`
	LastRunID            string         `gorm:"not null;default:''" json:"lastRunId"`
	LastStatus           string         `gorm:"not null;default:''" json:"lastStatus"`
	CreatedBy            string         `gorm:"not null;default:''" json:"createdBy"`
	UpdatedBy            string         `gorm:"not null;default:''" json:"updatedBy"`
	TimeoutSeconds       int            `gorm:"not null;default:300" json:"timeoutSeconds"`
	Enabled              bool           `gorm:"not null;default:true" json:"enabled"`
}

type ScheduledJobRun struct {
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
	ScheduledFor       *time.Time `json:"scheduledFor,omitempty"`
	StartedAt          *time.Time `json:"startedAt,omitempty"`
	FinishedAt         *time.Time `json:"finishedAt,omitempty"`
	ID                 string     `gorm:"primaryKey" json:"id"`
	ScheduledJobID     string     `gorm:"index;not null" json:"scheduledJobId"`
	ProjectID          string     `gorm:"index;not null" json:"projectId"`
	ApplicationID      string     `gorm:"not null;default:''" json:"applicationId"`
	DeploymentTargetID string     `gorm:"not null;default:''" json:"deploymentTargetId"`
	ClusterID          string     `gorm:"not null;default:''" json:"clusterId"`
	JobName            string     `gorm:"not null" json:"jobName"`
	JobType            string     `gorm:"not null" json:"jobType"`
	TriggerType        string     `gorm:"not null;default:cron" json:"triggerType"`
	TriggeredBy        string     `gorm:"not null;default:''" json:"triggeredBy"`
	Status             string     `gorm:"index;not null;default:queued" json:"status"`
	ImageRef           string     `gorm:"not null;default:''" json:"imageRef"`
	CommandSnapshot    string     `gorm:"type:text;not null;default:''" json:"commandSnapshot"`
	ScriptSnapshot     string     `gorm:"type:text;not null;default:''" json:"scriptSnapshot"`
	Shell              string     `gorm:"not null;default:sh" json:"shell"`
	CPURequest         string     `gorm:"column:cpu_request;not null;default:''" json:"cpuRequest"`
	MemoryRequest      string     `gorm:"column:memory_request;not null;default:''" json:"memoryRequest"`
	PodName            string     `gorm:"not null;default:''" json:"podName"`
	FailureCode        string     `gorm:"not null;default:''" json:"failureCode"`
	Message            string     `gorm:"type:text;not null;default:''" json:"message"`
	DurationMs         int64      `gorm:"not null;default:0" json:"durationMs"`
	ExitCode           int        `gorm:"not null;default:0" json:"exitCode"`
}

type ScheduledJobRunLog struct {
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ID        string    `gorm:"primaryKey" json:"id"`
	RunID     string    `gorm:"uniqueIndex;not null" json:"runId"`
	ProjectID string    `gorm:"index;not null" json:"projectId"`
	Content   string    `gorm:"type:text;not null;default:''" json:"content"`
	Truncated bool      `gorm:"not null;default:false" json:"truncated"`
}
