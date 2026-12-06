package volumeapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/projectapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
	"github.com/gin-gonic/gin"
)

const (
	volumeBrowseDownloadPeekBytes    = 32 * 1024
	volumeBrowseDownloadTicketTTL    = 60 * time.Second
	volumeBrowseDownloadTicketPrefix = "luna:volume-browse:download-ticket:"
)

type volumeBrowseDownloadAuthorizeInput struct {
	Path string `json:"path" binding:"required"`
}

type volumeBrowseDownloadTicketRecord struct {
	ExpiresAt time.Time `json:"expiresAt"`
	UserID    string    `json:"userId"`
	SubjectID string    `json:"subjectId"`
	ProjectID string    `json:"projectId"`
	VolumeID  string    `json:"volumeId"`
	Path      string    `json:"path"`
}

func (h *Handlers) ListProjectVolumeFiles(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	if !h.rejectCrossSiteBrowserBrowse(ctx) {
		return
	}
	user, _, projectVolume, ok := h.authorizeBrowsableVolume(ctx)
	if !ok {
		return
	}
	rawPath := ctx.DefaultQuery("path", "/")
	displayPath, _, err := volumebrowse.NormalizePath(rawPath)
	if err != nil {
		writeVolumeBrowseError(ctx, err)
		return
	}
	limit := volumebrowse.DefaultBrowseLimit
	if rawLimit := strings.TrimSpace(ctx.Query("limit")); rawLimit != "" {
		parsed, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil || parsed < 1 {
			writeErrorCode(ctx, http.StatusBadRequest, volume.CodeInvalidInput, "limit must be a positive integer")
			return
		}
		if parsed > volumebrowse.MaxBrowseLimit {
			parsed = volumebrowse.MaxBrowseLimit
		}
		limit = parsed
	}
	result, err := h.volumeBrowse.BrowseDirectory(ctx.Request.Context(), projectVolume, displayPath, limit)
	if err != nil {
		h.host.AuditWithContext(user.ID, "volume_browse.list", projectVolume.ID, false, volumeBrowseAuditCode(err), ctx.Request.Context())
		writeVolumeBrowseError(ctx, err)
		return
	}
	h.host.AuditWithContext(user.ID, "volume_browse.list", projectVolume.ID, true, "ok", ctx.Request.Context())
	ctx.JSON(http.StatusOK, result)
}

func (h *Handlers) PreviewProjectVolumeFile(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	if !h.rejectCrossSiteBrowserBrowse(ctx) {
		return
	}
	user, _, projectVolume, ok := h.authorizeBrowsableVolume(ctx)
	if !ok {
		return
	}
	rawPath := ctx.Query("path")
	if strings.TrimSpace(rawPath) == "" {
		writeErrorCode(ctx, http.StatusBadRequest, volumebrowse.CodePathInvalid, "file path is required")
		return
	}
	displayPath, relPath, err := volumebrowse.NormalizePath(rawPath)
	if err != nil {
		writeVolumeBrowseError(ctx, err)
		return
	}
	if relPath == "." {
		writeErrorCode(ctx, http.StatusBadRequest, volumebrowse.CodeIsDirectory, "cannot preview a directory")
		return
	}
	maxBytes := volumebrowse.DefaultPreviewMaxBytes
	if rawMax := strings.TrimSpace(ctx.Query("maxBytes")); rawMax != "" {
		parsed, parseErr := strconv.ParseInt(rawMax, 10, 64)
		if parseErr != nil || parsed < 1 {
			writeErrorCode(ctx, http.StatusBadRequest, volume.CodeInvalidInput, "maxBytes must be a positive integer")
			return
		}
		if parsed > volumebrowse.MaxPreviewBytes {
			parsed = volumebrowse.MaxPreviewBytes
		}
		maxBytes = parsed
	}
	result, err := h.volumeBrowse.PreviewFile(ctx.Request.Context(), projectVolume, displayPath, maxBytes)
	if err != nil {
		h.host.AuditWithContext(user.ID, "volume_browse.preview", projectVolume.ID, false, volumeBrowseAuditCode(err), ctx.Request.Context())
		writeVolumeBrowseError(ctx, err)
		return
	}
	h.host.AuditWithContext(user.ID, "volume_browse.preview", projectVolume.ID, true, "ok", ctx.Request.Context())
	ctx.JSON(http.StatusOK, result)
}

