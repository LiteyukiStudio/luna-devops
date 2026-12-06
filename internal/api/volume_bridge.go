package api

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/projectapi"
	"github.com/LiteyukiStudio/devops/internal/api/volumeapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var errProjectVolumeClusterUnavailable = volumeapi.ErrProjectVolumeClusterUnavailable

type volumeHost struct {
	domainHost
}

func (host volumeHost) EnsureBillingAllowsManagedVolumeChange(ctx *gin.Context, projectID string) bool {
	return host.handlers.ensureBillingAllowsManagedVolumeChange(ctx, projectID)
}
func (host volumeHost) AccessTokenAllows(scopeText, required string) bool {
	return accessTokenAllows(scopeText, required)
}
func (host volumeHost) CurrentInteractiveAuthorizationBinding(ctx *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool) {
	return host.handlers.domains.runtime.CurrentInteractiveAuthorizationBinding(ctx, user)
}

type projectVolumeClusterService = volumeapi.ProjectVolumeClusterService
type projectVolumeClusterAdapter = volumeapi.ProjectVolumeClusterAdapter
type volumeTaskEnqueuer = volumeapi.VolumeTaskEnqueuer
type projectVolumeCreateInput = volumeapi.ProjectVolumeCreateInput
type projectVolumeObservationResponse = volumeapi.ProjectVolumeObservationResponse
type projectVolumeResponse = volumeapi.ProjectVolumeResponse
type projectVolumeBindingResponse = volumeapi.ProjectVolumeBindingResponse
type projectVolumeDetailResponse = volumeapi.ProjectVolumeDetailResponse
type projectVolumeDeletionPreviewResponse = volumeapi.ProjectVolumeDeletionPreviewResponse
type volumeTransferContentService = volumeapi.VolumeTransferContentService
type volumeTransferContentAdapter = volumeapi.VolumeTransferContentAdapter
type volumeBrowseService = volumeapi.VolumeBrowseService
type volumeBrowseAdapter = volumeapi.VolumeBrowseAdapter
type volumeImportCreateInput = volumeapi.VolumeImportCreateInput
type volumeExportCreateInput = volumeapi.VolumeExportCreateInput
type volumeTransferResponse = volumeapi.VolumeTransferResponse
type volumeDownloadAuthorizationResponse = volumeapi.VolumeDownloadAuthorizationResponse
type volumeDownloadBinding = volumeapi.VolumeDownloadBinding
type volumeDownload = volumeapi.VolumeDownload
type volumeImportAuthorizationReference = volumeapi.VolumeImportAuthorizationReference
type volumeTransferDownloadAuthorizationReference = volumeapi.VolumeTransferDownloadAuthorizationReference

type volumeOperationDispatcher struct {
	tasks volumeTaskEnqueuer
}

func (dispatcher volumeOperationDispatcher) DispatchVolumeOperation(ctx context.Context, operation volume.VolumeOperation) error {
	return volumeapi.NewVolumeOperationDispatcher(dispatcher.tasks).DispatchVolumeOperation(ctx, operation)
}

func newProjectVolumeClusterAdapter(db *gorm.DB, secrets secret.Store) *projectVolumeClusterAdapter {
	return volumeapi.NewProjectVolumeClusterAdapter(db, secrets)
}

func newVolumeTransferContentAdapter(handlers *Handlers, cfg Config) (*volumeTransferContentAdapter, error) {
	if handlers == nil || handlers.volumes == nil || handlers.rateLimiter == nil || handlers.rateLimiter.redis == nil {
		return nil, errors.New("volume transfer dependencies are unavailable")
	}
	clusterAdapter, ok := handlers.volumeClusters.(*projectVolumeClusterAdapter)
	if !ok || clusterAdapter == nil {
		return nil, errors.New("volume transfer runtime streaming is unavailable")
	}
	return volumeapi.NewVolumeTransferContentAdapter(
		volumeHost{domainHost: domainHost{handlers: handlers}}, handlers.volumes, clusterAdapter,
		handlers.rateLimiter.redis, cfg.VolumeTransferMaxBytes,
	)
}

func newVolumeBrowseAdapter(handlers *Handlers, cfg Config) *volumeBrowseAdapter {
	if handlers == nil || !cfg.VolumeTransferEnabled() {
		return nil
	}
	clusterAdapter, ok := handlers.volumeClusters.(*projectVolumeClusterAdapter)
	if !ok || clusterAdapter == nil {
		return nil
	}
	return volumeapi.NewVolumeBrowseAdapter(clusterAdapter, cfg.VolumeTransferJobImage, cfg.VolumeTransferMaxBytes)
}

