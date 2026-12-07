package gatewayapi

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	gatewayOIDCLoginPath        = "/.luna-auth/login"
	gatewayOIDCLogoutPath       = "/.luna-auth/logout"
	gatewayOIDCCallbackPath     = "/.luna-auth/oidc/callback"
	gatewayOIDCTxCookieName     = "__luna_gw_oidc_tx"
	gatewayOIDCSessionPrefix    = "lgwo_"
	gatewayOIDCTxPrefix         = "lgwotx_"
	gatewayOIDCTxTTL            = 5 * time.Minute
	gatewayOIDCHTTPTimeout      = 15 * time.Second
	gatewayOIDCSessionKeyDomain = "gateway:external_oidc:session:v1"
	gatewayOIDCTxKeyDomain      = "gateway:external_oidc:tx:v1"
	gatewayOIDCLoginRateLimit   = 30
	gatewayOIDCLoginRateWindow  = time.Minute
)

type externalOIDCSessionClaims struct {
	Mode       string `json:"m"`
	RouteID    string `json:"rid"`
	Host       string `json:"h"`
	IssuerHash string `json:"ih"`
	Sub        string `json:"sub"`
	Name       string `json:"name,omitempty"`
	Email      string `json:"email,omitempty"`
	IssuedAt   int64  `json:"iat"`
	ExpiresAt  int64  `json:"exp"`
}

type externalOIDCTxPayload struct {
	Mode         string `json:"m"`
	RouteID      string `json:"rid"`
	Host         string `json:"h"`
	State        string `json:"st"`
	Nonce        string `json:"nc"`
	CodeVerifier string `json:"cv"`
	RedirectPath string `json:"rd"`
	ExpiresAt    int64  `json:"exp"`
}

func (h *Handlers) gatewayOIDCEgressPolicy(ctx context.Context) security.EgressPolicy {
	// 路由配置属于项目级可写资源，保存校验与运行时 OIDC Discovery/Token/JWKS 均统一遵循非管理员 Egress 策略
	// （默认拦截内网/回环/元数据地址，管理员可通过 security.egress.* 白名单显式放行内网 IdP）。
	return h.host.EgressPolicyForUser(model.User{}, ctx)
}

func (h *Handlers) gatewayOIDCEgressContext(ctx context.Context) context.Context {
	policy := h.gatewayOIDCEgressPolicy(ctx)
	return context.WithValue(ctx, oauth2.HTTPClient, security.NewHTTPClient(policy, gatewayOIDCHTTPTimeout))
}

