package gatewayapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openGatewayAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Project{},
		&model.Application{},
		&model.DeploymentTarget{},
		&model.GatewayRoute{},
		&model.GatewayRouteAuthCredential{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func newGatewayAuthTestEnv(t *testing.T, gatewayClass string) (*Handler, *aiGatewayTestHost, *gorm.DB, model.Project, model.GatewayRoute) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := openGatewayAuthTestDB(t)
	user := model.User{ID: "usr_owner", Name: "Owner", Email: "owner@example.com", Role: authz.PlatformRoleUser}
	project := model.Project{ID: "prj_1", Identifier: "demo", Name: "Demo"}
	app := model.Application{ID: "app_1", ProjectID: project.ID, Identifier: "loki", Name: "Loki"}
	target := model.DeploymentTarget{ID: "dplt_1", ProjectID: project.ID, ApplicationID: app.ID, Name: "prod", Stage: "production"}
	route := model.GatewayRoute{
		ID:                 "gwr_1",
		ProjectID:          project.ID,
		ApplicationID:      app.ID,
		DeploymentTargetID: target.ID,
		Host:               "loki.apps.example.com",
		DomainSuffix:       "apps.example.com",
		Path:               "/",
		ServicePort:        3100,
		TLSMode:            "http-only",
		AuthMode:           model.GatewayRouteAuthModeBasic,
		Enabled:            true,
		UpdatedAt:          time.Now().UTC(),
	}
	for _, record := range []any{&project, &app, &target, &route} {
		if err := db.Create(record).Error; err != nil {
			t.Fatalf("seed %T: %v", record, err)
		}
	}

	baseHost := &apihosttest.TestHost{DB: db, User: user}
	host := &aiGatewayTestHost{
		TestHost: baseHost,
		cluster: model.RuntimeCluster{
			ID:                       "cls_1",
			GatewayClassName:         gatewayClass,
			GatewayDomainSuffixesRaw: "apps.example.com",
		},
	}
	return New(host), host, db, project, route
}

func TestNormalizeGatewayRouteAuthModeAndClusterSupport(t *testing.T) {
	if mode, ok := normalizeGatewayRouteAuthMode(""); !ok || mode != model.GatewayRouteAuthModeNone {
		t.Fatalf("empty mode = (%q, %v), want none", mode, ok)
	}
	if mode, ok := normalizeGatewayRouteAuthMode("BASIC"); !ok || mode != model.GatewayRouteAuthModeBasic {
		t.Fatalf("BASIC mode = (%q, %v), want basic", mode, ok)
	}
	if _, ok := normalizeGatewayRouteAuthMode("jwt"); ok {
		t.Fatal("expected unknown auth mode to fail")
	}

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	if !validateGatewayRouteAuthForCluster(c, model.GatewayRouteAuthModeBasic, model.RuntimeCluster{GatewayClassName: "traefik"}, "https://devops.example.com") {
		t.Fatalf("expected traefik cluster to support basic auth, status=%d body=%s", rec.Code, rec.Body.String())
	}

	recUnsupported := httptest.NewRecorder()
	cUnsupported, _ := gin.CreateTestContext(recUnsupported)
	if validateGatewayRouteAuthForCluster(cUnsupported, model.GatewayRouteAuthModeBasic, model.RuntimeCluster{GatewayClassName: "envoy-gateway"}, "https://devops.example.com") {
		t.Fatal("expected envoy-gateway to be rejected")
	}
	if recUnsupported.Code != http.StatusBadRequest || !strings.Contains(recUnsupported.Body.String(), "gateway_route.auth_adapter_unsupported") {
		t.Fatalf("unexpected unsupported response: status=%d body=%s", recUnsupported.Code, recUnsupported.Body.String())
	}
}