func (h *Handlers) observeProjectVolumeResponses(ctx context.Context, items []model.ProjectVolume) map[string]projectVolumeObservationResponse {
	return h.domains.volume.ObserveProjectVolumeResponses(ctx, items)
}
func writeVolumeError(ctx *gin.Context, err error) {
	volumeapi.WriteVolumeError(ctx, err)
}
func (h *Handlers) volumeTransferDownloadBinding(ctx *gin.Context, user model.User) (volumeDownloadBinding, bool) {
	return h.domains.volume.VolumeTransferDownloadBinding(ctx, user)
}
func (h *Handlers) volumeImportAuthorizationAllowed(ctx context.Context, user model.User, reference volumeImportAuthorizationReference) bool {
	return h.domains.volume.VolumeImportAuthorizationAllowed(ctx, user, reference)
}
func volumeTransferArchiveFilename(transfer model.VolumeTransfer) string {
	return volumeapi.VolumeTransferArchiveFilename(transfer)
}
func (h *Handlers) serveDirectVolumeTransferDownload(ctx *gin.Context, manifest bool) {
	h.domains.volume.ServeDirectVolumeTransferDownload(ctx, manifest)
}
func (h *Handlers) volumeTransferDownloadAuthorizationAllowed(ctx context.Context, user model.User, reference volumeTransferDownloadAuthorizationReference) bool {
	return h.domains.volume.VolumeTransferDownloadAuthorizationAllowed(ctx, user, reference)
}
func copyVolumeDownloadBody(ctx context.Context, destination io.Writer, body io.ReadCloser, interrupt func()) error {
	return volumeapi.CopyVolumeDownloadBody(ctx, destination, body, interrupt)
}
func volumeDownloadStreamFailureReason(ctx context.Context, authorizationRevoked <-chan struct{}, streamErr error) string {
	return volumeapi.VolumeDownloadStreamFailureReason(ctx, authorizationRevoked, streamErr)
}
func (h *Handlers) auditVolumeTransferStreamOutcome(ctx context.Context, userID, action, transferID string, success bool, message string) {
	h.domains.volume.AuditVolumeTransferStreamOutcome(ctx, userID, action, transferID, success, message)
}
func (h *Handlers) volumeTransferForAction(ctx *gin.Context, action authz.Action) (model.User, model.Project, model.VolumeTransfer, bool) {
	return h.domains.volume.VolumeTransferForAction(ctx, action)
}
func (h *Handlers) ensureVolumeTransferConfigured(ctx *gin.Context) bool {
	return h.domains.volume.EnsureVolumeTransferConfigured(ctx)
}
func (h *Handlers) authorizeTransferDirection(ctx *gin.Context, user model.User, project model.Project, transfer model.VolumeTransfer) bool {
	return h.domains.volume.AuthorizeTransferDirection(ctx, user, project, transfer)
}

type closeOnceReadCloser struct {
	body io.ReadCloser
	err  error
	once sync.Once
}

func (reader *closeOnceReadCloser) Read(buffer []byte) (int, error) {
	return reader.body.Read(buffer)
}
func (reader *closeOnceReadCloser) Close() error {
	reader.once.Do(func() { reader.err = reader.body.Close() })
	return reader.err
}

type volumeTransferDeadlineController interface {
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

type volumeTransferDeadlineReader struct {
	reader     io.Reader
	controller volumeTransferDeadlineController
	timeout    time.Duration
}

func (reader *volumeTransferDeadlineReader) Read(buffer []byte) (int, error) {
	if reader.controller != nil {
		_ = reader.controller.SetReadDeadline(time.Now().Add(reader.timeout))
	}
	return reader.reader.Read(buffer)
}
func (reader *volumeTransferDeadlineReader) Close() error {
	if closer, ok := reader.reader.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

type volumeTransferDeadlineWriter struct {
	writer     io.Writer
	controller volumeTransferDeadlineController
	timeout    time.Duration
}

func (writer *volumeTransferDeadlineWriter) Write(buffer []byte) (int, error) {
	if writer.controller != nil {
		_ = writer.controller.SetWriteDeadline(time.Now().Add(writer.timeout))
	}
	return writer.writer.Write(buffer)
}
