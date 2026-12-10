package gatewayapi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type mockOIDCProvider struct {
	server           *httptest.Server
	privKey          *rsa.PrivateKey
	kid              string
	expectedClientID string
	expectedSecret   string

	mu                 sync.Mutex
	discoveryCount     int
	lastVerifier       string
	nextNonce          string
	nextSub            string
	nextName           string
	nextPreferred      string
	nextEmail          string
	nextEmailVerified  *bool
	nextExtraClaims    map[string]any
	nextUserInfoClaims map[string]any
	nextUserInfoSub    *string
	redirectUserInfo   bool
	oversizedUserInfo  bool
	nextTokenTTL       time.Duration
	forceBadNonce      bool
	redirectToken      bool
}

func boolPtr(v bool) *bool { return &v }

func newMockOIDCProvider(t *testing.T, clientID, clientSecret string) *mockOIDCProvider {
	t.Helper()
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	mock := &mockOIDCProvider{
		privKey:           privKey,
		kid:               "test-kid-1",
		expectedClientID:  clientID,
		expectedSecret:    clientSecret,
		nextSub:           "oidc-user-42",
		nextName:          "Alice External",
		nextPreferred:     "alice_ext",
		nextEmail:         "alice@external.example",
		nextEmailVerified: boolPtr(true),
		nextTokenTTL:      10 * time.Minute,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		mock.mu.Lock()
		mock.discoveryCount++
		mock.mu.Unlock()
		issuer := mock.server.URL
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                issuer,
			"authorization_endpoint":                issuer + "/authorize",
			"token_endpoint":                        issuer + "/token",
			"userinfo_endpoint":                     issuer + "/userinfo",
			"jwks_uri":                              issuer + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		mock.mu.Lock()
		sub := mock.nextSub
		userInfoSub := mock.nextUserInfoSub
		shouldRedirect := mock.redirectUserInfo
		oversized := mock.oversizedUserInfo
		extra := make(map[string]any, len(mock.nextUserInfoClaims))
		for k, v := range mock.nextUserInfoClaims {
			extra[k] = v
		}
		mock.mu.Unlock()
		if shouldRedirect {
			http.Redirect(w, r, mock.server.URL+"/userinfo-redirected", http.StatusFound)
			return
		}
		if oversized {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sub":"` + sub + `","roles":["platform-admin"],"pad":"` + strings.Repeat("a", gatewayOIDCUserInfoMaxBytes+64) + `"}`))
			return
		}
		payload := map[string]any{}
		if userInfoSub == nil {
			payload["sub"] = sub
		} else if *userInfoSub != "" {
			payload["sub"] = *userInfoSub
		}
		for k, v := range extra {
			payload[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		pub := mock.privKey.PublicKey
		n := base64.RawURLEncoding.EncodeToString(pub.N.Bytes())
		eBytes := big.NewInt(int64(pub.E)).Bytes()
		e := base64.RawURLEncoding.EncodeToString(eBytes)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": mock.kid,
				"use": "sig",
				"alg": "RS256",
				"n":   n,
				"e":   e,
			}},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		mock.mu.Lock()
		shouldRedirect := mock.redirectToken
		mock.mu.Unlock()
		if shouldRedirect {
			http.Redirect(w, r, mock.server.URL+"/token-redirected", http.StatusTemporaryRedirect)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		cid, csec, ok := r.BasicAuth()
		if !ok {
			cid = r.FormValue("client_id")
			csec = r.FormValue("client_secret")
		}
		if cid != mock.expectedClientID || csec != mock.expectedSecret {
			http.Error(w, "invalid client credentials", http.StatusUnauthorized)
			return
		}
		if r.FormValue("grant_type") != "authorization_code" || r.FormValue("code") == "" {
			http.Error(w, "invalid grant", http.StatusBadRequest)
			return
		}
		verifier := r.FormValue("code_verifier")
		if verifier == "" {
			http.Error(w, "missing code_verifier", http.StatusBadRequest)
			return
		}

		mock.mu.Lock()
		mock.lastVerifier = verifier
		nonce := mock.nextNonce
		if mock.forceBadNonce {
			nonce = "wrong-nonce-value"
		}
		sub := mock.nextSub
		name := mock.nextName
		preferred := mock.nextPreferred
		email := mock.nextEmail
		emailVerified := mock.nextEmailVerified
		extraClaims := make(map[string]any, len(mock.nextExtraClaims))
		for k, v := range mock.nextExtraClaims {
			extraClaims[k] = v
		}
		tokenTTL := mock.nextTokenTTL
		if tokenTTL <= 0 {
			tokenTTL = 10 * time.Minute
		}
		mock.mu.Unlock()

		now := time.Now().UTC()
		claims := map[string]any{
			"iss":                mock.server.URL,
			"sub":                sub,
			"aud":                mock.expectedClientID,
			"exp":                now.Add(tokenTTL).Unix(),
			"iat":                now.Unix(),
			"nonce":              nonce,
			"name":               name,
			"preferred_username": preferred,
			"email":              email,
		}
		if emailVerified != nil {
			claims["email_verified"] = *emailVerified
		}
		for k, v := range extraClaims {
			claims[k] = v
		}
		idToken := mock.signJWT(t, claims)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "ext_access_secret_should_never_leak",
			"refresh_token": "ext_refresh_secret_should_never_leak",
			"token_type":    "Bearer",
			"expires_in":    600,
			"id_token":      idToken,
		})
	})

	mock.server = httptest.NewServer(mux)
	t.Cleanup(mock.server.Close)
	return mock
}

func (m *mockOIDCProvider) signJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	headerJSON, _ := json.Marshal(map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": m.kid,
	})
	claimsJSON, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.privKey, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func newExternalOIDCForwardAuthTestEnv(t *testing.T) (*Handler, *aiGatewayTestHost, *gorm.DB, *gin.Engine, secret.Store) {
	t.Helper()
	handler, host, db, router := newForwardAuthTestEnv(t)
	if err := db.AutoMigrate(&model.SecretValue{}); err != nil {
		t.Fatalf("migrate secret_values: %v", err)
	}
	codec, err := secret.NewCodec("test-gateway-external-oidc-master-key-32bytes")
	if err != nil {
		t.Fatalf("new codec: %v", err)
	}
	store := secret.NewStore(db, nil, codec)
	handler.secrets = store
	return handler, host, db, router, store
}

