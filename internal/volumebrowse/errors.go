package volumebrowse

import (
	"errors"
	"os"
)

const (
	CodePathInvalid          = "volume_browse.path_invalid"
	CodeNotFound             = "volume_browse.not_found"
	CodeNotDirectory         = "volume_browse.not_directory"
	CodeIsDirectory          = "volume_browse.is_directory"
	CodePermissionDenied     = "volume_browse.permission_denied"
	CodeSymlinkUnsupported   = "volume_browse.symlink_unsupported"
	CodeUnsupportedFileType  = "volume_browse.unsupported_file_type"
	CodeFileTooLarge         = "volume_browse.file_too_large"
	CodeBlockModeUnsupported = "volume_browse.block_mode_unsupported"
	CodeExclusiveMountActive = "volume_browse.exclusive_mount_active"
	CodeUnavailable          = "volume_browse.unavailable"
	CodeSessionNotReady      = "volume_browse.session_not_ready"
	CodeFailed               = "volume_browse.failed"
)

// Error represents a structured volume browse failure with a stable machine-readable code.
type Error struct {
	Cause   error
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e == nil || e.Message == "" {
		return "volume browse failed"
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

func newError(code, message string, cause error) error {
	return &Error{Code: code, Message: message, Cause: cause}
}

func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var browseErr *Error
	if errors.As(err, &browseErr) && IsValidErrorCode(browseErr.Code) {
		return browseErr.Code
	}
	return ""
}

func IsValidErrorCode(code string) bool {
	switch code {
	case CodePathInvalid,
		CodeNotFound,
		CodeNotDirectory,
		CodeIsDirectory,
		CodePermissionDenied,
		CodeSymlinkUnsupported,
		CodeUnsupportedFileType,
		CodeFileTooLarge,
		CodeBlockModeUnsupported,
		CodeExclusiveMountActive,
		CodeUnavailable,
		CodeSessionNotReady,
		CodeFailed:
		return true
	default:
		return false
	}
}

func mapOSError(err error) error {
	if err == nil {
		return nil
	}
	var browseErr *Error
	if errors.As(err, &browseErr) {
		return err
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return newError(CodeNotFound, "path does not exist in volume", err)
	case errors.Is(err, os.ErrPermission):
		return newError(CodePermissionDenied, "permission denied for volume path", err)
	default:
		return newError(CodeFailed, "failed to access volume path", err)
	}
}
