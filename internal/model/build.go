package model

import (
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

type BuildRun struct {
	CreatedAt               time.Time                `json:"createdAt"`
	UpdatedAt               time.Time                `json:"updatedAt"`
	StartedAt               *time.Time               `json:"startedAt"`
	FinishedAt              *time.Time               `json:"finishedAt"`
	AIDiagnosis             *AIDeliveryDiagnosisView `gorm:"-" json:"aiDiagnosis,omitempty"`
	DeletedAt               gorm.DeletedAt           `gorm:"index" json:"-"`
	ID                      string                   `gorm:"primaryKey" json:"id"`
	ProjectID               string                   `gorm:"index;not null" json:"projectId"`
	ApplicationID           string                   `gorm:"index" json:"applicationId"`
	DeploymentTargetID      string                   `gorm:"index" json:"deploymentTargetId"`
	BuildVariableSetIDs     string                   `gorm:"type:text" json:"buildVariableSetIds"`
	BuildVariablesSnapshot  string                   `gorm:"type:text;not null;default:'{}'" json:"-"`
	BuildSecretRefsSnapshot string                   `gorm:"type:text;not null;default:'{}'" json:"-"`
	Status                  string                   `gorm:"index;not null;default:queued" json:"status"`
	FailureCode             string                   `gorm:"not null;default:''" json:"failureCode"`
	TriggerType             string                   `gorm:"not null;default:manual" json:"triggerType"`
	SourceBranch            string                   `json:"sourceBranch"`
	SourceTag               string                   `json:"sourceTag"`
	SourceCommit            string                   `json:"sourceCommit"`
	BuildDefinitionMode     string                   `gorm:"not null;default:repository_dockerfile" json:"buildDefinitionMode"`
	BuildTemplateID         string                   `gorm:"index;not null;default:''" json:"buildTemplateId"`
	BuildTemplateVersion    string                   `gorm:"not null;default:''" json:"buildTemplateVersion"`
	BuildTemplateValues     string                   `gorm:"type:text;not null;default:'{}'" json:"buildTemplateValues"`
	BuildTemplateDockerfile string                   `gorm:"type:text;not null;default:''" json:"-"`
	BuildTemplateChecksum   string                   `gorm:"not null;default:''" json:"buildTemplateChecksum"`
	DockerfilePath          string                   `gorm:"not null;default:Dockerfile" json:"dockerfilePath"`
	BuildContext            string                   `gorm:"not null;default:." json:"buildContext"`
	BuildDirectory          string                   `json:"buildDirectory"`
	BuildArgs               string                   `gorm:"type:text;not null;default:''" json:"buildArgs"`
	BuildEnvironmentID      string                   `gorm:"index;not null;default:''" json:"buildEnvironmentId"`
	BuildCPURequest         string                   `gorm:"not null;default:'2'" json:"buildCpuRequest"`
	BuildMemoryRequest      string                   `gorm:"not null;default:'4Gi'" json:"buildMemoryRequest"`
	TargetRegistryID        string                   `gorm:"index" json:"targetRegistryId"`
	TargetRepository        string                   `json:"targetRepository"`
	TargetTag               string                   `json:"targetTag"`
	ImageRef                string                   `json:"imageRef"`
	ImageDigest             string                   `json:"imageDigest"`
	CreatedBy               string                   `gorm:"index" json:"createdBy"`
	IdempotencyKey          string                   `gorm:"not null;default:''" json:"-"`
	IdempotencyRequestHash  string                   `gorm:"not null;default:''" json:"-"`
	TriggeredByName         string                   `json:"triggeredByName"`
	TriggeredByEmail        string                   `json:"triggeredByEmail"`
	SourceAuthorName        string                   `json:"sourceAuthorName"`
	SourceAuthorEmail       string                   `json:"sourceAuthorEmail"`
	SourceCommitMessage     string                   `gorm:"type:text;not null;default:''" json:"sourceCommitMessage"`
	BuildTimeoutSeconds     int                      `gorm:"not null;default:1800" json:"buildTimeoutSeconds"`
}

const (
	BuildEnvironmentScopeGlobal      = "global"
	BuildEnvironmentScopeApplication = "application"
	BuildEnvironmentScopeDeployment  = "deployment"
	BuildEnvironmentGlobalRef        = "platform"
)

type BuildEnvironmentConfig struct {
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	ID         string    `gorm:"primaryKey" json:"id"`
	Scope      string    `gorm:"uniqueIndex:idx_build_environment_scope_ref;not null" json:"scope"`
	ScopeRef   string    `gorm:"uniqueIndex:idx_build_environment_scope_ref;not null" json:"scopeRef"`
	Variables  string    `gorm:"type:text;not null;default:'{}'" json:"variables"`
	SecretRefs string    `gorm:"type:text;not null;default:'{}'" json:"-"`
	UpdatedBy  string    `gorm:"index;not null" json:"updatedBy"`
}

type DeploymentTargetHookBinding struct {
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	ID            string    `gorm:"primaryKey" json:"id"`
	ProjectID     string    `gorm:"index;not null" json:"projectId"`
	ApplicationID string    `gorm:"index;not null" json:"applicationId"`
	TargetID      string    `gorm:"uniqueIndex:idx_deployment_target_hook_bindings_target_hook;index;not null" json:"deploymentTargetId"`
	HookConfigID  string    `gorm:"uniqueIndex:idx_deployment_target_hook_bindings_target_hook;index;not null" json:"hookConfigId"`
	Phase         string    `gorm:"uniqueIndex:idx_deployment_target_hook_bindings_target_hook;index;not null" json:"phase"`
	RunOrder      int       `gorm:"not null;default:0" json:"runOrder"`
}

type BuildVariableSet struct {
	CreatedAt  time.Time      `json:"createdAt"`
	UpdatedAt  time.Time      `json:"updatedAt"`
	DeletedAt  gorm.DeletedAt `gorm:"index" json:"-"`
	ID         string         `gorm:"primaryKey" json:"id"`
	Name       string         `gorm:"not null" json:"name"`
	Scope      string         `gorm:"index;not null;default:global" json:"scope"`
	OwnerRef   string         `gorm:"index" json:"ownerRef"`
	Variables  string         `gorm:"type:text" json:"variables"`
	SecretRefs string         `gorm:"type:text;not null;default:''" json:"-"`
	CreatedBy  string         `gorm:"index" json:"createdBy"`
	ProjectIDs []string       `gorm:"-" json:"projectIds"`
	Enabled    bool           `gorm:"not null;default:true" json:"enabled"`
}

type BuildJob struct {
	CreatedAt    time.Time      `json:"createdAt"`
	UpdatedAt    time.Time      `json:"updatedAt"`
	StartedAt    *time.Time     `json:"startedAt"`
	FinishedAt   *time.Time     `json:"finishedAt"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
	ID           string         `gorm:"primaryKey" json:"id"`
	BuildRunID   string         `gorm:"index;not null" json:"buildRunId"`
	ProjectID    string         `gorm:"index;not null" json:"projectId"`
	Status       string         `gorm:"index;not null;default:queued" json:"status"`
	FailureCode  string         `gorm:"not null;default:''" json:"failureCode"`
	ExecutorID   string         `json:"executorId"`
	ExecutorName string         `json:"executorName"`
	Message      string         `json:"message"`
	// CurrentStep 是最近开始且未完成的 Dockerfile 指令（已按日志规则脱敏，过长时截断）。
	CurrentStep string `gorm:"type:text;not null;default:''" json:"currentStep"`
	LogRef      string `json:"logRef"`
	// StepsCompleted/StepsTotal 是执行中解析 BuildKit 输出得到的 Dockerfile 指令步骤进度；多阶段构建的总数随新阶段出现而增加。
	StepsCompleted int `gorm:"not null;default:0" json:"stepsCompleted"`
	StepsTotal     int `gorm:"not null;default:0" json:"stepsTotal"`
	Attempts       int `gorm:"not null;default:0" json:"attempts"`
}

type BuildLog struct {
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	ID         string    `gorm:"primaryKey" json:"id"`
	BuildRunID string    `gorm:"index;not null" json:"buildRunId"`
	BuildJobID string    `gorm:"uniqueIndex;not null" json:"buildJobId"`
	ProjectID  string    `gorm:"index;not null" json:"projectId"`
	Content    string    `gorm:"type:text" json:"content"`
}

// MaxSourceCommitMessageBytes 限制保存的提交消息长度，避免超长提交消息撑大构建记录。
const MaxSourceCommitMessageBytes = 4096

// NormalizeSourceCommitMessage 去掉首尾空白并按 UTF-8 字符边界截断到上限。
func NormalizeSourceCommitMessage(message string) string {
	message = strings.TrimSpace(message)
	if len(message) <= MaxSourceCommitMessageBytes {
		return message
	}
	cut := MaxSourceCommitMessageBytes
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return strings.TrimSpace(message[:cut])
}
