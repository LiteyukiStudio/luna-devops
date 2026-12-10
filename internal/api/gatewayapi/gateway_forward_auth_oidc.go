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
	"sort"
	"strings"
	"sync"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	gatewayOIDCLoginPath           = "/.luna-auth/login"
	gatewayOIDCLogoutPath          = "/.luna-auth/logout"
	gatewayOIDCCallbackPath        = "/.luna-auth/oidc/callback"
	gatewayOIDCTxCookieName        = "__luna_gw_oidc_tx"
	gatewayHostOIDCTxCookieName    = "__Host-luna_gw_oidc_tx"
	gatewayOIDCSessionPrefix       = "lgwo_"
	gatewayOIDCTxPrefix            = "lgwotx_"
	gatewayOIDCTxTTL               = 5 * time.Minute
	gatewayOIDCHTTPTimeout         = 15 * time.Second
	gatewayOIDCProviderCacheTTL    = 10 * time.Minute
	gatewayOIDCProviderCacheMaxLen = 128
	gatewayOIDCSessionKeyDomain    = "gateway:external_oidc:session:v1"
	gatewayOIDCTxKeyDomain         = "gateway:external_oidc:tx:v1"
	gatewayOIDCLoginRateLimit      = 30
	gatewayOIDCLoginRateWindow     = time.Minute
	gatewayOIDCUserInfoMaxBytes    = 1 << 20
)

type externalOIDCSessionClaims struct {
	Mode       string `json:"m"`
	RouteID    string `json:"rid"`
	Host       string `json:"h"`
	IssuerHash string `json:"ih"`
	SessionID  string `json:"sid"`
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

type cachedOIDCProvider struct {
	expiresAt time.Time
	provider  *oidc.Provider
}

type oidcProviderInflight struct {
	done     chan struct{}
	provider *oidc.Provider
	err      error
}

type gatewayOIDCProviderCache struct {
	entries  map[string]cachedOIDCProvider
	inflight map[string]*oidcProviderInflight
	mu       sync.Mutex
}

func newGatewayOIDCProviderCache() *gatewayOIDCProviderCache {
	return &gatewayOIDCProviderCache{
		entries:  make(map[string]cachedOIDCProvider),
		inflight: make(map[string]*oidcProviderInflight),
	}
}

func (h *Handlers) gatewayOIDCEgressPolicy(ctx context.Context) security.EgressPolicy {
	// 路由配置属于项目级可写资源，保存校验与运行时 OIDC Discovery/Token/JWKS 均统一遵循非管理员 Egress 策略
	// （默认拦截内网/回环/元数据地址，管理员可通过 security.egress.* 白名单显式放行内网 IdP）。
	return h.host.EgressPolicyForUser(model.User{}, ctx)
}

func gatewayOIDCPolicyFingerprint(policy security.EgressPolicy) string {
	normalized := security.EgressPolicy{
		DomainAllowList:      append([]string(nil), policy.DomainAllowList...),
		DomainBlockList:      append([]string(nil), policy.DomainBlockList...),
		IPAllowList:          append([]string(nil), policy.IPAllowList...),
		IPBlockList:          append([]string(nil), policy.IPBlockList...),
		AllowedPorts:         append([]int(nil), policy.AllowedPorts...),
		AllowPrivateNetwork:  policy.AllowPrivateNetwork,
		ApplyIPFilterToNames: policy.ApplyIPFilterToNames,
	}
	sort.Strings(normalized.DomainAllowList)
	sort.Strings(normalized.DomainBlockList)
	sort.Strings(normalized.IPAllowList)
	sort.Strings(normalized.IPBlockList)
	sort.Ints(normalized.AllowedPorts)
	raw, _ := json.Marshal(normalized)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// gatewayOIDCDiscoveryContext 返回用于 Discovery 与 JWKS 拉取的 Origin-Scoped HTTP Client（禁 HTTPS->HTTP 降级、跨源删 Authorization 并二次校公网 Egress）。
func gatewayOIDCDiscoveryContext(ctx context.Context, policy security.EgressPolicy) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, security.NewOriginScopedHTTPClient(policy, gatewayOIDCHTTPTimeout))
}

