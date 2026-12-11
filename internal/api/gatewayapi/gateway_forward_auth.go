package gatewayapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	gatewaySSOCookieName            = "__luna_gw_auth"
	gatewayHostSSOCookieName        = "__Host-luna_gw_auth"
	gatewaySSOStateCookieName       = "__luna_gw_state"
	gatewayHostSSOStateCookie       = "__Host-luna_gw_state"
	gatewayAuthCallbackPath         = "/.luna-auth/callback"
	gatewayAuthLogoutPath           = "/.luna-auth/logout"
	gatewayAuthCodePrefix           = "lgwc_"
	gatewayAuthStatePrefix          = "lgwst_"
	gatewayAuthSessionPrefix        = "lgws_"
	gatewaySSOSessionKeyDomain      = "gateway:platform_sso:session:v1"
	gatewaySSOLogoutReturnKeyDomain = "gateway:platform_sso:logout_return:v1"
	gatewayBearerTokenKeyDomain     = "gateway:bearer:token:v1"
	gatewayAuthCodeTTL              = 30 * time.Second
	gatewayAuthStateTTL             = 5 * time.Minute
	gatewayAuthSessionMaxTTL        = 12 * time.Hour
	gatewaySSOLogoutReturnTTL       = 30 * time.Minute
	gatewayAuthLastUsedInterval     = 5 * time.Minute

	gatewayForwardAuthFailureLimit  = 60
	gatewayForwardAuthFailureWindow = time.Minute
	gatewaySSOAuthorizeRateLimit    = 30
	gatewaySSOAuthorizeRateWindow   = time.Minute
)

type GatewayRouteSSOAuthorizeInput struct {
	RouteID  string `json:"routeId" binding:"required"`
	Redirect string `json:"redirect" binding:"required"`
	State    string `json:"state" binding:"required"`
}

type GatewayRouteSSOAuthorizeResponse struct {
	CallbackURL      string `json:"callbackUrl"`
	RouteHost        string `json:"routeHost"`
	ExpiresInSeconds int    `json:"expiresInSeconds"`
}

type GatewayRouteSSOLogoutTargetResponse struct {
	RedirectURL string `json:"redirectUrl,omitempty"`
	TargetHost  string `json:"targetHost,omitempty"`
	Valid       bool   `json:"valid"`
}

type gatewayRouteEndpointPolicy struct {
	allowedPorts map[string]bool
	defaultPort  string
	requireHTTPS bool
}