func (h *Handlers) handleGatewayForwardAuthExternalOIDC(
	ctx *gin.Context,
	route model.GatewayRoute,
	authConfig model.GatewayRouteAuthConfig,
	rawForwardedHost string,
	forwardedHost string,
	rawForwardedURI string,
	parsedURI *url.URL,
	reqPath string,
	endpointPolicy gatewayRouteEndpointPolicy,
	isHTTPS bool,
) {
	// 1. 内置路径：login / logout / oidc callback（优先级高于 bypassPaths，禁止被绕过）。
	switch reqPath {
	case gatewayOIDCLoginPath:
		h.handleGatewayExternalOIDCLogin(ctx, route, authConfig, rawForwardedHost, forwardedHost, parsedURI, endpointPolicy, isHTTPS)
		return
	case gatewayOIDCLogoutPath:
		h.handleGatewayExternalOIDCLogout(ctx, rawForwardedHost, forwardedHost, parsedURI, endpointPolicy, isHTTPS)
		return
	case gatewayOIDCCallbackPath:
		h.handleGatewayExternalOIDCCallback(ctx, route, authConfig, rawForwardedHost, forwardedHost, parsedURI, endpointPolicy, isHTTPS)
		return
	}

	// 2. 免鉴权路径：放行 200 且不写任何 X-Luna-User-*（由 Traefik 清空客户端伪造头）。
	if !isLunaAuthPath(reqPath) && matchesGatewayBypassPath(rawForwardedURI, reqPath, authConfig.BypassPaths) {
		preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
		ctx.Status(http.StatusOK)
		return
	}

	// 3. 可选路由专用 Bearer Token 绕过（仅处理 lgwt_*，不干扰业务自身 Authorization）。
	if authConfig.AllowBearerBypass {
		if plainToken, hasBearer := extractBearerToken(ctx.GetHeader("Authorization")); hasBearer &&
			strings.HasPrefix(plainToken, gatewayBearerTokenPrefix) {
			h.handleGatewayForwardAuthBearer(ctx, route, model.GatewayRouteAuthModeExternalOIDC, authConfig, plainToken)
			return
		}
	}

	// 4. 网关签名会话 Cookie 校验（绑定 route_id + host + mode:"external_oidc" + issuerHash）。
	if cookieToken, err := ctx.Cookie(gatewaySSOCookieName); err == nil && strings.TrimSpace(cookieToken) != "" {
		if !authConfig.AllowAnonymous && h.isForwardAuthRateLimited(ctx, route.ID) {
			writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
			return
		}
		if claims, ok := h.verifyExternalOIDCSessionCookie(strings.TrimSpace(cookieToken), route.ID, forwardedHost, authConfig.ExternalOIDC); ok {
			if authConfig.PassUserHeaders {
				writeExternalOIDCUserHeaders(ctx, claims)
			}
			preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
			ctx.Status(http.StatusOK)
			return
		}
		// 失效 Cookie（或从 platform_sso 切换残留的 lgws_* Cookie）立即清理。
		clearGatewaySSOCookie(ctx, isHTTPS)
		if !authConfig.AllowAnonymous {
			h.recordForwardAuthFailure(ctx, route.ID)
		}
	}

	// 5. 软鉴权（allowAnonymous=true）：未登录或 Cookie 失效时直接放行 200，不写 X-Luna-User-*。
	if authConfig.AllowAnonymous {
		preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
		ctx.Status(http.StatusOK)
		return
	}

	// 6. 硬鉴权（allowAnonymous=false）：非 HTML 请求返回 401，浏览器 HTML 导航 302 跳转外部 IdP 登录。
	forwardedMethod := strings.ToUpper(strings.TrimSpace(ctx.GetHeader("X-Forwarded-Method")))
	if !isBrowserHTMLNavigation(forwardedMethod, ctx.GetHeader("Accept")) {
		writeForwardAuthUnauthorized(ctx, authConfig.AllowBearerBypass)
		return
	}

	redirectPath := sanitizeExternalOIDCRedirectPath(rawForwardedURI)
	h.startExternalOIDCLogin(ctx, route, authConfig, rawForwardedHost, forwardedHost, redirectPath, endpointPolicy, isHTTPS)
}

func (h *Handlers) handleGatewayExternalOIDCLogin(
	ctx *gin.Context,
	route model.GatewayRoute,
	authConfig model.GatewayRouteAuthConfig,
	rawForwardedHost string,
	forwardedHost string,
	parsedURI *url.URL,
	endpointPolicy gatewayRouteEndpointPolicy,
	isHTTPS bool,
) {
	forwardedMethod := strings.ToUpper(strings.TrimSpace(ctx.GetHeader("X-Forwarded-Method")))
	if forwardedMethod != "" && forwardedMethod != http.MethodGet {
		ctx.Status(http.StatusMethodNotAllowed)
		return
	}
	redirectPath := sanitizeExternalOIDCRedirectPath(parsedURI.Query().Get("redirect"))
	h.startExternalOIDCLogin(ctx, route, authConfig, rawForwardedHost, forwardedHost, redirectPath, endpointPolicy, isHTTPS)
}

