package volumeapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	"github.com/LiteyukiStudio/devops/internal/api/projectapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"github.com/LiteyukiStudio/devops/internal/volumebrowse"
	"github.com/LiteyukiStudio/devops/internal/volumetransferapi"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type browseTestHost struct {
	*volumeAITestHost
	continuousAllowed bool
	revoked           bool
	bearer            bool
	zeroDeadline      bool
}

func (h *browseTestHost) RequestUsesBearerToken(_ *gin.Context) bool {
	return h.bearer
}

func (h *browseTestHost) RequireContinuousAuthorizationBinding(_ *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool) {
	deadline := time.Now().Add(time.Minute)
	if h.zeroDeadline {
		deadline = time.Time{}
	}
	return projectapi.ContinuousAuthorizationBinding{
		UserID:    user.ID,
		SubjectID: "tok_1",
		Deadline:  deadline,
	}, true
}

func (h *browseTestHost) CurrentInteractiveAuthorizationBinding(_ *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool) {
	if h.bearer {
		return projectapi.ContinuousAuthorizationBinding{}, false
	}
	return projectapi.ContinuousAuthorizationBinding{
		UserID:    user.ID,
		SubjectID: "sess_1",
		Deadline:  time.Now().Add(time.Minute),
	}, true
}

func (h *browseTestHost) MonitorContinuousAuthorization(ctx context.Context, _ projectapi.ContinuousAuthorizationBinding, _ func(context.Context, model.User) bool, _ func()) (<-chan struct{}, bool) {
	if ctx.Err() != nil || !h.continuousAllowed {
		ch := make(chan struct{})
		close(ch)
		return ch, false
	}
	ch := make(chan struct{})
	if h.revoked {
		close(ch)
	}
	return ch, true
}

type fakeVolumeBrowseStream struct {
	reader *bytes.Reader
	result volumebrowse.DownloadResult
	err    error
	closed bool
}

func (s *fakeVolumeBrowseStream) Read(p []byte) (int, error) {
	if s.reader == nil {
		return 0, io.EOF
	}
	return s.reader.Read(p)
}
func (s *fakeVolumeBrowseStream) Close() error {
	s.closed = true
	return nil
}
func (s *fakeVolumeBrowseStream) Wait() (volumebrowse.DownloadResult, error) { return s.result, s.err }

type fakeVolumeBrowseService struct {
	browseFn   func(context.Context, model.ProjectVolume, string, int) (volumebrowse.BrowseResult, error)
	previewFn  func(context.Context, model.ProjectVolume, string, int64) (volumebrowse.PreviewResult, error)
	downloadFn func(context.Context, model.ProjectVolume, string, int64) (volumeBrowseDownloadStream, error)
	closeFn    func(context.Context, model.ProjectVolume) error
}

func (f *fakeVolumeBrowseService) BrowseDirectory(ctx context.Context, vol model.ProjectVolume, path string, limit int) (volumebrowse.BrowseResult, error) {
	return f.browseFn(ctx, vol, path, limit)
}
func (f *fakeVolumeBrowseService) PreviewFile(ctx context.Context, vol model.ProjectVolume, path string, maxBytes int64) (volumebrowse.PreviewResult, error) {
	return f.previewFn(ctx, vol, path, maxBytes)
}
func (f *fakeVolumeBrowseService) OpenFileDownload(ctx context.Context, vol model.ProjectVolume, path string, maxBytes int64) (volumeBrowseDownloadStream, error) {
	return f.downloadFn(ctx, vol, path, maxBytes)
}
func (f *fakeVolumeBrowseService) CloseSession(ctx context.Context, vol model.ProjectVolume) error {
	if f.closeFn != nil {
		return f.closeFn(ctx, vol)
	}
	return nil
}