// ForwardAuthGatewayRoute 处理 Traefik ForwardAuth 回调请求。
// 根据路由鉴权模式执行 Bearer Token、平台 PAT 或跨主域平台 SSO 校验。
func (h *Handlers) ForwardAuthGatewayRoute(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	ctx.Header("Pragma", "no-cache")
	ctx.Header("Vary", "Authorization, Cookie, Accept, X-Forwarded-Host, X-Forwarded-Uri")

	routeID := strings.TrimSpace(ctx.Query("routeId"))
	if routeID == "" {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	var route model.GatewayRoute
	if err := h.host.DBFor(ctx).First(&route, "id = ?", routeID).Error; err != nil {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}
	if !route.Enabled || !gatewayRouteDeleteStatusMutable(route.DeleteStatus) {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	authMode := kubeprovider.NormalizeGatewayAuthMode(route.AuthMode)
	if authMode != model.GatewayRouteAuthModeBearer &&
		authMode != model.GatewayRouteAuthModePlatformSSO &&
		authMode != model.GatewayRouteAuthModeExternalOIDC {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	rawForwardedHost := strings.TrimSpace(ctx.GetHeader("X-Forwarded-Host"))
	forwardedHost := normalizeHostWithoutPort(rawForwardedHost)
	if forwardedHost == "" || !gatewayRouteMatchesHost(route, forwardedHost) {
		// 统一返回 401，避免通过 401 vs 403 差异枚举有效 routeId 或路由配置。
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	rawForwardedURI := strings.TrimSpace(ctx.GetHeader("X-Forwarded-Uri"))
	if rawForwardedURI == "" {
		rawForwardedURI = "/"
	}
	if !strings.HasPrefix(rawForwardedURI, "/") || strings.ContainsAny(rawForwardedURI, "\r\n\x00") {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.forward_auth_uri_invalid", "forwarded uri is invalid")
		return
	}
	parsedURI, err := url.ParseRequestURI(rawForwardedURI)
	if err != nil || parsedURI.Scheme != "" || parsedURI.Host != "" {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.forward_auth_uri_invalid", "forwarded uri is invalid")
		return
	}
	reqPath := parsedURI.Path
	if reqPath == "" {
		reqPath = "/"
	}

	endpointPolicy, policyErr := h.gatewayRouteEndpointPolicy(ctx.Request.Context(), route)
	if policyErr != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.runtime_cluster_unavailable", "runtime cluster policy is unavailable for gateway route")
		return
	}
	isHTTPS := forwardedProtoIsHTTPS(ctx, endpointPolicy)
	authConfig := model.DecodeGatewayRouteAuthConfig(route.AuthConfigJSON)

	// 0. 外部 OIDC 模式走独立协议分支（内置 login/logout/callback -> bypassPaths -> 可选 lgwt_* Bearer -> Cookie -> allowAnonymous）。
	if authMode == model.GatewayRouteAuthModeExternalOIDC {
		h.handleGatewayForwardAuthExternalOIDC(ctx, route, authConfig, rawForwardedHost, forwardedHost, rawForwardedURI, parsedURI, reqPath, endpointPolicy, isHTTPS)
		return
	}

	// 1. 免鉴权路径（不透传任何 X-Luna-User-* 头，由 Traefik authResponseHeaders 自动剥离客户端伪造头；
	//    非网关 lgwt_* 的业务自身 Authorization 与非网关 Cookie 原样保留）。
	if !isLunaAuthPath(reqPath) && matchesGatewayBypassPath(rawForwardedURI, reqPath, authConfig.BypassPaths) {
		preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
		preserveUpstreamCookiesWithoutGatewayCookies(ctx)
		ctx.Status(http.StatusOK)
		return
	}

	// 2. 平台 SSO 内置路径：回调换取域隔离 Cookie 与主动退出网关登录。
	if authMode == model.GatewayRouteAuthModePlatformSSO {
		switch reqPath {
		case gatewayAuthCallbackPath:
			h.handleGatewayForwardAuthCallback(ctx, route, authConfig, forwardedHost, isHTTPS, parsedURI)
			return
		case gatewayAuthLogoutPath:
			h.handleGatewayPlatformSSOLogout(ctx, route, rawForwardedHost, forwardedHost, parsedURI, endpointPolicy, isHTTPS)
			return
		}
	}

	// 3. Bearer Token / 平台 PAT 校验（bearer 模式，或 platform_sso 开启 allowBearerBypass）。
	//    在 platform_sso 模式下仅拦截网关/平台令牌前缀，避免误吞业务自身的 Authorization: Bearer <jwt>。
	allowBearer := authMode == model.GatewayRouteAuthModeBearer ||
		(authMode == model.GatewayRouteAuthModePlatformSSO && authConfig.AllowBearerBypass)
	if allowBearer {
		if plainToken, hasBearer := extractBearerToken(ctx.GetHeader("Authorization")); hasBearer {
			if authMode == model.GatewayRouteAuthModeBearer || isGatewayOrPlatformBearerToken(plainToken, authConfig.AllowPlatformPAT) {
				h.handleGatewayForwardAuthBearer(ctx, route, authMode, authConfig, plainToken)
				return
			}
		}
		if authMode == model.GatewayRouteAuthModeBearer {
			writeForwardAuthUnauthorized(ctx, true)
			return
		}
	}

	// 4. 平台 SSO 域隔离 Cookie 会话校验（HTTPS 强制 __Host- 前缀并拒绝同名重复 Cookie 防 Cookie Tossing）。
	cookieToken, hasCookie, dupCookie := singleGatewayCookie(ctx, gatewaySessionCookieName(isHTTPS))
	if dupCookie {
		clearGatewaySSOCookie(ctx, isHTTPS)
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}
	if hasCookie {
		tokenHash := transportapi.HashToken(cookieToken)
		hmacTrusted := h.verifySignedGatewaySSOSessionToken(cookieToken, route.ID, forwardedHost)
		if hmacTrusted {
			if h.isForwardAuthTokenRateLimited(ctx, route.ID, tokenHash) {
				writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
				return
			}
		} else if h.isForwardAuthRateLimited(ctx, route.ID) {
			writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
			return
		}
		user, sessionState := h.verifyGatewaySSOCookie(ctx, route, authConfig, forwardedHost, cookieToken)
		switch sessionState {
		case gatewaySSOSessionValid:
			if authConfig.PassUserHeaders {
				writeLunaUserHeaders(ctx, user)
			}
			preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
			preserveUpstreamCookiesWithoutGatewayCookies(ctx)
			ctx.Status(http.StatusOK)
			return
		case gatewaySSOSessionForbidden:
			writeErrorCode(ctx, http.StatusForbidden, "gateway_route.sso_forbidden", "user is not permitted to access this gateway route")
			return
		case gatewaySSOSessionInvalid:
			clearGatewaySSOCookie(ctx, isHTTPS)
			var allowed bool
			if hmacTrusted {
				allowed = h.recordForwardAuthTokenFailure(ctx, route.ID, tokenHash)
			} else {
				allowed = h.recordForwardAuthFailure(ctx, route.ID)
			}
			if !allowed {
				writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
				return
			}
		}
	}

	// 5. 未认证处理：非 HTML / 非 GET-HEAD 请求返回 401，浏览器页面导航 302 跳转平台授权页。
	forwardedMethod := strings.ToUpper(strings.TrimSpace(ctx.GetHeader("X-Forwarded-Method")))
	if !isBrowserHTMLNavigation(forwardedMethod, ctx.GetHeader("Accept")) {
		writeForwardAuthUnauthorized(ctx, allowBearer)
		return
	}

	publicBaseURL := strings.TrimRight(strings.TrimSpace(h.host.PublicBaseURL()), "/")
	if publicBaseURL == "" {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.sso_public_base_url_missing", "PUBLIC_BASE_URL is not configured")
		return
	}

	targetURI := rawForwardedURI
	if isLunaAuthPath(reqPath) {
		targetURI = "/"
	}
	scheme := "http"
	if isHTTPS {
		scheme = "https"
	}
	safeHostHeader := buildSafeForwardedHostHeader(rawForwardedHost, forwardedHost, endpointPolicy)
	originalURL := scheme + "://" + safeHostHeader + targetURI

	// 绑定浏览器侧一次性 state Cookie（HTTPS 使用 __Host- 前缀 + Path=/ 防多租户子域 Cookie Tossing / Login CSRF）。
	plainState := gatewayAuthStatePrefix + transportapi.RandomHex(16)
	setGatewaySSOStateCookie(ctx, plainState, isHTTPS)

	authorizeURL := publicBaseURL + "/gateway-auth/authorize?routeId=" + url.QueryEscape(route.ID) +
		"&redirect=" + url.QueryEscape(originalURL) +
		"&state=" + url.QueryEscape(plainState)
	ctx.Redirect(http.StatusFound, authorizeURL)
}

// AuthorizeGatewayRouteSSO 为已登录平台会话签发一次性 30 秒回调授权码（POST + CSRF 同源保护）。
func (h *Handlers) AuthorizeGatewayRouteSSO(ctx *gin.Context) {
	markLiveObservationResponse(ctx)

	userSession, ok := h.host.CurrentSessionFromCookie(ctx)
	if !ok || strings.TrimSpace(userSession.ID) == "" || strings.TrimSpace(userSession.UserID) == "" {
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.session.missing", "platform session is required")
		return
	}
	var user model.User
	if err := h.host.DBFor(ctx).First(&user, "id = ? AND disabled = ?", userSession.UserID, false).Error; err != nil {
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.account.disabled", "account is disabled or unavailable")
		return
	}

	var input GatewayRouteSSOAuthorizeInput
	if !bindJSON(ctx, &input) {
		return
	}
	routeID := strings.TrimSpace(input.RouteID)
	plainState := strings.TrimSpace(input.State)
	if !strings.HasPrefix(plainState, gatewayAuthStatePrefix) || len(plainState) < 16 || len(plainState) > 128 {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.sso_redirect_invalid", "sso state parameter is invalid")
		return
	}

	rateKey := "gw_sso_auth:" + transportapi.HashToken(user.ID+":"+routeID)
	if !h.allowForwardAuthAttempt(ctx, rateKey, gatewaySSOAuthorizeRateLimit, gatewaySSOAuthorizeRateWindow) {
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authorization requests")
		return
	}

	var route model.GatewayRoute
	if err := h.host.DBFor(ctx).First(&route, "id = ?", routeID).Error; err != nil {
		writeErrorCode(ctx, http.StatusNotFound, "gateway_route.sso_unavailable", "gateway route is not available for SSO")
		return
	}
	if !route.Enabled || !gatewayRouteDeleteStatusMutable(route.DeleteStatus) ||
		kubeprovider.NormalizeGatewayAuthMode(route.AuthMode) != model.GatewayRouteAuthModePlatformSSO {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.sso_unavailable", "gateway route does not have platform SSO enabled")
		return
	}

	endpointPolicy, policyErr := h.gatewayRouteEndpointPolicy(ctx.Request.Context(), route)
	if policyErr != nil {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.runtime_cluster_unavailable", "runtime cluster policy is unavailable for gateway route")
		return
	}
	parsedRedirect, normalizedHost, err := validateGatewaySSORedirectURL(input.Redirect, route, endpointPolicy)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.sso_redirect_invalid", err.Error())
		return
	}

	authConfig := model.DecodeGatewayRouteAuthConfig(route.AuthConfigJSON)
	allowed, err := h.userSatisfiesGatewaySSOScope(ctx.Request.Context(), user, route.ProjectID, authConfig.SSOScope)
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if !allowed {
		h.host.AuditWithContext(user.ID, "gateway_route.sso.authorize", route.ID, false, "scope_denied", ctx.Request.Context())
		writeErrorCode(ctx, http.StatusForbidden, "gateway_route.sso_forbidden", "you do not have permission to access this gateway route")
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	plainCode := gatewayAuthCodePrefix + transportapi.RandomHex(24)
	codeRecord := model.GatewayAuthCode{
		CodeHash:      transportapi.HashToken(plainCode),
		RouteID:       route.ID,
		ProjectID:     route.ProjectID,
		UserID:        user.ID,
		UserSessionID: userSession.ID,
		Host:          normalizedHost,
		RedirectURI:   parsedRedirect.String(),
		StateHash:     transportapi.HashToken(plainState),
		ExpiresAt:     now.Add(gatewayAuthCodeTTL),
		CreatedAt:     now,
	}
	if err := h.host.DBFor(ctx).Create(&codeRecord).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}

	callbackURL := parsedRedirect.Scheme + "://" + parsedRedirect.Host + gatewayAuthCallbackPath + "?code=" + url.QueryEscape(plainCode)
	h.host.AuditWithContext(user.ID, "gateway_route.sso.authorize", route.ID, true, "host="+normalizedHost, ctx.Request.Context())
	ctx.JSON(http.StatusOK, GatewayRouteSSOAuthorizeResponse{
		CallbackURL:      callbackURL,
		RouteHost:        route.Host,
		ExpiresInSeconds: int(gatewayAuthCodeTTL / time.Second),
	})
}

func (h *Handlers) handleGatewayForwardAuthCallback(
	ctx *gin.Context,
	route model.GatewayRoute,
	authConfig model.GatewayRouteAuthConfig,
	forwardedHost string,
	isHTTPS bool,
	parsedURI *url.URL,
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
	clearGatewaySSOStateCookie(ctx, isHTTPS)

	plainCode := strings.TrimSpace(parsedURI.Query().Get("code"))
	stateCookie, hasState, dupState := singleGatewayCookie(ctx, gatewayStateCookieName(isHTTPS))
	if dupState || plainCode == "" || !strings.HasPrefix(plainCode, gatewayAuthCodePrefix) ||
		!hasState || !strings.HasPrefix(stateCookie, gatewayAuthStatePrefix) {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	codeHash := transportapi.HashToken(plainCode)
	stateHash := transportapi.HashToken(stateCookie)

	var consumed model.GatewayAuthCode
	err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		var record model.GatewayAuthCode
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(
				&record,
				"code_hash = ? AND route_id = ? AND host = ? AND state_hash = ? AND consumed_at IS NULL AND expires_at > ?",
				codeHash, route.ID, forwardedHost, stateHash, now,
			).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.GatewayAuthCode{}).
			Where("code_hash = ? AND consumed_at IS NULL", record.CodeHash).
			Update("consumed_at", &now).Error; err != nil {
			return err
		}
		consumed = record
		return nil
	})
	if err != nil {
		h.recordForwardAuthFailure(ctx, route.ID)
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	var userSession model.UserSession
	if err := h.host.DBFor(ctx).First(&userSession, "id = ? AND user_id = ? AND expires_at > ?", consumed.UserSessionID, consumed.UserID, now).Error; err != nil {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}
	var user model.User
	if err := h.host.DBFor(ctx).First(&user, "id = ? AND disabled = ?", consumed.UserID, false).Error; err != nil {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}
	allowed, err := h.userSatisfiesGatewaySSOScope(ctx.Request.Context(), user, route.ProjectID, authConfig.SSOScope)
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if !allowed {
		writeErrorCode(ctx, http.StatusForbidden, "gateway_route.sso_forbidden", "user is not permitted to access this gateway route")
		return
	}

	expiresAt := now.Add(gatewayAuthSessionMaxTTL)
	if userSession.ExpiresAt.Before(expiresAt) {
		expiresAt = userSession.ExpiresAt.UTC().Truncate(time.Microsecond)
	}
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge <= 0 {
		writeForwardAuthUnauthorized(ctx, false)
		return
	}

	plainSessionToken := h.mintGatewaySSOSessionToken(route.ID, forwardedHost)
	gwSession := model.GatewayAuthSession{
		ID:            id.New("gwas"),
		TokenHash:     transportapi.HashToken(plainSessionToken),
		RouteID:       route.ID,
		ProjectID:     route.ProjectID,
		UserID:        user.ID,
		UserSessionID: userSession.ID,
		Host:          forwardedHost,
		ExpiresAt:     expiresAt,
		CreatedAt:     now,
	}
	if err := h.host.DBFor(ctx).Create(&gwSession).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}

	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySessionCookieName(isHTTPS), plainSessionToken, maxAge, "/", "", isHTTPS, true)
	ctx.Redirect(http.StatusFound, consumed.RedirectURI)
}