func (h *Handlers) handleGatewayExternalOIDCLogout(
	ctx *gin.Context,
	rawForwardedHost string,
	forwardedHost string,
	parsedURI *url.URL,
	endpointPolicy gatewayRouteEndpointPolicy,
	isHTTPS bool,
) {
	forwardedMethod := strings.ToUpper(strings.TrimSpace(ctx.GetHeader("X-Forwarded-Method")))
	if forwardedMethod != "" && forwardedMethod != http.MethodGet {
		ctx.Status(http.StatusMethodNotAllowed)
		return
	}
	clearGatewaySSOCookie(ctx, isHTTPS)
	clearGatewayOIDCTxCookie(ctx, isHTTPS)
	redirectURL := buildExternalOIDCRedirectURL(rawForwardedHost, forwardedHost, endpointPolicy, isHTTPS, parsedURI.Query().Get("redirect"))
	ctx.Redirect(http.StatusFound, redirectURL)
}

func (h *Handlers) startExternalOIDCLogin(
	ctx *gin.Context,
	route model.GatewayRoute,
	authConfig model.GatewayRouteAuthConfig,
	rawForwardedHost string,
	forwardedHost string,
	redirectPath string,
	endpointPolicy gatewayRouteEndpointPolicy,
	isHTTPS bool,
) {
	oidcCfg := authConfig.ExternalOIDC
	if oidcCfg == nil || strings.TrimSpace(oidcCfg.IssuerURL) == "" || strings.TrimSpace(oidcCfg.ClientID) == "" {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_misconfigured", "external OIDC configuration is incomplete")
		return
	}
	if !h.secrets.Available() {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_unavailable", "secret store is unavailable")
		return
	}
	loginRateKey := "gw_oidc_login:" + transportapi.HashToken(ctx.ClientIP()+":"+route.ID)
	if !h.allowForwardAuthAttempt(ctx, loginRateKey, gatewayOIDCLoginRateLimit, gatewayOIDCLoginRateWindow) {
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
		return
	}

	egressCtx := h.gatewayOIDCEgressContext(ctx.Request.Context())
	provider, err := oidc.NewProvider(egressCtx, strings.TrimSpace(oidcCfg.IssuerURL))
	if err != nil {
		writeErrorCode(ctx, http.StatusBadGateway, "gateway_route.auth_oidc_discovery_failed", "external OIDC discovery failed")
		return
	}

	state := transportapi.RandomHex(24)
	nonce := transportapi.RandomHex(24)
	codeVerifier := oauth2.GenerateVerifier()
	now := time.Now().UTC()
	txPayload := externalOIDCTxPayload{
		Mode:         model.GatewayRouteAuthModeExternalOIDC,
		RouteID:      route.ID,
		Host:         forwardedHost,
		State:        state,
		Nonce:        nonce,
		CodeVerifier: codeVerifier,
		RedirectPath: sanitizeExternalOIDCRedirectPath(redirectPath),
		ExpiresAt:    now.Add(gatewayOIDCTxTTL).Unix(),
	}
	txToken, err := h.sealExternalOIDCTx(txPayload)
	if err != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_unavailable", "failed to initialize external OIDC transaction")
		return
	}

	redirectURI := buildExternalOIDCCallbackURL(rawForwardedHost, forwardedHost, endpointPolicy, isHTTPS)
	oauthCfg := oauth2.Config{
		ClientID:    strings.TrimSpace(oidcCfg.ClientID),
		Endpoint:    provider.Endpoint(),
		RedirectURL: redirectURI,
		Scopes:      effectiveExternalOIDCScopes(oidcCfg.Scopes),
	}

	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewayOIDCTxCookieName, txToken, int(gatewayOIDCTxTTL/time.Second), gatewayOIDCCallbackPath, "", isHTTPS, true)

	authURL := oauthCfg.AuthCodeURL(
		state,
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(codeVerifier),
	)
	ctx.Redirect(http.StatusFound, authURL)
}