func TestExternalOIDCConfigValidationAndSecretLifecycle(t *testing.T) {
	handler, _, db, _, store := newExternalOIDCForwardAuthTestEnv(t)

	// 1. SSRF / Egress 拦截私网与元数据地址
	for _, blocked := range []string{"http://127.0.0.1:8080", "http://169.254.169.254/latest", "http://10.0.0.1/oidc"} {
		_, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
			ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
				IssuerURL:    blocked,
				ClientID:     "cli_1",
				ClientSecret: "sec_1",
			},
		}, nil, security.PublicEgressPolicy())
		if code != "gateway_route.auth_oidc_issuer_blocked" {
			t.Fatalf("issuer %q expected egress blocked code, got %q", blocked, code)
		}
	}

	// 2. 非法 Issuer URL（带 query / fragment / 嵌入凭据）
	for _, invalid := range []string{"", "ftp://idp.example.com", "https://user:pass@idp.example.com", "https://idp.example.com?foo=1", "https://idp.example.com#frag"} {
		_, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
			ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
				IssuerURL:    invalid,
				ClientID:     "cli_1",
				ClientSecret: "sec_1",
			},
		}, nil, security.PublicEgressPolicy())
		if code != "gateway_route.auth_oidc_issuer_invalid" {
			t.Fatalf("issuer %q expected invalid code, got %q", invalid, code)
		}
	}

	// 3. clientId / clientSecret 必填校验
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:    "https://idp.example.com",
			ClientSecret: "sec_1",
		},
	}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_client_id_invalid" {
		t.Fatalf("expected client_id_invalid, got %q", code)
	}
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL: "https://idp.example.com",
			ClientID:  "cli_1",
		},
	}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_client_secret_required" {
		t.Fatalf("expected client_secret_required, got %q", code)
	}

	// 4. 正常规范化：scopes 默认 + 强制 openid + AllowPlatformPAT 强制 false
	cfg, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		AllowPlatformPAT:  true,
		AllowBearerBypass: true,
		AllowAnonymous:    true,
		PassUserHeaders:   true,
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:    "https://idp.example.com/realms/main",
			ClientID:     "cli_1",
			ClientSecret: "super-secret-value",
			Scopes:       []string{"email", "profile", "email"},
		},
	}, nil, security.PublicEgressPolicy())
	if code != "" {
		t.Fatalf("unexpected error code %q", code)
	}
	if cfg.AllowPlatformPAT {
		t.Fatal("external_oidc must never enable AllowPlatformPAT")
	}
	if len(cfg.ExternalOIDC.Scopes) != 3 || cfg.ExternalOIDC.Scopes[0] != "openid" {
		t.Fatalf("unexpected normalized scopes: %#v", cfg.ExternalOIDC.Scopes)
	}

	// 5. 密钥加密存储、不明文落业务表、DTO 不回显、编辑态留空保留、显式清除校验与切离清理
	route := model.GatewayRoute{
		ID:                 "gwr_oidc_lifecycle",
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "oidc-life.example.test",
		AuthMode:           model.GatewayRouteAuthModeExternalOIDC,
		AuthConfig:         cfg,
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := handler.syncExternalOIDCSecretLockedTx(context.Background(), tx, &route, nil, "usr_owner", false); err != nil {
			return err
		}
		return tx.Create(&route).Error
	}); err != nil {
		t.Fatalf("syncExternalOIDCSecretLockedTx(create): %v", err)
	}
	if strings.Contains(route.AuthConfigJSON, "super-secret-value") {
		t.Fatal("plaintext clientSecret must never be stored in auth_config_json")
	}
	if route.AuthConfig.ExternalOIDC.ClientSecret != "" || !route.AuthConfig.ExternalOIDC.ClientSecretSet {
		t.Fatalf("DTO should not echo clientSecret and must set clientSecretSet=true: %+v", route.AuthConfig.ExternalOIDC)
	}
	rawJSON, _ := json.Marshal(route.AuthConfig)
	if strings.Contains(string(rawJSON), "super-secret-value") || strings.Contains(string(rawJSON), "secret-id:") {
		t.Fatalf("serialized response AuthConfig leaked secret or secretRef: %s", string(rawJSON))
	}
	firstSecretRef := route.AuthConfig.ExternalOIDC.ClientSecretRef
	if resolved := store.ResolveContext(context.Background(), firstSecretRef); resolved != "super-secret-value" {
		t.Fatalf("resolved secret = %q, want super-secret-value", resolved)
	}

	// 编辑态留空保留原密钥
	keptCfg, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL: "https://idp.example.com/realms/main",
			ClientID:  "cli_1",
		},
	}, route.AuthConfig.ExternalOIDC, security.PublicEgressPolicy())
	if code != "" || keptCfg.ExternalOIDC.ClientSecretRef != firstSecretRef || !keptCfg.ExternalOIDC.ClientSecretSet {
		t.Fatalf("expected blank edit to preserve secret ref, code=%q cfg=%+v", code, keptCfg.ExternalOIDC)
	}

	// 变更 issuerUrl 或 clientId 时严禁留空复用既有 clientSecretRef（防止把已存密钥外泄到攻击者受控 IdP）
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL: "https://evil-idp.example.com/realms/steal",
			ClientID:  "cli_1",
		},
	}, route.AuthConfig.ExternalOIDC, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_client_secret_required" {
		t.Fatalf("changing issuerUrl without clientSecret must be rejected, got %q", code)
	}
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL: "https://idp.example.com/realms/main",
			ClientID:  "cli_other",
		},
	}, route.AuthConfig.ExternalOIDC, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_client_secret_required" {
		t.Fatalf("changing clientId without clientSecret must be rejected, got %q", code)
	}

	// 事务层同样校验（防绕过 normalize 直接调用 syncExternalOIDCSecretLockedTx）
	tamperedRoute := route
	tamperedRoute.AuthConfig.ExternalOIDC = &model.GatewayRouteExternalOIDCConfig{
		IssuerURL: "https://evil-idp.example.com/realms/steal",
		ClientID:  "cli_1",
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		_, err := handler.syncExternalOIDCSecretLockedTx(context.Background(), tx, &tamperedRoute, &route, "usr_owner", false)
		return err
	}); !errors.Is(err, errExternalOIDCSecretMissing) {
		t.Fatalf("syncExternalOIDCSecretLockedTx must reject issuerUrl change without new secret, got %v", err)
	}

	// 显式 clearClientSecret=true 且无新密钥 -> 拒绝（必填）
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:         "https://idp.example.com/realms/main",
			ClientID:          "cli_1",
			ClearClientSecret: true,
		},
	}, route.AuthConfig.ExternalOIDC, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_client_secret_required" {
		t.Fatalf("expected client_secret_required on clearClientSecret, got %q", code)
	}

	// 切离 external_oidc -> 清理关联 secret_values（事务内基于权威行读取当前 secretRef）
	prevRouteSnapshot := route
	route.AuthMode = model.GatewayRouteAuthModeNone
	route.AuthConfig = model.GatewayRouteAuthConfig{}
	if err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := handler.syncExternalOIDCSecretLockedTx(context.Background(), tx, &route, &prevRouteSnapshot, "usr_owner", false); err != nil {
			return err
		}
		return tx.Save(&route).Error
	}); err != nil {
		t.Fatalf("syncExternalOIDCSecretLockedTx(switch away): %v", err)
	}
	if resolved := store.ResolveContext(context.Background(), firstSecretRef); resolved != "" {
		t.Fatalf("expected secret deleted after switching away from external_oidc, got %q", resolved)
	}
}