// handleGatewayPlatformSSOLogout 主动撤销当前路由的平台 SSO 网关会话并清理域隔离 Cookie，
// 随后跳转至平台主域已退出页，避免直接回跳受保护路由触发自动静默重登循环。
func (h *Handlers) handleGatewayPlatformSSOLogout(
	ctx *gin.Context,
	route model.GatewayRoute,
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
	if ctx.Request != nil {
		cookieName := gatewaySessionCookieName(isHTTPS)
		now := time.Now().UTC().Truncate(time.Microsecond)
		seenTokens := make(map[string]struct{}, 8)
		trustedCount := 0
		untrustedCount := 0
		for _, c := range ctx.Request.Cookies() {
			if c.Name != cookieName {
				continue
			}
			cookieToken := strings.TrimSpace(c.Value)
			if cookieToken == "" || !strings.HasPrefix(cookieToken, gatewayAuthSessionPrefix) {
				continue
			}
			tokenHash := transportapi.HashToken(cookieToken)
			if _, dup := seenTokens[tokenHash]; dup {
				continue
			}
			hmacTrusted := h.verifySignedGatewaySSOSessionToken(cookieToken, route.ID, forwardedHost)
			if hmacTrusted {
				if trustedCount >= 4 {
					continue
				}
				trustedCount++
				seenTokens[tokenHash] = struct{}{}
				if h.isForwardAuthTokenRateLimited(ctx, route.ID, tokenHash) {
					continue
				}
			} else {
				if untrustedCount >= 4 {
					continue
				}
				untrustedCount++
				seenTokens[tokenHash] = struct{}{}
				if h.isForwardAuthRateLimited(ctx, route.ID) {
					continue
				}
			}
			res := h.host.DBFor(ctx).Model(&model.GatewayAuthSession{}).
				Where("token_hash = ? AND route_id = ? AND host = ? AND revoked_at IS NULL",
					tokenHash, route.ID, forwardedHost).
				Update("revoked_at", &now)
			if res.Error == nil && res.RowsAffected == 0 {
				if hmacTrusted {
					h.recordForwardAuthTokenFailure(ctx, route.ID, tokenHash)
				} else {
					h.recordForwardAuthFailure(ctx, route.ID)
				}
			}
		}
	}
	clearGatewaySSOCookie(ctx, isHTTPS)
	clearGatewaySSOStateCookie(ctx, isHTTPS)

	publicBaseURL := strings.TrimRight(strings.TrimSpace(h.host.PublicBaseURL()), "/")
	if publicBaseURL == "" {
		writeErrorCode(ctx, http.StatusServiceUnavailable, "gateway_route.sso_public_base_url_missing", "PUBLIC_BASE_URL is not configured")
		return
	}

	returnURL := buildExternalOIDCRedirectURL(rawForwardedHost, forwardedHost, endpointPolicy, isHTTPS, parsedURI.Query().Get("redirect"))
	exp := time.Now().UTC().Add(gatewaySSOLogoutReturnTTL).Unix()
	loggedOutURL := publicBaseURL + "/gateway-auth/logged-out"
	if sig, ok := h.signGatewaySSOLogoutReturn(route.ID, returnURL, exp); ok {
		loggedOutURL += "?routeId=" + url.QueryEscape(route.ID) +
			"&redirect=" + url.QueryEscape(returnURL) +
			"&exp=" + strconv.FormatInt(exp, 10) +
			"&sig=" + url.QueryEscape(sig)
	}
	ctx.Redirect(http.StatusFound, loggedOutURL)
}