func TestGatewayRouteBasicAuthCredentialCRUDAndValidation(t *testing.T) {
	handler, host, db, project, route := newGatewayAuthTestEnv(t, "traefik")
	router := gin.New()
	router.GET("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials", handler.ListGatewayRouteAuthCredentials)
	router.POST("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials", handler.CreateGatewayRouteAuthCredential)
	router.DELETE("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials/:credentialId", handler.DeleteGatewayRouteAuthCredential)

	basePath := "/api/v1/projects/" + project.ID + "/gateway-routes/" + route.ID + "/auth-credentials"

	// 1. Reject reserved __luna_ username and short/oversized password.
	for _, tc := range []struct {
		body string
		code string
	}{
		{`{"name":"__luna_locked__","password":"password123"}`, "gateway_route.auth_credential_name_invalid"},
		{`{"name":"bad:user","password":"password123"}`, "gateway_route.auth_credential_name_invalid"},
		{`{"name":"ops","password":"short"}`, "gateway_route.auth_credential_password_invalid"},
		{`{"name":"ops","password":"` + strings.Repeat("a", 73) + `"}`, "gateway_route.auth_credential_password_invalid"},
	} {
		req := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.code) {
			t.Fatalf("body=%s -> status=%d resp=%s, want 400 %s", tc.body, rec.Code, rec.Body.String(), tc.code)
		}
	}

	// 2. Create valid basic_user credential.
	createReq := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(`{"name":"ops-bot","password":"super-secret-pass"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), "super-secret-pass") || strings.Contains(createRec.Body.String(), "secretHash") || strings.Contains(createRec.Body.String(), "$2") {
		t.Fatalf("response must never echo password or hash: %s", createRec.Body.String())
	}
	var created model.GatewayRouteAuthCredential
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	if created.ID == "" || created.Name != "ops-bot" || created.Kind != model.GatewayRouteAuthCredentialKindBasicUser {
		t.Fatalf("unexpected created credential: %#v", created)
	}
	if len(host.appliedRoutes) != 1 || host.appliedRoutes[0] != route.ID {
		t.Fatalf("expected gateway apply enqueued once, got %v", host.appliedRoutes)
	}

	// Verify bcrypt hash stored in DB matches password.
	var stored model.GatewayRouteAuthCredential
	if err := db.First(&stored, "id = ?", created.ID).Error; err != nil {
		t.Fatalf("load stored credential: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(stored.SecretHash), []byte("super-secret-pass")); err != nil {
		t.Fatalf("stored bcrypt hash failed comparison: %v", err)
	}

	// 3. Duplicate active name returns 409.
	dupReq := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(`{"name":"ops-bot","password":"another-secret-pass"}`))
	dupReq.Header.Set("Content-Type", "application/json")
	dupRec := httptest.NewRecorder()
	router.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict || !strings.Contains(dupRec.Body.String(), "gateway_route.auth_credential_exists") {
		t.Fatalf("duplicate status = %d body = %s, want 409", dupRec.Code, dupRec.Body.String())
	}

	// 4. List & count helper return 1 active credential.
	listReq := httptest.NewRequest(http.MethodGet, basePath, nil)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", listRec.Code, listRec.Body.String())
	}
	var items []model.GatewayRouteAuthCredential
	if err := json.Unmarshal(listRec.Body.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("unexpected list items: %#v", items)
	}

	routes := []model.GatewayRoute{route}
	handler.populateGatewayRouteAuthCounts(context.Background(), routes)
	if routes[0].AuthCredentialCount != 1 {
		t.Fatalf("AuthCredentialCount = %d, want 1", routes[0].AuthCredentialCount)
	}

	// 5. Delete revokes credential, enqueues sync, and allows re-creation of same username.
	delReq := httptest.NewRequest(http.MethodDelete, basePath+"/"+created.ID, nil)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body = %s", delRec.Code, delRec.Body.String())
	}
	if len(host.appliedRoutes) != 2 {
		t.Fatalf("expected second gateway apply after delete, got %v", host.appliedRoutes)
	}

	recreateReq := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(`{"name":"ops-bot","password":"rotated-secret-pass"}`))
	recreateReq.Header.Set("Content-Type", "application/json")
	recreateRec := httptest.NewRecorder()
	router.ServeHTTP(recreateRec, recreateReq)
	if recreateRec.Code != http.StatusCreated {
		t.Fatalf("recreate after revoke status = %d body = %s", recreateRec.Code, recreateRec.Body.String())
	}
}

type failingEnqueueGatewayHost struct {
	*aiGatewayTestHost
	failEnqueue bool
}

func (h *failingEnqueueGatewayHost) EnqueueGatewayApply(ctx context.Context, route model.GatewayRoute, actorID string) bool {
	if h.failEnqueue {
		return false
	}
	return h.aiGatewayTestHost.EnqueueGatewayApply(ctx, route, actorID)
}

func TestGatewayRouteAuthCredentialCompensatesOnEnqueueFailureAndSkipsUpdatedAtWhenUnprotected(t *testing.T) {
	_, baseHost, db, project, route := newGatewayAuthTestEnv(t, "traefik")
	host := &failingEnqueueGatewayHost{aiGatewayTestHost: baseHost, failEnqueue: true}
	handler := New(host)
	router := gin.New()
	router.POST("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials", handler.CreateGatewayRouteAuthCredential)
	router.DELETE("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials/:credentialId", handler.DeleteGatewayRouteAuthCredential)
	basePath := "/api/v1/projects/" + project.ID + "/gateway-routes/" + route.ID + "/auth-credentials"

	// 1. Create fails to enqueue -> 503 and DB is compensated so retry succeeds cleanly.
	req := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(`{"name":"retry-user","password":"super-secret-pass"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on enqueue failure, got %d body=%s", rec.Code, rec.Body.String())
	}
	var count int64
	if err := db.Model(&model.GatewayRouteAuthCredential{}).Where("route_id = ?", route.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("expected compensated 0 credentials after enqueue failure, count=%d err=%v", count, err)
	}

	// Retry once enqueue recovers -> 201.
	host.failEnqueue = false
	retryReq := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(`{"name":"retry-user","password":"super-secret-pass"}`))
	retryReq.Header.Set("Content-Type", "application/json")
	retryRec := httptest.NewRecorder()
	router.ServeHTTP(retryRec, retryReq)
	if retryRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on retry, got %d body=%s", retryRec.Code, retryRec.Body.String())
	}
	var created model.GatewayRouteAuthCredential
	_ = json.Unmarshal(retryRec.Body.Bytes(), &created)

	// 2. Delete fails to enqueue -> 503 and revoked_at is restored to NULL so credential stays visible & retryable.
	host.failEnqueue = true
	delReq := httptest.NewRequest(http.MethodDelete, basePath+"/"+created.ID, nil)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on delete enqueue failure, got %d body=%s", delRec.Code, delRec.Body.String())
	}
	var restored model.GatewayRouteAuthCredential
	if err := db.First(&restored, "id = ?", created.ID).Error; err != nil || restored.RevokedAt != nil {
		t.Fatalf("expected revoked_at compensated back to nil, cred=%#v err=%v", restored, err)
	}

	// 3. When route authMode=none, creating a credential must NOT bump gateway_routes.updated_at.
	host.failEnqueue = false
	originalUpdatedAt := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	if err := db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Updates(map[string]any{
		"auth_mode":  model.GatewayRouteAuthModeNone,
		"updated_at": originalUpdatedAt,
	}).Error; err != nil {
		t.Fatalf("set route none: %v", err)
	}
	noneReq := httptest.NewRequest(http.MethodPost, basePath, bytes.NewBufferString(`{"name":"preseed-user","password":"super-secret-pass"}`))
	noneReq.Header.Set("Content-Type", "application/json")
	noneRec := httptest.NewRecorder()
	router.ServeHTTP(noneRec, noneReq)
	if noneRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on none route, got %d body=%s", noneRec.Code, noneRec.Body.String())
	}
	var afterRoute model.GatewayRoute
	_ = db.First(&afterRoute, "id = ?", route.ID)
	if !afterRoute.UpdatedAt.UTC().Equal(originalUpdatedAt) {
		t.Fatalf("updated_at changed on none route: got %v, want %v", afterRoute.UpdatedAt, originalUpdatedAt)
	}
}