func setupBrowseHandlerFixture(t *testing.T, volMode, lifecycle string, svc volumeBrowseService) (*Handler, *browseTestHost, model.ProjectVolume) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.Project{},
		&model.ProjectMember{},
		&model.ProjectVolume{},
		&model.DeploymentVolumeMount{},
		&model.VolumeTransfer{},
		&model.AuditLog{},
	); err != nil {
		t.Fatal(err)
	}
	user := model.User{ID: "usr_1", Role: authz.PlatformRoleAdmin}
	project := model.Project{ID: "prj_1", Identifier: "demo", Name: "demo", KubernetesNamespace: "luna-demo", DeleteStatus: "active"}
	vol := model.ProjectVolume{
		ID:               "vol_1",
		ProjectID:        project.ID,
		DisplayName:      "data",
		ClusterID:        "cls_1",
		Namespace:        "luna-demo",
		ClaimName:        "pvc-data",
		OwnershipMode:    model.ProjectVolumeOwnershipManaged,
		SourceKind:       model.ProjectVolumeSourceBlank,
		LifecycleState:   lifecycle,
		Availability:     model.ProjectVolumeAvailabilityAvailable,
		CapacityRequest:  "10Gi",
		CapacityBytes:    10 * 1024 * 1024 * 1024,
		StorageClassName: "local-path",
		AccessMode:       model.ProjectVolumeAccessReadWriteOnce,
		VolumeMode:       volMode,
		Revision:         1,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&project).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&vol).Error; err != nil {
		t.Fatal(err)
	}
	base := &apihosttest.TestHost{DB: db, User: user, CanInspect: true}
	host := &browseTestHost{
		volumeAITestHost:  &volumeAITestHost{TestHost: base},
		continuousAllowed: true,
	}
	handler := New(host, Dependencies{
		Volumes:          volume.NewGormService(db, nil),
		Browse:           svc,
		BrowseTickets:    volumetransferapi.NewMemoryTicketStore(),
		TransferMaxBytes: 1024 * 1024,
		TransferEnabled:  true,
	})
	return handler, host, vol
}

func performBrowseRequest(method, target string, body string, headers map[string]string, handlerFn gin.HandlerFunc, volumeID string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, bodyReader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	ctx.Request = req
	ctx.Params = gin.Params{
		{Key: "projectId", Value: "prj_1"},
		{Key: "volumeId", Value: volumeID},
	}
	handlerFn(ctx)
	ctx.Writer.WriteHeaderNow()
	return recorder
}

func TestListProjectVolumeFilesValidationAndCrossSiteGuard(t *testing.T) {
	calledPath := ""
	calledLimit := 0
	svc := &fakeVolumeBrowseService{
		browseFn: func(_ context.Context, _ model.ProjectVolume, path string, limit int) (volumebrowse.BrowseResult, error) {
			calledPath = path
			calledLimit = limit
			return volumebrowse.BrowseResult{
				Path:          path,
				Entries:       []volumebrowse.Entry{{Name: "app.log", Path: "/logs/app.log", Type: volumebrowse.EntryTypeFile, SizeBytes: 42, Readable: true}},
				TotalReturned: 1,
			}, nil
		},
	}
	handler, _, vol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeFilesystem, model.ProjectVolumeLifecycleReady, svc)

	// Cross-site browser request rejected
	rec := performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files", "", map[string]string{"Sec-Fetch-Site": "cross-site"}, handler.ListProjectVolumeFiles, vol.ID)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "auth.csrf_rejected") {
		t.Fatalf("expected 403 auth.csrf_rejected, got %d %s", rec.Code, rec.Body.String())
	}

	// Happy path
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files?path=/logs/&limit=5000", "", map[string]string{"Sec-Fetch-Site": "same-origin"}, handler.ListProjectVolumeFiles, vol.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", rec.Header().Get("Cache-Control"))
	}
	if calledPath != "/logs" || calledLimit != volumebrowse.MaxBrowseLimit {
		t.Fatalf("calledPath=%q calledLimit=%d", calledPath, calledLimit)
	}

	// Path traversal rejected before service call
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files?path=/../etc", "", nil, handler.ListProjectVolumeFiles, vol.ID)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), volumebrowse.CodePathInvalid) {
		t.Fatalf("expected 400 path_invalid, got %d %s", rec.Code, rec.Body.String())
	}

	// Block mode volume rejected
	blockHandler, _, blockVol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeBlock, model.ProjectVolumeLifecycleReady, svc)
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files", "", nil, blockHandler.ListProjectVolumeFiles, blockVol.ID)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), volumebrowse.CodeBlockModeUnsupported) {
		t.Fatalf("expected 400 block_mode_unsupported, got %d %s", rec.Code, rec.Body.String())
	}

	// Non-ready volume rejected
	provHandler, _, provVol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeFilesystem, model.ProjectVolumeLifecycleProvisioning, svc)
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files", "", nil, provHandler.ListProjectVolumeFiles, provVol.ID)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), volume.CodeStateConflict) {
		t.Fatalf("expected 409 state_conflict, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestPreviewProjectVolumeFile(t *testing.T) {
	svc := &fakeVolumeBrowseService{
		previewFn: func(_ context.Context, _ model.ProjectVolume, path string, _ int64) (volumebrowse.PreviewResult, error) {
			if path == "/link" {
				return volumebrowse.PreviewResult{}, &volumebrowse.Error{Code: volumebrowse.CodeSymlinkUnsupported, Message: "symlink"}
			}
			return volumebrowse.PreviewResult{
				Path:        path,
				Name:        "config.yaml",
				SizeBytes:   12,
				ContentType: "text/yaml; charset=utf-8",
				Content:     "port: 8080\n",
			}, nil
		},
	}
	handler, _, vol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeFilesystem, model.ProjectVolumeLifecycleReady, svc)

	rec := performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/content?path=/config.yaml", "", nil, handler.PreviewProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var payload volumebrowse.PreviewResult
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || payload.Content != "port: 8080\n" {
		t.Fatalf("unexpected preview payload: %+v err=%v", payload, err)
	}

	// Symlink -> 422
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/content?path=/link", "", nil, handler.PreviewProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), volumebrowse.CodeSymlinkUnsupported) {
		t.Fatalf("expected 422 symlink_unsupported, got %d %s", rec.Code, rec.Body.String())
	}

	// Root directory -> 400 is_directory
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/content?path=/", "", nil, handler.PreviewProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), volumebrowse.CodeIsDirectory) {
		t.Fatalf("expected 400 is_directory, got %d %s", rec.Code, rec.Body.String())
	}
}