// VerifyGatewayRouteSSOLogoutTarget 无状态验签已退出页的回跳目标，防止攻击者构造开放重定向钓鱼链接。
func (h *Handlers) VerifyGatewayRouteSSOLogoutTarget(ctx *gin.Context) {
	markLiveObservationResponse(ctx)

	routeID := strings.TrimSpace(ctx.Query("routeId"))
	rawRedirect := strings.TrimSpace(ctx.Query("redirect"))
	rawExp := strings.TrimSpace(ctx.Query("exp"))
	sig := strings.TrimSpace(ctx.Query("sig"))
	if routeID == "" || rawRedirect == "" || len(rawRedirect) > 2048 || rawExp == "" || sig == "" || strings.ContainsAny(rawRedirect, "\r\n\x00") {
		ctx.JSON(http.StatusOK, GatewayRouteSSOLogoutTargetResponse{Valid: false})
		return
	}
	exp, err := strconv.ParseInt(rawExp, 10, 64)
	if err != nil || exp <= time.Now().UTC().Unix() {
		ctx.JSON(http.StatusOK, GatewayRouteSSOLogoutTargetResponse{Valid: false})
		return
	}
	parsed, err := url.Parse(rawRedirect)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || strings.TrimSpace(parsed.Host) == "" || isLunaAuthPath(parsed.Path) {
		ctx.JSON(http.StatusOK, GatewayRouteSSOLogoutTargetResponse{Valid: false})
		return
	}
	if !h.verifyGatewaySSOLogoutReturn(routeID, rawRedirect, exp, sig) {
		ctx.JSON(http.StatusOK, GatewayRouteSSOLogoutTargetResponse{Valid: false})
		return
	}
	ctx.JSON(http.StatusOK, GatewayRouteSSOLogoutTargetResponse{
		Valid:       true,
		RedirectURL: parsed.String(),
		TargetHost:  parsed.Host,
	})
}

