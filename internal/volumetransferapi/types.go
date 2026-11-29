package volumetransferapi

import (
	"context"
	"io"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
)

type Actor struct {
	UserID    string
	CanManage bool
}

type ImportRequest struct {
	ProjectID        string
	Namespace        string
	DisplayName      string
	ClusterID        string
	CapacityRequest  string
	StorageClassName string
	AccessMode       string
	VolumeMode       string
	Format           string
	Filename         string
	ActorID          string
	IdempotencyKey   string
	CapacityBytes    int64
	ContentLength    int64
}

type ImportResult struct {
	Volume   model.ProjectVolume
	Transfer model.VolumeTransfer
}

type ExportRequest struct {
	ProjectID      string
	VolumeID       string
	Format         string
	Consistency    string
	ActorID        string
	IdempotencyKey string
}

type DownloadBinding struct {
	Deadline  time.Time `json:"deadline"`
	UserID    string    `json:"userId"`
	SubjectID string    `json:"subjectId"`
}

type DownloadAuthorization struct {
	ExpiresAt time.Time
	Ticket    string
}

type Download struct {
	Body        io.ReadCloser
	ContentType string
}

type StreamResult struct {
	SHA256           string
	DataSHA256       string
	TransferredBytes int64
	ProcessedFiles   int64
	LogicalBytes     int64
}

type ExportStream interface {
	io.ReadCloser
	Wait() (StreamResult, error)
}

// RuntimeStreamer connects the API request body/response directly to the
// deterministic transfer Pod prepared by the Worker.
type RuntimeStreamer interface {
	OpenVolumeTransferImport(context.Context, model.ProjectVolume, model.VolumeTransfer, io.Reader) (StreamResult, error)
	OpenVolumeTransferExport(context.Context, model.ProjectVolume, model.VolumeTransfer) (ExportStream, error)
	// VolumeSnapshotSupported 实时读取数据卷 PVC 所用 StorageClass 是否有匹配的 VolumeSnapshotClass，不使用缓存。
	VolumeSnapshotSupported(context.Context, model.ProjectVolume) (bool, error)
}

type BlockManifest struct {
	ExportedAt      time.Time `json:"exportedAt"`
	VolumeMode      string    `json:"volumeMode"`
	Format          string    `json:"format"`
	DataSHA256      string    `json:"dataSHA256"`
	ConsistencyMode string    `json:"consistencyMode"`
	SchemaVersion   int       `json:"schemaVersion"`
	LogicalBytes    int64     `json:"logicalBytes"`
	FileCount       int64     `json:"fileCount"`
}