func (h *Handlers) handleGatewayExternalOIDCCallback(
	ctx *gin.Context,
	route model.GatewayRoute,
	authConfig model.GatewayRouteAuthConfig,
	rawForwardedHost string,
	forwardedHost string,
	parsedURI *url.URL,
	endpointPolicy gatewayRouteEndpointPolicy,
	isHTTPS bool,
) {
	forwardedMethod := strings.ToUpper(strings.TrimSpace(ctx.GetHeader("X-Forwarded-Method")))
	if forwardedMethod != "" && forwardedMethod != http.MethodGet {
		ctx.Status(http.StatusMethodNotAllowed)
		return
	}
	if h.isForwardAuthRateLimited(ctx, route.ID) {
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
		return
	}

	// 无论成功或失败，回调立即清理一次性事务 Cookie。
	clearGatewayOIDCTxCookie(ctx, isHTTPS)

	oidcCfg := authConfig.ExternalOIDC
	if oidcCfg == nil || strings.TrimSpace(oidcCfg.IssuerURL) == "" || strings.TrimSpace(oidcCfg.ClientID) == "" {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_misconfigured", "external OIDC configuration is incomplete")
		return
	}

	query := parsedURI.Query()
	if strings.TrimSpace(query.Get("error")) != "" {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}
	code := strings.TrimSpace(query.Get("code"))
	queryState := strings.TrimSpace(query.Get("state"))
	txCookie, txErr := ctx.Cookie(gatewayOIDCTxCookieName)
	txCookie = strings.TrimSpace(txCookie)
	if code == "" || queryState == "" || txErr != nil || txCookie == "" {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	txPayload, ok := h.openExternalOIDCTx(txCookie)
	if !ok ||
		txPayload.Mode != model.GatewayRouteAuthModeExternalOIDC ||
		txPayload.RouteID != route.ID ||
		txPayload.Host != forwardedHost ||
		time.Now().UTC().Unix() >= txPayload.ExpiresAt ||
		subtle.ConstantTimeCompare([]byte(txPayload.State), []byte(queryState)) != 1 {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	clientSecret := strings.TrimSpace(h.secrets.ResolveContext(ctx.Request.Context(), oidcCfg.ClientSecretRef))
	if clientSecret == "" {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_misconfigured", "external OIDC client secret is unavailable")
		return
	}

	egressCtx := h.gatewayOIDCEgressContext(ctx.Request.Context())
	provider, err := oidc.NewProvider(egressCtx, strings.TrimSpace(oidcCfg.IssuerURL))
	if err != nil {
		writeErrorCode(ctx, http.StatusBadGateway, "gateway_route.auth_oidc_discovery_failed", "external OIDC discovery failed")
		return
	}

	redirectURI := buildExternalOIDCCallbackURL(rawForwardedHost, forwardedHost, endpointPolicy, isHTTPS)
	oauthCfg := oauth2.Config{
		ClientID:     strings.TrimSpace(oidcCfg.ClientID),
		ClientSecret: clientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURI,
		Scopes:       effectiveExternalOIDCScopes(oidcCfg.Scopes),
	}

	token, err := oauthCfg.Exchange(egressCtx, code, oauth2.VerifierOption(txPayload.CodeVerifier))
	if err != nil {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || strings.TrimSpace(rawIDToken) == "" {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	verifier := provider.Verifier(&oidc.Config{
		ClientID: strings.TrimSpace(oidcCfg.ClientID),
	})
	idToken, err := verifier.Verify(egressCtx, rawIDToken)
	if err != nil {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(txPayload.Nonce)) != 1 {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	var rawClaims struct {
		Sub               string `json:"sub"`
		Name              string `json:"name"`
		PreferredUsername string `json:"preferred_username"`
		Email             string `json:"email"`
	}
	if err := idToken.Claims(&rawClaims); err != nil || strings.TrimSpace(rawClaims.Sub) == "" {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	displayName := strings.TrimSpace(rawClaims.Name)
	if displayName == "" {
		displayName = strings.TrimSpace(rawClaims.PreferredUsername)
	}

	now := time.Now().UTC()
	expiresAt := now.Add(gatewayAuthSessionMaxTTL)
	sessionClaims := externalOIDCSessionClaims{
		Mode:       model.GatewayRouteAuthModeExternalOIDC,
		RouteID:    route.ID,
		Host:       forwardedHost,
		IssuerHash: externalOIDCIssuerHash(oidcCfg),
		Sub:        strings.TrimSpace(rawClaims.Sub),
		Name:       displayName,
		Email:      strings.TrimSpace(rawClaims.Email),
		IssuedAt:   now.Unix(),
		ExpiresAt:  expiresAt.Unix(),
	}
	signedCookie, err := h.signExternalOIDCSessionCookie(sessionClaims)
	if err != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_unavailable", "failed to issue external OIDC session cookie")
		return
	}

	// 外部 OIDC 的 access_token / refresh_token / id_token 校验完成后即丢弃，绝不落库、不进日志、不透传给业务容器。
	// ForwardAuth 响应必须返回带业务域名的绝对 Location；若返回相对路径，Traefik 会按 ForwardAuth 地址改写到平台域名。
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySSOCookieName, signedCookie, int(gatewayAuthSessionMaxTTL/time.Second), "/", "", isHTTPS, true)
	redirectURL := buildExternalOIDCRedirectURL(rawForwardedHost, forwardedHost, endpointPolicy, isHTTPS, txPayload.RedirectPath)
	ctx.Redirect(http.StatusFound, redirectURL)
}

func (h *Handlers) signExternalOIDCSessionCookie(claims externalOIDCSessionClaims) (string, error) {
	key := h.secrets.DeriveKey(gatewayOIDCSessionKeyDomain)
	if len(key) == 0 {
		return "", errors.New("signing key unavailable")
	}
	rawJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(rawJSON)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(encodedPayload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return gatewayOIDCSessionPrefix + encodedPayload + "." + sig, nil
}

func (h *Handlers) verifyExternalOIDCSessionCookie(
	cookieValue string,
	routeID string,
	forwardedHost string,
	oidcCfg *model.GatewayRouteExternalOIDCConfig,
) (externalOIDCSessionClaims, bool) {
	if oidcCfg == nil || !strings.HasPrefix(cookieValue, gatewayOIDCSessionPrefix) {
		return externalOIDCSessionClaims{}, false
	}
	key := h.secrets.DeriveKey(gatewayOIDCSessionKeyDomain)
	if len(key) == 0 {
		return externalOIDCSessionClaims{}, false
	}
	body := strings.TrimPrefix(cookieValue, gatewayOIDCSessionPrefix)
	encodedPayload, encodedSig, ok := strings.Cut(body, ".")
	if !ok || encodedPayload == "" || encodedSig == "" {
		return externalOIDCSessionClaims{}, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil {
		return externalOIDCSessionClaims{}, false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(encodedPayload))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return externalOIDCSessionClaims{}, false
	}
	rawJSON, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return externalOIDCSessionClaims{}, false
	}
	var claims externalOIDCSessionClaims
	if err := json.Unmarshal(rawJSON, &claims); err != nil {
		return externalOIDCSessionClaims{}, false
	}
	if claims.Mode != model.GatewayRouteAuthModeExternalOIDC ||
		claims.RouteID != routeID ||
		claims.Host != forwardedHost ||
		claims.IssuerHash != externalOIDCIssuerHash(oidcCfg) ||
		strings.TrimSpace(claims.Sub) == "" ||
		time.Now().UTC().Unix() >= claims.ExpiresAt {
		return externalOIDCSessionClaims{}, false
	}
	return claims, true
}

func (h *Handlers) sealExternalOIDCTx(payload externalOIDCTxPayload) (string, error) {
	key := h.secrets.DeriveKey(gatewayOIDCTxKeyDomain)
	if len(key) != 32 {
		return "", errors.New("tx encryption key unavailable")
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := append(nonce, gcm.Seal(nil, nonce, plain, nil)...)
	return gatewayOIDCTxPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (h *Handlers) openExternalOIDCTx(cookieValue string) (externalOIDCTxPayload, bool) {
	if !strings.HasPrefix(cookieValue, gatewayOIDCTxPrefix) {
		return externalOIDCTxPayload{}, false
	}
	key := h.secrets.DeriveKey(gatewayOIDCTxKeyDomain)
	if len(key) != 32 {
		return externalOIDCTxPayload{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(cookieValue, gatewayOIDCTxPrefix))
	if err != nil {
		return externalOIDCTxPayload{}, false
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return externalOIDCTxPayload{}, false
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return externalOIDCTxPayload{}, false
	}
	if len(raw) < gcm.NonceSize() {
		return externalOIDCTxPayload{}, false
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return externalOIDCTxPayload{}, false
	}
	var payload externalOIDCTxPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return externalOIDCTxPayload{}, false
	}
	return payload, true
}

func writeExternalOIDCUserHeaders(ctx *gin.Context, claims externalOIDCSessionClaims) {
	ctx.Header("X-Luna-User-Id", sanitizeHeaderValue(claims.Sub))
	ctx.Header("X-Luna-User-Name", sanitizeHeaderValue(claims.Name))
	ctx.Header("X-Luna-User-Email", sanitizeHeaderValue(claims.Email))
}

func clearGatewayOIDCTxCookie(ctx *gin.Context, secure bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewayOIDCTxCookieName, "", -1, gatewayOIDCCallbackPath, "", secure, true)
}

func buildExternalOIDCOriginURL(rawForwardedHost, forwardedHost string, policy gatewayRouteEndpointPolicy, isHTTPS bool) string {
	scheme := "http"
	if isHTTPS {
		scheme = "https"
	}
	safeHostHeader := buildSafeForwardedHostHeader(rawForwardedHost, forwardedHost, policy)
	return scheme + "://" + safeHostHeader
}

func buildExternalOIDCCallbackURL(rawForwardedHost, forwardedHost string, policy gatewayRouteEndpointPolicy, isHTTPS bool) string {
	return buildExternalOIDCOriginURL(rawForwardedHost, forwardedHost, policy, isHTTPS) + gatewayOIDCCallbackPath
}

func buildExternalOIDCRedirectURL(rawForwardedHost, forwardedHost string, policy gatewayRouteEndpointPolicy, isHTTPS bool, rawPath string) string {
	return buildExternalOIDCOriginURL(rawForwardedHost, forwardedHost, policy, isHTTPS) + sanitizeExternalOIDCRedirectPath(rawPath)
}

func effectiveExternalOIDCScopes(scopes []string) []string {
	normalized, err := normalizeGatewayOIDCScopes(scopes)
	if err != nil || len(normalized) == 0 {
		return []string{oidc.ScopeOpenID, "profile", "email"}
	}
	return normalized
}

func externalOIDCIssuerHash(cfg *model.GatewayRouteExternalOIDCConfig) string {
	if cfg == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(cfg.IssuerURL) + "\x00" + strings.TrimSpace(cfg.ClientID)))
	return hex.EncodeToString(sum[:8])
}

// sanitizeExternalOIDCRedirectPath 仅允许站内相对路径（如 /...），禁止 //、反斜杠、控制字符、绝对外链以及 /.luna-auth/*，防 Open Redirect 与重定向循环。
func sanitizeExternalOIDCRedirectPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 2048 {
		return "/"
	}
	if strings.ContainsAny(trimmed, "\r\n\x00\\") {
		return "/"
	}
	if !strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") {
		return "/"
	}
	parsed, err := url.ParseRequestURI(trimmed)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.User != nil {
		return "/"
	}
	if isLunaAuthPath(parsed.Path) {
		return "/"
	}
	return trimmed
}