// gatewayOIDCTokenExchangeContext 返回用于 Token 换取的严格 HTTP Client：在 Origin-Scoped 基础上禁止任何 3xx 重定向，防止 client_secret 随跳转泄漏。
func gatewayOIDCTokenExchangeContext(ctx context.Context, policy security.EgressPolicy) context.Context {
	client := security.NewOriginScopedHTTPClient(policy, gatewayOIDCHTTPTimeout)
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("redirects are not allowed on OIDC token endpoint")
	}
	return context.WithValue(ctx, oauth2.HTTPClient, client)
}

type boundedBodyReadCloser struct {
	rc        io.ReadCloser
	remaining int64
}

func (b *boundedBodyReadCloser) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		var probe [1]byte
		n, err := b.rc.Read(probe[:])
		if n > 0 {
			return 0, errors.New("OIDC userinfo response body exceeds size limit")
		}
		return 0, err
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.rc.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func (b *boundedBodyReadCloser) Close() error {
	return b.rc.Close()
}

type boundedResponseTransport struct {
	base     http.RoundTripper
	maxBytes int64
}

func (t *boundedResponseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		return resp, err
	}
	resp.Body = &boundedBodyReadCloser{
		rc:        resp.Body,
		remaining: t.maxBytes,
	}
	return resp, nil
}

// gatewayOIDCUserInfoContext 返回用于 UserInfo 查询的严格 HTTP Client：禁止任何 3xx 重定向（防止 Bearer access_token 随跳转泄漏），并限制响应体不超过 1 MiB。
func gatewayOIDCUserInfoContext(ctx context.Context, policy security.EgressPolicy) context.Context {
	client := security.NewOriginScopedHTTPClient(policy, gatewayOIDCHTTPTimeout)
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("redirects are not allowed on OIDC userinfo endpoint")
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client.Transport = &boundedResponseTransport{
		base:     base,
		maxBytes: gatewayOIDCUserInfoMaxBytes,
	}
	return context.WithValue(ctx, oauth2.HTTPClient, client)
}