func (h *Handlers) handleGatewayForwardAuthBearer(
	ctx *gin.Context,
	route model.GatewayRoute,
	authMode string,
	authConfig model.GatewayRouteAuthConfig,
	plainToken string,
) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	tokenHash := transportapi.HashToken(plainToken)

	// 对携带有效服务端 HMAC 标签的路由 Bearer Token：豁免共享出口 IP 失败桶（防共享 IP DoS），
	// 但使用独立 per-token 失败桶拦截已吊销/过期 HMAC 令牌的重复重放（防 DB 洪泛且不污染共享 IP 桶）。
	// 伪造/无签名凭据与平台 PAT 仍使用共享 IP 失败桶。
	hmacTrusted := h.verifySignedGatewayBearerToken(plainToken, route.ID)
	if hmacTrusted {
		if h.isForwardAuthTokenRateLimited(ctx, route.ID, tokenHash) {
			writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
			return
		}
	} else if h.isForwardAuthRateLimited(ctx, route.ID) {
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
		return
	}

	// 1. 路由专用 Bearer Token (lgwt_*) — 成功时不回写 Authorization，由 Traefik 从上游请求剥离，并过滤网关 Cookie。
	if strings.HasPrefix(plainToken, gatewayBearerTokenPrefix) {
		var cred model.GatewayRouteAuthCredential
		err := h.host.DBFor(ctx).First(
			&cred,
			"route_id = ? AND kind = ? AND secret_hash = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)",
			route.ID,
			model.GatewayRouteAuthCredentialKindBearerToken,
			tokenHash,
			now,
		).Error
		if err == nil {
			if cred.LastUsedAt == nil || now.Sub(*cred.LastUsedAt) >= gatewayAuthLastUsedInterval {
				_ = h.host.DBFor(ctx).Model(&model.GatewayRouteAuthCredential{}).
					Where("id = ?", cred.ID).
					Update("last_used_at", &now).Error
			}
			preserveUpstreamCookiesWithoutGatewayCookies(ctx)
			ctx.Status(http.StatusOK)
			return
		}
		var allowed bool
		if hmacTrusted {
			allowed = h.recordForwardAuthTokenFailure(ctx, route.ID, tokenHash)
		} else {
			allowed = h.recordForwardAuthFailure(ctx, route.ID)
		}
		if !allowed {
			writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
			return
		}
		writeForwardAuthUnauthorized(ctx, true)
		return
	}

	// 2. 平台个人访问令牌 (PAT) — 成功时不回写 Authorization，防止平台 PAT 泄漏到业务 Pod。
	if authConfig.AllowPlatformPAT {
		var pat model.AccessToken
		err := h.host.DBFor(ctx).First(
			&pat,
			"token_hash = ? AND source = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)",
			tokenHash,
			model.AccessTokenSourcePersonal,
			now,
		).Error
		if err == nil && authz.AccessTokenAllows(pat.Scope, string(authz.ActionGatewayRead)) {
			var user model.User
			if err := h.host.DBFor(ctx).First(&user, "id = ? AND disabled = ?", pat.UserID, false).Error; err == nil {
				requiredScope := model.GatewayRouteSSOScopeProjectMembers
				if authMode == model.GatewayRouteAuthModePlatformSSO {
					requiredScope = authConfig.SSOScope
				}
				allowed, scopeErr := h.userSatisfiesGatewaySSOScope(ctx.Request.Context(), user, route.ProjectID, requiredScope)
				if scopeErr == nil && allowed {
					if authConfig.PassUserHeaders {
						writeLunaUserHeaders(ctx, user)
					}
					preserveUpstreamCookiesWithoutGatewayCookies(ctx)
					ctx.Status(http.StatusOK)
					return
				}
			}
		}
	}

	if !h.recordForwardAuthFailure(ctx, route.ID) {
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
		return
	}
	writeForwardAuthUnauthorized(ctx, true)
}

type gatewaySSOSessionState int

const (
	gatewaySSOSessionInvalid gatewaySSOSessionState = iota
	gatewaySSOSessionValid
	gatewaySSOSessionForbidden
)

func (h *Handlers) verifyGatewaySSOCookie(
	ctx *gin.Context,
	route model.GatewayRoute,
	authConfig model.GatewayRouteAuthConfig,
	forwardedHost string,
	cookieToken string,
) (model.User, gatewaySSOSessionState) {
	if !strings.HasPrefix(cookieToken, gatewayAuthSessionPrefix) {
		return model.User{}, gatewaySSOSessionInvalid
	}
	now := time.Now().UTC()
	var gwSession model.GatewayAuthSession
	if err := h.host.DBFor(ctx).First(
		&gwSession,
		"token_hash = ? AND route_id = ? AND host = ? AND revoked_at IS NULL AND expires_at > ?",
		transportapi.HashToken(cookieToken),
		route.ID,
		forwardedHost,
		now,
	).Error; err != nil {
		return model.User{}, gatewaySSOSessionInvalid
	}

	var userSession model.UserSession
	if err := h.host.DBFor(ctx).First(
		&userSession,
		"id = ? AND user_id = ? AND expires_at > ?",
		gwSession.UserSessionID,
		gwSession.UserID,
		now,
	).Error; err != nil {
		return model.User{}, gatewaySSOSessionInvalid
	}

	var user model.User
	if err := h.host.DBFor(ctx).First(&user, "id = ? AND disabled = ?", gwSession.UserID, false).Error; err != nil {
		return model.User{}, gatewaySSOSessionInvalid
	}

	allowed, err := h.userSatisfiesGatewaySSOScope(ctx.Request.Context(), user, route.ProjectID, authConfig.SSOScope)
	if err != nil || !allowed {
		return model.User{}, gatewaySSOSessionForbidden
	}
	return user, gatewaySSOSessionValid
}