func TestAuthorizeAndDownloadProjectVolumeFile(t *testing.T) {
	svc := &fakeVolumeBrowseService{
		previewFn: func(_ context.Context, _ model.ProjectVolume, path string, _ int64) (volumebrowse.PreviewResult, error) {
			switch path {
			case "/hello.txt":
				return volumebrowse.PreviewResult{Path: path, Name: "hello.txt", SizeBytes: 12}, nil
			case "/huge.bin":
				return volumebrowse.PreviewResult{Path: path, Name: "huge.bin", SizeBytes: 10 * 1024 * 1024}, nil
			case "/missing.txt":
				return volumebrowse.PreviewResult{}, &volumebrowse.Error{Code: volumebrowse.CodeNotFound, Message: "not found"}
			default:
				return volumebrowse.PreviewResult{Path: path, Name: "empty.txt", SizeBytes: 0}, nil
			}
		},
		downloadFn: func(_ context.Context, _ model.ProjectVolume, path string, _ int64) (volumeBrowseDownloadStream, error) {
			switch path {
			case "/hello.txt":
				return &fakeVolumeBrowseStream{
					reader: bytes.NewReader([]byte("hello volume")),
					result: volumebrowse.DownloadResult{Path: path, Name: "hello.txt", SizeBytes: 12},
				}, nil
			case "/empty.txt":
				return &fakeVolumeBrowseStream{
					reader: bytes.NewReader(nil),
					result: volumebrowse.DownloadResult{Path: path, Name: "empty.txt", SizeBytes: 0},
				}, nil
			case "/missing.txt":
				return &fakeVolumeBrowseStream{
					reader: bytes.NewReader(nil),
					err:    &volumebrowse.Error{Code: volumebrowse.CodeNotFound, Message: "not found"},
				}, nil
			default:
				return nil, &volumebrowse.Error{Code: volumebrowse.CodePermissionDenied, Message: "denied"}
			}
		},
	}
	handler, host, vol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeFilesystem, model.ProjectVolumeLifecycleReady, svc)

	// 1. Preflight oversized file -> 413 before issuing ticket
	rec := performBrowseRequest(http.MethodPost, "/api/v1/projects/prj_1/volumes/vol_1/files/download-authorizations", `{"path":"/huge.bin"}`, nil, handler.AuthorizeProjectVolumeFileDownload, vol.ID)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), volumebrowse.CodeFileTooLarge) {
		t.Fatalf("expected 413 file_too_large, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Preflight missing file -> 404 before issuing ticket
	rec = performBrowseRequest(http.MethodPost, "/api/v1/projects/prj_1/volumes/vol_1/files/download-authorizations", `{"path":"/missing.txt"}`, nil, handler.AuthorizeProjectVolumeFileDownload, vol.ID)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), volumebrowse.CodeNotFound) {
		t.Fatalf("expected 404 not_found, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Cookie download without ticket -> 401
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/hello.txt", "", nil, handler.DownloadProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when cookie download omits ticket, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Issue ticket -> download succeeds once -> replay rejected
	authRec := performBrowseRequest(http.MethodPost, "/api/v1/projects/prj_1/volumes/vol_1/files/download-authorizations", `{"path":"/hello.txt"}`, nil, handler.AuthorizeProjectVolumeFileDownload, vol.ID)
	if authRec.Code != http.StatusCreated {
		t.Fatalf("authorize status=%d body=%s", authRec.Code, authRec.Body.String())
	}
	var authResp volumeDownloadAuthorizationResponse
	if err := json.Unmarshal(authRec.Body.Bytes(), &authResp); err != nil || authResp.Ticket == "" {
		t.Fatalf("invalid auth response: %+v err=%v", authResp, err)
	}

	dlURL := "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/hello.txt&ticket=" + authResp.Ticket
	rec = performBrowseRequest(http.MethodGet, dlURL, "", map[string]string{"Sec-Fetch-Site": "same-origin"}, handler.DownloadProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello volume" {
		t.Fatalf("ticketed download failed: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "hello.txt") {
		t.Fatalf("unexpected download headers: %#v", rec.Header())
	}
	// Replay must fail with 401
	replayRec := performBrowseRequest(http.MethodGet, dlURL, "", nil, handler.DownloadProjectVolumeFile, vol.ID)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on ticket replay, got %d %s", replayRec.Code, replayRec.Body.String())
	}

	// 5. Non-expiring Bearer PAT (zero Deadline) downloads directly without ticket
	host.bearer = true
	host.zeroDeadline = true
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/hello.txt", "", nil, handler.DownloadProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusOK || rec.Body.String() != "hello volume" {
		t.Fatalf("non-expiring PAT download failed: status=%d body=%q", rec.Code, rec.Body.String())
	}

	// 6. Legitimate 0-byte file via Bearer
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/empty.txt", "", nil, handler.DownloadProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Content-Length") != "0" {
		t.Fatalf("empty file download failed: status=%d len=%d cl=%q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Length"))
	}

	// 7. Helper reports not_found on stderr with 0 stdout bytes -> proper 404 JSON error
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/missing.txt", "", nil, handler.DownloadProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), volumebrowse.CodeNotFound) {
		t.Fatalf("expected 404 not_found JSON error, got %d %s", rec.Code, rec.Body.String())
	}

	// 8. Revoked continuous authorization -> 401
	host.continuousAllowed = false
	rec = performBrowseRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/hello.txt", "", nil, handler.DownloadProjectVolumeFile, vol.ID)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when continuous auth revoked, got %d %s", rec.Code, rec.Body.String())
	}
}