func (h *Handlers) getOrLoadExternalOIDCProvider(ctx context.Context, issuerURL string, policy security.EgressPolicy) (*oidc.Provider, error) {
	normalizedIssuer := strings.TrimSpace(issuerURL)
	cache := h.oidcProviderCache
	if cache == nil {
		provider, err := oidc.NewProvider(gatewayOIDCDiscoveryContext(ctx, policy), normalizedIssuer)
		if err == nil && provider != nil {
			if validateErr := validateExternalOIDCDiscoveryEndpoints(provider, normalizedIssuer); validateErr != nil {
				return nil, validateErr
			}
		}
		return provider, err
	}
	cacheKey := normalizedIssuer + "\x00" + gatewayOIDCPolicyFingerprint(policy)
	now := time.Now().UTC()

	cache.mu.Lock()
	if cached, ok := cache.entries[cacheKey]; ok && cached.provider != nil && now.Before(cached.expiresAt) {
		cache.mu.Unlock()
		return cached.provider, nil
	}
	if call, ok := cache.inflight[cacheKey]; ok {
		cache.mu.Unlock()
		select {
		case <-call.done:
			return call.provider, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	call := &oidcProviderInflight{done: make(chan struct{})}
	cache.inflight[cacheKey] = call
	cache.mu.Unlock()

	go func() {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayOIDCHTTPTimeout)
		defer cancel()
		provider, err := oidc.NewProvider(gatewayOIDCDiscoveryContext(fetchCtx, policy), normalizedIssuer)
		if err == nil && provider != nil {
			err = validateExternalOIDCDiscoveryEndpoints(provider, normalizedIssuer)
		}

		cache.mu.Lock()
		call.provider = provider
		call.err = err
		delete(cache.inflight, cacheKey)
		if err == nil && provider != nil {
			fetchedAt := time.Now().UTC()
			if len(cache.entries) >= gatewayOIDCProviderCacheMaxLen {
				evictOIDCProviderCacheLocked(cache.entries, fetchedAt)
			}
			cache.entries[cacheKey] = cachedOIDCProvider{
				provider:  provider,
				expiresAt: fetchedAt.Add(gatewayOIDCProviderCacheTTL),
			}
		}
		close(call.done)
		cache.mu.Unlock()
	}()

	select {
	case <-call.done:
		return call.provider, call.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func evictOIDCProviderCacheLocked(entries map[string]cachedOIDCProvider, now time.Time) {
	oldestKey := ""
	var oldestExpiry time.Time
	for k, v := range entries {
		if !now.Before(v.expiresAt) {
			delete(entries, k)
			continue
		}
		if oldestKey == "" || v.expiresAt.Before(oldestExpiry) {
			oldestKey = k
			oldestExpiry = v.expiresAt
		}
	}
	if len(entries) >= gatewayOIDCProviderCacheMaxLen && oldestKey != "" {
		delete(entries, oldestKey)
	}
}

func validateExternalOIDCEndpointURL(rawURL, issuerURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(issuerURL)), "https://") && scheme != "https" {
		return false
	}
	return true
}

func validateExternalOIDCDiscoveryEndpoints(provider *oidc.Provider, issuerURL string) error {
	endpoint := provider.Endpoint()
	if !validateExternalOIDCEndpointURL(endpoint.AuthURL, issuerURL) {
		return errors.New("external OIDC authorization_endpoint is invalid or downgraded")
	}
	if !validateExternalOIDCEndpointURL(endpoint.TokenURL, issuerURL) {
		return errors.New("external OIDC token_endpoint is invalid or downgraded")
	}
	var discoveryClaims struct {
		JWKSURL string `json:"jwks_uri"`
	}
	if err := provider.Claims(&discoveryClaims); err != nil || !validateExternalOIDCEndpointURL(discoveryClaims.JWKSURL, issuerURL) {
		return errors.New("external OIDC jwks_uri is invalid or downgraded")
	}
	return nil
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
		h.handleGatewayExternalOIDCLogout(ctx, route, authConfig, rawForwardedHost, forwardedHost, parsedURI, endpointPolicy, isHTTPS)
		return
	case gatewayOIDCCallbackPath:
		h.handleGatewayExternalOIDCCallback(ctx, route, authConfig, rawForwardedHost, forwardedHost, parsedURI, endpointPolicy, isHTTPS)
		return
	}

	// 2. 免鉴权路径：放行 200 且不写任何 X-Luna-User-*（由 Traefik 清空客户端伪造头，剥离网关 Cookie）。
	if !isLunaAuthPath(reqPath) && matchesGatewayBypassPath(rawForwardedURI, reqPath, authConfig.BypassPaths) {
		preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
		preserveUpstreamCookiesWithoutGatewayCookies(ctx)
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

	// 4. 网关签名会话 Cookie 校验（HTTPS 强制 __Host- 前缀并拒绝同名重复 Cookie 防 Cookie Tossing；
	//    先零 DB 校验 HMAC 签名防止共享 IP 失败桶 DoS 牵连合法已登录用户，再核验服务端会话撤销状态）。
	cookieToken, hasCookie, dupCookie := singleGatewayCookie(ctx, gatewaySessionCookieName(isHTTPS))
	if dupCookie {
		clearGatewaySSOCookie(ctx, isHTTPS)
		if !authConfig.AllowAnonymous {
			h.recordForwardAuthFailure(ctx, route.ID)
			writeForwardAuthUnauthorized(ctx, authConfig.AllowBearerBypass)
			return
		}
	}
	if hasCookie {
		claims, hmacOK := h.verifyExternalOIDCSessionCookie(cookieToken, route.ID, forwardedHost, authConfig.ExternalOIDC)
		if hmacOK {
			tokenHash := transportapi.HashToken(cookieToken)
			if h.isForwardAuthTokenRateLimited(ctx, route.ID, tokenHash) {
				clearGatewaySSOCookie(ctx, isHTTPS)
				if !authConfig.AllowAnonymous {
					writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
					return
				}
			} else if h.isExternalOIDCSessionActive(ctx, route.ID, forwardedHost, cookieToken, claims.SessionID) {
				if authConfig.PassUserHeaders {
					writeExternalOIDCUserHeaders(ctx, claims)
				}
				preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
				preserveUpstreamCookiesWithoutGatewayCookies(ctx)
				ctx.Status(http.StatusOK)
				return
			} else {
				// 会话已登出或因路由变更被撤销，清理 Cookie 并计入 per-token 失败桶，防止重放已撤销 HMAC Cookie 洪泛数据库。
				clearGatewaySSOCookie(ctx, isHTTPS)
				if !h.recordForwardAuthTokenFailure(ctx, route.ID, tokenHash) && !authConfig.AllowAnonymous {
					writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
					return
				}
			}
		} else {
			if !authConfig.AllowAnonymous && h.isForwardAuthRateLimited(ctx, route.ID) {
				writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
				return
			}
			// 失效/伪造 Cookie（或从 platform_sso 切换残留的 lgws_* Cookie）立即清理。
			clearGatewaySSOCookie(ctx, isHTTPS)
			if !authConfig.AllowAnonymous && !h.recordForwardAuthFailure(ctx, route.ID) {
				writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
				return
			}
		}
	}

	// 5. 软鉴权（allowAnonymous=true）：未登录或 Cookie 失效时直接放行 200，不写 X-Luna-User-*，剥离网关 Cookie。
	if authConfig.AllowAnonymous {
		preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
		preserveUpstreamCookiesWithoutGatewayCookies(ctx)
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
	// 服务端立即撤销请求中所有通过 HMAC 校验的会话记录，即使 HTTP 环境下存在子域伪造同名 Cookie 也确保撤销真实会话；
	// 同时按 tokenHash 去重并接入 per-token 失败桶，防止攻击者反复重放已撤销的 lgwo_* Cookie 放大数据库写负载。
	if ctx.Request != nil {
		cookieName := gatewaySessionCookieName(isHTTPS)
		now := time.Now().UTC().Truncate(time.Microsecond)
		seenTokens := make(map[string]struct{}, 4)
		for _, c := range ctx.Request.Cookies() {
			if c.Name != cookieName {
				continue
			}
			cookieToken := strings.TrimSpace(c.Value)
			if cookieToken == "" {
				continue
			}
			claims, ok := h.verifyExternalOIDCSessionCookie(cookieToken, route.ID, forwardedHost, authConfig.ExternalOIDC)
			if !ok || claims.SessionID == "" {
				continue
			}
			tokenHash := transportapi.HashToken(cookieToken)
			if _, dup := seenTokens[tokenHash]; dup {
				continue
			}
			if len(seenTokens) >= 4 {
				break
			}
			seenTokens[tokenHash] = struct{}{}
			if h.isForwardAuthTokenRateLimited(ctx, route.ID, tokenHash) {
				continue
			}
			res := h.host.DBFor(ctx).Model(&model.GatewayAuthSession{}).
				Where("id = ? AND token_hash = ? AND route_id = ? AND host = ? AND revoked_at IS NULL",
					claims.SessionID, tokenHash, route.ID, forwardedHost).
				Update("revoked_at", &now)
			if res.Error == nil && res.RowsAffected == 0 {
				h.recordForwardAuthTokenFailure(ctx, route.ID, tokenHash)
			}
		}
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

	policy := h.gatewayOIDCEgressPolicy(ctx.Request.Context())
	provider, err := h.getOrLoadExternalOIDCProvider(ctx.Request.Context(), oidcCfg.IssuerURL, policy)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadGateway, "gateway_route.auth_oidc_discovery_failed", "external OIDC discovery failed")
		return
	}
	if !validateExternalOIDCEndpointURL(provider.Endpoint().AuthURL, oidcCfg.IssuerURL) {
		writeErrorCode(ctx, http.StatusBadGateway, "gateway_route.auth_oidc_discovery_failed", "external OIDC authorization endpoint is invalid")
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

	setGatewayOIDCTxCookie(ctx, txToken, isHTTPS)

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
	txCookie, hasTxCookie, dupTxCookie := singleGatewayCookie(ctx, gatewayOIDCTxCookieNameForScheme(isHTTPS))
	if dupTxCookie || code == "" || queryState == "" || !hasTxCookie {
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

	policy := h.gatewayOIDCEgressPolicy(ctx.Request.Context())
	provider, err := h.getOrLoadExternalOIDCProvider(ctx.Request.Context(), oidcCfg.IssuerURL, policy)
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

	tokenExchangeCtx := gatewayOIDCTokenExchangeContext(ctx.Request.Context(), policy)
	token, err := oauthCfg.Exchange(tokenExchangeCtx, code, oauth2.VerifierOption(txPayload.CodeVerifier))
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
	verifyCtx := gatewayOIDCDiscoveryContext(ctx.Request.Context(), policy)
	idToken, err := verifier.Verify(verifyCtx, rawIDToken)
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
		EmailVerified     *bool  `json:"email_verified"`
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

	if len(oidcCfg.AllowedGroups) > 0 {
		groupClaim := effectiveExternalOIDCGroupClaim(oidcCfg.GroupClaim)
		var idTokenClaimsMap map[string]any
		_ = idToken.Claims(&idTokenClaimsMap)
		allowed := matchesAllowedOIDCGroups(extractOIDCClaimGroups(idTokenClaimsMap, groupClaim), oidcCfg.AllowedGroups)
		if !allowed {
			userInfoCtx := gatewayOIDCUserInfoContext(ctx.Request.Context(), policy)
			if userInfoClaims, ok := fetchExternalOIDCUserInfoClaims(userInfoCtx, provider, oidcCfg.IssuerURL, token, strings.TrimSpace(rawClaims.Sub)); ok {
				allowed = matchesAllowedOIDCGroups(extractOIDCClaimGroups(userInfoClaims, groupClaim), oidcCfg.AllowedGroups)
			}
		}
		if !allowed {
			clearGatewaySSOCookie(ctx, isHTTPS)
			writeErrorCode(ctx, http.StatusForbidden, "gateway_route.auth_oidc_group_forbidden", "user is not in the allowed OIDC groups for this gateway route")
			return
		}
	}

	displayName := strings.TrimSpace(rawClaims.Name)
	if displayName == "" {
		displayName = strings.TrimSpace(rawClaims.PreferredUsername)
	}
	// Fail-closed：仅在外部 IdP 明确声明 email_verified=true 时透传 X-Luna-User-Email，防止未验证邮箱接管上游账号。
	verifiedEmail := ""
	if rawClaims.EmailVerified != nil && *rawClaims.EmailVerified {
		verifiedEmail = strings.TrimSpace(rawClaims.Email)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	expiresAt := now.Add(gatewayAuthSessionMaxTTL)
	if !idToken.Expiry.IsZero() && idToken.Expiry.UTC().Before(expiresAt) {
		expiresAt = idToken.Expiry.UTC().Truncate(time.Microsecond)
	}
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge <= 0 {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	issuerHash := externalOIDCIssuerHash(oidcCfg)
	sessionID := id.New("gwas")
	sessionClaims := externalOIDCSessionClaims{
		Mode:       model.GatewayRouteAuthModeExternalOIDC,
		RouteID:    route.ID,
		Host:       forwardedHost,
		IssuerHash: issuerHash,
		SessionID:  sessionID,
		Sub:        strings.TrimSpace(rawClaims.Sub),
		Name:       displayName,
		Email:      verifiedEmail,
		IssuedAt:   now.Unix(),
		ExpiresAt:  expiresAt.Unix(),
	}
	signedCookie, err := h.signExternalOIDCSessionCookie(sessionClaims)
	if err != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.auth_oidc_unavailable", "failed to issue external OIDC session cookie")
		return
	}

	// 持久化轻量服务端会话索引（不含任何外部 OIDC token），支持登出、停用、切模式与密钥轮换时立即撤销。
	gwSession := model.GatewayAuthSession{
		ID:            sessionID,
		TokenHash:     transportapi.HashToken(signedCookie),
		RouteID:       route.ID,
		ProjectID:     route.ProjectID,
		UserID:        "oidc:" + issuerHash + ":" + sessionClaims.Sub,
		UserSessionID: "",
		Host:          forwardedHost,
		ExpiresAt:     expiresAt,
		CreatedAt:     now,
	}
	if err := h.host.DBFor(ctx).Create(&gwSession).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}

	// 外部 OIDC 的 access_token / refresh_token / id_token 校验完成后即丢弃，绝不落库、不进日志、不透传给业务容器。
	// ForwardAuth 响应必须返回带业务域名的绝对 Location；若返回相对路径，Traefik 会按 ForwardAuth 地址改写到平台域名。
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySessionCookieName(isHTTPS), signedCookie, maxAge, "/", "", isHTTPS, true)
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
		strings.TrimSpace(claims.SessionID) == "" ||
		strings.TrimSpace(claims.Sub) == "" ||
		time.Now().UTC().Unix() >= claims.ExpiresAt {
		return externalOIDCSessionClaims{}, false
	}
	return claims, true
}

func (h *Handlers) isExternalOIDCSessionActive(
	ctx *gin.Context,
	routeID string,
	forwardedHost string,
	cookieValue string,
	sessionID string,
) bool {
	if strings.TrimSpace(sessionID) == "" {
		return false
	}
	now := time.Now().UTC()
	var gwSession model.GatewayAuthSession
	err := h.host.DBFor(ctx).
		Select("id").
		First(
			&gwSession,
			"id = ? AND token_hash = ? AND route_id = ? AND host = ? AND revoked_at IS NULL AND expires_at > ?",
			sessionID,
			transportapi.HashToken(cookieValue),
			routeID,
			forwardedHost,
			now,
		).Error
	return err == nil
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

func gatewayOIDCTxCookieNameForScheme(isHTTPS bool) string {
	if isHTTPS {
		return gatewayHostOIDCTxCookieName
	}
	return gatewayOIDCTxCookieName
}

func gatewayOIDCTxCookiePath(isHTTPS bool) string {
	if isHTTPS {
		return "/"
	}
	return gatewayOIDCCallbackPath
}

func setGatewayOIDCTxCookie(ctx *gin.Context, txToken string, isHTTPS bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewayOIDCTxCookieNameForScheme(isHTTPS), txToken, int(gatewayOIDCTxTTL/time.Second), gatewayOIDCTxCookiePath(isHTTPS), "", isHTTPS, true)
}

func clearGatewayOIDCTxCookie(ctx *gin.Context, secure bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewayOIDCTxCookieNameForScheme(secure), "", -1, gatewayOIDCTxCookiePath(secure), "", secure, true)
	if secure {
		ctx.SetCookie(gatewayOIDCTxCookieName, "", -1, gatewayOIDCCallbackPath, "", true, true)
	}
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

func effectiveExternalOIDCGroupClaim(claim string) string {
	trimmed := strings.TrimSpace(claim)
	if trimmed == "" {
		return defaultGatewayOIDCGroupClaim
	}
	return trimmed
}

func fetchExternalOIDCUserInfoClaims(
	ctx context.Context,
	provider *oidc.Provider,
	issuerURL string,
	token *oauth2.Token,
	expectedSub string,
) (map[string]any, bool) {
	if provider == nil || token == nil || strings.TrimSpace(token.AccessToken) == "" {
		return nil, false
	}
	var discoveryClaims struct {
		UserInfoURL string `json:"userinfo_endpoint"`
	}
	if err := provider.Claims(&discoveryClaims); err != nil || !validateExternalOIDCEndpointURL(discoveryClaims.UserInfoURL, issuerURL) {
		return nil, false
	}
	userInfo, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil || userInfo == nil {
		return nil, false
	}
	// OIDC Core 1.0 §5.3.2 & §5.3.4：UserInfo 响应必须包含 sub 且与 ID Token 的 sub 精确一致，否则 fail-closed 拒绝使用。
	if strings.TrimSpace(expectedSub) == "" || strings.TrimSpace(userInfo.Subject) != strings.TrimSpace(expectedSub) {
		return nil, false
	}
	var claims map[string]any
	if err := userInfo.Claims(&claims); err != nil || len(claims) == 0 {
		return nil, false
	}
	return claims, true
}

func lookupOIDCClaimValue(claims map[string]any, claimPath string) (any, bool) {
	if len(claims) == 0 {
		return nil, false
	}
	path := strings.TrimSpace(claimPath)
	if path == "" {
		return nil, false
	}
	if val, ok := claims[path]; ok {
		return val, true
	}
	if !strings.Contains(path, ".") {
		return nil, false
	}
	var current any = claims
	for _, segment := range strings.Split(path, ".") {
		if segment == "" {
			return nil, false
		}
		m, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[segment]
		if !exists {
			return nil, false
		}
		current = next
	}
	return current, true
}

func extractOIDCClaimGroups(claims map[string]any, claimPath string) []string {
	val, ok := lookupOIDCClaimValue(claims, claimPath)
	if !ok || val == nil {
		return nil
	}
	switch typed := val.(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil
		}
		return []string{trimmed}
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			str, ok := item.(string)
			if !ok {
				continue
			}
			if trimmed := strings.TrimSpace(str); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	default:
		return nil
	}
}

func matchesAllowedOIDCGroups(userGroups, allowedGroups []string) bool {
	if len(allowedGroups) == 0 {
		return true
	}
	if len(userGroups) == 0 {
		return false
	}
	allowedSet := make(map[string]struct{}, len(allowedGroups))
	for _, g := range allowedGroups {
		if trimmed := strings.TrimSpace(g); trimmed != "" {
			allowedSet[trimmed] = struct{}{}
		}
	}
	if len(allowedSet) == 0 {
		return true
	}
	for _, g := range userGroups {
		if _, ok := allowedSet[strings.TrimSpace(g)]; ok {
			return true
		}
	}
	return false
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