func TestForwardAuthExternalOIDCFullFlowHardAndSoftModes(t *testing.T) {
	handler, host, db, router, store := newExternalOIDCForwardAuthTestEnv(t)
	mockIDP := newMockOIDCProvider(t, "app-client-id", "app-client-secret")

	routeID := "gwr_ext_oidc_1"
	secretRef := store.StoreContext(context.Background(), "app-client-secret", "usr_owner", externalOIDCSecretResource(routeID))
	if secretRef == "" {
		t.Fatal("failed to store external OIDC client secret")
	}

	authCfg := model.GatewayRouteAuthConfig{
		BypassPaths:       []string{"/healthz", "/public/"},
		PassUserHeaders:   true,
		AllowBearerBypass: true,
		AllowAnonymous:    false,
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:       mockIDP.server.URL,
			ClientID:        "app-client-id",
			ClientSecretRef: secretRef,
			Scopes:          []string{"openid", "profile", "email"},
		},
	}
	route := model.GatewayRoute{
		ID:                 routeID,
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "app.external.test",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModeExternalOIDC,
		AuthConfigJSON:     model.EncodeGatewayRouteAuthConfig(authCfg),
		Enabled:            true,
		DeleteStatus:       "active",
	}
	db.Create(&route)

	// 创建一条路由专用 lgwt_* Bearer Token
	plainBearer := "lgwt_route_bypass_token_123456"
	db.Create(&model.GatewayRouteAuthCredential{
		ID:          "gwac_oidc_bearer",
		RouteID:     route.ID,
		ProjectID:   "prj_1",
		Kind:        model.GatewayRouteAuthCredentialKindBearerToken,
		Name:        "ci-probe",
		SecretHash:  transportapi.HashToken(plainBearer),
		TokenPrefix: plainBearer[:12],
	})

	// 1. bypassPaths 放行 200 且不写 X-Luna-User-*，同时保留业务 Authorization 头
	bypassReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	bypassReq.Header.Set("X-Forwarded-Host", "app.external.test")
	bypassReq.Header.Set("X-Forwarded-Proto", "https")
	bypassReq.Header.Set("X-Forwarded-Uri", "/healthz")
	bypassReq.Header.Set("X-Luna-User-Id", "spoofed-user")
	bypassReq.Header.Set("Authorization", "Bearer upstream-app-jwt")
	bypassRec := httptest.NewRecorder()
	router.ServeHTTP(bypassRec, bypassReq)
	if bypassRec.Code != http.StatusOK || bypassRec.Header().Get("X-Luna-User-Id") != "" || bypassRec.Header().Get("Authorization") != "Bearer upstream-app-jwt" {
		t.Fatalf("bypass path unexpected response: status=%d uid=%q auth=%q", bypassRec.Code, bypassRec.Header().Get("X-Luna-User-Id"), bypassRec.Header().Get("Authorization"))
	}

	// 2. allowBearerBypass：路由专用 lgwt_* 放行并剥离 Authorization；无效 lgwt_* 返回 401
	bearerReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	bearerReq.Header.Set("X-Forwarded-Host", "app.external.test")
	bearerReq.Header.Set("X-Forwarded-Proto", "https")
	bearerReq.Header.Set("X-Forwarded-Uri", "/api/data")
	bearerReq.Header.Set("Authorization", "Bearer "+plainBearer)
	bearerRec := httptest.NewRecorder()
	router.ServeHTTP(bearerRec, bearerReq)
	if bearerRec.Code != http.StatusOK || bearerRec.Header().Get("Authorization") != "" {
		t.Fatalf("bearer bypass expected 200 with stripped Authorization, got status=%d auth=%q", bearerRec.Code, bearerRec.Header().Get("Authorization"))
	}

	badBearerReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	badBearerReq.Header.Set("X-Forwarded-Host", "app.external.test")
	badBearerReq.Header.Set("X-Forwarded-Proto", "https")
	badBearerReq.Header.Set("X-Forwarded-Uri", "/api/data")
	badBearerReq.Header.Set("Authorization", "Bearer lgwt_invalid_token")
	badBearerRec := httptest.NewRecorder()
	router.ServeHTTP(badBearerRec, badBearerReq)
	if badBearerRec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid lgwt_* token expected 401, got %d", badBearerRec.Code)
	}

	// 3. 硬鉴权未登录：非 HTML 返回 401
	apiReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	apiReq.Header.Set("X-Forwarded-Host", "app.external.test")
	apiReq.Header.Set("X-Forwarded-Proto", "https")
	apiReq.Header.Set("X-Forwarded-Uri", "/api/items")
	apiReq.Header.Set("Accept", "application/json")
	apiRec := httptest.NewRecorder()
	router.ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated API request expected 401, got %d", apiRec.Code)
	}

	// 4. 硬鉴权未登录：浏览器 HTML 导航 -> 302 到外部 IdP（带 PKCE S256 + state + nonce + redirect_uri）
	navReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	navReq.Header.Set("X-Forwarded-Host", "app.external.test")
	navReq.Header.Set("X-Forwarded-Proto", "https")
	navReq.Header.Set("X-Forwarded-Method", "GET")
	navReq.Header.Set("X-Forwarded-Uri", "/dashboard?tab=overview")
	navReq.Header.Set("Accept", "text/html,application/xhtml+xml")
	navRec := httptest.NewRecorder()
	router.ServeHTTP(navRec, navReq)
	if navRec.Code != http.StatusFound {
		t.Fatalf("HTML navigation expected 302, got %d body=%s", navRec.Code, navRec.Body.String())
	}
	authLoc, err := url.Parse(navRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect location: %v", err)
	}
	if authLoc.Path != "/authorize" {
		t.Fatalf("expected /authorize redirect, got %s", authLoc.String())
	}
	q := authLoc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" || q.Get("nonce") == "" {
		t.Fatalf("missing PKCE/state/nonce params: %v", q)
	}
	if q.Get("redirect_uri") != "https://app.external.test/.luna-auth/oidc/callback" {
		t.Fatalf("unexpected redirect_uri: %q", q.Get("redirect_uri"))
	}
	var txCookie *http.Cookie
	for _, c := range navRec.Result().Cookies() {
		if c.Name == gatewayHostOIDCTxCookieName {
			txCookie = c
		}
	}
	if txCookie == nil || !txCookie.HttpOnly || !txCookie.Secure || txCookie.Path != "/" || txCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("expected HttpOnly Secure Path=/ SameSite=Lax __Host-luna_gw_oidc_tx cookie, got %#v", txCookie)
	}

	// 5. 回调防 Login CSRF：state 不匹配 -> 401
	badStateReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	badStateReq.Header.Set("X-Forwarded-Host", "app.external.test")
	badStateReq.Header.Set("X-Forwarded-Proto", "https")
	badStateReq.Header.Set("X-Forwarded-Method", "GET")
	badStateReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/oidc/callback?code=abc&state=tampered-state")
	badStateReq.AddCookie(txCookie)
	badStateRec := httptest.NewRecorder()
	router.ServeHTTP(badStateRec, badStateReq)
	if badStateRec.Code != http.StatusUnauthorized {
		t.Fatalf("mismatched state expected 401, got %d", badStateRec.Code)
	}

	// 6. 回调防 nonce 重放：nonce 不匹配 -> 401
	mockIDP.mu.Lock()
	mockIDP.nextNonce = q.Get("nonce")
	mockIDP.forceBadNonce = true
	mockIDP.mu.Unlock()
	badNonceReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	badNonceReq.Header.Set("X-Forwarded-Host", "app.external.test")
	badNonceReq.Header.Set("X-Forwarded-Proto", "https")
	badNonceReq.Header.Set("X-Forwarded-Method", "GET")
	badNonceReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/oidc/callback?code=valid-code&state="+url.QueryEscape(q.Get("state")))
	badNonceReq.AddCookie(txCookie)
	badNonceRec := httptest.NewRecorder()
	router.ServeHTTP(badNonceRec, badNonceReq)
	if badNonceRec.Code != http.StatusUnauthorized {
		t.Fatalf("mismatched nonce expected 401, got %d", badNonceRec.Code)
	}

	// 7. 完整有效回调：PKCE S256 校验通过 + JWKS 验签通过 -> 签发域隔离会话 Cookie、清理 tx Cookie、302 回原路径
	mockIDP.mu.Lock()
	mockIDP.forceBadNonce = false
	mockIDP.mu.Unlock()
	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	cbReq.Header.Set("X-Forwarded-Host", "app.external.test")
	cbReq.Header.Set("X-Forwarded-Proto", "https")
	cbReq.Header.Set("X-Forwarded-Method", "GET")
	cbReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/oidc/callback?code=valid-code&state="+url.QueryEscape(q.Get("state")))
	cbReq.AddCookie(txCookie)
	cbRec := httptest.NewRecorder()
	router.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("valid callback expected 302, got %d body=%s", cbRec.Code, cbRec.Body.String())
	}
	if cbRec.Header().Get("Location") != "https://app.external.test/dashboard?tab=overview" {
		t.Fatalf("callback redirect = %q, want https://app.external.test/dashboard?tab=overview", cbRec.Header().Get("Location"))
	}
	// 验证 PKCE code_verifier 与 code_challenge(S256) 匹配
	mockIDP.mu.Lock()
	verHash := sha256.Sum256([]byte(mockIDP.lastVerifier))
	mockIDP.mu.Unlock()
	if base64.RawURLEncoding.EncodeToString(verHash[:]) != q.Get("code_challenge") {
		t.Fatal("PKCE S256 code_verifier did not match code_challenge")
	}
	// 确认外部 OIDC token 绝未泄露到响应头或响应体
	if strings.Contains(cbRec.Body.String(), "ext_access_secret") || strings.Contains(cbRec.Body.String(), "ext_refresh_secret") {
		t.Fatal("external OIDC tokens leaked in callback response")
	}
	var sessionCookie *http.Cookie
	txCleared := false
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == gatewayHostSSOCookieName && c.MaxAge > 0 {
			sessionCookie = c
		}
		if c.Name == gatewayHostOIDCTxCookieName && c.MaxAge < 0 {
			txCleared = true
		}
	}
	if sessionCookie == nil || !sessionCookie.HttpOnly || !sessionCookie.Secure || sessionCookie.Path != "/" || sessionCookie.SameSite != http.SameSiteLaxMode || !strings.HasPrefix(sessionCookie.Value, gatewayOIDCSessionPrefix) {
		t.Fatalf("expected signed __Host-luna_gw_auth external_oidc session cookie, got %#v", sessionCookie)
	}
	// 验证 Cookie MaxAge 受 id_token exp 上限约束（mock 设为 10 分钟 <= 600s，而非硬编码 12h=43200s）
	if sessionCookie.MaxAge > 605 {
		t.Fatalf("expected session cookie MaxAge capped by id_token exp (~600s), got %d", sessionCookie.MaxAge)
	}
	if !txCleared {
		t.Fatal("expected one-time tx cookie cleared on callback")
	}

	// 验证 OIDC Discovery 缓存生效：login + 2 次 callback 仅触发 1 次 /.well-known/openid-configuration 请求
	mockIDP.mu.Lock()
	discCount := mockIDP.discoveryCount
	mockIDP.mu.Unlock()
	if discCount != 1 {
		t.Fatalf("expected cached OIDC discovery to perform 1 outbound request, got %d", discCount)
	}

	// 8. 携带有效会话 Cookie 访问 -> 200 且注入 X-Luna-User-*，保留非 lgwt_* 业务 Authorization，并支持多条 Cookie 头剥离网关 Cookie 保留业务 Cookie
	okReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	okReq.Header.Set("X-Forwarded-Host", "app.external.test")
	okReq.Header.Set("X-Forwarded-Proto", "https")
	okReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	okReq.Header.Set("Authorization", "Bearer app-own-jwt")
	okReq.Header.Add("Cookie", sessionCookie.Name+"="+sessionCookie.Value)
	okReq.Header.Add("Cookie", "biz_pref=dark; biz_lang=zh")
	okRec := httptest.NewRecorder()
	router.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("authenticated request expected 200, got %d", okRec.Code)
	}
	if okRec.Header().Get("X-Luna-User-Id") != "oidc-user-42" ||
		okRec.Header().Get("X-Luna-User-Name") != "Alice External" ||
		okRec.Header().Get("X-Luna-User-Email") != "alice@external.example" ||
		okRec.Header().Get("Authorization") != "Bearer app-own-jwt" ||
		okRec.Header().Get("Cookie") != "biz_pref=dark; biz_lang=zh" {
		t.Fatalf("unexpected headers: uid=%q name=%q email=%q auth=%q cookie=%q",
			okRec.Header().Get("X-Luna-User-Id"),
			okRec.Header().Get("X-Luna-User-Name"),
			okRec.Header().Get("X-Luna-User-Email"),
			okRec.Header().Get("Authorization"),
			okRec.Header().Get("Cookie"),
		)
	}

	// 8.5 共享 IP 失败桶被攻击者打满时，合法已签名 lgwo_* 会话仍正常放行 200，伪造 Cookie 返回 429
	host.ratePeekFn = func(key string, _ int) (bool, error) {
		if strings.HasPrefix(key, "gw_fa_fail:") {
			return false, nil
		}
		return true, nil
	}
	validUnderLimitReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	validUnderLimitReq.Header.Set("X-Forwarded-Host", "app.external.test")
	validUnderLimitReq.Header.Set("X-Forwarded-Proto", "https")
	validUnderLimitReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	validUnderLimitReq.AddCookie(sessionCookie)
	validUnderLimitRec := httptest.NewRecorder()
	router.ServeHTTP(validUnderLimitRec, validUnderLimitReq)
	if validUnderLimitRec.Code != http.StatusOK {
		t.Fatalf("valid HMAC-signed external_oidc session must not be DoS'd by shared-IP failure bucket, got %d", validUnderLimitRec.Code)
	}
	forgedUnderLimitReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	forgedUnderLimitReq.Header.Set("X-Forwarded-Host", "app.external.test")
	forgedUnderLimitReq.Header.Set("X-Forwarded-Proto", "https")
	forgedUnderLimitReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	forgedUnderLimitReq.AddCookie(&http.Cookie{Name: gatewayHostSSOCookieName, Value: "lgwo_forged.bad"})
	forgedUnderLimitRec := httptest.NewRecorder()
	router.ServeHTTP(forgedUnderLimitRec, forgedUnderLimitReq)
	if forgedUnderLimitRec.Code != http.StatusTooManyRequests {
		t.Fatalf("forged cookie under shared-IP failure bucket expected 429, got %d", forgedUnderLimitRec.Code)
	}
	// per-token 失败桶触发时，即使 HMAC 合法也直接返回 429 拦截已撤销令牌重放洪泛
	host.ratePeekFn = func(key string, _ int) (bool, error) {
		if strings.HasPrefix(key, "gw_fa_tok_fail:") {
			return false, nil
		}
		return true, nil
	}
	tokLimitedReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	tokLimitedReq.Header.Set("X-Forwarded-Host", "app.external.test")
	tokLimitedReq.Header.Set("X-Forwarded-Proto", "https")
	tokLimitedReq.Header.Set("X-Forwarded-Uri", "/dashboard")
	tokLimitedReq.AddCookie(sessionCookie)
	tokLimitedRec := httptest.NewRecorder()
	router.ServeHTTP(tokLimitedRec, tokLimitedReq)
	if tokLimitedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("per-token rate-limited HMAC cookie expected 429, got %d", tokLimitedRec.Code)
	}
	host.ratePeekFn = nil

	// 9. 模式切换隔离：platform_sso 的 lgws_* Cookie 在 external_oidc 被拒；external_oidc 的 lgwo_* Cookie 切到 platform_sso 后也被拒
	ssoCookieReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	ssoCookieReq.Header.Set("X-Forwarded-Host", "app.external.test")
	ssoCookieReq.Header.Set("X-Forwarded-Proto", "https")
	ssoCookieReq.Header.Set("X-Forwarded-Uri", "/api/private")
	ssoCookieReq.AddCookie(&http.Cookie{Name: gatewayHostSSOCookieName, Value: "lgws_from_platform_sso"})
	ssoCookieRec := httptest.NewRecorder()
	router.ServeHTTP(ssoCookieRec, ssoCookieReq)
	if ssoCookieRec.Code != http.StatusUnauthorized {
		t.Fatalf("platform_sso cookie must be rejected in external_oidc mode, got %d", ssoCookieRec.Code)
	}

	// 切换路由到 platform_sso，验证 external_oidc 的 lgwo_* Cookie 自动失效
	db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Update("auth_mode", model.GatewayRouteAuthModePlatformSSO)
	switchReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	switchReq.Header.Set("X-Forwarded-Host", "app.external.test")
	switchReq.Header.Set("X-Forwarded-Proto", "https")
	switchReq.Header.Set("X-Forwarded-Uri", "/api/private")
	switchReq.AddCookie(sessionCookie)
	switchRec := httptest.NewRecorder()
	router.ServeHTTP(switchRec, switchReq)
	if switchRec.Code != http.StatusUnauthorized {
		t.Fatalf("external_oidc cookie must be rejected after switching to platform_sso, got %d", switchRec.Code)
	}
	// 切回 external_oidc
	db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Update("auth_mode", model.GatewayRouteAuthModeExternalOIDC)

	// 10. 软鉴权（allowAnonymous=true）：未登录/无效 Cookie 放行 200 且不写任何 X-Luna-User-*（清空伪造头）；已登录正常注入
	authCfg.AllowAnonymous = true
	db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Update("auth_config_json", model.EncodeGatewayRouteAuthConfig(authCfg))

	anonReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	anonReq.Header.Set("X-Forwarded-Host", "app.external.test")
	anonReq.Header.Set("X-Forwarded-Proto", "https")
	anonReq.Header.Set("X-Forwarded-Uri", "/posts/1")
	anonReq.Header.Set("Accept", "text/html")
	anonReq.Header.Set("X-Luna-User-Id", "spoofed-admin")
	anonReq.Header.Set("X-Luna-User-Name", "Spoofed")
	anonReq.Header.Set("X-Luna-User-Email", "spoof@evil.test")
	anonReq.Header.Set("Authorization", "Bearer guest-app-token")
	anonReq.AddCookie(&http.Cookie{Name: gatewayHostSSOCookieName, Value: "lgwo_tampered.invalid"})
	anonRec := httptest.NewRecorder()
	router.ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusOK {
		t.Fatalf("soft-auth anonymous request expected 200, got %d", anonRec.Code)
	}
	if anonRec.Header().Get("X-Luna-User-Id") != "" || anonRec.Header().Get("X-Luna-User-Name") != "" || anonRec.Header().Get("X-Luna-User-Email") != "" {
		t.Fatalf("soft-auth anonymous request must not write any X-Luna-User-* headers")
	}
	if anonRec.Header().Get("Authorization") != "Bearer guest-app-token" {
		t.Fatalf("soft-auth anonymous request should preserve non-gateway Authorization, got %q", anonRec.Header().Get("Authorization"))
	}

	softLoggedInReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	softLoggedInReq.Header.Set("X-Forwarded-Host", "app.external.test")
	softLoggedInReq.Header.Set("X-Forwarded-Proto", "https")
	softLoggedInReq.Header.Set("X-Forwarded-Uri", "/posts/1")
	softLoggedInReq.AddCookie(sessionCookie)
	softLoggedInRec := httptest.NewRecorder()
	router.ServeHTTP(softLoggedInRec, softLoggedInReq)
	if softLoggedInRec.Code != http.StatusOK || softLoggedInRec.Header().Get("X-Luna-User-Id") != "oidc-user-42" {
		t.Fatalf("soft-auth logged-in request expected 200 with user headers, got status=%d uid=%q", softLoggedInRec.Code, softLoggedInRec.Header().Get("X-Luna-User-Id"))
	}

	// 11. 主动登录 /.luna-auth/login（含 Open Redirect 防护、name 回退 preferred_username、以及 email_verified=false 时不透传 X-Luna-User-Email）
	mockIDP.mu.Lock()
	mockIDP.nextName = ""
	mockIDP.nextPreferred = "alice_fallback"
	mockIDP.nextEmail = "unverified-admin@company.example"
	mockIDP.nextEmailVerified = boolPtr(false)
	mockIDP.mu.Unlock()

	loginReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	loginReq.Header.Set("X-Forwarded-Host", "app.external.test")
	loginReq.Header.Set("X-Forwarded-Proto", "https")
	loginReq.Header.Set("X-Forwarded-Method", "GET")
	loginReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/login?redirect="+url.QueryEscape("https://evil.example/steal"))
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusFound {
		t.Fatalf("explicit login expected 302, got %d", loginRec.Code)
	}
	loginLoc, _ := url.Parse(loginRec.Header().Get("Location"))
	var loginTxCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == gatewayHostOIDCTxCookieName {
			loginTxCookie = c
		}
	}
	txData, ok := handler.openExternalOIDCTx(loginTxCookie.Value)
	if !ok || txData.RedirectPath != "/" {
		t.Fatalf("open redirect in /.luna-auth/login must sanitize to /, got %+v", txData)
	}
	// 完成此次回调验证 preferred_username 回退与 email_verified=false 拦截
	mockIDP.mu.Lock()
	mockIDP.nextNonce = loginLoc.Query().Get("nonce")
	mockIDP.mu.Unlock()
	cb2Req := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	cb2Req.Header.Set("X-Forwarded-Host", "app.external.test")
	cb2Req.Header.Set("X-Forwarded-Proto", "https")
	cb2Req.Header.Set("X-Forwarded-Method", "GET")
	cb2Req.Header.Set("X-Forwarded-Uri", "/.luna-auth/oidc/callback?code=c2&state="+url.QueryEscape(loginLoc.Query().Get("state")))
	cb2Req.AddCookie(loginTxCookie)
	cb2Rec := httptest.NewRecorder()
	router.ServeHTTP(cb2Rec, cb2Req)
	if cb2Rec.Code != http.StatusFound || cb2Rec.Header().Get("Location") != "https://app.external.test/" {
		t.Fatalf("second callback expected 302 to https://app.external.test/, got %d loc=%q", cb2Rec.Code, cb2Rec.Header().Get("Location"))
	}
	var sessionCookie2 *http.Cookie
	for _, c := range cb2Rec.Result().Cookies() {
		if c.Name == gatewayHostSSOCookieName && c.MaxAge > 0 {
			sessionCookie2 = c
		}
	}
	fallbackReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	fallbackReq.Header.Set("X-Forwarded-Host", "app.external.test")
	fallbackReq.Header.Set("X-Forwarded-Proto", "https")
	fallbackReq.Header.Set("X-Forwarded-Uri", "/me")
	fallbackReq.AddCookie(sessionCookie2)
	fallbackRec := httptest.NewRecorder()
	router.ServeHTTP(fallbackRec, fallbackReq)
	if fallbackRec.Header().Get("X-Luna-User-Name") != "alice_fallback" {
		t.Fatalf("expected preferred_username fallback, got %q", fallbackRec.Header().Get("X-Luna-User-Name"))
	}
	if fallbackRec.Header().Get("X-Luna-User-Email") != "" {
		t.Fatalf("unverified email (email_verified=false) must not populate X-Luna-User-Email, got %q", fallbackRec.Header().Get("X-Luna-User-Email"))
	}

	// 12. 主动登出 /.luna-auth/logout（清除 Cookie + 合法相对路径跳转 + Open Redirect 防护）
	// 同时验证 /.luna-auth/login 触发限流时返回 429，防止外发 OIDC Discovery 洪泛。
	host.rateAllowFn = func(string, int, time.Duration) (bool, error) { return false, nil }
	rateLimitedLoginReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	rateLimitedLoginReq.Header.Set("X-Forwarded-Host", "app.external.test")
	rateLimitedLoginReq.Header.Set("X-Forwarded-Proto", "https")
	rateLimitedLoginReq.Header.Set("X-Forwarded-Method", "GET")
	rateLimitedLoginReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/login?redirect=/")
	rateLimitedLoginRec := httptest.NewRecorder()
	router.ServeHTTP(rateLimitedLoginRec, rateLimitedLoginReq)
	if rateLimitedLoginRec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited login expected 429, got %d", rateLimitedLoginRec.Code)
	}
	host.rateAllowFn = nil

	logoutReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	logoutReq.Header.Set("X-Forwarded-Host", "app.external.test")
	logoutReq.Header.Set("X-Forwarded-Proto", "https")
	logoutReq.Header.Set("X-Forwarded-Method", "GET")
	logoutReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/logout?redirect="+url.QueryEscape("/goodbye?from=1"))
	logoutReq.AddCookie(sessionCookie2)
	logoutRec := httptest.NewRecorder()
	router.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusFound || logoutRec.Header().Get("Location") != "https://app.external.test/goodbye?from=1" {
		t.Fatalf("logout expected 302 to https://app.external.test/goodbye?from=1, got %d loc=%q", logoutRec.Code, logoutRec.Header().Get("Location"))
	}
	clearedSession := false
	for _, c := range logoutRec.Result().Cookies() {
		if c.Name == gatewayHostSSOCookieName && c.MaxAge < 0 {
			clearedSession = true
		}
	}
	if !clearedSession {
		t.Fatal("logout must clear __Host-luna_gw_auth session cookie")
	}

	// 12.5 服务端登出撤销验证：重放登出前窃取的 sessionCookie2 必须被拒绝（软鉴权下不注入 X-Luna-User-Id；硬鉴权下 401）
	replayedAfterLogout := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	replayedAfterLogout.Header.Set("X-Forwarded-Host", "app.external.test")
	replayedAfterLogout.Header.Set("X-Forwarded-Proto", "https")
	replayedAfterLogout.Header.Set("X-Forwarded-Uri", "/me")
	replayedAfterLogout.AddCookie(sessionCookie2)
	replayedRec := httptest.NewRecorder()
	router.ServeHTTP(replayedRec, replayedAfterLogout)
	if replayedRec.Header().Get("X-Luna-User-Id") != "" {
		t.Fatalf("revoked external_oidc cookie must not authenticate after logout, got uid=%q", replayedRec.Header().Get("X-Luna-User-Id"))
	}

	// 12.6 Token 端点返回 3xx 重定向时必须拒绝（防止 client_secret 随跳转外泄）
	mockIDP.mu.Lock()
	mockIDP.redirectToken = true
	mockIDP.mu.Unlock()
	redirLoginReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	redirLoginReq.Header.Set("X-Forwarded-Host", "app.external.test")
	redirLoginReq.Header.Set("X-Forwarded-Proto", "https")
	redirLoginReq.Header.Set("X-Forwarded-Method", "GET")
	redirLoginReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/login?redirect=/")
	redirLoginRec := httptest.NewRecorder()
	router.ServeHTTP(redirLoginRec, redirLoginReq)
	redirLoc, _ := url.Parse(redirLoginRec.Header().Get("Location"))
	var redirTxCookie *http.Cookie
	for _, c := range redirLoginRec.Result().Cookies() {
		if c.Name == gatewayHostOIDCTxCookieName {
			redirTxCookie = c
		}
	}
	redirCBReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
	redirCBReq.Header.Set("X-Forwarded-Host", "app.external.test")
	redirCBReq.Header.Set("X-Forwarded-Proto", "https")
	redirCBReq.Header.Set("X-Forwarded-Method", "GET")
	redirCBReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/oidc/callback?code=c3&state="+url.QueryEscape(redirLoc.Query().Get("state")))
	redirCBReq.AddCookie(redirTxCookie)
	redirCBRec := httptest.NewRecorder()
	router.ServeHTTP(redirCBRec, redirCBReq)
	if redirCBRec.Code != http.StatusUnauthorized {
		t.Fatalf("redirected token endpoint must be rejected with 401, got %d", redirCBRec.Code)
	}
	mockIDP.mu.Lock()
	mockIDP.redirectToken = false
	mockIDP.mu.Unlock()

	for _, badRedirect := range []string{"//evil.com/p", "https://evil.com", `/\evil.com`, "/.luna-auth/login"} {
		badLogoutReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
		badLogoutReq.Header.Set("X-Forwarded-Host", "app.external.test")
		badLogoutReq.Header.Set("X-Forwarded-Proto", "https")
		badLogoutReq.Header.Set("X-Forwarded-Method", "GET")
		badLogoutReq.Header.Set("X-Forwarded-Uri", "/.luna-auth/logout?redirect="+url.QueryEscape(badRedirect))
		badLogoutRec := httptest.NewRecorder()
		router.ServeHTTP(badLogoutRec, badLogoutReq)
		if badLogoutRec.Code != http.StatusFound || badLogoutRec.Header().Get("Location") != "https://app.external.test/" {
			t.Fatalf("logout redirect %q must sanitize to https://app.external.test/, got %d loc=%q", badRedirect, badLogoutRec.Code, badLogoutRec.Header().Get("Location"))
		}
	}
}