func (h *Handlers) userSatisfiesGatewaySSOScope(ctx context.Context, user model.User, projectID, scope string) (bool, error) {
	if user.Disabled || strings.TrimSpace(user.ID) == "" {
		return false, nil
	}
	normalized := strings.ToLower(strings.TrimSpace(scope))
	if normalized == "" {
		normalized = model.GatewayRouteSSOScopeProjectMembers
	}
	if normalized == model.GatewayRouteSSOScopePlatformUsers {
		return true, nil
	}
	if authz.IsPlatformAdmin(user.Role) {
		return true, nil
	}
	var member model.ProjectMember
	err := h.host.DBWithContext(ctx).First(&member, "project_id = ? AND user_id = ?", projectID, user.ID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	switch normalized {
	case model.GatewayRouteSSOScopeProjectAdmins:
		return authz.ProjectRoleAllows(member.Role, authz.ActionProjectManage), nil
	case model.GatewayRouteSSOScopeProjectMembers:
		return authz.ProjectRoleAllows(member.Role, authz.ActionProjectRead), nil
	default:
		return false, nil
	}
}

func (h *Handlers) gatewayRouteEndpointPolicy(ctx context.Context, route model.GatewayRoute) (gatewayRouteEndpointPolicy, error) {
	tlsMode := strings.ToLower(strings.TrimSpace(route.TLSMode))
	requireHTTPS := tlsMode != "" && tlsMode != "http-only"
	allowedPorts := map[string]bool{"": true}
	defaultPort := ""

	cluster, err := h.runtimeClusterForGatewayRoute(route, ctx)
	if err != nil {
		// http-only 路由可能依赖集群上游 TLS（gatewayPublicScheme=https）决定是否强制 HTTPS；
		// 集群查询失败时必须 fail-closed，避免静默降级为明文 HTTP。
		if !requireHTTPS {
			return gatewayRouteEndpointPolicy{}, err
		}
	} else {
		clusterIsHTTPS := strings.EqualFold(strings.TrimSpace(cluster.GatewayPublicScheme), "https")
		if clusterIsHTTPS {
			requireHTTPS = true
		}
		effectivePort := cluster.GatewayPublicPort
		// 默认 http:80 集群上的 TLS 路由（http-challenge / manual-cert / external）实际走 HTTPS 443，
		// 不能把集群默认 HTTP 80 端口拼进 https://<host>:80。
		if requireHTTPS && !clusterIsHTTPS && effectivePort == 80 {
			effectivePort = 443
		}
		if effectivePort > 0 && effectivePort <= 65535 {
			portStr := strconv.Itoa(effectivePort)
			allowedPorts[portStr] = true
			if (requireHTTPS && effectivePort != 443) || (!requireHTTPS && effectivePort != 80) {
				defaultPort = portStr
			}
		}
	}
	if requireHTTPS {
		allowedPorts["443"] = true
	} else {
		allowedPorts["80"] = true
		allowedPorts["443"] = true
	}
	return gatewayRouteEndpointPolicy{
		allowedPorts: allowedPorts,
		defaultPort:  defaultPort,
		requireHTTPS: requireHTTPS,
	}, nil
}

func (h *Handlers) forwardAuthFailureRateKey(ctx *gin.Context, routeID string) string {
	return "gw_fa_fail:" + transportapi.HashToken(ctx.ClientIP()+":"+routeID)
}

func forwardAuthTokenFailureRateKey(routeID, tokenHash string) string {
	return "gw_fa_tok_fail:" + transportapi.HashToken(routeID+":"+tokenHash)
}

func (h *Handlers) isForwardAuthRateLimited(ctx *gin.Context, routeID string) bool {
	allowed, err := h.host.PeekGatewayForwardAuthRateLimit(ctx, h.forwardAuthFailureRateKey(ctx, routeID), gatewayForwardAuthFailureLimit)
	if err != nil {
		return false
	}
	return !allowed
}

func (h *Handlers) isForwardAuthTokenRateLimited(ctx *gin.Context, routeID, tokenHash string) bool {
	allowed, err := h.host.PeekGatewayForwardAuthRateLimit(ctx, forwardAuthTokenFailureRateKey(routeID, tokenHash), gatewayForwardAuthFailureLimit)
	if err != nil {
		return false
	}
	return !allowed
}

func (h *Handlers) allowForwardAuthAttempt(ctx *gin.Context, key string, limit int, window time.Duration) bool {
	allowed, err := h.host.AllowGatewayForwardAuthAttempt(ctx, key, limit, window)
	if err != nil {
		return true
	}
	return allowed
}

func (h *Handlers) recordForwardAuthFailure(ctx *gin.Context, routeID string) bool {
	return h.allowForwardAuthAttempt(ctx, h.forwardAuthFailureRateKey(ctx, routeID), gatewayForwardAuthFailureLimit, gatewayForwardAuthFailureWindow)
}

func (h *Handlers) recordForwardAuthTokenFailure(ctx *gin.Context, routeID, tokenHash string) bool {
	return h.allowForwardAuthAttempt(ctx, forwardAuthTokenFailureRateKey(routeID, tokenHash), gatewayForwardAuthFailureLimit, gatewayForwardAuthFailureWindow)
}

func preserveUpstreamAuthorizationIfNotGatewayToken(ctx *gin.Context) {
	rawAuth := strings.TrimSpace(ctx.GetHeader("Authorization"))
	if rawAuth == "" {
		return
	}
	if token, ok := extractBearerToken(rawAuth); ok {
		lower := strings.ToLower(token)
		// 禁止任何网关或平台高权限令牌（路由 Token/SSO 凭据/外部 OIDC Cookie/平台 PAT lyd_ / 平台 OAuth lyo_）透传给业务容器。
		for _, prefix := range []string{"lgwt_", "lgws_", "lgwc_", "lgwst_", "lgwo_", "lgwotx_", "lyd_", "lyo_", "pat_"} {
			if strings.HasPrefix(lower, prefix) {
				return
			}
		}
	}
	ctx.Header("Authorization", sanitizeHeaderValue(rawAuth))
}

func writeForwardAuthUnauthorized(ctx *gin.Context, bearerChallenge bool) {
	if bearerChallenge {
		ctx.Header("WWW-Authenticate", `Bearer realm="Luna DevOps"`)
	}
	writeErrorCode(ctx, http.StatusUnauthorized, "gateway_route.auth_required", "authentication required")
}

func writeLunaUserHeaders(ctx *gin.Context, user model.User) {
	ctx.Header("X-Luna-User-Id", sanitizeHeaderValue(user.ID))
	ctx.Header("X-Luna-User-Name", sanitizeHeaderValue(user.Name))
	ctx.Header("X-Luna-User-Email", sanitizeHeaderValue(user.Email))
}

func sanitizeHeaderValue(value string) string {
	return strings.TrimSpace(strings.NewReplacer("\r", "", "\n", "", "\x00", "").Replace(value))
}

func isGatewayOrPlatformBearerToken(plainToken string, allowPlatformPAT bool) bool {
	lower := strings.ToLower(strings.TrimSpace(plainToken))
	if strings.HasPrefix(lower, gatewayBearerTokenPrefix) {
		return true
	}
	if allowPlatformPAT && (strings.HasPrefix(lower, "lyd_") || strings.HasPrefix(lower, "pat_")) {
		return true
	}
	return false
}

func gatewaySessionCookieName(isHTTPS bool) string {
	if isHTTPS {
		return gatewayHostSSOCookieName
	}
	return gatewaySSOCookieName
}

func gatewayStateCookieName(isHTTPS bool) string {
	if isHTTPS {
		return gatewayHostSSOStateCookie
	}
	return gatewaySSOStateCookieName
}

func gatewayStateCookiePath(isHTTPS bool) string {
	if isHTTPS {
		return "/"
	}
	return gatewayAuthCallbackPath
}

// singleGatewayCookie 读取指定名称的网关 Cookie；若请求中出现多个同名 Cookie（典型子域 Cookie Tossing），立即标记 duplicate=true 拒绝。
func singleGatewayCookie(ctx *gin.Context, name string) (value string, present bool, duplicate bool) {
	if ctx == nil || ctx.Request == nil {
		return "", false, false
	}
	matched := 0
	for _, c := range ctx.Request.Cookies() {
		if c.Name != name {
			continue
		}
		matched++
		if matched > 1 {
			return "", false, true
		}
		value = strings.TrimSpace(c.Value)
	}
	if matched == 0 || value == "" {
		return "", false, false
	}
	return value, true, false
}

func isGatewayOwnedCookieName(name string) bool {
	switch strings.TrimSpace(name) {
	case gatewaySSOCookieName,
		gatewayHostSSOCookieName,
		gatewaySSOStateCookieName,
		gatewayHostSSOStateCookie,
		gatewayOIDCTxCookieName,
		gatewayHostOIDCTxCookieName:
		return true
	default:
		return false
	}
}

// preserveUpstreamCookiesWithoutGatewayCookies 遍历所有 Cookie 请求头，剥离所有网关自有 Cookie，仅将业务应用自身 Cookie 透传给上游容器。
func preserveUpstreamCookiesWithoutGatewayCookies(ctx *gin.Context) {
	if ctx == nil || ctx.Request == nil {
		return
	}
	rawCookies := ctx.Request.Header.Values("Cookie")
	if len(rawCookies) == 0 {
		return
	}
	kept := make([]string, 0, len(rawCookies)*2)
	for _, rawCookie := range rawCookies {
		for _, part := range strings.Split(rawCookie, ";") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			name, _, hasEq := strings.Cut(trimmed, "=")
			if !hasEq {
				kept = append(kept, trimmed)
				continue
			}
			if isGatewayOwnedCookieName(name) {
				continue
			}
			kept = append(kept, trimmed)
		}
	}
	if len(kept) == 0 {
		return
	}
	sanitized := sanitizeHeaderValue(strings.Join(kept, "; "))
	if sanitized != "" {
		ctx.Header("Cookie", sanitized)
	}
}