func (h *Handlers) AuthorizeProjectVolumeFileDownload(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	user, project, projectVolume, ok := h.authorizeBrowsableVolume(ctx)
	if !ok {
		return
	}
	binding, ok := h.volumeTransferDownloadBinding(ctx, user)
	if !ok {
		return
	}
	if h.volumeBrowseTickets == nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, volumebrowse.CodeUnavailable, "volume file download authorization is unavailable")
		return
	}
	var input volumeBrowseDownloadAuthorizeInput
	if !bindJSON(ctx, &input) {
		return
	}
	displayPath, relPath, err := volumebrowse.NormalizePath(input.Path)
	if err != nil {
		writeVolumeBrowseError(ctx, err)
		return
	}
	if relPath == "." {
		writeErrorCode(ctx, http.StatusBadRequest, volumebrowse.CodeIsDirectory, "cannot download a directory")
		return
	}

	// Preflight against the read-only helper Pod (1-byte read) so missing files,
	// directories, symlinks, permission errors, and oversized files surface cleanly
	// as structured JSON errors before the browser initiates native download.
	preview, err := h.volumeBrowse.PreviewFile(ctx.Request.Context(), projectVolume, displayPath, 1)
	if err != nil {
		h.host.AuditWithContext(user.ID, "volume_browse.download_authorize", projectVolume.ID, false, volumeBrowseAuditCode(err), ctx.Request.Context())
		writeVolumeBrowseError(ctx, err)
		return
	}
	maxDownloadBytes := h.volumeBrowseDownloadLimit()
	if preview.SizeBytes > maxDownloadBytes {
		err := &volumebrowse.Error{Code: volumebrowse.CodeFileTooLarge, Message: "file exceeds maximum download size"}
		h.host.AuditWithContext(user.ID, "volume_browse.download_authorize", projectVolume.ID, false, volumebrowse.CodeFileTooLarge, ctx.Request.Context())
		writeVolumeBrowseError(ctx, err)
		return
	}

	now := time.Now().UTC()
	ttl := volumeBrowseDownloadTicketTTL
	if !binding.Deadline.IsZero() {
		remaining := time.Until(binding.Deadline)
		if remaining <= 0 {
			writeErrorCode(ctx, http.StatusUnauthorized, volume.CodeTransferDownloadUnauthorized, "download authorization expired")
			return
		}
		if remaining < ttl {
			ttl = remaining
		}
	}
	expiresAt := now.Add(ttl)
	ticket, err := generateVolumeBrowseTicket()
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, volumebrowse.CodeFailed, "failed to create download ticket")
		return
	}
	payload, err := json.Marshal(volumeBrowseDownloadTicketRecord{
		UserID:    binding.UserID,
		SubjectID: binding.SubjectID,
		ProjectID: project.ID,
		VolumeID:  projectVolume.ID,
		Path:      displayPath,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, volumebrowse.CodeFailed, "failed to encode download ticket")
		return
	}
	if err := h.volumeBrowseTickets.Put(ctx.Request.Context(), volumeBrowseDownloadTicketKey(ticket), payload, ttl); err != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, volumebrowse.CodeUnavailable, "volume file download authorization is unavailable")
		return
	}
	h.host.AuditWithContext(user.ID, "volume_browse.download_authorize", projectVolume.ID, true, "ok", ctx.Request.Context())
	ctx.JSON(http.StatusCreated, volumeDownloadAuthorizationResponse{
		Ticket:    ticket,
		ExpiresAt: expiresAt,
	})
}