func TestSanitizeExternalOIDCRedirectPath(t *testing.T) {
	cases := map[string]string{
		"":                          "/",
		"/":                         "/",
		"/docs/getting-started":     "/docs/getting-started",
		"/search?q=1&p=2":           "/search?q=1&p=2",
		"//evil.com/phish":          "/",
		"https://evil.com/phish":    "/",
		"http://app.external.test":  "/",
		`/\evil.com`:                "/",
		"/.luna-auth/login":         "/",
		"/.luna-auth/oidc/callback": "/",
		"/ok\r\nSet-Cookie: bad":    "/",
	}
	for input, want := range cases {
		if got := sanitizeExternalOIDCRedirectPath(input); got != want {
			t.Errorf("sanitizeExternalOIDCRedirectPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestGatewayRouteUpdateGuardCompensationAndExternalOIDCRevocation(t *testing.T) {
	handler, host, db, _, store := newExternalOIDCForwardAuthTestEnv(t)

	// 1. Create with enqueue failure -> 补偿回滚新建路由与刚写入的密钥
	host.enqueueGatewayApplyFail = true
	failedCreate := model.GatewayRoute{
		ID:                 "gwr_fail_create",
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "fail-create.example.test",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModeExternalOIDC,
		AuthConfig: model.GatewayRouteAuthConfig{
			ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
				IssuerURL:    "https://idp.example.com",
				ClientID:     "cli_fail",
				ClientSecret: "secret-should-rollback",
			},
		},
		Enabled:      true,
		DeleteStatus: "active",
	}
	enqueued, err := handler.createGatewayRouteAndEnqueue(context.Background(), db, &failedCreate, "usr_owner")
	if err != nil || enqueued {
		t.Fatalf("expected enqueue failure rollback (enqueued=false, err=nil), got enqueued=%v err=%v", enqueued, err)
	}
	var count int64
	db.Model(&model.GatewayRoute{}).Where("id = ?", failedCreate.ID).Count(&count)
	if count != 0 {
		t.Fatalf("failed create route must be rolled back, found %d rows", count)
	}
	if resolved := store.ResolveContext(context.Background(), failedCreate.AuthConfig.ExternalOIDC.ClientSecretRef); resolved != "" {
		t.Fatalf("failed create secret must be cleaned up, got %q", resolved)
	}

	// 2. 正常创建路由并写入外部 OIDC 会话
	host.enqueueGatewayApplyFail = false
	route := model.GatewayRoute{
		ID:                 "gwr_comp_1",
		ProjectID:          "prj_1",
		ApplicationID:      "app_1",
		DeploymentTargetID: "tgt_1",
		Host:               "comp.example.test",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModeExternalOIDC,
		AuthConfig: model.GatewayRouteAuthConfig{
			ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
				IssuerURL:    "https://idp.example.com",
				ClientID:     "cli_1",
				ClientSecret: "secret-v1",
			},
		},
		Enabled:      true,
		DeleteStatus: "active",
	}
	enqueued, err = handler.createGatewayRouteAndEnqueue(context.Background(), db, &route, "usr_owner")
	if err != nil || !enqueued {
		t.Fatalf("createGatewayRouteAndEnqueue failed: enqueued=%v err=%v", enqueued, err)
	}
	v1SecretRef := route.AuthConfig.ExternalOIDC.ClientSecretRef

	// 3. 更新路由（轮换密钥）且入队失败 -> 回滚回 v1 配置，原 v1 密钥仍可读，新 v2 密钥已清理
	host.enqueueGatewayApplyFail = true
	rotateFail := route
	rotateFail.AuthConfig.ExternalOIDC = &model.GatewayRouteExternalOIDCConfig{
		IssuerURL:    "https://idp.example.com",
		ClientID:     "cli_1",
		ClientSecret: "secret-v2-failed",
	}
	_, enqueued, err = handler.updateGatewayRouteAndEnqueue(context.Background(), db, &rotateFail, "usr_owner")
	if err != nil || enqueued {
		t.Fatalf("expected update enqueue failure compensation, got enqueued=%v err=%v", enqueued, err)
	}
	var reloaded model.GatewayRoute
	if err := db.First(&reloaded, "id = ?", route.ID).Error; err != nil {
		t.Fatalf("reload route: %v", err)
	}
	if model.DecodeGatewayRouteAuthConfig(reloaded.AuthConfigJSON).ExternalOIDC.ClientSecretRef != v1SecretRef {
		t.Fatalf("route must be restored to v1 secretRef %q, got %q", v1SecretRef, model.DecodeGatewayRouteAuthConfig(reloaded.AuthConfigJSON).ExternalOIDC.ClientSecretRef)
	}
	if resolved := store.ResolveContext(context.Background(), v1SecretRef); resolved != "secret-v1" {
		t.Fatalf("v1 secret must remain intact after failed update rollback, got %q", resolved)
	}
	if resolved := store.ResolveContext(context.Background(), rotateFail.AuthConfig.ExternalOIDC.ClientSecretRef); resolved != "" {
		t.Fatalf("failed v2 secret must be deleted on rollback, got %q", resolved)
	}

	// 4. 正常轮换密钥 -> 撤销旧 external_oidc 会话，清理旧 v1 密钥，且 updated_at 单调递增
	host.enqueueGatewayApplyFail = false
	sess := model.GatewayAuthSession{
		ID:        "gwas_ext_rot",
		TokenHash: transportapi.HashToken("lgwo_old_session"),
		RouteID:   route.ID,
		ProjectID: route.ProjectID,
		UserID:    "oidc:test:sub1",
		Host:      route.Host,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		CreatedAt: time.Now().UTC(),
	}
	db.Create(&sess)

	prevUpdatedAt := reloaded.UpdatedAt
	rotateOK := reloaded
	rotateOK.AuthConfig = model.DecodeGatewayRouteAuthConfig(reloaded.AuthConfigJSON)
	rotateOK.AuthConfig.ExternalOIDC.ClientSecret = "secret-v2-ok"
	_, enqueued, err = handler.updateGatewayRouteAndEnqueue(context.Background(), db, &rotateOK, "usr_owner")
	if err != nil || !enqueued {
		t.Fatalf("expected secret rotation update success, got enqueued=%v err=%v", enqueued, err)
	}
	if !rotateOK.UpdatedAt.After(prevUpdatedAt) {
		t.Fatalf("expected monotonic updated_at > %v, got %v", prevUpdatedAt, rotateOK.UpdatedAt)
	}
	if resolved := store.ResolveContext(context.Background(), v1SecretRef); resolved != "" {
		t.Fatalf("old v1 secret must be deleted after successful rotation, got %q", resolved)
	}
	var reloadedSess model.GatewayAuthSession
	db.First(&reloadedSess, "id = ?", sess.ID)
	if reloadedSess.RevokedAt == nil {
		t.Fatal("rotating external_oidc clientSecret must revoke active gateway_auth_sessions")
	}

	// 5. delete_status=deleting 时在 FOR UPDATE 事务内被拒绝，不能复活已删除路由
	db.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).Update("delete_status", "deleting")
	resurrect := rotateOK
	resurrect.DeleteStatus = "active"
	_, _, err = handler.updateGatewayRouteAndEnqueue(context.Background(), db, &resurrect, "usr_owner")
	if !errors.Is(err, errGatewayRouteDeleting) {
		t.Fatalf("expected errGatewayRouteDeleting for deleting route, got %v", err)
	}

	// 6. 默认 http:80 集群上的 TLS 路由必须归一化为 HTTPS 443，不拼出 https://<host>:80
	host.cluster.GatewayPublicScheme = "http"
	host.cluster.GatewayPublicPort = 80
	policy, err := handler.gatewayRouteEndpointPolicy(context.Background(), rotateOK)
	if err != nil {
		t.Fatalf("gatewayRouteEndpointPolicy error = %v", err)
	}
	if policy.defaultPort != "" || !policy.requireHTTPS || !policy.allowedPorts["443"] || policy.allowedPorts["80"] {
		t.Fatalf("default http:80 cluster on TLS route must normalize to HTTPS 443, got %+v", policy)
	}
	if cb := buildExternalOIDCCallbackURL("comp.example.test", "comp.example.test", policy, true); cb != "https://comp.example.test/.luna-auth/oidc/callback" {
		t.Fatalf("unexpected callback url on http:80 cluster TLS route: %q", cb)
	}

	// 7. https:// issuer 的 discovery 端点不得降级为 http:// 或携带嵌入凭据
	if validateExternalOIDCEndpointURL("http://idp.example.com/token", "https://idp.example.com") {
		t.Fatal("https issuer must reject http token_endpoint downgrade")
	}
	if validateExternalOIDCEndpointURL("https://user:pass@idp.example.com/jwks", "https://idp.example.com") {
		t.Fatal("discovery endpoint with embedded credentials must be rejected")
	}
}

