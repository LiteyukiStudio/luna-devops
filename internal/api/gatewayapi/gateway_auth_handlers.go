package gatewayapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxGatewayAuthBypassPaths   = 20
	maxGatewayAuthBypassPathLen = 256
	maxBearerTokenExpiryDays    = 3650
	gatewayBearerTokenPrefix    = "lgwt_"

	maxGatewayOIDCIssuerURLLen    = 1024
	maxGatewayOIDCClientIDLen     = 256
	maxGatewayOIDCClientSecretLen = 1024
	maxGatewayOIDCScopes          = 16
	maxGatewayOIDCScopeLen        = 64
	defaultGatewayOIDCGroupClaim  = "groups"
	maxGatewayOIDCGroupClaimLen   = 128
	maxGatewayOIDCAllowedGroups   = 64
	maxGatewayOIDCGroupLen        = 128

	maxGatewayRateLimitValue = 1000000
	maxGatewayPathRegexLen   = 512
)

var basicAuthUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._@-]{1,64}$`)

type GatewayRouteAuthCredentialInput struct {
	ExpiresInDays *int   `json:"expiresInDays"`
	Kind          string `json:"kind"`
	Name          string `json:"name" binding:"required"`
	Password      string `json:"password"`
}

func normalizeGatewayRouteAuthMode(raw string) (string, bool) {
	mode := kubeprovider.NormalizeGatewayAuthMode(raw)
	switch mode {
	case model.GatewayRouteAuthModeNone,
		model.GatewayRouteAuthModeBasic,
		model.GatewayRouteAuthModeBearer,
		model.GatewayRouteAuthModePlatformSSO,
		model.GatewayRouteAuthModeExternalOIDC:
		return mode, true
	default:
		return "", false
	}
}

func normalizeGatewayRouteAuthConfig(
	mode string,
	raw *model.GatewayRouteAuthConfig,
	prevExternalOIDC *model.GatewayRouteExternalOIDCConfig,
	egressPolicy security.EgressPolicy,
) (model.GatewayRouteAuthConfig, string, string) {
	mode = kubeprovider.NormalizeGatewayAuthMode(mode)
	if mode == model.GatewayRouteAuthModeNone || mode == model.GatewayRouteAuthModeBasic {
		return model.GatewayRouteAuthConfig{}, "", ""
	}
	var input model.GatewayRouteAuthConfig
	if raw != nil {
		input = *raw
	}

	bypassPaths, err := normalizeGatewayAuthBypassPaths(input.BypassPaths)
	if err != nil {
		return model.GatewayRouteAuthConfig{}, "gateway_route.auth_bypass_path_invalid", err.Error()
	}

	switch mode {
	case model.GatewayRouteAuthModeBearer:
		return model.GatewayRouteAuthConfig{
			BypassPaths:      bypassPaths,
			AllowPlatformPAT: input.AllowPlatformPAT,
			PassUserHeaders:  input.PassUserHeaders,
		}, "", ""
	case model.GatewayRouteAuthModePlatformSSO:
		scope := strings.ToLower(strings.TrimSpace(input.SSOScope))
		if scope == "" {
			scope = model.GatewayRouteSSOScopeProjectMembers
		}
		switch scope {
		case model.GatewayRouteSSOScopeProjectMembers,
			model.GatewayRouteSSOScopeProjectAdmins,
			model.GatewayRouteSSOScopePlatformUsers:
		default:
			return model.GatewayRouteAuthConfig{}, "gateway_route.auth_sso_scope_invalid", "ssoScope must be project_members, project_admins, or platform_users"
		}
		allowPlatformPAT := input.AllowPlatformPAT
		if !input.AllowBearerBypass {
			allowPlatformPAT = false
		}
		return model.GatewayRouteAuthConfig{
			BypassPaths:       bypassPaths,
			SSOScope:          scope,
			PassUserHeaders:   input.PassUserHeaders,
			AllowBearerBypass: input.AllowBearerBypass,
			AllowPlatformPAT:  allowPlatformPAT,
		}, "", ""
	case model.GatewayRouteAuthModeExternalOIDC:
		oidcCfg, errCode, errMsg := normalizeGatewayExternalOIDCConfig(input.ExternalOIDC, prevExternalOIDC, egressPolicy)
		if errCode != "" {
			return model.GatewayRouteAuthConfig{}, errCode, errMsg
		}
		return model.GatewayRouteAuthConfig{
			BypassPaths:       bypassPaths,
			PassUserHeaders:   input.PassUserHeaders,
			AllowBearerBypass: input.AllowBearerBypass,
			AllowAnonymous:    input.AllowAnonymous,
			ExternalOIDC:      oidcCfg,
		}, "", ""
	default:
		return model.GatewayRouteAuthConfig{}, "", ""
	}
}

func normalizeGatewayExternalOIDCConfig(
	input *model.GatewayRouteExternalOIDCConfig,
	prev *model.GatewayRouteExternalOIDCConfig,
	egressPolicy security.EgressPolicy,
) (*model.GatewayRouteExternalOIDCConfig, string, string) {
	var in model.GatewayRouteExternalOIDCConfig
	if input != nil {
		in = *input
	}
	issuerURL := strings.TrimSpace(in.IssuerURL)
	if issuerURL == "" || len(issuerURL) > maxGatewayOIDCIssuerURLLen || strings.ContainsAny(issuerURL, " \t\r\n\x00") {
		return nil, "gateway_route.auth_oidc_issuer_invalid", "external OIDC issuerUrl is required and must be a valid http/https URL"
	}
	parsedIssuer, err := egressPolicy.ValidateURL(issuerURL)
	if err != nil {
		if errors.Is(err, security.ErrBlockedByPolicy) {
			return nil, "gateway_route.auth_oidc_issuer_blocked", "external OIDC issuerUrl is blocked by egress policy"
		}
		return nil, "gateway_route.auth_oidc_issuer_invalid", "external OIDC issuerUrl is invalid"
	}
	if parsedIssuer.User != nil || parsedIssuer.RawQuery != "" || parsedIssuer.Fragment != "" {
		return nil, "gateway_route.auth_oidc_issuer_invalid", "external OIDC issuerUrl must not contain credentials, query parameters, or fragments"
	}

	clientID := strings.TrimSpace(in.ClientID)
	if clientID == "" || utf8.RuneCountInString(clientID) > maxGatewayOIDCClientIDLen || containsControlRune(clientID) {
		return nil, "gateway_route.auth_oidc_client_id_invalid", "external OIDC clientId is required"
	}

	scopes, err := normalizeGatewayOIDCScopes(in.Scopes)
	if err != nil {
		return nil, "gateway_route.auth_oidc_scopes_invalid", err.Error()
	}

	groupClaim, err := normalizeGatewayOIDCGroupClaim(in.GroupClaim)
	if err != nil {
		return nil, "gateway_route.auth_oidc_group_claim_invalid", err.Error()
	}

	allowedGroups, err := normalizeGatewayOIDCAllowedGroups(in.AllowedGroups)
	if err != nil {
		return nil, "gateway_route.auth_oidc_allowed_groups_invalid", err.Error()
	}

	canReusePrevSecret := sameExternalOIDCIdentity(prev, &model.GatewayRouteExternalOIDCConfig{
		IssuerURL: issuerURL,
		ClientID:  clientID,
	})
	prevSecretRef := ""
	if prev != nil {
		prevSecretRef = strings.TrimSpace(prev.ClientSecretRef)
	}
	plainSecret := strings.TrimSpace(in.ClientSecret)
	if plainSecret != "" {
		if len(plainSecret) > maxGatewayOIDCClientSecretLen || strings.ContainsAny(plainSecret, "\r\n\x00") {
			return nil, "gateway_route.auth_oidc_client_secret_invalid", "external OIDC clientSecret is invalid"
		}
		return &model.GatewayRouteExternalOIDCConfig{
			IssuerURL:       issuerURL,
			ClientID:        clientID,
			ClientSecretRef: prevSecretRef,
			ClientSecret:    plainSecret,
			ClientSecretSet: true,
			Scopes:          scopes,
			GroupClaim:      groupClaim,
			AllowedGroups:   allowedGroups,
		}, "", ""
	}
	if in.ClearClientSecret || !canReusePrevSecret || !secret.HasValue(prevSecretRef) {
		return nil, "gateway_route.auth_oidc_client_secret_required", "external OIDC clientSecret is required"
	}
	return &model.GatewayRouteExternalOIDCConfig{
		IssuerURL:       issuerURL,
		ClientID:        clientID,
		ClientSecretRef: prevSecretRef,
		ClientSecretSet: true,
		Scopes:          scopes,
		GroupClaim:      groupClaim,
		AllowedGroups:   allowedGroups,
	}, "", ""
}

func normalizeGatewayOIDCScopes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return []string{"openid", "profile", "email"}, nil
	}
	seen := make(map[string]bool, len(raw)+1)
	out := make([]string, 0, len(raw)+1)
	for _, item := range raw {
		for _, field := range strings.Fields(item) {
			trimmed := strings.TrimSpace(field)
			if trimmed == "" {
				continue
			}
			if len(trimmed) > maxGatewayOIDCScopeLen || !validOIDCScopeToken(trimmed) {
				return nil, fmt.Errorf("invalid OIDC scope %q", trimmed)
			}
			if !seen[trimmed] {
				seen[trimmed] = true
				out = append(out, trimmed)
			}
		}
	}
	if len(out) == 0 {
		return []string{"openid", "profile", "email"}, nil
	}
	if !seen["openid"] {
		out = append([]string{"openid"}, out...)
	}
	if len(out) > maxGatewayOIDCScopes {
		return nil, fmt.Errorf("at most %d OIDC scopes are allowed", maxGatewayOIDCScopes)
	}
	return out, nil
}

func normalizeGatewayOIDCGroupClaim(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxGatewayOIDCGroupClaimLen || strings.ContainsAny(trimmed, " \t\r\n\x00") || containsControlRune(trimmed) {
		return "", fmt.Errorf("external OIDC groupClaim must be 1-%d non-whitespace characters", maxGatewayOIDCGroupClaimLen)
	}
	return trimmed, nil
}

func normalizeGatewayOIDCAllowedGroups(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if utf8.RuneCountInString(trimmed) > maxGatewayOIDCGroupLen || containsControlRune(trimmed) {
			return nil, fmt.Errorf("invalid external OIDC group %q", trimmed)
		}
		if !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
		if len(out) > maxGatewayOIDCAllowedGroups {
			return nil, fmt.Errorf("at most %d external OIDC allowed groups are supported", maxGatewayOIDCAllowedGroups)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func sameExternalOIDCGroupPolicy(prev, next *model.GatewayRouteExternalOIDCConfig) bool {
	var prevGroups, nextGroups []string
	var prevClaim, nextClaim string
	if prev != nil {
		prevClaim = effectiveExternalOIDCGroupClaim(prev.GroupClaim)
		prevGroups = prev.AllowedGroups
	}
	if next != nil {
		nextClaim = effectiveExternalOIDCGroupClaim(next.GroupClaim)
		nextGroups = next.AllowedGroups
	}
	if len(prevGroups) == 0 && len(nextGroups) == 0 {
		return true
	}
	if prevClaim != nextClaim || len(prevGroups) != len(nextGroups) {
		return false
	}
	prevSet := make(map[string]struct{}, len(prevGroups))
	for _, g := range prevGroups {
		prevSet[strings.TrimSpace(g)] = struct{}{}
	}
	for _, g := range nextGroups {
		if _, ok := prevSet[strings.TrimSpace(g)]; !ok {
			return false
		}
	}
	return true
}

func validOIDCScopeToken(token string) bool {
	for i := 0; i < len(token); i++ {
		c := token[i]
		// RFC 6749 section 3.3 scope-token: %x21 / %x23-5B / %x5D-7E
		if c < 0x21 || c > 0x7E || c == '"' || c == '\\' {
			return false
		}
	}
	return token != ""
}

func containsControlRune(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func externalOIDCSecretResource(routeID string) string {
	return "gateway_route:" + strings.TrimSpace(routeID) + ":external_oidc_client_secret"
}

func previousExternalOIDCConfig(route *model.GatewayRoute) *model.GatewayRouteExternalOIDCConfig {
	if route == nil {
		return nil
	}
	cfg := model.DecodeGatewayRouteAuthConfig(route.AuthConfigJSON)
	return cfg.ExternalOIDC
}

func sameExternalOIDCIdentity(prev, next *model.GatewayRouteExternalOIDCConfig) bool {
	if prev == nil || next == nil {
		return false
	}
	prevIssuer := strings.TrimRight(strings.TrimSpace(prev.IssuerURL), "/")
	nextIssuer := strings.TrimRight(strings.TrimSpace(next.IssuerURL), "/")
	prevClientID := strings.TrimSpace(prev.ClientID)
	nextClientID := strings.TrimSpace(next.ClientID)
	return prevIssuer != "" && prevIssuer == nextIssuer && prevClientID != "" && prevClientID == nextClientID
}

var errExternalOIDCSecretMissing = errors.New("external OIDC client secret is no longer available")

type externalOIDCSecretSyncResult struct {
	createdSecretRef string
	staleSecretRef   string
}

func (h *Handlers) syncExternalOIDCSecretLockedTx(
	ctx context.Context,
	tx *gorm.DB,
	route *model.GatewayRoute,
	lockedCurrent *model.GatewayRoute,
	actorID string,
	deferDeleteStale bool,
) (externalOIDCSecretSyncResult, error) {
	if route == nil {
		return externalOIDCSecretSyncResult{}, nil
	}
	resource := externalOIDCSecretResource(route.ID)
	var currentExt *model.GatewayRouteExternalOIDCConfig
	currentSecretRef := ""
	if lockedCurrent != nil {
		currentExt = previousExternalOIDCConfig(lockedCurrent)
		if currentExt != nil {
			currentSecretRef = strings.TrimSpace(currentExt.ClientSecretRef)
		}
	}

	var result externalOIDCSecretSyncResult
	if kubeprovider.NormalizeGatewayAuthMode(route.AuthMode) == model.GatewayRouteAuthModeExternalOIDC &&
		route.AuthConfig.ExternalOIDC != nil {
		plainSecret := strings.TrimSpace(route.AuthConfig.ExternalOIDC.ClientSecret)
		if plainSecret != "" {
			newRef, err := h.secrets.StoreContextWithDB(ctx, tx, plainSecret, actorID, resource)
			if err != nil {
				return result, err
			}
			result.createdSecretRef = newRef
			if currentSecretRef != "" && currentSecretRef != newRef {
				if deferDeleteStale {
					result.staleSecretRef = currentSecretRef
				} else if err := h.secrets.DeleteRefContextWithDB(ctx, tx, currentSecretRef, resource); err != nil {
					return result, err
				}
			}
			route.AuthConfig.ExternalOIDC.ClientSecretRef = newRef
		} else {
			// 安全约束：issuerUrl 或 clientId 发生变更时严禁复用既有 clientSecretRef，防止开发者把已存密钥外泄到受控 IdP。
			if !sameExternalOIDCIdentity(currentExt, route.AuthConfig.ExternalOIDC) || !secret.HasValue(currentSecretRef) {
				return result, errExternalOIDCSecretMissing
			}
			route.AuthConfig.ExternalOIDC.ClientSecretRef = currentSecretRef
		}
		route.AuthConfig = model.SanitizeGatewayRouteAuthConfigForResponse(route.AuthConfig)
		route.AuthConfigJSON = model.EncodeGatewayRouteAuthConfig(route.AuthConfig)
		return result, nil
	}
	if currentSecretRef != "" {
		if deferDeleteStale {
			result.staleSecretRef = currentSecretRef
		} else if err := h.secrets.DeleteRefContextWithDB(ctx, tx, currentSecretRef, resource); err != nil {
			return result, err
		}
	}
	return result, nil
}

// createGatewayRouteAndEnqueue 在事务内持久化路由并投递网关生效任务；若入队失败，自动按 generation 补偿回滚，避免 DB 与 K8s 长期漂移。
func (h *Handlers) createGatewayRouteAndEnqueue(
	ctx context.Context,
	db *gorm.DB,
	route *model.GatewayRoute,
	actorID string,
) (bool, error) {
	desiredEnabled := route.Enabled
	now := time.Now().UTC().Truncate(time.Microsecond)
	route.CreatedAt = now
	route.UpdatedAt = now

	var secretSync externalOIDCSecretSyncResult
	if err := persistGatewayRouteForTarget(db, func(tx *gorm.DB) error {
		var syncErr error
		secretSync, syncErr = h.syncExternalOIDCSecretLockedTx(ctx, tx, route, nil, actorID, false)
		if syncErr != nil {
			return syncErr
		}
		if err := tx.Create(route).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).UpdateColumn("updated_at", now).Error; err != nil {
			return err
		}
		route.UpdatedAt = now
		if !desiredEnabled && route.Enabled {
			if err := tx.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).UpdateColumn("enabled", false).Error; err != nil {
				return err
			}
			route.Enabled = false
		}
		return nil
	}, route.DeploymentTargetID); err != nil {
		return false, err
	}

	enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	enqueued := h.enqueueGatewayApply(enqueueCtx, *route, actorID)
	cancel()
	if enqueued {
		return true, nil
	}

	// 入队失败：仅当尚未被并发更新覆盖时回滚新建路由与刚写入的外部 OIDC 密钥。
	compCtx, compCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer compCancel()
	superseded := false
	compErr := db.WithContext(compCtx).Transaction(func(tx *gorm.DB) error {
		var current model.GatewayRoute
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "updated_at").
			First(&current, "id = ?", route.ID).Error; err != nil {
			return err
		}
		if !current.UpdatedAt.UTC().Truncate(time.Microsecond).Equal(now) {
			superseded = true
			return nil
		}
		if err := tx.Where("id = ?", route.ID).Delete(&model.GatewayRoute{}).Error; err != nil {
			return err
		}
		if secretSync.createdSecretRef != "" {
			return h.secrets.DeleteRefContextWithDB(compCtx, tx, secretSync.createdSecretRef, externalOIDCSecretResource(route.ID))
		}
		return nil
	})
	if compErr == nil && superseded {
		return true, nil
	}
	return false, nil
}

// updateGatewayRouteAndEnqueue 在路由级互斥锁 + 行锁事务内校验 delete_status、单调递增 updated_at、同步外部 OIDC 密钥并撤销失效会话；
// 若入队失败，自动按 generation 补偿回滚至锁定前快照，避免数据库显示已加固/停用但集群仍处于旧状态，同时与凭据增删串行避免交叉回滚漂移。
func (h *Handlers) updateGatewayRouteAndEnqueue(
	ctx context.Context,
	db *gorm.DB,
	route *model.GatewayRoute,
	actorID string,
) (previous model.GatewayRoute, enqueued bool, err error) {
	var lockedPrevious model.GatewayRoute
	var secretSync externalOIDCSecretSyncResult
	var committedUpdatedAt time.Time

	lockErr := withGatewayRouteCredentialLock(ctx, db, route.ID, func() error {
		if txErr := persistGatewayRouteForTarget(db, func(tx *gorm.DB) error {
			var current model.GatewayRoute
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&current, "id = ?", route.ID).Error; err != nil {
				return err
			}
			if !gatewayRouteDeleteStatusMutable(current.DeleteStatus) {
				return errGatewayRouteDeleting
			}
			lockedPrevious = current
			var syncErr error
			secretSync, syncErr = h.syncExternalOIDCSecretLockedTx(ctx, tx, route, &current, actorID, true)
			if syncErr != nil {
				return syncErr
			}
			now := time.Now().UTC().Truncate(time.Microsecond)
			committedUpdatedAt = monotonicRouteUpdatedAt(now, current.UpdatedAt)
			route.UpdatedAt = committedUpdatedAt
			if err := tx.Omit("delete_status", "delete_message", "delete_started_at", "delete_finished_at", "deleted_at").Save(route).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).UpdateColumn("updated_at", committedUpdatedAt).Error; err != nil {
				return err
			}
			route.UpdatedAt = committedUpdatedAt
			if shouldRevokeGatewaySSOSessions(lockedPrevious, *route) {
				if err := revokeGatewayRouteSSOSessionsTx(tx, route.ID, now); err != nil {
					return err
				}
			}
			return nil
		}, route.DeploymentTargetID); txErr != nil {
			return txErr
		}

		enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		enqueued = h.enqueueGatewayApply(enqueueCtx, *route, actorID)
		cancel()
		if enqueued {
			if secretSync.staleSecretRef != "" {
				cleanCtx, cleanCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = h.secrets.DeleteRefContextWithDB(cleanCtx, db.WithContext(cleanCtx), secretSync.staleSecretRef, externalOIDCSecretResource(route.ID))
				cleanCancel()
			}
			return nil
		}

		// 入队失败：仅当尚未被并发更新覆盖时回滚路由至锁定前快照，并清理新写入的外部 OIDC 密钥（保留原密钥引用）。
		// 若并发 DeleteGatewayRoute 已将路由标记为删除中，明确返回 errGatewayRouteDeleting，绝不伪造 200 成功。
		compCtx, compCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer compCancel()
		superseded := false
		deleting := false
		runCompTx := func(tx *gorm.DB) error {
			var current model.GatewayRoute
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Select("id", "delete_status", "updated_at").
				First(&current, "id = ?", route.ID).Error; err != nil {
				return err
			}
			if !gatewayRouteDeleteStatusMutable(current.DeleteStatus) {
				deleting = true
				return nil
			}
			if !current.UpdatedAt.UTC().Truncate(time.Microsecond).Equal(committedUpdatedAt) {
				superseded = true
				return nil
			}
			restored := lockedPrevious
			restoredUpdatedAt := monotonicRouteUpdatedAt(time.Now().UTC(), current.UpdatedAt)
			restored.UpdatedAt = restoredUpdatedAt
			if err := tx.Omit("delete_status", "delete_message", "delete_started_at", "delete_finished_at", "deleted_at").Save(&restored).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.GatewayRoute{}).Where("id = ?", route.ID).UpdateColumn("updated_at", restoredUpdatedAt).Error; err != nil {
				return err
			}
			if secretSync.createdSecretRef != "" {
				return h.secrets.DeleteRefContextWithDB(compCtx, tx, secretSync.createdSecretRef, externalOIDCSecretResource(route.ID))
			}
			return nil
		}
		var compErr error
		if lockedPrevious.DeploymentTargetID != route.DeploymentTargetID {
			compErr = persistGatewayRouteForTarget(db.WithContext(compCtx), runCompTx, lockedPrevious.DeploymentTargetID)
		} else {
			compErr = db.WithContext(compCtx).Transaction(runCompTx)
		}
		if compErr == nil && deleting {
			if secretSync.staleSecretRef != "" {
				cleanCtx, cleanCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = h.secrets.DeleteRefContextWithDB(cleanCtx, db.WithContext(cleanCtx), secretSync.staleSecretRef, externalOIDCSecretResource(route.ID))
				cleanCancel()
			}
			return errGatewayRouteDeleting
		}
		if compErr == nil && superseded {
			if secretSync.staleSecretRef != "" {
				cleanCtx, cleanCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_ = h.secrets.DeleteRefContextWithDB(cleanCtx, db.WithContext(cleanCtx), secretSync.staleSecretRef, externalOIDCSecretResource(route.ID))
				cleanCancel()
			}
			enqueued = true
			return nil
		}
		enqueued = false
		return nil
	})
	if lockErr != nil {
		return model.GatewayRoute{}, false, lockErr
	}
	return lockedPrevious, enqueued, nil
}

func normalizeGatewayAuthBypassPaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if len(trimmed) > maxGatewayAuthBypassPathLen {
			return nil, fmt.Errorf("bypass path %q exceeds %d characters", trimmed, maxGatewayAuthBypassPathLen)
		}
		if strings.HasPrefix(trimmed, "~") {
			pattern := trimmed[1:]
			if pattern == "" || strings.ContainsAny(pattern, " \t\r\n\x00") || containsControlRune(pattern) {
				return nil, fmt.Errorf("bypass path regex %q is invalid", trimmed)
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("bypass path regex %q failed to compile: %w", trimmed, err)
			}
			// 禁止正则匹配根路径或内置 /.luna-auth 端点，防止误配导致整站免鉴权或绕过认证回调。
			if re.MatchString("/") ||
				re.MatchString("/.luna-auth") ||
				re.MatchString("/.luna-auth/callback") ||
				re.MatchString("/.luna-auth/login") ||
				re.MatchString("/.luna-auth/logout") ||
				re.MatchString("/.luna-auth/oidc/callback") {
				return nil, fmt.Errorf("bypass path regex %q must not match / or /.luna-auth", trimmed)
			}
			if !seen[trimmed] {
				seen[trimmed] = true
				out = append(out, trimmed)
			}
			continue
		}
		if !strings.HasPrefix(trimmed, "/") {
			return nil, fmt.Errorf("bypass path %q must start with / or ~", trimmed)
		}
		if trimmed == "/" {
			return nil, fmt.Errorf("bypass path cannot be root /")
		}
		if strings.ContainsAny(trimmed, " \t\r\n?#\\") {
			return nil, fmt.Errorf("bypass path %q contains invalid characters", trimmed)
		}
		lower := strings.ToLower(trimmed)
		if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
			return nil, fmt.Errorf("bypass path %q must not contain encoded traversal sequences", trimmed)
		}
		for _, seg := range strings.Split(trimmed, "/") {
			if seg == "." || seg == ".." {
				return nil, fmt.Errorf("bypass path %q must not contain dot segments", trimmed)
			}
		}
		if isLunaAuthPath(trimmed) {
			return nil, fmt.Errorf("bypass path %q cannot overlap /.luna-auth", trimmed)
		}
		if !seen[trimmed] {
			seen[trimmed] = true
			out = append(out, trimmed)
		}
	}
	if len(out) > maxGatewayAuthBypassPaths {
		return nil, fmt.Errorf("at most %d bypass paths are allowed", maxGatewayAuthBypassPaths)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func normalizeGatewayRouteRateLimit(raw *model.GatewayRouteRateLimit, cluster model.RuntimeCluster) (*model.GatewayRouteRateLimit, string, string) {
	if raw == nil {
		return nil, "", ""
	}
	gatewayClass := strings.TrimSpace(cluster.GatewayClassName)
	if _, ok := kubeprovider.ResolveGatewayAuthAdapter(gatewayClass); !ok {
		return nil, "gateway_route.rate_limit_unsupported", fmt.Sprintf("gateway rate limiting is not supported for GatewayClass %q", gatewayClass)
	}
	if raw.Average < 1 || raw.Average > maxGatewayRateLimitValue {
		return nil, "gateway_route.rate_limit_invalid", fmt.Sprintf("rateLimit.average must be between 1 and %d", maxGatewayRateLimitValue)
	}
	burst := raw.Burst
	if burst == 0 {
		burst = raw.Average
	}
	if burst < 1 || burst > maxGatewayRateLimitValue {
		return nil, "gateway_route.rate_limit_invalid", fmt.Sprintf("rateLimit.burst must be between 1 and %d", maxGatewayRateLimitValue)
	}
	period := strings.TrimSpace(raw.Period)
	if period == "" {
		period = "1s"
	}
	switch period {
	case "1s", "10s", "1m", "1h":
	default:
		return nil, "gateway_route.rate_limit_invalid", "rateLimit.period must be one of 1s, 10s, 1m, 1h"
	}
	return &model.GatewayRouteRateLimit{
		Average: raw.Average,
		Burst:   burst,
		Period:  period,
	}, "", ""
}

func validateGatewayRouteAuthForCluster(ctx *gin.Context, authMode string, cluster model.RuntimeCluster, publicBaseURL string) bool {
	if authMode == model.GatewayRouteAuthModeNone {
		return true
	}
	gatewayClass := strings.TrimSpace(cluster.GatewayClassName)
	if gatewayClass == "" {
		gatewayClass = "traefik"
	}
	if _, ok := kubeprovider.ResolveGatewayAuthAdapter(gatewayClass); !ok {
		writeErrorCode(
			ctx,
			http.StatusBadRequest,
			"gateway_route.auth_adapter_unsupported",
			fmt.Sprintf("GatewayClass %s does not support gateway route authentication", gatewayClass),
		)
		return false
	}
	if authMode == model.GatewayRouteAuthModeBearer ||
		authMode == model.GatewayRouteAuthModePlatformSSO ||
		authMode == model.GatewayRouteAuthModeExternalOIDC {
		if firstNonEmpty(cluster.GatewayForwardAuthBaseURL, publicBaseURL) == "" {
			writeErrorCode(
				ctx,
				http.StatusBadRequest,
				"gateway_route.forward_auth_url_missing",
				"forward auth base URL is not configured (set cluster gatewayForwardAuthBaseUrl or PUBLIC_BASE_URL)",
			)
			return false
		}
	}
	if authMode == model.GatewayRouteAuthModePlatformSSO && strings.TrimSpace(publicBaseURL) == "" {
		writeErrorCode(
			ctx,
			http.StatusBadRequest,
			"gateway_route.sso_public_base_url_missing",
			"PUBLIC_BASE_URL must be configured to enable platform SSO",
		)
		return false
	}
	return true
}

func (h *Handlers) populateGatewayRouteAuthCounts(ctx context.Context, routes []model.GatewayRoute) {
	if len(routes) == 0 {
		return
	}
	routeIDs := make([]string, 0, len(routes))
	for i := range routes {
		routes[i].AuthMode = kubeprovider.NormalizeGatewayAuthMode(routes[i].AuthMode)
		routes[i].AuthConfig = model.DecodeGatewayRouteAuthConfig(routes[i].AuthConfigJSON)
		routes[i].RateLimit = model.DecodeGatewayRouteRateLimit(routes[i].RateLimitJSON)
		if strings.TrimSpace(routes[i].ID) != "" {
			routeIDs = append(routeIDs, routes[i].ID)
		}
	}
	if len(routeIDs) == 0 {
		return
	}
	type countRow struct {
		RouteID string
		Kind    string
		Total   int64
	}
	var rows []countRow
	now := time.Now().UTC()
	if err := h.host.DBWithContext(ctx).
		Model(&model.GatewayRouteAuthCredential{}).
		Select("route_id, kind, COUNT(*) AS total").
		Where("route_id IN ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", routeIDs, now).
		Group("route_id, kind").
		Scan(&rows).Error; err != nil {
		return
	}
	countsByRouteKind := make(map[string]map[string]int64, len(rows))
	for _, row := range rows {
		if countsByRouteKind[row.RouteID] == nil {
			countsByRouteKind[row.RouteID] = map[string]int64{}
		}
		countsByRouteKind[row.RouteID][row.Kind] = row.Total
	}
	for i := range routes {
		switch routes[i].AuthMode {
		case model.GatewayRouteAuthModeBasic:
			routes[i].AuthCredentialCount = countsByRouteKind[routes[i].ID][model.GatewayRouteAuthCredentialKindBasicUser]
		case model.GatewayRouteAuthModeBearer, model.GatewayRouteAuthModePlatformSSO, model.GatewayRouteAuthModeExternalOIDC:
			routes[i].AuthCredentialCount = countsByRouteKind[routes[i].ID][model.GatewayRouteAuthCredentialKindBearerToken]
		default:
			routes[i].AuthCredentialCount = 0
		}
	}
}

func (h *Handlers) ListGatewayRouteAuthCredentials(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayRead); !ok {
		return
	}
	route, ok := h.findGatewayRoute(ctx)
	if !ok {
		return
	}
	query := h.host.DBFor(ctx).
		Where("route_id = ? AND project_id = ? AND revoked_at IS NULL", route.ID, route.ProjectID)
	if kind := strings.ToLower(strings.TrimSpace(ctx.Query("kind"))); kind != "" {
		if kind != model.GatewayRouteAuthCredentialKindBasicUser && kind != model.GatewayRouteAuthCredentialKindBearerToken {
			writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.auth_credential_kind_invalid", "unsupported gateway auth credential kind")
			return
		}
		query = query.Where("kind = ?", kind)
	}
	var items []model.GatewayRouteAuthCredential
	if err := query.Order("created_at DESC, id DESC").Find(&items).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, items)
}

func (h *Handlers) CreateGatewayRouteAuthCredential(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayManage)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	route, ok := h.findGatewayRoute(ctx)
	if !ok {
		return
	}
	if !h.host.EnsureGatewayRouteCanMutate(ctx, route) {
		return
	}

	var input GatewayRouteAuthCredentialInput
	if !bindJSON(ctx, &input) {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if kind == "" {
		kind = model.GatewayRouteAuthCredentialKindBasicUser
	}
	if kind != model.GatewayRouteAuthCredentialKindBasicUser && kind != model.GatewayRouteAuthCredentialKindBearerToken {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.auth_credential_kind_invalid", "unsupported gateway auth credential kind")
		return
	}

	name := strings.TrimSpace(input.Name)
	var secretHash string
	var tokenPrefix string
	var plainToken string
	var expiresAt *time.Time

	switch kind {
	case model.GatewayRouteAuthCredentialKindBasicUser:
		if !basicAuthUsernamePattern.MatchString(name) || strings.HasPrefix(strings.ToLower(name), "__luna_") {
			writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.auth_credential_name_invalid", "basic auth username must match ^[a-zA-Z0-9._@-]{1,64}$ and must not start with __luna_")
			return
		}
		if strings.TrimSpace(input.Password) == "" || len(input.Password) < 8 || len(input.Password) > 72 {
			writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.auth_credential_password_invalid", "basic auth password must be 8 to 72 bytes")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			writeError(ctx, http.StatusInternalServerError, err.Error())
			return
		}
		secretHash = string(hash)

	case model.GatewayRouteAuthCredentialKindBearerToken:
		if !validBearerTokenLabel(name) {
			writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.auth_bearer_name_invalid", "bearer token name must be 1 to 64 printable characters")
			return
		}
		if input.ExpiresInDays != nil {
			days := *input.ExpiresInDays
			if days < 0 || days > maxBearerTokenExpiryDays {
				writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.auth_credential_expiry_invalid", fmt.Sprintf("expiresInDays must be between 0 and %d", maxBearerTokenExpiryDays))
				return
			}
			if days > 0 {
				exp := time.Now().UTC().Truncate(time.Microsecond).Add(time.Duration(days) * 24 * time.Hour)
				expiresAt = &exp
			}
		}
		plainToken = h.mintGatewayBearerToken(route.ID)
		tokenPrefix = plainToken[:12]
		secretHash = transportapi.HashToken(plainToken)
	}

	var cred model.GatewayRouteAuthCredential
	var lockedRoute model.GatewayRoute
	var syncUpdatedAt time.Time
	shouldSync := false
	enqueueFailed := false

	err := withGatewayRouteCredentialLock(ctx.Request.Context(), h.host.DBFor(ctx), route.ID, func() error {
		if txErr := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&lockedRoute, "id = ? AND project_id = ?", route.ID, project.ID).Error; err != nil {
				return err
			}
			if !gatewayRouteDeleteStatusMutable(lockedRoute.DeleteStatus) {
				return errGatewayRouteDeleting
			}

			var existingCount int64
			if err := tx.Model(&model.GatewayRouteAuthCredential{}).
				Where("route_id = ? AND kind = ? AND name = ? AND revoked_at IS NULL", lockedRoute.ID, kind, name).
				Count(&existingCount).Error; err != nil {
				return err
			}
			if existingCount > 0 {
				return errGatewayAuthCredentialExists
			}

			now := time.Now().UTC().Truncate(time.Microsecond)
			cred = model.GatewayRouteAuthCredential{
				ID:          id.New("gwac"),
				RouteID:     lockedRoute.ID,
				ProjectID:   project.ID,
				Kind:        kind,
				Name:        name,
				SecretHash:  secretHash,
				TokenPrefix: tokenPrefix,
				ExpiresAt:   expiresAt,
				CreatedBy:   user.ID,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if err := tx.Create(&cred).Error; err != nil {
				if isGatewayAuthCredentialUniqueViolation(err) {
					return errGatewayAuthCredentialExists
				}
				return err
			}

			shouldSync = kind == model.GatewayRouteAuthCredentialKindBasicUser &&
				lockedRoute.Enabled &&
				kubeprovider.NormalizeGatewayAuthMode(lockedRoute.AuthMode) == model.GatewayRouteAuthModeBasic
			if shouldSync {
				syncUpdatedAt = monotonicRouteUpdatedAt(now, lockedRoute.UpdatedAt)
				lockedRoute.UpdatedAt = syncUpdatedAt
				if err := tx.Model(&model.GatewayRoute{}).Where("id = ?", lockedRoute.ID).Update("updated_at", syncUpdatedAt).Error; err != nil {
					return err
				}
			}
			return nil
		}); txErr != nil {
			return txErr
		}

		if shouldSync {
			enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 5*time.Second)
			enqueued := h.enqueueGatewayApply(enqueueCtx, lockedRoute, user.ID)
			cancel()
			if !enqueued {
				compCtx, compCancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 5*time.Second)
				defer compCancel()
				superseded := false
				compErr := h.host.DBWithContext(compCtx).Transaction(func(tx *gorm.DB) error {
					var current model.GatewayRoute
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Select("id", "updated_at").
						First(&current, "id = ?", lockedRoute.ID).Error; err != nil {
						return err
					}
					if !current.UpdatedAt.UTC().Truncate(time.Microsecond).Equal(syncUpdatedAt.UTC().Truncate(time.Microsecond)) {
						// 已有并发路由更新推进了 generation，后续任务已包含当前凭据，保留记录避免幽灵凭据。
						superseded = true
						return nil
					}
					if err := tx.Where("id = ? AND route_id = ?", cred.ID, lockedRoute.ID).Delete(&model.GatewayRouteAuthCredential{}).Error; err != nil {
						return err
					}
					nextUpdatedAt := monotonicRouteUpdatedAt(time.Now().UTC(), current.UpdatedAt)
					return tx.Model(&model.GatewayRoute{}).
						Where("id = ?", lockedRoute.ID).
						Update("updated_at", nextUpdatedAt).Error
				})
				if compErr != nil || !superseded {
					enqueueFailed = true
					h.host.AuditWithContext(user.ID, "gateway_route.auth_credential.create", lockedRoute.ID, false, "gateway_apply_enqueue_failed", compCtx)
					return nil
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(ctx, http.StatusNotFound, "gateway route not found")
			return
		}
		if errors.Is(err, errGatewayRouteDeleting) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.delete_in_progress", "访问入口正在删除中，无法修改访问凭据")
			return
		}
		if errors.Is(err, errGatewayAuthCredentialExists) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.auth_credential_exists", "an active credential with this name already exists on the route")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if enqueueFailed {
		writeError(ctx, http.StatusServiceUnavailable, "网关任务投递失败，请稍后重试")
		return
	}

	cred.PlainToken = plainToken
	h.host.AuditWithContext(user.ID, "gateway_route.auth_credential.create", lockedRoute.ID, true, fmt.Sprintf("credential=%s kind=%s", cred.ID, cred.Kind), ctx.Request.Context())
	ctx.JSON(http.StatusCreated, cred)
}

func (h *Handlers) DeleteGatewayRouteAuthCredential(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayManage)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	route, ok := h.findGatewayRoute(ctx)
	if !ok {
		return
	}
	if !h.host.EnsureGatewayRouteCanMutate(ctx, route) {
		return
	}

	credID := strings.TrimSpace(ctx.Param("credentialId"))
	var cred model.GatewayRouteAuthCredential
	var lockedRoute model.GatewayRoute
	var syncUpdatedAt time.Time
	var revokedAt time.Time
	shouldSync := false
	enqueueFailed := false

	err := withGatewayRouteCredentialLock(ctx.Request.Context(), h.host.DBFor(ctx), route.ID, func() error {
		if txErr := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				First(&lockedRoute, "id = ? AND project_id = ?", route.ID, project.ID).Error; err != nil {
				return err
			}
			if !gatewayRouteDeleteStatusMutable(lockedRoute.DeleteStatus) {
				return errGatewayRouteDeleting
			}
			if err := tx.First(&cred, "id = ? AND route_id = ? AND project_id = ? AND revoked_at IS NULL", credID, lockedRoute.ID, project.ID).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return errGatewayAuthCredentialNotFound
				}
				return err
			}

			now := time.Now().UTC().Truncate(time.Microsecond)
			revokedAt = now
			if err := tx.Model(&model.GatewayRouteAuthCredential{}).
				Where("id = ? AND route_id = ? AND revoked_at IS NULL", cred.ID, lockedRoute.ID).
				Updates(map[string]any{
					"revoked_at": &revokedAt,
					"updated_at": now,
				}).Error; err != nil {
				return err
			}

			shouldSync = cred.Kind == model.GatewayRouteAuthCredentialKindBasicUser &&
				lockedRoute.Enabled &&
				kubeprovider.NormalizeGatewayAuthMode(lockedRoute.AuthMode) == model.GatewayRouteAuthModeBasic
			if shouldSync {
				syncUpdatedAt = monotonicRouteUpdatedAt(now, lockedRoute.UpdatedAt)
				lockedRoute.UpdatedAt = syncUpdatedAt
				if err := tx.Model(&model.GatewayRoute{}).Where("id = ?", lockedRoute.ID).Update("updated_at", syncUpdatedAt).Error; err != nil {
					return err
				}
			}
			return nil
		}); txErr != nil {
			return txErr
		}

		if shouldSync {
			enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 5*time.Second)
			enqueued := h.enqueueGatewayApply(enqueueCtx, lockedRoute, user.ID)
			cancel()
			if !enqueued {
				compCtx, compCancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 5*time.Second)
				defer compCancel()
				superseded := false
				compErr := h.host.DBWithContext(compCtx).Transaction(func(tx *gorm.DB) error {
					var current model.GatewayRoute
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Select("id", "updated_at").
						First(&current, "id = ?", lockedRoute.ID).Error; err != nil {
						return err
					}
					if !current.UpdatedAt.UTC().Truncate(time.Microsecond).Equal(syncUpdatedAt.UTC().Truncate(time.Microsecond)) {
						// 已有并发路由更新推进了 generation，后续任务已包含吊销状态，不再回滚撤销标记。
						superseded = true
						return nil
					}
					if err := tx.Model(&model.GatewayRouteAuthCredential{}).
						Where("id = ? AND route_id = ? AND revoked_at = ?", cred.ID, lockedRoute.ID, revokedAt).
						Update("revoked_at", nil).Error; err != nil {
						return err
					}
					nextUpdatedAt := monotonicRouteUpdatedAt(time.Now().UTC(), current.UpdatedAt)
					return tx.Model(&model.GatewayRoute{}).
						Where("id = ?", lockedRoute.ID).
						Update("updated_at", nextUpdatedAt).Error
				})
				if compErr != nil || !superseded {
					enqueueFailed = true
					h.host.AuditWithContext(user.ID, "gateway_route.auth_credential.delete", lockedRoute.ID, false, "gateway_apply_enqueue_failed", compCtx)
					return nil
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(ctx, http.StatusNotFound, "gateway route not found")
			return
		}
		if errors.Is(err, errGatewayRouteDeleting) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.delete_in_progress", "访问入口正在删除中，无法修改访问凭据")
			return
		}
		if errors.Is(err, errGatewayAuthCredentialNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "gateway_route.auth_credential_not_found", "gateway route auth credential not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if enqueueFailed {
		writeError(ctx, http.StatusServiceUnavailable, "网关任务投递失败，请稍后重试")
		return
	}

	h.host.AuditWithContext(user.ID, "gateway_route.auth_credential.delete", lockedRoute.ID, true, fmt.Sprintf("credential=%s kind=%s", cred.ID, cred.Kind), ctx.Request.Context())
	ctx.Status(http.StatusNoContent)
}

func validBearerTokenLabel(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 64 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func shouldRevokeGatewaySSOSessions(prev, next model.GatewayRoute) bool {
	prevMode := kubeprovider.NormalizeGatewayAuthMode(prev.AuthMode)
	nextMode := kubeprovider.NormalizeGatewayAuthMode(next.AuthMode)
	if prevMode != model.GatewayRouteAuthModePlatformSSO && prevMode != model.GatewayRouteAuthModeExternalOIDC {
		return false
	}
	if prevMode != nextMode {
		return true
	}
	if !next.Enabled {
		return true
	}
	if !strings.EqualFold(strings.TrimSpace(prev.Host), strings.TrimSpace(next.Host)) {
		return true
	}
	prevCfg := model.DecodeGatewayRouteAuthConfig(prev.AuthConfigJSON)
	nextCfg := model.DecodeGatewayRouteAuthConfig(next.AuthConfigJSON)
	if prevMode == model.GatewayRouteAuthModePlatformSSO {
		return strings.TrimSpace(prevCfg.SSOScope) != strings.TrimSpace(nextCfg.SSOScope)
	}
	// external_oidc：issuerUrl / clientId 变更、clientSecret 轮换，或 group 白名单策略变更时立即撤销存量会话。
	if !sameExternalOIDCIdentity(prevCfg.ExternalOIDC, nextCfg.ExternalOIDC) {
		return true
	}
	if !sameExternalOIDCGroupPolicy(prevCfg.ExternalOIDC, nextCfg.ExternalOIDC) {
		return true
	}
	prevRef := ""
	nextRef := ""
	if prevCfg.ExternalOIDC != nil {
		prevRef = strings.TrimSpace(prevCfg.ExternalOIDC.ClientSecretRef)
	}
	if nextCfg.ExternalOIDC != nil {
		nextRef = strings.TrimSpace(nextCfg.ExternalOIDC.ClientSecretRef)
	}
	return prevRef != nextRef
}

func revokeGatewayRouteSSOSessionsTx(tx *gorm.DB, routeID string, now time.Time) error {
	if err := tx.Model(&model.GatewayAuthSession{}).
		Where("route_id = ? AND revoked_at IS NULL", routeID).
		Update("revoked_at", &now).Error; err != nil {
		return err
	}
	return tx.Where("route_id = ?", routeID).Delete(&model.GatewayAuthCode{}).Error
}

var gatewayRouteCredentialLocks sync.Map

func withGatewayRouteCredentialLock(ctx context.Context, db *gorm.DB, routeID string, fn func() error) error {
	trimmed := strings.TrimSpace(routeID)
	if trimmed == "" {
		return fn()
	}
	lockAny, _ := gatewayRouteCredentialLocks.LoadOrStore(trimmed, &sync.Mutex{})
	mu := lockAny.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	if db != nil && db.Dialector != nil && db.Dialector.Name() == "postgres" {
		sqlDB, err := db.DB()
		if err != nil {
			return err
		}
		conn, err := sqlDB.Conn(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		lockKey := "gateway_route_cred:" + trimmed
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(hashtext($1))", lockKey); err != nil {
			return err
		}
		defer func() {
			unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock(hashtext($1))", lockKey)
		}()
	}
	return fn()
}

func gatewayRouteDeleteStatusMutable(status string) bool {
	trimmed := strings.TrimSpace(status)
	return trimmed == "" || trimmed == "active"
}

func monotonicRouteUpdatedAt(now, previous time.Time) time.Time {
	nowUTC := now.UTC().Truncate(time.Microsecond)
	prevUTC := previous.UTC().Truncate(time.Microsecond)
	if !nowUTC.After(prevUTC) {
		return prevUTC.Add(time.Microsecond)
	}
	return nowUTC
}

func isGatewayAuthCredentialUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "unique constraint")
}

var (
	errGatewayAuthCredentialExists   = errors.New("gateway auth credential already exists")
	errGatewayAuthCredentialNotFound = errors.New("gateway auth credential not found")
	errGatewayRouteDeleting          = errors.New("gateway route is deleting")
)