func (h *Handlers) DownloadProjectVolumeFile(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	if !h.rejectCrossSiteBrowserBrowse(ctx) {
		return
	}
	user, project, projectVolume, ok := h.authorizeBrowsableVolume(ctx)
	if !ok {
		return
	}
	rawPath := ctx.Query("path")
	if strings.TrimSpace(rawPath) == "" {
		writeErrorCode(ctx, http.StatusBadRequest, volumebrowse.CodePathInvalid, "file path is required")
		return
	}
	displayPath, relPath, err := volumebrowse.NormalizePath(rawPath)
	if err != nil {
		writeVolumeBrowseError(ctx, err)
		return
	}
	if relPath == "." {
		writeErrorCode(ctx, http.StatusBadRequest, volumebrowse.CodeIsDirectory, "cannot download a directory")
		return
	}

	var binding projectapi.ContinuousAuthorizationBinding
	if h.host.RequestUsesBearerToken(ctx) {
		binding, ok = h.host.RequireContinuousAuthorizationBinding(ctx, user)
		if !ok {
			return
		}
	} else {
		binding, ok = h.volumeTransferDownloadBinding(ctx, user)
		if !ok {
			return
		}
		if !h.consumeVolumeBrowseDownloadTicket(ctx, binding, project.ID, projectVolume.ID, displayPath) {
			return
		}
	}

	var streamCtx context.Context
	var cancelStream context.CancelFunc
	if !binding.Deadline.IsZero() {
		streamCtx, cancelStream = context.WithDeadline(ctx.Request.Context(), binding.Deadline)
	} else {
		streamCtx, cancelStream = context.WithCancel(ctx.Request.Context())
	}
	defer cancelStream()

	authorizationRevoked, authorizationActive := h.monitorContinuousAuthorization(
		streamCtx,
		binding,
		func(checkCtx context.Context, currentUser model.User) bool {
			return h.volumeBrowseAuthorizationAllowed(checkCtx, currentUser, project.ID, projectVolume.ID)
		},
		cancelStream,
	)
	if !authorizationActive {
		h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, "authorization_revoked")
		writeContinuousAuthorizationRevoked(ctx)
		return
	}

	stream, err := h.volumeBrowse.OpenFileDownload(streamCtx, projectVolume, displayPath, h.volumeBrowseDownloadLimit())
	if err != nil {
		select {
		case <-authorizationRevoked:
			h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, "authorization_revoked")
			writeContinuousAuthorizationRevoked(ctx)
			return
		default:
		}
		h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, volumeBrowseAuditCode(err))
		writeVolumeBrowseError(ctx, err)
		return
	}
	defer func() { _ = stream.Close() }()

	// Peek the first chunk before committing HTTP 200 so not_found / permission_denied /
	// file_too_large / symlink_unsupported errors still return proper JSON error responses.
	peek := make([]byte, volumeBrowseDownloadPeekBytes)
	peekN, peekErr := stream.Read(peek)
	if peekN == 0 {
		_ = stream.Close()
		_, waitErr := stream.Wait()
		if waitErr != nil {
			select {
			case <-authorizationRevoked:
				h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, "authorization_revoked")
				writeContinuousAuthorizationRevoked(ctx)
				return
			default:
			}
			h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, volumeBrowseAuditCode(waitErr))
			writeVolumeBrowseError(ctx, waitErr)
			return
		}
		if peekErr != nil && !errors.Is(peekErr, io.EOF) {
			h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, volumeBrowseAuditCode(peekErr))
			writeVolumeBrowseError(ctx, peekErr)
			return
		}
	}

	select {
	case <-authorizationRevoked:
		h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, "authorization_revoked")
		writeContinuousAuthorizationRevoked(ctx)
		return
	default:
	}

	filename := sanitizeDownloadFilename(path.Base(displayPath))
	ctx.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	ctx.Header("Content-Type", "application/octet-stream")
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("Cache-Control", "no-store")
	if peekN == 0 {
		ctx.Header("Content-Length", "0")
		ctx.Status(http.StatusOK)
		h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, true, "ok")
		return
	}

	ctx.Status(http.StatusOK)
	deadlineController := http.NewResponseController(ctx.Writer)
	defer func() { _ = deadlineController.SetWriteDeadline(time.Time{}) }()
	destination := &volumeTransferDeadlineWriter{
		writer:     ctx.Writer,
		controller: deadlineController,
		timeout:    volumeTransferHTTPIdleTimeout,
	}

	var streamErr error
	if _, writeErr := destination.Write(peek[:peekN]); writeErr != nil {
		streamErr = writeErr
		_ = stream.Close()
	} else if !errors.Is(peekErr, io.EOF) {
		streamErr = copyVolumeDownloadBody(streamCtx, destination, stream, func() {
			_ = deadlineController.SetWriteDeadline(time.Now())
		})
	} else {
		_ = stream.Close()
	}
	_, waitErr := stream.Wait()
	finalErr := errors.Join(streamErr, waitErr)
	reason := volumeDownloadStreamFailureReason(streamCtx, authorizationRevoked, finalErr)
	cancelStream()
	if reason != "" {
		h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, false, reason)
		return
	}
	h.auditVolumeTransferStreamOutcome(ctx.Request.Context(), user.ID, "volume_browse.download", projectVolume.ID, true, "ok")
}