type failingResponseWriter struct {
	*httptest.ResponseRecorder
}

func (w *failingResponseWriter) Write(_ []byte) (int, error) {
	return 0, errors.New("broken pipe")
}

func TestDownloadProjectVolumeFileClosesStreamBeforeWaitOnPeekWriteFailure(t *testing.T) {
	reader, writer := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		// Write > 32KiB so writer blocks until reader is closed.
		_, _ = writer.Write(bytes.Repeat([]byte("a"), 64*1024))
		_ = writer.Close()
	}()
	pipeStream := &pipeWaitStream{reader: reader, done: done}
	svc := &fakeVolumeBrowseService{
		downloadFn: func(_ context.Context, _ model.ProjectVolume, _ string, _ int64) (volumeBrowseDownloadStream, error) {
			return pipeStream, nil
		},
	}
	handler, host, vol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeFilesystem, model.ProjectVolumeLifecycleReady, svc)
	host.bearer = true
	host.zeroDeadline = true

	gin.SetMode(gin.TestMode)
	baseRecorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(&failingResponseWriter{ResponseRecorder: baseRecorder})
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/projects/prj_1/volumes/vol_1/files/download?path=/big.bin", nil)
	ctx.Params = gin.Params{
		{Key: "projectId", Value: "prj_1"},
		{Key: "volumeId", Value: vol.ID},
	}

	finished := make(chan struct{})
	go func() {
		handler.DownloadProjectVolumeFile(ctx)
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("DownloadProjectVolumeFile deadlocked on peek write failure")
	}
}

type pipeWaitStream struct {
	reader *io.PipeReader
	done   <-chan struct{}
}

func (s *pipeWaitStream) Read(p []byte) (int, error) { return s.reader.Read(p) }
func (s *pipeWaitStream) Close() error               { return s.reader.Close() }
func (s *pipeWaitStream) Wait() (volumebrowse.DownloadResult, error) {
	<-s.done
	return volumebrowse.DownloadResult{}, nil
}

func TestCloseProjectVolumeBrowseSession(t *testing.T) {
	closed := false
	svc := &fakeVolumeBrowseService{
		closeFn: func(_ context.Context, vol model.ProjectVolume) error {
			closed = vol.ID == "vol_1"
			return nil
		},
	}
	handler, _, vol := setupBrowseHandlerFixture(t, model.ProjectVolumeModeFilesystem, model.ProjectVolumeLifecycleReady, svc)
	rec := performBrowseRequest(http.MethodDelete, "/api/v1/projects/prj_1/volumes/vol_1/browse-session", "", nil, handler.CloseProjectVolumeBrowseSession, vol.ID)
	if rec.Code != http.StatusNoContent || !closed {
		t.Fatalf("expected 204 and closed=true, got status=%d closed=%v body=%s", rec.Code, closed, rec.Body.String())
	}
}