func (h *Handlers) mintGatewaySSOSessionToken(routeID, forwardedHost string) string {
	raw := gatewayAuthSessionPrefix + transportapi.RandomHex(32)
	if h == nil || !h.secrets.Available() {
		return raw
	}
	key := h.secrets.DeriveKey(gatewaySSOSessionKeyDomain)
	if len(key) == 0 {
		return raw
	}
	return raw + "." + computeGatewayTokenMAC(key, routeID+"\x00"+forwardedHost+"\x00"+raw)
}

func (h *Handlers) verifySignedGatewaySSOSessionToken(token, routeID, forwardedHost string) bool {
	if h == nil || !h.secrets.Available() {
		return false
	}
	if !strings.HasPrefix(token, gatewayAuthSessionPrefix) {
		return false
	}
	raw, sig, ok := strings.Cut(token, ".")
	if !ok || raw == "" || sig == "" {
		return false
	}
	key := h.secrets.DeriveKey(gatewaySSOSessionKeyDomain)
	if len(key) == 0 {
		return false
	}
	return verifyGatewayTokenMAC(key, routeID+"\x00"+forwardedHost+"\x00"+raw, sig)
}

func (h *Handlers) signGatewaySSOLogoutReturn(routeID, returnURL string, exp int64) (string, bool) {
	if h == nil || !h.secrets.Available() {
		return "", false
	}
	key := h.secrets.DeriveKey(gatewaySSOLogoutReturnKeyDomain)
	if len(key) == 0 {
		return "", false
	}
	return computeGatewayTokenMAC(key, routeID+"\x00"+returnURL+"\x00"+strconv.FormatInt(exp, 10)), true
}

func (h *Handlers) verifyGatewaySSOLogoutReturn(routeID, returnURL string, exp int64, sig string) bool {
	if h == nil || !h.secrets.Available() {
		return false
	}
	key := h.secrets.DeriveKey(gatewaySSOLogoutReturnKeyDomain)
	if len(key) == 0 {
		return false
	}
	return verifyGatewayTokenMAC(key, routeID+"\x00"+returnURL+"\x00"+strconv.FormatInt(exp, 10), sig)
}

func (h *Handlers) mintGatewayBearerToken(routeID string) string {
	raw := gatewayBearerTokenPrefix + transportapi.RandomHex(32)
	if h == nil || !h.secrets.Available() {
		return raw
	}
	key := h.secrets.DeriveKey(gatewayBearerTokenKeyDomain)
	if len(key) == 0 {
		return raw
	}
	return raw + "." + computeGatewayTokenMAC(key, routeID+"\x00"+raw)
}

func (h *Handlers) verifySignedGatewayBearerToken(token, routeID string) bool {
	if h == nil || !h.secrets.Available() {
		return false
	}
	if !strings.HasPrefix(token, gatewayBearerTokenPrefix) {
		return false
	}
	raw, sig, ok := strings.Cut(token, ".")
	if !ok || raw == "" || sig == "" {
		return false
	}
	key := h.secrets.DeriveKey(gatewayBearerTokenKeyDomain)
	if len(key) == 0 {
		return false
	}
	return verifyGatewayTokenMAC(key, routeID+"\x00"+raw, sig)
}

func computeGatewayTokenMAC(key []byte, message string) string {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

func verifyGatewayTokenMAC(key []byte, message, encodedSig string) bool {
	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil || len(sig) != 16 {
		return false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(message))
	return hmac.Equal(sig, mac.Sum(nil)[:16])
}

func setGatewaySSOStateCookie(ctx *gin.Context, plainState string, isHTTPS bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewayStateCookieName(isHTTPS), plainState, int(gatewayAuthStateTTL/time.Second), gatewayStateCookiePath(isHTTPS), "", isHTTPS, true)
}

func clearGatewaySSOCookie(ctx *gin.Context, secure bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySessionCookieName(secure), "", -1, "/", "", secure, true)
	if secure {
		// 同步清理历史上未带 __Host- 前缀的遗留会话 Cookie。
		ctx.SetCookie(gatewaySSOCookieName, "", -1, "/", "", true, true)
	}
}

func clearGatewaySSOStateCookie(ctx *gin.Context, secure bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewayStateCookieName(secure), "", -1, gatewayStateCookiePath(secure), "", secure, true)
	if secure {
		ctx.SetCookie(gatewaySSOStateCookieName, "", -1, gatewayAuthCallbackPath, "", true, true)
	}
}

func extractBearerToken(authHeader string) (string, bool) {
	trimmed := strings.TrimSpace(authHeader)
	if len(trimmed) <= len("Bearer ") || !strings.EqualFold(trimmed[:len("Bearer ")], "bearer ") {
		return "", false
	}
	token := strings.TrimSpace(trimmed[len("Bearer "):])
	return token, token != ""
}

