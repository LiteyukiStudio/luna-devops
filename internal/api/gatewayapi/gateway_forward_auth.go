package gatewayapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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
	gatewaySSOCookieName        = "__luna_gw_auth"
	gatewaySSOStateCookieName   = "__luna_gw_state"
	gatewayAuthCallbackPath     = "/.luna-auth/callback"
	gatewayAuthCodePrefix       = "lgwc_"
	gatewayAuthStatePrefix      = "lgwst_"
	gatewayAuthSessionPrefix    = "lgws_"
	gatewayAuthCodeTTL          = 30 * time.Second
	gatewayAuthStateTTL         = 5 * time.Minute
	gatewayAuthSessionMaxTTL    = 12 * time.Hour
	gatewayAuthLastUsedInterval = 5 * time.Minute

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
		writeErrorCode(ctx, http.StatusForbidden, "gateway_route.forward_auth_host_mismatch", "forwarded host does not match gateway route")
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
	//    非网关 lgwt_* 的业务自身 Authorization 头原样保留）。
	if !isLunaAuthPath(reqPath) && matchesGatewayBypassPath(rawForwardedURI, reqPath, authConfig.BypassPaths) {
		preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
		ctx.Status(http.StatusOK)
		return
	}

	// 2. 平台 SSO 回调换取域隔离 Cookie：GET /.luna-auth/callback?code=...
	if authMode == model.GatewayRouteAuthModePlatformSSO && reqPath == gatewayAuthCallbackPath {
		h.handleGatewayForwardAuthCallback(ctx, route, authConfig, forwardedHost, isHTTPS, parsedURI)
		return
	}

	// 3. Bearer Token / 平台 PAT 校验（bearer 模式，或 platform_sso 开启 allowBearerBypass）。
	allowBearer := authMode == model.GatewayRouteAuthModeBearer ||
		(authMode == model.GatewayRouteAuthModePlatformSSO && authConfig.AllowBearerBypass)
	if allowBearer {
		if plainToken, hasBearer := extractBearerToken(ctx.GetHeader("Authorization")); hasBearer {
			h.handleGatewayForwardAuthBearer(ctx, route, authMode, authConfig, plainToken)
			return
		}
		if authMode == model.GatewayRouteAuthModeBearer {
			writeForwardAuthUnauthorized(ctx, true)
			return
		}
	}

	// 4. 平台 SSO 域隔离 Cookie 会话校验。
	if cookieToken, err := ctx.Cookie(gatewaySSOCookieName); err == nil && strings.TrimSpace(cookieToken) != "" {
		if h.isForwardAuthRateLimited(ctx, route.ID) {
			writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
			return
		}
		user, sessionState := h.verifyGatewaySSOCookie(ctx, route, authConfig, forwardedHost, strings.TrimSpace(cookieToken))
		switch sessionState {
		case gatewaySSOSessionValid:
			if authConfig.PassUserHeaders {
				writeLunaUserHeaders(ctx, user)
			}
			preserveUpstreamAuthorizationIfNotGatewayToken(ctx)
			ctx.Status(http.StatusOK)
			return
		case gatewaySSOSessionForbidden:
			writeErrorCode(ctx, http.StatusForbidden, "gateway_route.sso_forbidden", "user is not permitted to access this gateway route")
			return
		case gatewaySSOSessionInvalid:
			h.recordForwardAuthFailure(ctx, route.ID)
			clearGatewaySSOCookie(ctx, isHTTPS)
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

	// 绑定浏览器侧一次性 state Cookie（防 Login CSRF / Session Fixation）。
	plainState := gatewayAuthStatePrefix + transportapi.RandomHex(16)
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySSOStateCookieName, plainState, int(gatewayAuthStateTTL/time.Second), gatewayAuthCallbackPath, "", isHTTPS, true)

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
	stateCookie, stateErr := ctx.Cookie(gatewaySSOStateCookieName)
	stateCookie = strings.TrimSpace(stateCookie)
	if plainCode == "" || !strings.HasPrefix(plainCode, gatewayAuthCodePrefix) ||
		stateErr != nil || !strings.HasPrefix(stateCookie, gatewayAuthStatePrefix) {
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

	plainSessionToken := gatewayAuthSessionPrefix + transportapi.RandomHex(32)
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
	ctx.SetCookie(gatewaySSOCookieName, plainSessionToken, maxAge, "/", "", isHTTPS, true)
	ctx.Redirect(http.StatusFound, consumed.RedirectURI)
}

func (h *Handlers) handleGatewayForwardAuthBearer(
	ctx *gin.Context,
	route model.GatewayRoute,
	authMode string,
	authConfig model.GatewayRouteAuthConfig,
	plainToken string,
) {
	// 先做只读限流检查，已达上限时直接拒绝，避免暴力枚举持续撞库或绕过限流。
	if h.isForwardAuthRateLimited(ctx, route.ID) {
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway_route.auth_rate_limited", "too many authentication attempts")
		return
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	tokenHash := transportapi.HashToken(plainToken)

	// 1. 路由专用 Bearer Token (lgwt_*) — 成功时不回写 Authorization，由 Traefik 从上游请求剥离。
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
			ctx.Status(http.StatusOK)
			return
		}
		if !h.recordForwardAuthFailure(ctx, route.ID) {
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
		if strings.EqualFold(strings.TrimSpace(cluster.GatewayPublicScheme), "https") {
			requireHTTPS = true
		}
		if cluster.GatewayPublicPort > 0 && cluster.GatewayPublicPort <= 65535 {
			portStr := strconv.Itoa(cluster.GatewayPublicPort)
			allowedPorts[portStr] = true
			if (requireHTTPS && cluster.GatewayPublicPort != 443) || (!requireHTTPS && cluster.GatewayPublicPort != 80) {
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

func (h *Handlers) isForwardAuthRateLimited(ctx *gin.Context, routeID string) bool {
	allowed, err := h.host.PeekGatewayForwardAuthRateLimit(ctx, h.forwardAuthFailureRateKey(ctx, routeID), gatewayForwardAuthFailureLimit)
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

func clearGatewaySSOCookie(ctx *gin.Context, secure bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySSOCookieName, "", -1, "/", "", secure, true)
}

func clearGatewaySSOStateCookie(ctx *gin.Context, secure bool) {
	ctx.SetSameSite(http.SameSiteLaxMode)
	ctx.SetCookie(gatewaySSOStateCookieName, "", -1, gatewayAuthCallbackPath, "", secure, true)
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

func matchesGatewayBypassPath(rawURI, decodedPath string, bypassPaths []string) bool {
	if len(bypassPaths) == 0 {
		return false
	}
	rawPath := rawURI
	if idx := strings.IndexAny(rawPath, "?#"); idx >= 0 {
		rawPath = rawPath[:idx]
	}
	// 拒绝路径遍历、双重编码（%25）、矩阵参数（; / %3b）、反斜杠及空段（//）。
	lowerRaw := strings.ToLower(rawPath)
	for _, forbidden := range []string{"%25", "%2e", "%2f", "%5c", "%3b", ";", "\\", "//"} {
		if strings.Contains(lowerRaw, forbidden) {
			return false
		}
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
	for _, prefix := range bypassPaths {
		if prefix == "" || prefix == "/" || isLunaAuthPath(prefix) {
			continue
		}
		if strings.HasSuffix(prefix, "/") {
			if strings.HasPrefix(decodedPath, prefix) {
				return true
			}
			continue
		}
		if decodedPath == prefix || strings.HasPrefix(decodedPath, prefix+"/") {
			return true
		}
	}
	return false
}
