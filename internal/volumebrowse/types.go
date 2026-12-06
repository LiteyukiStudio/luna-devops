package volumebrowse

import "time"

const (
	DefaultBrowseLimit      = 500
	MaxBrowseLimit          = 2000
	MaxScanEntries          = 10000
	MaxBrowseResponseBytes  = 1536 * 1024
	DefaultPreviewMaxBytes  = int64(256 * 1024)
	MaxPreviewBytes         = int64(256 * 1024)
	DefaultDownloadMaxBytes = int64(1024 * 1024 * 1024)
	MaxPathLength           = 4096
	MaxSymlinkTargetLength  = 1024

	EntryTypeDir     = "dir"
	EntryTypeFile    = "file"
	EntryTypeSymlink = "symlink"
	EntryTypeOther   = "other"

	ControlRecordPrefix = "LUNA_VOLUME_BROWSE_RESULT "
)

type Entry struct {
	ModTime       time.Time `json:"modTime"`
	Name          string    `json:"name"`
	Path          string    `json:"path"`
	Type          string    `json:"type"`
	Mode          string    `json:"mode"`
	SymlinkTarget string    `json:"symlinkTarget,omitempty"`
	SizeBytes     int64     `json:"sizeBytes"`
	Readable      bool      `json:"readable"`
}

type BrowseResult struct {
	Path          string  `json:"path"`
	Entries       []Entry `json:"entries"`
	TotalReturned int     `json:"totalReturned"`
	Truncated     bool    `json:"truncated"`
}

type PreviewResult struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
	SizeBytes   int64  `json:"sizeBytes"`
	Truncated   bool   `json:"truncated"`
	IsBinary    bool   `json:"isBinary"`
}

type DownloadResult struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
}

type ControlRecord struct {
	Browse    *BrowseResult   `json:"browse,omitempty"`
	Preview   *PreviewResult  `json:"preview,omitempty"`
	Download  *DownloadResult `json:"download,omitempty"`
	ErrorCode string          `json:"errorCode,omitempty"`
}