func isBrowserHTMLNavigation(method, accept string) bool {
	if method != "" && method != http.MethodGet && method != http.MethodHead {
		return false
	}
	return strings.Contains(strings.ToLower(accept), "text/html")
}

func forwardedProtoIsHTTPS(ctx *gin.Context, policy gatewayRouteEndpointPolicy) bool {
	if policy.requireHTTPS {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(ctx.GetHeader("X-Forwarded-Proto")), "https")
}

func normalizeHostWithoutPort(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n/@\\") {
		return ""
	}
	if strings.Contains(trimmed, ",") {
		trimmed = strings.TrimSpace(strings.Split(trimmed, ",")[0])
	}
	host := trimmed
	if h, _, err := net.SplitHostPort(trimmed); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), ".")
	return host
}

func buildSafeForwardedHostHeader(rawHeader, normalizedHost string, policy gatewayRouteEndpointPolicy) string {
	trimmed := strings.TrimSpace(rawHeader)
	if strings.Contains(trimmed, ",") {
		trimmed = strings.TrimSpace(strings.Split(trimmed, ",")[0])
	}
	if _, port, err := net.SplitHostPort(trimmed); err == nil && port != "" && policy.allowedPorts[port] {
		return net.JoinHostPort(normalizedHost, port)
	}
	if policy.defaultPort != "" {
		return net.JoinHostPort(normalizedHost, policy.defaultPort)
	}
	return normalizedHost
}

func gatewayRouteAllowedHosts(route model.GatewayRoute) []string {
	host := normalizeHostWithoutPort(route.Host)
	if host == "" {
		return nil
	}
	return []string{host}
}

func gatewayRouteMatchesHost(route model.GatewayRoute, host string) bool {
	target := normalizeHostWithoutPort(host)
	if target == "" {
		return false
	}
	for _, allowed := range gatewayRouteAllowedHosts(route) {
		if allowed == target {
			return true
		}
	}
	return false
}

func validateGatewaySSORedirectURL(raw string, route model.GatewayRoute, policy gatewayRouteEndpointPolicy) (*url.URL, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 2048 || strings.ContainsAny(trimmed, "\r\n\x00") {
		return nil, "", errors.New("redirect URL is invalid")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, "", errors.New("redirect URL could not be parsed")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, "", errors.New("redirect URL must use http or https")
	}
	if policy.requireHTTPS && parsed.Scheme != "https" {
		return nil, "", errors.New("redirect URL must use https for TLS-enabled route")
	}
	if parsed.User != nil || strings.TrimSpace(parsed.Host) == "" {
		return nil, "", errors.New("redirect URL host is invalid")
	}
	host := normalizeHostWithoutPort(parsed.Host)
	if !gatewayRouteMatchesHost(route, host) {
		return nil, "", errors.New("redirect URL host does not match gateway route")
	}
	port := parsed.Port()
	if !policy.allowedPorts[port] {
		return nil, "", errors.New("redirect URL port is not permitted for gateway route")
	}
	if isLunaAuthPath(parsed.Path) {
		return nil, "", errors.New("redirect URL cannot target /.luna-auth")
	}
	return parsed, host, nil
}

func isLunaAuthPath(reqPath string) bool {
	lower := strings.ToLower(strings.TrimSpace(reqPath))
	return lower == "/.luna-auth" || strings.HasPrefix(lower, "/.luna-auth/")
}

const maxGatewayBypassRegexCacheSize = 256

var (
	gatewayBypassRegexCacheMu sync.RWMutex
	gatewayBypassRegexCache   = make(map[string]*regexp.Regexp)
)

func compileGatewayBypassRegex(pattern string) (*regexp.Regexp, error) {
	gatewayBypassRegexCacheMu.RLock()
	cached, ok := gatewayBypassRegexCache[pattern]
	gatewayBypassRegexCacheMu.RUnlock()
	if ok {
		return cached, nil
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	gatewayBypassRegexCacheMu.Lock()
	if len(gatewayBypassRegexCache) >= maxGatewayBypassRegexCacheSize {
		gatewayBypassRegexCache = make(map[string]*regexp.Regexp, maxGatewayBypassRegexCacheSize)
	}
	gatewayBypassRegexCache[pattern] = compiled
	gatewayBypassRegexCacheMu.Unlock()
	return compiled, nil
}

func matchesGatewayBypassPath(rawURI, decodedPath string, bypassPaths []string) bool {
	if len(bypassPaths) == 0 {
		return false
	}
	rawPath := rawURI
	if idx := strings.IndexAny(rawPath, "?#"); idx >= 0 {
		rawPath = rawPath[:idx]
	}
	// 拒绝路径遍历、双重编码（%25）、编码控制字节（%00/%0a/%0d）、矩阵参数（; / %3b）、反斜杠及空段（//）。
	lowerRaw := strings.ToLower(rawPath)
	for _, forbidden := range []string{"%25", "%2e", "%2f", "%5c", "%3b", "%00", "%0a", "%0d", ";", "\\", "//"} {
		if strings.Contains(lowerRaw, forbidden) {
			return false
		}
	}
	if containsControlRune(decodedPath) {
		return false
	}
	lowerDecoded := strings.ToLower(decodedPath)
	for _, forbidden := range []string{"%2e", "%2f", "%5c", ";", "\\", "//"} {
		if strings.Contains(lowerDecoded, forbidden) {
			return false
		}
	}
	for _, seg := range strings.Split(rawPath, "/") {
		baseSeg, _, _ := strings.Cut(seg, ";")
		if baseSeg == "." || baseSeg == ".." {
			return false
		}
	}
	for _, seg := range strings.Split(decodedPath, "/") {
		baseSeg, _, _ := strings.Cut(seg, ";")
		if baseSeg == "." || baseSeg == ".." {
			return false
		}
	}
	for _, entry := range bypassPaths {
		if entry == "" || entry == "/" || isLunaAuthPath(entry) {
			continue
		}
		if strings.HasPrefix(entry, "~") {
			pattern := entry[1:]
			if pattern == "" {
				continue
			}
			re, err := compileGatewayBypassRegex(pattern)
			if err != nil || re.MatchString("/") {
				continue
			}
			if re.MatchString(decodedPath) {
				return true
			}
			continue
		}
		if strings.HasSuffix(entry, "/") {
			if strings.HasPrefix(decodedPath, entry) {
				return true
			}
			continue
		}
		if decodedPath == entry || strings.HasPrefix(decodedPath, entry+"/") {
			return true
		}
	}
	return false
}
