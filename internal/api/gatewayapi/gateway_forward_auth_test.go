package gatewayapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func openForwardAuthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.UserSession{},
		&model.AccessToken{},
		&model.Project{},
		&model.ProjectMember{},
		&model.Application{},
		&model.DeploymentTarget{},
		&model.GatewayRoute{},
		&model.GatewayRouteAuthCredential{},
		&model.GatewayAuthCode{},
		&model.GatewayAuthSession{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func newForwardAuthTestEnv(t *testing.T) (*Handler, *aiGatewayTestHost, *gorm.DB, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := openForwardAuthTestDB(t)
	owner := model.User{ID: "usr_owner", Name: "Owner", Email: "owner@example.com", Role: authz.PlatformRoleUser}
	db.Create(&owner)
	project := model.Project{ID: "prj_1", Identifier: "demo", Name: "Demo"}
	db.Create(&project)
	db.Create(&model.ProjectMember{ProjectID: project.ID, UserID: owner.ID, Role: authz.ProjectRoleOwner})
	app := model.Application{ID: "app_1", ProjectID: project.ID, Name: "Web", Identifier: "web"}
	db.Create(&app)
	target := model.DeploymentTarget{ID: "tgt_1", ProjectID: project.ID, ApplicationID: app.ID, Name: "prod", Stage: "prod", Enabled: true}
	db.Create(&target)

	base := &apihosttest.TestHost{DB: db, User: owner}
	host := &aiGatewayTestHost{
		TestHost:      base,
		publicBaseURL: "https://devops.example.com",
		cluster: model.RuntimeCluster{
			ID:               "cls_1",
			GatewayClassName: "traefik",
		},
	}
	handler := New(host)
	router := gin.New()
	router.GET("/api/v1/gateway/forward-auth", handler.ForwardAuthGatewayRoute)
	router.POST("/api/v1/gateway/auth/authorize", handler.AuthorizeGatewayRouteSSO)
	router.GET("/api/v1/gateway/auth/logged-out-target", handler.VerifyGatewayRouteSSOLogoutTarget)
	router.GET("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials", handler.ListGatewayRouteAuthCredentials)
	router.POST("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials", handler.CreateGatewayRouteAuthCredential)
	router.DELETE("/api/v1/projects/:projectId/gateway-routes/:routeId/auth-credentials/:credentialId", handler.DeleteGatewayRouteAuthCredential)
	return handler, host, db, router
}

func TestForwardAuthBearerTokenPATAndBypassPaths(t *testing.T) {
	_, _, db, router := newForwardAuthTestEnv(t)

	cfg := model.GatewayRouteAuthConfig{
		BypassPaths:      []string{"/healthz", "/api/webhook/"},
		AllowPlatformPAT: true,
		PassUserHeaders:  true,
	}
	route := model.GatewayRoute{
		ID:                 "gwr_bearer_1",
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "loki.example.com",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModeBearer,
		AuthConfigJSON:     model.EncodeGatewayRouteAuthConfig(cfg),
		Enabled:            true,
		DeleteStatus:       "active",
	}
	db.Create(&route)

	// 1. 创建 Bearer Token（仅返回一次明文，列表不回显）。
	createBody := bytes.NewBufferString(`{"kind":"bearer_token","name":"prod-alloy","expiresInDays":30}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/prj_1/gateway-routes/gwr_bearer_1/auth-credentials", createBody)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create bearer token status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created model.GatewayRouteAuthCredential
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created token: %v", err)
	}
	if !strings.HasPrefix(created.PlainToken, "lgwt_") || len(created.PlainToken) < 40 {
		t.Fatalf("expected lgwt_ plaintext token on creation, got %q", created.PlainToken)
	}
	if created.TokenPrefix != created.PlainToken[:12] {
		t.Fatalf("tokenPrefix = %q, want %q", created.TokenPrefix, created.PlainToken[:12])
	}

	// 列表绝不回显明文 Token。
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/projects/prj_1/gateway-routes/gwr_bearer_1/auth-credentials", nil)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if strings.Contains(listRec.Body.String(), created.PlainToken) {
		t.Fatalf("list response must never echo plaintext token")
	}

	// 2. Host 不匹配 -> 统一返回 401（防止 401 vs 403 路由枚举 Oracle）。
	hostReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
	hostReq.Header.Set("X-Forwarded-Host", "evil.example.com")
	hostReq.Header.Set("X-Forwarded-Uri", "/loki/api/v1/push")
	hostReq.Header.Set("Authorization", "Bearer "+created.PlainToken)
	hostRec := httptest.NewRecorder()
	router.ServeHTTP(hostRec, hostReq)
	if hostRec.Code != http.StatusUnauthorized {
		t.Fatalf("host mismatch status = %d, want 401", hostRec.Code)
	}

	// 3. 合法路由 Bearer Token -> 200，更新 last_used_at，不注入 X-Luna-User-* 且剥离 Authorization。
	okReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
	okReq.Header.Set("X-Forwarded-Host", "loki.example.com")
	okReq.Header.Set("X-Forwarded-Uri", "/loki/api/v1/push")
	okReq.Header.Set("Authorization", "Bearer "+created.PlainToken)
	okRec := httptest.NewRecorder()
	router.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("valid bearer token status = %d, body = %s", okRec.Code, okRec.Body.String())
	}
	if okRec.Header().Get("X-Luna-User-Id") != "" || okRec.Header().Get("Authorization") != "" {
		t.Fatalf("route bearer token must not set X-Luna-User-Id or echo Authorization")
	}

	// 4. BypassPaths 放行与穿越/矩阵参数/双编码/绝对 URI 拦截。
	for _, tc := range []struct {
		uri  string
		want int
	}{
		{"/healthz", http.StatusOK},
		{"/healthz/ready", http.StatusOK},
		{"/api/webhook/github", http.StatusOK},
		{"/healthz-admin", http.StatusUnauthorized},
		{"/healthz/../secret", http.StatusUnauthorized},
		{"/healthz/%2e%2e/secret", http.StatusUnauthorized},
		{"/healthz/..;/admin", http.StatusUnauthorized},
		{"/healthz/..%3b/admin", http.StatusUnauthorized},
		{"/healthz/%252e%252e/admin", http.StatusUnauthorized},
		{"/healthz//admin", http.StatusUnauthorized},
		{"http://anything/healthz", http.StatusBadRequest},
		{"/.luna-auth/callback", http.StatusUnauthorized},
	} {
		bpReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
		bpReq.Header.Set("X-Forwarded-Host", "loki.example.com")
		bpReq.Header.Set("X-Forwarded-Uri", tc.uri)
		bpRec := httptest.NewRecorder()
		router.ServeHTTP(bpRec, bpReq)
		if bpRec.Code != tc.want {
			t.Fatalf("bypass uri %q status = %d, want %d", tc.uri, bpRec.Code, tc.want)
		}
		if bpRec.Header().Get("X-Luna-User-Id") != "" {
			t.Fatalf("bypass uri %q must never set X-Luna-User-Id", tc.uri)
		}
	}

	// 4.5 BypassPaths 上携带平台 PAT (lyd_*) 或 OAuth Token (lyo_*) 时必须剥离 Authorization，防止泄漏到上游容器。
	for _, platformTok := range []string{"Bearer lyd_high_priv_pat", "Bearer lyo_oauth_access_token"} {
		stripReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
		stripReq.Header.Set("X-Forwarded-Host", "loki.example.com")
		stripReq.Header.Set("X-Forwarded-Uri", "/healthz")
		stripReq.Header.Set("Authorization", platformTok)
		stripRec := httptest.NewRecorder()
		router.ServeHTTP(stripRec, stripReq)
		if stripRec.Code != http.StatusOK {
			t.Fatalf("bypass path with %q status = %d, want 200", platformTok, stripRec.Code)
		}
		if stripRec.Header().Get("Authorization") != "" {
			t.Fatalf("bypass path must strip platform token %q, got %q", platformTok, stripRec.Header().Get("Authorization"))
		}
	}

	// 5. 平台 PAT（具备项目成员身份 + gateway:read scope）-> 200 + X-Luna-User-*，且绝不回写 Authorization（防 PAT 泄漏到业务 Pod）。
	plainPAT := "pat_valid_owner_token"
	db.Create(&model.AccessToken{
		ID:        "tok_1",
		UserID:    "usr_owner",
		Name:      "ops-pat",
		Source:    model.AccessTokenSourcePersonal,
		TokenHash: transportapi.HashToken(plainPAT),
		Scope:     "gateway:read",
	})
	patReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
	patReq.Header.Set("X-Forwarded-Host", "loki.example.com")
	patReq.Header.Set("X-Forwarded-Uri", "/metrics")
	patReq.Header.Set("Authorization", "Bearer "+plainPAT)
	patRec := httptest.NewRecorder()
	router.ServeHTTP(patRec, patReq)
	if patRec.Code != http.StatusOK {
		t.Fatalf("valid PAT status = %d, body = %s", patRec.Code, patRec.Body.String())
	}
	if patRec.Header().Get("X-Luna-User-Id") != "usr_owner" || patRec.Header().Get("X-Luna-User-Email") != "owner@example.com" {
		t.Fatalf("expected X-Luna-User headers for PAT, got id=%q email=%q", patRec.Header().Get("X-Luna-User-Id"), patRec.Header().Get("X-Luna-User-Email"))
	}
	if patRec.Header().Get("Authorization") != "" {
		t.Fatalf("PAT must be stripped from upstream Authorization header, got %q", patRec.Header().Get("Authorization"))
	}

	// 非项目成员 PAT -> 401。
	outsider := model.User{ID: "usr_outsider", Name: "Outsider", Email: "out@example.com", Role: authz.PlatformRoleUser}
	db.Create(&outsider)
	outsiderPAT := "pat_outsider_token"
	db.Create(&model.AccessToken{
		ID:        "tok_out",
		UserID:    outsider.ID,
		Name:      "out-pat",
		Source:    model.AccessTokenSourcePersonal,
		TokenHash: transportapi.HashToken(outsiderPAT),
		Scope:     "gateway:read",
	})
	outReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
	outReq.Header.Set("X-Forwarded-Host", "loki.example.com")
	outReq.Header.Set("X-Forwarded-Uri", "/metrics")
	outReq.Header.Set("Authorization", "Bearer "+outsiderPAT)
	outRec := httptest.NewRecorder()
	router.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusUnauthorized {
		t.Fatalf("outsider PAT status = %d, want 401", outRec.Code)
	}

	// 6. 吊销路由 Bearer Token -> 立即返回 401。
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/prj_1/gateway-routes/gwr_bearer_1/auth-credentials/"+created.ID, nil)
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete bearer token status = %d", delRec.Code)
	}
	revokedReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_bearer_1", nil)
	revokedReq.Header.Set("X-Forwarded-Host", "loki.example.com")
	revokedReq.Header.Set("X-Forwarded-Uri", "/loki/api/v1/push")
	revokedReq.Header.Set("Authorization", "Bearer "+created.PlainToken)
	revokedRec := httptest.NewRecorder()
	router.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bearer token status = %d, want 401", revokedRec.Code)
	}
}

func TestForwardAuthPlatformSSOFullFlowAndRevocation(t *testing.T) {
	_, host, db, router := newForwardAuthTestEnv(t)

	cfg := model.GatewayRouteAuthConfig{
		SSOScope:          model.GatewayRouteSSOScopeProjectMembers,
		PassUserHeaders:   true,
		AllowBearerBypass: true,
	}
	route := model.GatewayRoute{
		ID:                 "gwr_sso_1",
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "app.custom.com",
		HostnameAliases:    "evil.attacker.com",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModePlatformSSO,
		AuthConfigJSON:     model.EncodeGatewayRouteAuthConfig(cfg),
		Enabled:            true,
		DeleteStatus:       "active",
	}
	db.Create(&route)

	// 1. 未认证 HTML 浏览器访问 -> 302 跳转平台授权页并写入 __Host-luna_gw_state 防多租户子域 Cookie Tossing / Login CSRF。
	htmlReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	htmlReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	htmlReq.Header.Set("X-Forwarded-Proto", "http") // TLS 路由不允许被 X-Forwarded-Proto 降级为 http
	htmlReq.Header.Set("X-Forwarded-Uri", "/dashboard?tab=logs")
	htmlReq.Header.Set("X-Forwarded-Method", "GET")
	htmlReq.Header.Set("Accept", "text/html,application/xhtml+xml")
	htmlRec := httptest.NewRecorder()
	router.ServeHTTP(htmlRec, htmlReq)
	if htmlRec.Code != http.StatusFound {
		t.Fatalf("unauthenticated HTML status = %d, want 302", htmlRec.Code)
	}
	loc := htmlRec.Header().Get("Location")
	parsedAuthzLoc, err := url.Parse(loc)
	if err != nil || parsedAuthzLoc.Path != "/gateway-auth/authorize" || parsedAuthzLoc.Query().Get("routeId") != "gwr_sso_1" {
		t.Fatalf("unexpected authorize redirect location: %q", loc)
	}
	if !strings.HasPrefix(parsedAuthzLoc.Query().Get("redirect"), "https://app.custom.com/") {
		t.Fatalf("TLS route redirect should stay https, got %q", parsedAuthzLoc.Query().Get("redirect"))
	}
	ssoState := parsedAuthzLoc.Query().Get("state")
	if !strings.HasPrefix(ssoState, gatewayAuthStatePrefix) {
		t.Fatalf("expected state query param, got %q", ssoState)
	}
	var stateCookie *http.Cookie
	for _, c := range htmlRec.Result().Cookies() {
		if c.Name == gatewayHostSSOStateCookie {
			stateCookie = c
		}
	}
	if stateCookie == nil || stateCookie.Value != ssoState || !stateCookie.HttpOnly || !stateCookie.Secure || stateCookie.Path != "/" {
		t.Fatalf("expected HttpOnly Secure Path=/ __Host-luna_gw_state cookie matching state, got %+v", stateCookie)
	}

	// 2. 未认证 API/XHR 访问 -> 401（不 302）。
	apiReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	apiReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	apiReq.Header.Set("X-Forwarded-Uri", "/api/items")
	apiReq.Header.Set("X-Forwarded-Method", "GET")
	apiReq.Header.Set("Accept", "application/json")
	apiRec := httptest.NewRecorder()
	router.ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated JSON status = %d, want 401", apiRec.Code)
	}

	// 3. POST /api/v1/gateway/auth/authorize 未登录 -> 401。
	unauthAuthzReq := httptest.NewRequest(http.MethodPost, "/api/v1/gateway/auth/authorize",
		bytes.NewBufferString(`{"routeId":"gwr_sso_1","redirect":"https://app.custom.com/dashboard?tab=logs","state":"`+ssoState+`"}`))
	unauthAuthzReq.Header.Set("Content-Type", "application/json")
	unauthAuthzRec := httptest.NewRecorder()
	router.ServeHTTP(unauthAuthzRec, unauthAuthzReq)
	if unauthAuthzRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated authorize status = %d, want 401", unauthAuthzRec.Code)
	}

	// 4. 登录后测试 Open Redirect / HTTP 降级 / 任意端口防护与正常签发 code。
	userSession := model.UserSession{
		ID:        "ses_1",
		UserID:    "usr_owner",
		TokenHash: transportapi.HashToken("sess_plain"),
		ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
	}
	db.Create(&userSession)
	host.cookieSession = &userSession

	for _, badRedirect := range []string{
		"https://evil.com/steal",
		"https://evil.attacker.com/via-unvalidated-alias",
		"http://app.custom.com/downgrade",
		"https://app.custom.com:8888/arbitrary-port",
		"https://app.custom.com/.luna-auth/callback",
	} {
		badReq := httptest.NewRequest(http.MethodPost, "/api/v1/gateway/auth/authorize",
			bytes.NewBufferString(`{"routeId":"gwr_sso_1","redirect":"`+badRedirect+`","state":"`+ssoState+`"}`))
		badReq.Header.Set("Content-Type", "application/json")
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("bad redirect %q status = %d, want 400", badRedirect, badRec.Code)
		}
	}

	okAuthzReq := httptest.NewRequest(http.MethodPost, "/api/v1/gateway/auth/authorize",
		bytes.NewBufferString(`{"routeId":"gwr_sso_1","redirect":"https://app.custom.com/dashboard?tab=logs","state":"`+ssoState+`"}`))
	okAuthzReq.Header.Set("Content-Type", "application/json")
	okAuthzRec := httptest.NewRecorder()
	router.ServeHTTP(okAuthzRec, okAuthzReq)
	if okAuthzRec.Code != http.StatusOK {
		t.Fatalf("authorize status = %d, body = %s", okAuthzRec.Code, okAuthzRec.Body.String())
	}
	var authzResp GatewayRouteSSOAuthorizeResponse
	if err := json.Unmarshal(okAuthzRec.Body.Bytes(), &authzResp); err != nil {
		t.Fatalf("decode authorize response: %v", err)
	}
	parsedCB, err := url.Parse(authzResp.CallbackURL)
	if err != nil || parsedCB.Host != "app.custom.com" || parsedCB.Path != gatewayAuthCallbackPath || !strings.HasPrefix(parsedCB.Query().Get("code"), "lgwc_") {
		t.Fatalf("unexpected callbackUrl: %q", authzResp.CallbackURL)
	}

	// 4.5 缺少 __luna_gw_state Cookie 的回调（Login CSRF）必须被拒绝且不消费 code。
	csrfCBReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	csrfCBReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	csrfCBReq.Header.Set("X-Forwarded-Proto", "https")
	csrfCBReq.Header.Set("X-Forwarded-Uri", parsedCB.RequestURI())
	csrfCBReq.Header.Set("X-Forwarded-Method", "GET")
	csrfCBRec := httptest.NewRecorder()
	router.ServeHTTP(csrfCBRec, csrfCBReq)
	if csrfCBRec.Code != http.StatusUnauthorized {
		t.Fatalf("callback without state cookie status = %d, want 401", csrfCBRec.Code)
	}

	// 5. 浏览器携带一次性 code + 匹配的 __luna_gw_state Cookie 访问 /.luna-auth/callback -> 302 + Set-Cookie(__luna_gw_auth)。
	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	cbReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	cbReq.Header.Set("X-Forwarded-Proto", "https")
	cbReq.Header.Set("X-Forwarded-Uri", parsedCB.RequestURI())
	cbReq.Header.Set("X-Forwarded-Method", "GET")
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	router.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("callback status = %d, body = %s", cbRec.Code, cbRec.Body.String())
	}
	if cbRec.Header().Get("Location") != "https://app.custom.com/dashboard?tab=logs" {
		t.Fatalf("callback redirect location = %q", cbRec.Header().Get("Location"))
	}
	var gwCookie *http.Cookie
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == gatewayHostSSOCookieName {
			gwCookie = c
		}
	}
	if gwCookie == nil || !strings.HasPrefix(gwCookie.Value, "lgws_") || !gwCookie.HttpOnly || !gwCookie.Secure || gwCookie.Path != "/" {
		t.Fatalf("expected HttpOnly Secure Path=/ __Host-luna_gw_auth cookie, got %+v", gwCookie)
	}

	// 6. 重放同一 code -> 401。
	replayReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	replayReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	replayReq.Header.Set("X-Forwarded-Proto", "https")
	replayReq.Header.Set("X-Forwarded-Uri", parsedCB.RequestURI())
	replayReq.AddCookie(stateCookie)
	replayRec := httptest.NewRecorder()
	router.ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed code status = %d, want 401", replayRec.Code)
	}

	// 7. 携带 __Host-luna_gw_auth Cookie 访问业务路径 -> 200 + X-Luna-User-*，
	//    同时验证 allowBearerBypass=true 时不误拦截业务自身 Authorization: Bearer <app-jwt>，且剥离网关 Cookie 保留业务 Cookie。
	authedReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	authedReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	authedReq.Header.Set("X-Forwarded-Proto", "https")
	authedReq.Header.Set("X-Forwarded-Uri", "/dashboard?tab=logs")
	authedReq.Header.Set("Authorization", "Bearer upstream-app-jwt-token")
	authedReq.AddCookie(gwCookie)
	authedReq.AddCookie(&http.Cookie{Name: "app_session", Value: "biz-123"})
	authedRec := httptest.NewRecorder()
	router.ServeHTTP(authedRec, authedReq)
	if authedRec.Code != http.StatusOK {
		t.Fatalf("authenticated cookie status = %d, body = %s", authedRec.Code, authedRec.Body.String())
	}
	if authedRec.Header().Get("X-Luna-User-Id") != "usr_owner" {
		t.Fatalf("expected X-Luna-User-Id=usr_owner, got %q", authedRec.Header().Get("X-Luna-User-Id"))
	}
	if authedRec.Header().Get("Authorization") != "Bearer upstream-app-jwt-token" {
		t.Fatalf("expected non-gateway Bearer Authorization preserved on platform_sso cookie request, got %q", authedRec.Header().Get("Authorization"))
	}
	if gotCookie := authedRec.Header().Get("Cookie"); gotCookie != "app_session=biz-123" {
		t.Fatalf("expected gateway cookie stripped and app cookie preserved, got %q", gotCookie)
	}

	// 7.1 同名重复 __Host-luna_gw_auth Cookie（防子域 Cookie Tossing）-> 401 拒绝。
	dupReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	dupReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	dupReq.Header.Set("X-Forwarded-Proto", "https")
	dupReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	dupReq.AddCookie(&http.Cookie{Name: gatewayHostSSOCookieName, Value: "lgws_attacker_tossed"})
	dupReq.AddCookie(gwCookie)
	dupRec := httptest.NewRecorder()
	router.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusUnauthorized {
		t.Fatalf("duplicate gateway cookie expected 401, got %d", dupRec.Code)
	}

	// 7.2 platform_sso 且关闭 allowBearerBypass 时，Cookie 请求携带平台 PAT (lyd_*) / OAuth (lyo_*) 必须放行但剥离 Authorization。
	cfgNoBypass := cfg
	cfgNoBypass.AllowBearerBypass = false
	db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Update("auth_config_json", model.EncodeGatewayRouteAuthConfig(cfgNoBypass))
	for _, platformTok := range []string{"Bearer lyd_should_not_leak", "Bearer lyo_should_not_leak"} {
		cookiePATReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
		cookiePATReq.Header.Set("X-Forwarded-Host", "app.custom.com")
		cookiePATReq.Header.Set("X-Forwarded-Proto", "https")
		cookiePATReq.Header.Set("X-Forwarded-Uri", "/dashboard")
		cookiePATReq.Header.Set("Authorization", platformTok)
		cookiePATReq.AddCookie(gwCookie)
		cookiePATRec := httptest.NewRecorder()
		router.ServeHTTP(cookiePATRec, cookiePATReq)
		if cookiePATRec.Code != http.StatusOK || cookiePATRec.Header().Get("Authorization") != "" {
			t.Fatalf("expected 200 with stripped %q Authorization, got status=%d auth=%q", platformTok, cookiePATRec.Code, cookiePATRec.Header().Get("Authorization"))
		}
	}
	db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Update("auth_config_json", model.EncodeGatewayRouteAuthConfig(cfg))

	// 7.5 前置限流触发时，即使携带有效 Cookie 也直接返回 429 阻止继续撞库。
	host.ratePeekFn = func(string, int) (bool, error) { return false, nil }
	limitedReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	limitedReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	limitedReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	limitedReq.AddCookie(gwCookie)
	limitedRec := httptest.NewRecorder()
	router.ServeHTTP(limitedRec, limitedReq)
	if limitedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited cookie request status = %d, want 429", limitedRec.Code)
	}
	host.ratePeekFn = nil

	// 8. 移出项目成员 -> 立即返回 403（无死循环 302）。
	db.Where("project_id = ? AND user_id = ?", "prj_1", "usr_owner").Delete(&model.ProjectMember{})
	removedReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	removedReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	removedReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	removedReq.Header.Set("Accept", "text/html")
	removedReq.AddCookie(gwCookie)
	removedRec := httptest.NewRecorder()
	router.ServeHTTP(removedRec, removedReq)
	if removedRec.Code != http.StatusForbidden {
		t.Fatalf("removed member status = %d, want 403", removedRec.Code)
	}

	// 9. 恢复成员但注销平台主会话 -> 立即失效（重定向登录页 + 清除 Cookie）。
	db.Create(&model.ProjectMember{ProjectID: "prj_1", UserID: "usr_owner", Role: authz.ProjectRoleOwner})
	db.Where("id = ?", userSession.ID).Delete(&model.UserSession{})
	loggedOutReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_1", nil)
	loggedOutReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	loggedOutReq.Header.Set("X-Forwarded-Proto", "https")
	loggedOutReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	loggedOutReq.Header.Set("Accept", "text/html")
	loggedOutReq.AddCookie(gwCookie)
	loggedOutRec := httptest.NewRecorder()
	router.ServeHTTP(loggedOutRec, loggedOutReq)
	if loggedOutRec.Code != http.StatusFound {
		t.Fatalf("logged-out platform session status = %d, want 302", loggedOutRec.Code)
	}
}

func TestForwardAuthPlatformSSOLogoutFlow(t *testing.T) {
	handler, host, db, router := newForwardAuthTestEnv(t)
	codec, err := secret.NewCodec("test-gateway-platform-sso-master-key-32bytes")
	if err != nil {
		t.Fatalf("new codec: %v", err)
	}
	handler.secrets = secret.NewStore(db, nil, codec)

	cfg := model.GatewayRouteAuthConfig{
		SSOScope:        model.GatewayRouteSSOScopeProjectMembers,
		PassUserHeaders: true,
	}
	route := model.GatewayRoute{
		ID:                 "gwr_sso_logout",
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "app.custom.com",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModePlatformSSO,
		AuthConfigJSON:     model.EncodeGatewayRouteAuthConfig(cfg),
		Enabled:            true,
		DeleteStatus:       "active",
	}
	db.Create(&route)

	now := time.Now().UTC()
	userSession := model.UserSession{
		ID:        "sess_logout_1",
		UserID:    "usr_owner",
		TokenHash: "hash_sess_logout_1",
		ExpiresAt: now.Add(24 * time.Hour),
		CreatedAt: now,
	}
	db.Create(&userSession)
	host.cookieSession = &userSession

	// 1. 走完整授权回调拿到 __Host-luna_gw_auth Cookie。
	initReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_logout", nil)
	initReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	initReq.Header.Set("X-Forwarded-Proto", "https")
	initReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	initReq.Header.Set("X-Forwarded-Method", "GET")
	initReq.Header.Set("Accept", "text/html")
	initRec := httptest.NewRecorder()
	router.ServeHTTP(initRec, initReq)
	if initRec.Code != http.StatusFound {
		t.Fatalf("init status = %d, want 302", initRec.Code)
	}
	initLoc, _ := url.Parse(initRec.Header().Get("Location"))
	ssoState := initLoc.Query().Get("state")
	var stateCookie *http.Cookie
	for _, c := range initRec.Result().Cookies() {
		if c.Name == gatewayHostSSOStateCookie {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("missing state cookie")
	}

	authzReq := httptest.NewRequest(http.MethodPost, "/api/v1/gateway/auth/authorize",
		bytes.NewBufferString(`{"routeId":"gwr_sso_logout","redirect":"https://app.custom.com/dashboard","state":"`+ssoState+`"}`))
	authzReq.Header.Set("Content-Type", "application/json")
	authzRec := httptest.NewRecorder()
	router.ServeHTTP(authzRec, authzReq)
	if authzRec.Code != http.StatusOK {
		t.Fatalf("authorize status = %d, body = %s", authzRec.Code, authzRec.Body.String())
	}
	var authzResp GatewayRouteSSOAuthorizeResponse
	if err := json.Unmarshal(authzRec.Body.Bytes(), &authzResp); err != nil {
		t.Fatalf("unmarshal authorize resp: %v", err)
	}
	cbURL, _ := url.Parse(authzResp.CallbackURL)

	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_logout", nil)
	cbReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	cbReq.Header.Set("X-Forwarded-Proto", "https")
	cbReq.Header.Set("X-Forwarded-Uri", cbURL.RequestURI())
	cbReq.Header.Set("X-Forwarded-Method", "GET")
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	router.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("callback status = %d, want 302", cbRec.Code)
	}
	var gwCookie *http.Cookie
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == gatewayHostSSOCookieName {
			gwCookie = c
		}
	}
	if gwCookie == nil || !strings.HasPrefix(gwCookie.Value, gatewayAuthSessionPrefix) {
		t.Fatalf("expected gateway session cookie, got %+v", gwCookie)
	}

	// 2. 非 GET 方法访问 /.luna-auth/logout -> 返回 405。
	postLogoutReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_logout", nil)
	postLogoutReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	postLogoutReq.Header.Set("X-Forwarded-Proto", "https")
	postLogoutReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/logout?redirect=/")
	postLogoutReq.Header.Set("X-Forwarded-Method", "POST")
	postLogoutReq.AddCookie(gwCookie)
	postLogoutRec := httptest.NewRecorder()
	router.ServeHTTP(postLogoutRec, postLogoutReq)
	if postLogoutRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST logout status = %d, want 405", postLogoutRec.Code)
	}

	// 3. GET /.luna-auth/logout?redirect=/dashboard?tab=1（前置 4 个伪造 Cookie Tossing 模拟）
	//    -> 仍须成功撤销第 5 个合法 HMAC 签名会话、清 Cookie、302 跳转带签名的平台已退出页。
	logoutReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_logout", nil)
	logoutReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	logoutReq.Header.Set("X-Forwarded-Proto", "https")
	logoutReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/logout?redirect="+url.QueryEscape("/dashboard?tab=1"))
	logoutReq.Header.Set("X-Forwarded-Method", "GET")
	logoutReq.Header.Set("Accept", "text/html")
	for i := 1; i <= 4; i++ {
		logoutReq.AddCookie(&http.Cookie{Name: gatewayHostSSOCookieName, Value: gatewayAuthSessionPrefix + "forged_" + strconv.Itoa(i)})
	}
	logoutReq.AddCookie(gwCookie)
	logoutRec := httptest.NewRecorder()
	router.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusFound {
		t.Fatalf("logout status = %d, want 302", logoutRec.Code)
	}
	logoutLoc, err := url.Parse(logoutRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse logout location: %v", err)
	}
	if logoutLoc.Scheme+"://"+logoutLoc.Host != "https://devops.example.com" || logoutLoc.Path != "/gateway-auth/logged-out" {
		t.Fatalf("unexpected logout redirect target: %q", logoutLoc.String())
	}
	if logoutLoc.Query().Get("routeId") != "gwr_sso_logout" {
		t.Fatalf("unexpected logout routeId: %q", logoutLoc.Query().Get("routeId"))
	}
	if logoutLoc.Query().Get("redirect") != "https://app.custom.com/dashboard?tab=1" {
		t.Fatalf("unexpected logout redirect param: %q", logoutLoc.Query().Get("redirect"))
	}
	if logoutLoc.Query().Get("exp") == "" || logoutLoc.Query().Get("sig") == "" {
		t.Fatalf("expected signed exp and sig query params, got %q", logoutLoc.RawQuery)
	}

	// 3.5 无状态验签接口：合法签名返回 valid=true，篡改 redirect 或过期均返回 valid=false。
	verifyReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/auth/logged-out-target?"+logoutLoc.RawQuery, nil)
	verifyRec := httptest.NewRecorder()
	router.ServeHTTP(verifyRec, verifyReq)
	if verifyRec.Code != http.StatusOK {
		t.Fatalf("verify logged-out target status = %d, want 200", verifyRec.Code)
	}
	var verifyResp GatewayRouteSSOLogoutTargetResponse
	if err := json.Unmarshal(verifyRec.Body.Bytes(), &verifyResp); err != nil {
		t.Fatalf("unmarshal verify resp: %v", err)
	}
	if !verifyResp.Valid || verifyResp.RedirectURL != "https://app.custom.com/dashboard?tab=1" || verifyResp.TargetHost != "app.custom.com" {
		t.Fatalf("unexpected verify resp: %+v", verifyResp)
	}

	tamperedQuery := logoutLoc.Query()
	tamperedQuery.Set("redirect", "https://evil.example.com/phish")
	tamperedReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/auth/logged-out-target?"+tamperedQuery.Encode(), nil)
	tamperedRec := httptest.NewRecorder()
	router.ServeHTTP(tamperedRec, tamperedReq)
	var tamperedResp GatewayRouteSSOLogoutTargetResponse
	if err := json.Unmarshal(tamperedRec.Body.Bytes(), &tamperedResp); err != nil || tamperedResp.Valid {
		t.Fatalf("tampered redirect must fail verification, got %+v (err=%v)", tamperedResp, err)
	}
	clearedHostCookie := false
	for _, c := range logoutRec.Result().Cookies() {
		if c.Name == gatewayHostSSOCookieName && c.MaxAge < 0 {
			clearedHostCookie = true
		}
	}
	if !clearedHostCookie {
		t.Fatalf("expected %s to be cleared on logout, cookies=%+v", gatewayHostSSOCookieName, logoutRec.Result().Cookies())
	}

	// 4. 数据库中网关会话已标记 revoked_at，但平台 UserSession 保持有效。
	var gwSess model.GatewayAuthSession
	if err := db.First(&gwSess, "route_id = ?", "gwr_sso_logout").Error; err != nil {
		t.Fatalf("load gateway_auth_sessions: %v", err)
	}
	if gwSess.RevokedAt == nil {
		t.Fatal("expected gateway_auth_sessions.revoked_at to be set after logout")
	}
	var remainingPlatformSess model.UserSession
	if err := db.First(&remainingPlatformSess, "id = ?", userSession.ID).Error; err != nil {
		t.Fatalf("platform user_session must remain active after gateway-only logout: %v", err)
	}

	// 5. 重放已退出的网关 Cookie -> 被拒绝并重新走授权跳转，不再返回 200。
	replayReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_logout", nil)
	replayReq.Header.Set("X-Forwarded-Host", "app.custom.com")
	replayReq.Header.Set("X-Forwarded-Proto", "https")
	replayReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	replayReq.Header.Set("Accept", "text/html")
	replayReq.AddCookie(gwCookie)
	replayRec := httptest.NewRecorder()
	router.ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusFound {
		t.Fatalf("replayed cookie after logout status = %d, want 302", replayRec.Code)
	}
	if !strings.Contains(replayRec.Header().Get("Location"), "/gateway-auth/authorize") {
		t.Fatalf("expected authorize redirect on replayed cookie, got %q", replayRec.Header().Get("Location"))
	}

	// 6. 恶意 redirect 参数（外链 / 协议相对 / /.luna-auth/*）统一清洗为站内根路径。
	for _, badRedirect := range []string{"https://evil.example.com/phish", "//evil.example.com", "/.luna-auth/callback"} {
		badReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId=gwr_sso_logout", nil)
		badReq.Header.Set("X-Forwarded-Host", "app.custom.com")
		badReq.Header.Set("X-Forwarded-Proto", "https")
		badReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/logout?redirect="+url.QueryEscape(badRedirect))
		badReq.Header.Set("X-Forwarded-Method", "GET")
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusFound {
			t.Fatalf("bad redirect %q status = %d, want 302", badRedirect, badRec.Code)
		}
		badLoc, _ := url.Parse(badRec.Header().Get("Location"))
		if got := badLoc.Query().Get("redirect"); got != "https://app.custom.com/" {
			t.Fatalf("bad redirect %q should sanitize to https://app.custom.com/, got %q", badRedirect, got)
		}
	}
}

func TestNormalizeGatewayRouteAuthConfigValidation(t *testing.T) {
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModePlatformSSO, &model.GatewayRouteAuthConfig{
		SSOScope: "invalid_scope",
	}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_sso_scope_invalid" {
		t.Fatalf("expected invalid ssoScope code, got %q", code)
	}
	for _, badPath := range []string{"/", "no-leading-slash", "/a/../b", "/.luna-auth/callback", "/a?b=1", "/%2e%2e/x"} {
		if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeBearer, &model.GatewayRouteAuthConfig{
			BypassPaths: []string{badPath},
		}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_bypass_path_invalid" {
			t.Fatalf("path %q expected invalid bypass path code, got %q", badPath, code)
		}
	}
	cfg, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModePlatformSSO, &model.GatewayRouteAuthConfig{
		AllowBearerBypass: false,
		AllowPlatformPAT:  true,
		BypassPaths:       []string{"/healthz", "/healthz", " /metrics "},
	}, nil, security.PublicEgressPolicy())
	if code != "" {
		t.Fatalf("unexpected error code %q", code)
	}
	if cfg.SSOScope != model.GatewayRouteSSOScopeProjectMembers {
		t.Fatalf("default ssoScope = %q", cfg.SSOScope)
	}
	if cfg.AllowPlatformPAT {
		t.Fatalf("allowPlatformPAT should be cleared when allowBearerBypass is false in platform_sso")
	}
	if len(cfg.BypassPaths) != 2 || cfg.BypassPaths[0] != "/healthz" || cfg.BypassPaths[1] != "/metrics" {
		t.Fatalf("unexpected deduplicated bypassPaths: %#v", cfg.BypassPaths)
	}
}

func TestGatewayBypassPathRegexAndRateLimitValidation(t *testing.T) {
	// 1. 合法正则 bypassPaths
	cfg, code, msg := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeBearer, &model.GatewayRouteAuthConfig{
		BypassPaths: []string{"/healthz", "~^/api/v[0-9]+/webhook/[a-z0-9-]+$", "~^/public/.*\\.png$"},
	}, nil, security.PublicEgressPolicy())
	if code != "" {
		t.Fatalf("expected valid regex bypassPaths, got code=%q msg=%q", code, msg)
	}
	if len(cfg.BypassPaths) != 3 {
		t.Fatalf("expected 3 bypassPaths, got %#v", cfg.BypassPaths)
	}

	// 2. 非法正则：空正则、语法错、匹配根路径 /、匹配 /.luna-auth/*
	for _, bad := range []string{"~", "~[unclosed", "~.*", "~/", "~^/.*", "~^/\\.luna-auth/callback$", "~^/a b$"} {
		if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeBearer, &model.GatewayRouteAuthConfig{
			BypassPaths: []string{bad},
		}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_bypass_path_invalid" {
			t.Fatalf("regex %q expected gateway_route.auth_bypass_path_invalid, got %q", bad, code)
		}
	}

	// 3. 运行时匹配：正常命中、不命中、含路径穿越拒绝
	rules := []string{"/healthz", "~^/api/v[0-9]+/webhook/[a-z0-9-]+$"}
	if !matchesGatewayBypassPath("/api/v2/webhook/github-1", "/api/v2/webhook/github-1", rules) {
		t.Fatal("expected regex bypass path to match /api/v2/webhook/github-1")
	}
	if matchesGatewayBypassPath("/api/v2/admin", "/api/v2/admin", rules) {
		t.Fatal("did not expect /api/v2/admin to match bypass rules")
	}
	if matchesGatewayBypassPath("/api/v2/webhook/../admin", "/api/v2/webhook/github-1", rules) {
		t.Fatal("path traversal in raw URI must never match regex bypass")
	}
	if matchesGatewayBypassPath("/admin%0a/healthz", "/admin\n/healthz", []string{"~(?m)^/healthz$"}) {
		t.Fatal("percent-encoded newline must never match regex bypass")
	}
	if matchesGatewayBypassPath("/admin%00.png", "/admin\x00.png", []string{"~\\.png$"}) {
		t.Fatal("percent-encoded null byte must never match regex bypass")
	}

	// 4. RateLimit 校验
	traefikCluster := model.RuntimeCluster{GatewayClassName: "traefik"}
	rl, rlCode, rlMsg := normalizeGatewayRouteRateLimit(&model.GatewayRouteRateLimit{Average: 120}, traefikCluster)
	if rlCode != "" {
		t.Fatalf("expected valid rate limit, got code=%q msg=%q", rlCode, rlMsg)
	}
	if rl.Burst != 120 || rl.Period != "1s" {
		t.Fatalf("expected default burst=120 period=1s, got %+v", rl)
	}
	if _, rlCode, _ := normalizeGatewayRouteRateLimit(&model.GatewayRouteRateLimit{Average: 0}, traefikCluster); rlCode != "gateway_route.rate_limit_invalid" {
		t.Fatalf("expected rate_limit_invalid for average=0, got %q", rlCode)
	}
	if _, rlCode, _ := normalizeGatewayRouteRateLimit(&model.GatewayRouteRateLimit{Average: 10, Period: "5s"}, traefikCluster); rlCode != "gateway_route.rate_limit_invalid" {
		t.Fatalf("expected rate_limit_invalid for unsupported period, got %q", rlCode)
	}
	if _, rlCode, _ := normalizeGatewayRouteRateLimit(&model.GatewayRouteRateLimit{Average: 10}, model.RuntimeCluster{GatewayClassName: "envoy-gateway"}); rlCode != "gateway_route.rate_limit_unsupported" {
		t.Fatalf("expected rate_limit_unsupported for non-traefik cluster, got %q", rlCode)
	}
}
