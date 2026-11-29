package volume

import (
	"context"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100

	OperationProvision = "provision"
	OperationExpand    = "expand"
	OperationDelete    = "delete"
	OperationImport    = "import"
	OperationExport    = "export"
	OperationCleanup   = "cleanup"
)

type ProjectVolumeListOptions struct {
	SortBy         string
	SortOrder      string
	Search         string
	Availability   string
	LifecycleState string
	ClusterID      string
	SourceKind     string
	OwnershipMode  string
	VolumeMode     string
	Page           int
	PageSize       int
}

type ProjectVolumeListResult struct {
	SortBy     string                `json:"sortBy"`
	SortOrder  string                `json:"sortOrder"`
	Items      []model.ProjectVolume `json:"items"`
	Page       int                   `json:"page"`
	PageSize   int                   `json:"pageSize"`
	Total      int64                 `json:"total"`
	TotalPages int                   `json:"totalPages"`
}

type ProjectVolumeDetail struct {
	Bindings           []model.DeploymentVolumeMount `json:"bindings"`
	Transfers          []model.VolumeTransfer        `json:"transfers"`
	Volume             model.ProjectVolume           `json:"volume"`
	BindingPage        int                           `json:"bindingPage"`
	BindingPageSize    int                           `json:"bindingPageSize"`
	BindingTotal       int64                         `json:"bindingTotal"`
	BindingTotalPages  int                           `json:"bindingTotalPages"`
	TransferPage       int                           `json:"transferPage"`
	TransferPageSize   int                           `json:"transferPageSize"`
	TransferTotal      int64                         `json:"transferTotal"`
	TransferTotalPages int                           `json:"transferTotalPages"`
}

type ProjectVolumeDeletionPreview struct {
	RequiredDataAction    string                        `json:"requiredDataAction"`
	BlockingBindings      []model.DeploymentVolumeMount `json:"blockingBindings"`
	BlockingTransfers     []model.VolumeTransfer        `json:"blockingTransfers"`
	Volume                model.ProjectVolume           `json:"volume"`
	BlockingBindingCount  int64                         `json:"blockingBindingCount"`
	BlockingTransferCount int64                         `json:"blockingTransferCount"`
	CanDelete             bool                          `json:"canDelete"`
}

type CreateProjectVolumeInput struct {
	ProjectID                string
	DisplayName              string
	ClusterID                string
	Namespace                string
	ClaimName                string
	OwnershipMode            string
	SourceKind               string
	SourceSnapshotName       string
	CapacityRequest          string
	StorageClassName         string
	AccessMode               string
	VolumeMode               string
	SourceApplicationID      string
	SourceApplicationName    string
	SourceDeploymentTargetID string
	ActorID                  string
	IdempotencyKey           string
	CapacityBytes            int64
}

type CreateProjectVolumeResult struct {
	Volume   model.ProjectVolume
	Replayed bool
}

type UpdateProjectVolumeInput struct {
	DisplayName     *string
	CapacityRequest *string
	CapacityBytes   *int64
	ActorID         string
}

type DeleteProjectVolumeInput struct {
	ProjectID        string
	VolumeID         string
	ActorID          string
	DataAction       string
	ExpectedRevision int64
}

type ReserveMountInput struct {
	ProjectID          string
	ApplicationID      string
	DeploymentTargetID string
	SourceType         string
	ProjectVolumeID    string
	LogicalName        string
	MountPath          string
	DevicePath         string
	EmptyDirMedium     string
	EmptyDirSizeLimit  string
	ReadOnly           bool
}

type VolumeTransferListOptions struct {
	SortBy    string
	SortOrder string
	Direction string
	State     string
	VolumeID  string
	CreatedBy string
	Page      int
	PageSize  int
}

type VolumeTransferListResult struct {
	SortBy     string                 `json:"sortBy"`
	SortOrder  string                 `json:"sortOrder"`
	Items      []model.VolumeTransfer `json:"items"`
	Page       int                    `json:"page"`
	PageSize   int                    `json:"pageSize"`
	Total      int64                  `json:"total"`
	TotalPages int                    `json:"totalPages"`
}

type CreateVolumeTransferInput struct {
	ExpiresAt       time.Time
	ProjectID       string
	ProjectVolumeID string
	Direction       string
	Format          string
	ConsistencyMode string
	SourceFilename  string
	ActorID         string
	// IdempotencyKey is hashed into an internal transfer identity and is never
	// persisted or exposed. It is used to make one transfer request idempotent.
	IdempotencyKey string
	ExpectedBytes  int64
}

type TransferProgress struct {
	Phase            string
	TransferredBytes int64
	ProcessedFiles   int64
}

// TransferCompletion contains only execution results observed by the transfer
// Job. DataSHA256 hashes the uncompressed Block device bytes and is never
// accepted from a public import request.
type TransferCompletion struct {
	ExpectedState    string
	SHA256           string
	DataSHA256       string
	TransferredBytes int64
	ProcessedFiles   int64
	LogicalBytes     int64
}

type MaintenanceScanOptions struct {
	Cutoff time.Time
	Limit  int
}

type VolumeOperation struct {
	Kind       string
	ProjectID  string
	VolumeID   string
	TransferID string
	ActorID    string
}

// OperationDispatcher is implemented by the API/Worker task adapter. The
// domain does not import Asynq or provider packages, so task context can retain
// its parent trace without reversing dependency direction.
type OperationDispatcher interface {
	DispatchVolumeOperation(context.Context, VolumeOperation) error
}

type ExistingClaimInspectionInput struct {
	ProjectID string
	VolumeID  string
	ClusterID string
	Namespace string
	ClaimName string
}

type ExistingClaimInspection struct {
	CapacityRequest     string
	StorageClassName    string
	AccessMode          string
	VolumeMode          string
	ManagedBy           string
	OwnerProjectID      string
	OwnerVolumeID       string
	CapacityBytes       int64
	ActivePodReferences int
}

// ExistingClaimInspector is an API-side adapter over the cluster provider.
// Implementations must build their Kubernetes client from trusted cluster and
// Secret Store state; request data never contains kubeconfig material.
type ExistingClaimInspector interface {
	InspectExistingClaim(context.Context, ExistingClaimInspectionInput) (ExistingClaimInspection, error)
}