func TestNormalizeGatewayExternalOIDCGroupWhitelist(t *testing.T) {
	cfg, code, msg := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:     "https://idp.example.com/oidc",
			ClientID:      "app-1",
			ClientSecret:  "secret-1",
			GroupClaim:    "  roles ",
			AllowedGroups: []string{" admin ", "dev", "admin", "  "},
		},
	}, nil, security.PublicEgressPolicy())
	if code != "" {
		t.Fatalf("expected valid config, got code=%q msg=%q", code, msg)
	}
	if cfg.ExternalOIDC.GroupClaim != "roles" {
		t.Fatalf("expected groupClaim=roles, got %q", cfg.ExternalOIDC.GroupClaim)
	}
	if len(cfg.ExternalOIDC.AllowedGroups) != 2 || cfg.ExternalOIDC.AllowedGroups[0] != "admin" || cfg.ExternalOIDC.AllowedGroups[1] != "dev" {
		t.Fatalf("unexpected normalized allowedGroups: %#v", cfg.ExternalOIDC.AllowedGroups)
	}

	// 非法 groupClaim（含空格）
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:    "https://idp.example.com/oidc",
			ClientID:     "app-1",
			ClientSecret: "secret-1",
			GroupClaim:   "bad claim",
		},
	}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_group_claim_invalid" {
		t.Fatalf("expected auth_oidc_group_claim_invalid, got %q", code)
	}

	// 非法 allowedGroups（超过 64 项）
	tooMany := make([]string, 65)
	for i := range tooMany {
		tooMany[i] = "grp-" + string(rune('a'+i%26)) + "-" + strings.Repeat("x", i%5+1)
		if i >= 26 {
			tooMany[i] = "grp-" + strings.Repeat("g", 1) + "-" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		}
	}
	if _, code, _ := normalizeGatewayRouteAuthConfig(model.GatewayRouteAuthModeExternalOIDC, &model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:     "https://idp.example.com/oidc",
			ClientID:      "app-1",
			ClientSecret:  "secret-1",
			AllowedGroups: tooMany,
		},
	}, nil, security.PublicEgressPolicy()); code != "gateway_route.auth_oidc_allowed_groups_invalid" {
		t.Fatalf("expected auth_oidc_allowed_groups_invalid, got %q", code)
	}

	// shouldRevokeGatewaySSOSessions：白名单变化应撤销存量会话
	prevRoute := model.GatewayRoute{
		AuthMode: model.GatewayRouteAuthModeExternalOIDC,
		Enabled:  true,
		Host:     "app.example.com",
		AuthConfigJSON: model.EncodeGatewayRouteAuthConfig(model.GatewayRouteAuthConfig{
			ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
				IssuerURL:       "https://idp.example.com/oidc",
				ClientID:        "app-1",
				ClientSecretRef: "secret-id:1",
				GroupClaim:      "roles",
				AllowedGroups:   []string{"admin", "dev"},
			},
		}),
	}
	sameOrderDiff := prevRoute
	sameOrderDiff.AuthConfigJSON = model.EncodeGatewayRouteAuthConfig(model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:       "https://idp.example.com/oidc",
			ClientID:        "app-1",
			ClientSecretRef: "secret-id:1",
			GroupClaim:      "roles",
			AllowedGroups:   []string{"dev", "admin"},
		},
	})
	if shouldRevokeGatewaySSOSessions(prevRoute, sameOrderDiff) {
		t.Fatal("reordering identical allowedGroups must not revoke sessions")
	}
	tightened := prevRoute
	tightened.AuthConfigJSON = model.EncodeGatewayRouteAuthConfig(model.GatewayRouteAuthConfig{
		ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:       "https://idp.example.com/oidc",
			ClientID:        "app-1",
			ClientSecretRef: "secret-id:1",
			GroupClaim:      "roles",
			AllowedGroups:   []string{"admin"},
		},
	})
	if !shouldRevokeGatewaySSOSessions(prevRoute, tightened) {
		t.Fatal("tightening allowedGroups must revoke existing external_oidc sessions")
	}
}