func (h *Handlers) CloseProjectVolumeBrowseSession(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionVolumeExport)
	if !ok {
		return
	}
	projectVolume, err := h.volumes.GetProjectVolume(ctx.Request.Context(), project.ID, ctx.Param("volumeId"))
	if err != nil {
		writeVolumeError(ctx, err)
		return
	}
	if h.volumeBrowse != nil {
		if err := h.volumeBrowse.CloseSession(ctx.Request.Context(), projectVolume); err != nil {
			h.host.AuditWithContext(user.ID, "volume_browse.session_close", projectVolume.ID, false, volumeBrowseAuditCode(err), ctx.Request.Context())
			writeVolumeBrowseError(ctx, err)
			return
		}
	}
	h.host.AuditWithContext(user.ID, "volume_browse.session_close", projectVolume.ID, true, "ok", ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}

func (h *Handlers) rejectCrossSiteBrowserBrowse(ctx *gin.Context) bool {
	if h.host.RequestUsesBearerToken(ctx) {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(ctx.GetHeader("Sec-Fetch-Site")), "cross-site") {
		writeErrorCode(ctx, http.StatusForbidden, "auth.csrf_rejected", "cross-site browser request rejected")
		return false
	}
	return true
}

func (h *Handlers) consumeVolumeBrowseDownloadTicket(ctx *gin.Context, binding projectapi.ContinuousAuthorizationBinding, projectID, volumeID, displayPath string) bool {
	ticket := strings.TrimSpace(ctx.Query("ticket"))
	if ticket == "" {
		writeErrorCode(ctx, http.StatusUnauthorized, volume.CodeTransferDownloadUnauthorized, "a one-time download ticket is required")
		return false
	}
	if h.volumeBrowseTickets == nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, volumebrowse.CodeUnavailable, "volume file download authorization is unavailable")
		return false
	}
	raw, found, err := h.volumeBrowseTickets.Consume(ctx.Request.Context(), volumeBrowseDownloadTicketKey(ticket))
	if err != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, volumebrowse.CodeUnavailable, "volume file download authorization is unavailable")
		return false
	}
	if !found {
		writeErrorCode(ctx, http.StatusUnauthorized, volume.CodeTransferDownloadUnauthorized, "download ticket is invalid or expired")
		return false
	}
	var record volumeBrowseDownloadTicketRecord
	if err := json.Unmarshal(raw, &record); err != nil ||
		record.UserID != binding.UserID ||
		record.SubjectID != binding.SubjectID ||
		record.ProjectID != projectID ||
		record.VolumeID != volumeID ||
		record.Path != displayPath ||
		!record.ExpiresAt.After(time.Now()) {
		writeErrorCode(ctx, http.StatusUnauthorized, volume.CodeTransferDownloadUnauthorized, "download ticket is invalid or expired")
		return false
	}
	return true
}

func (h *Handlers) volumeBrowseDownloadLimit() int64 {
	if h != nil && h.volumeTransferMaxBytes > 0 {
		return h.volumeTransferMaxBytes
	}
	return volumebrowse.DefaultDownloadMaxBytes
}

func volumeBrowseDownloadTicketKey(ticket string) string {
	digest := sha256.Sum256([]byte(ticket))
	return volumeBrowseDownloadTicketPrefix + hex.EncodeToString(digest[:])
}

func generateVolumeBrowseTicket() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (h *Handlers) authorizeBrowsableVolume(ctx *gin.Context) (model.User, model.Project, model.ProjectVolume, bool) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionVolumeExport)
	if !ok {
		return model.User{}, model.Project{}, model.ProjectVolume{}, false
	}
	projectVolume, err := h.volumes.GetProjectVolume(ctx.Request.Context(), project.ID, ctx.Param("volumeId"))
	if err != nil {
		writeVolumeError(ctx, err)
		return model.User{}, model.Project{}, model.ProjectVolume{}, false
	}
	if projectVolume.VolumeMode == model.ProjectVolumeModeBlock {
		writeErrorCode(ctx, http.StatusBadRequest, volumebrowse.CodeBlockModeUnsupported, "block mode volumes do not support file browsing")
		return model.User{}, model.Project{}, model.ProjectVolume{}, false
	}
	if projectVolume.LifecycleState != model.ProjectVolumeLifecycleReady {
		writeErrorCode(ctx, http.StatusConflict, volume.CodeStateConflict, "project volume must be ready before browsing files")
		return model.User{}, model.Project{}, model.ProjectVolume{}, false
	}
	if !h.volumeTransferEnabled || h.volumeBrowse == nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, volumebrowse.CodeUnavailable, "volume file browsing is not configured")
		return model.User{}, model.Project{}, model.ProjectVolume{}, false
	}
	return user, project, projectVolume, true
}

func (h *Handlers) volumeBrowseAuthorizationAllowed(ctx context.Context, user model.User, projectID, volumeID string) bool {
	if !h.host.ProjectContinuousAuthorizationAllowed(ctx, user, projectID, authz.ActionVolumeExport) {
		return false
	}
	db := h.host.DBWithContext(ctx)
	if db == nil {
		return false
	}
	var item model.ProjectVolume
	if err := db.First(&item, "id = ? and project_id = ?", volumeID, projectID).Error; err != nil {
		return false
	}
	return item.LifecycleState == model.ProjectVolumeLifecycleReady && item.VolumeMode != model.ProjectVolumeModeBlock
}

func sanitizeDownloadFilename(name string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(name, "\r", ""), "\n", ""))
	if clean == "" || clean == "." || clean == ".." || clean == "/" {
		return "download"
	}
	return clean
}

func volumeBrowseAuditCode(err error) string {
	if code := volumebrowse.ErrorCode(err); code != "" {
		return code
	}
	if code := volume.ErrorCode(err); code != "" {
		return code
	}
	return volumebrowse.CodeFailed
}

func writeVolumeBrowseError(ctx *gin.Context, err error) {
	code := volumebrowse.ErrorCode(err)
	status := http.StatusInternalServerError
	message := "volume file browse operation failed"
	switch code {
	case volumebrowse.CodePathInvalid:
		status, message = http.StatusBadRequest, "volume file path is invalid"
	case volumebrowse.CodeNotDirectory:
		status, message = http.StatusBadRequest, "target path is not a directory"
	case volumebrowse.CodeIsDirectory:
		status, message = http.StatusBadRequest, "target path is a directory"
	case volumebrowse.CodeBlockModeUnsupported:
		status, message = http.StatusBadRequest, "block mode volumes do not support file browsing"
	case volumebrowse.CodePermissionDenied:
		status, message = http.StatusForbidden, "permission denied for volume path"
	case volumebrowse.CodeNotFound:
		status, message = http.StatusNotFound, "path does not exist in volume"
	case volumebrowse.CodeExclusiveMountActive:
		status, message = http.StatusConflict, "volume is exclusively mounted by an active workload"
	case volumebrowse.CodeFileTooLarge:
		status, message = http.StatusRequestEntityTooLarge, "file exceeds maximum download size"
	case volumebrowse.CodeSymlinkUnsupported:
		status, message = http.StatusUnprocessableEntity, "symlinks cannot be traversed or read"
	case volumebrowse.CodeUnsupportedFileType:
		status, message = http.StatusUnprocessableEntity, "only regular files can be read"
	case volumebrowse.CodeUnavailable:
		status, message = http.StatusServiceUnavailable, "volume file browsing is unavailable"
	case volumebrowse.CodeSessionNotReady:
		status, message = http.StatusServiceUnavailable, "volume browse session is not ready"
	case volumebrowse.CodeFailed:
		status, message = http.StatusInternalServerError, "volume file browse operation failed"
	default:
		if volume.ErrorCode(err) != "" {
			writeVolumeError(ctx, err)
			return
		}
		code = volumebrowse.CodeFailed
	}
	writeErrorCode(ctx, status, code, message)
}