func TestForwardAuthExternalOIDCGroupWhitelist(t *testing.T) {
	handler, _, db, router, store := newExternalOIDCForwardAuthTestEnv(t)
	mockIDP := newMockOIDCProvider(t, "oidc-group-client", "oidc-group-secret")

	secretRef := store.StoreContext(context.Background(), "oidc-group-secret", "usr_owner", externalOIDCSecretResource("gwr_oidc_grp"))
	if secretRef == "" {
		t.Fatal("store secret returned empty ref")
	}
	route := model.GatewayRoute{
		ID:                 "gwr_oidc_grp",
		ProjectID:          "prj_oidc",
		ApplicationID:      "app_oidc",
		DeploymentTargetID: "dt_oidc",
		Host:               "grp.example.test",
		Path:               "/",
		TLSMode:            "http-challenge",
		AuthMode:           model.GatewayRouteAuthModeExternalOIDC,
		AuthConfigJSON: model.EncodeGatewayRouteAuthConfig(model.GatewayRouteAuthConfig{
			ExternalOIDC: &model.GatewayRouteExternalOIDCConfig{
				IssuerURL:       mockIDP.server.URL,
				ClientID:        "oidc-group-client",
				ClientSecretRef: secretRef,
				Scopes:          []string{"openid", "profile", "email", "roles"},
				GroupClaim:      "roles",
				AllowedGroups:   []string{"platform-admin", "ops"},
			},
			PassUserHeaders: true,
		}),
		Enabled:      true,
		DeleteStatus: "active",
	}
	if err := db.Create(&route).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}

	runCallback := func() *httptest.ResponseRecorder {
		t.Helper()
		loginReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
		loginReq.Header.Set("X-Forwarded-Host", route.Host)
		loginReq.Header.Set("X-Forwarded-Proto", "https")
		loginReq.Header.Set("X-Forwarded-Uri", "/dashboard")
		loginReq.Header.Set("X-Forwarded-Method", http.MethodGet)
		loginReq.Header.Set("Accept", "text/html")
		loginRec := httptest.NewRecorder()
		router.ServeHTTP(loginRec, loginReq)
		if loginRec.Code != http.StatusFound {
			t.Fatalf("expected 302 login redirect, got %d: %s", loginRec.Code, loginRec.Body.String())
		}
		authURL, err := url.Parse(loginRec.Header().Get("Location"))
		if err != nil {
			t.Fatalf("parse auth url: %v", err)
		}
		mockIDP.mu.Lock()
		mockIDP.nextNonce = authURL.Query().Get("nonce")
		mockIDP.mu.Unlock()

		var txCookie *http.Cookie
		for _, c := range loginRec.Result().Cookies() {
			if c.Name == gatewayHostOIDCTxCookieName {
				txCookie = c
			}
		}
		if txCookie == nil {
			t.Fatal("missing OIDC tx cookie")
		}
		cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/gateway/forward-auth?routeId="+route.ID, nil)
		cbReq.Header.Set("X-Forwarded-Host", route.Host)
		cbReq.Header.Set("X-Forwarded-Proto", "https")
		cbReq.Header.Set("X-Forwarded-Uri", gatewayOIDCCallbackPath+"?code=auth-code-1&state="+url.QueryEscape(authURL.Query().Get("state")))
		cbReq.Header.Set("X-Forwarded-Method", http.MethodGet)
		cbReq.AddCookie(txCookie)
		cbRec := httptest.NewRecorder()
		router.ServeHTTP(cbRec, cbReq)
		return cbRec
	}

	// 1. 用户不在白名单中 -> 403 gateway_route.auth_oidc_group_forbidden，且不签发会话 Cookie
	mockIDP.mu.Lock()
	mockIDP.nextExtraClaims = map[string]any{"roles": []string{"viewer"}}
	mockIDP.nextUserInfoClaims = nil
	mockIDP.mu.Unlock()

	deniedRec := runCallback()
	if deniedRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed group, got %d: %s", deniedRec.Code, deniedRec.Body.String())
	}
	if !strings.Contains(deniedRec.Body.String(), "gateway_route.auth_oidc_group_forbidden") {
		t.Fatalf("expected gateway_route.auth_oidc_group_forbidden code, got %s", deniedRec.Body.String())
	}
	for _, c := range deniedRec.Result().Cookies() {
		if c.Name == gatewaySessionCookieName(true) && c.Value != "" {
			t.Fatalf("disallowed user must not receive session cookie, got %q", c.Value)
		}
	}

	// 2. 自定义 claim（Logto roles）命中白名单 -> 302 且签发会话 Cookie
	mockIDP.mu.Lock()
	mockIDP.nextExtraClaims = map[string]any{"roles": []string{"viewer", "ops"}}
	mockIDP.nextUserInfoClaims = nil
	mockIDP.mu.Unlock()

	allowedRec := runCallback()
	if allowedRec.Code != http.StatusFound {
		t.Fatalf("expected 302 for allowed group in ID token, got %d: %s", allowedRec.Code, allowedRec.Body.String())
	}

	// 3. ID Token 不含 roles，但 UserInfo 端点返回 roles（典型 Logto 行为）-> 自动回退 UserInfo 并放行
	mockIDP.mu.Lock()
	mockIDP.nextExtraClaims = nil
	mockIDP.nextUserInfoClaims = map[string]any{"roles": []string{"platform-admin"}}
	mockIDP.mu.Unlock()

	userInfoRec := runCallback()
	if userInfoRec.Code != http.StatusFound {
		t.Fatalf("expected 302 when group matches via userinfo fallback, got %d: %s", userInfoRec.Code, userInfoRec.Body.String())
	}

	// 3b. UserInfo 省略 sub -> fail-closed 403
	emptySub := ""
	mockIDP.mu.Lock()
	mockIDP.nextUserInfoSub = &emptySub
	mockIDP.mu.Unlock()
	if rec := runCallback(); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when userinfo omits sub, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3c. UserInfo sub 与 ID Token sub 不一致 -> fail-closed 403
	otherSub := "different-user-sub"
	mockIDP.mu.Lock()
	mockIDP.nextUserInfoSub = &otherSub
	mockIDP.mu.Unlock()
	if rec := runCallback(); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when userinfo sub mismatches ID token sub, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3d. UserInfo 返回 3xx 重定向 -> 拒绝跟随重定向并 fail-closed 403
	mockIDP.mu.Lock()
	mockIDP.nextUserInfoSub = nil
	mockIDP.redirectUserInfo = true
	mockIDP.mu.Unlock()
	if rec := runCallback(); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when userinfo redirects, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3e. UserInfo 响应体超过 1 MiB 上限 -> fail-closed 403
	mockIDP.mu.Lock()
	mockIDP.redirectUserInfo = false
	mockIDP.oversizedUserInfo = true
	mockIDP.mu.Unlock()
	if rec := runCallback(); rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when userinfo exceeds size limit, got %d: %s", rec.Code, rec.Body.String())
	}
	mockIDP.mu.Lock()
	mockIDP.oversizedUserInfo = false
	mockIDP.mu.Unlock()

	// 4. 点分嵌套 claim（如 Keycloak realm_access.roles）与带点顶级 claim（如 Auth0 URL claim）均能正确解析
	nestedClaims := map[string]any{
		"realm_access": map[string]any{
			"roles": []any{"dev", "ops"},
		},
		"https://example.com/roles": []any{"team-a"},
	}
	if !matchesAllowedOIDCGroups(extractOIDCClaimGroups(nestedClaims, "realm_access.roles"), []string{"ops"}) {
		t.Fatal("expected nested dot-path claim realm_access.roles to match")
	}
	if !matchesAllowedOIDCGroups(extractOIDCClaimGroups(nestedClaims, "https://example.com/roles"), []string{"team-a"}) {
		t.Fatal("expected exact top-level URL claim https://example.com/roles to match")
	}
	_ = handler
}
