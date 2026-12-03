package gatewayapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/externalcert"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/observation"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type PlatformExternalCertSettingsInput struct {
	TimeoutSeconds       *int   `json:"timeoutSeconds"`
	CooldownSeconds      *int   `json:"cooldownSeconds"`
	ForceCooldownSeconds *int   `json:"forceCooldownSeconds"`
	BaseURL              string `json:"baseUrl"`
	SigningSecret        string `json:"signingSecret"`
	Enabled              bool   `json:"enabled"`
	ClearSigningSecret   bool   `json:"clearSigningSecret"`
}

type PlatformExternalCertSettingsResponse struct {
	BaseURL              string `json:"baseUrl"`
	TimeoutSeconds       int    `json:"timeoutSeconds"`
	CooldownSeconds      int    `json:"cooldownSeconds"`
	ForceCooldownSeconds int    `json:"forceCooldownSeconds"`
	Enabled              bool   `json:"enabled"`
	SigningSecretSet     bool   `json:"signingSecretSet"`
}

type triggerExternalCertInput struct {
	Force bool `json:"force"`
}

const platformExternalCertSecretResource = "platform_external_cert_settings:" + externalcert.SettingsID + ":signing_secret"

func PlatformExternalCertSettingsResponseFor(settings model.PlatformExternalCertSettings) PlatformExternalCertSettingsResponse {
	normalized := externalcert.NormalizePlatformSettings(settings)
	return PlatformExternalCertSettingsResponse{
		Enabled:              normalized.Enabled,
		BaseURL:              normalized.BaseURL,
		SigningSecretSet:     strings.TrimSpace(normalized.SigningSecretRef) != "",
		TimeoutSeconds:       normalized.TimeoutSeconds,
		CooldownSeconds:      normalized.CooldownSeconds,
		ForceCooldownSeconds: normalized.ForceCooldownSeconds,
	}
}

func PlatformExternalCertSettingsFromInput(existing model.PlatformExternalCertSettings, input PlatformExternalCertSettingsInput) (model.PlatformExternalCertSettings, string) {
	next := externalcert.NormalizePlatformSettings(existing)
	next.Enabled = input.Enabled
	next.BaseURL = externalcert.NormalizeBaseURL(input.BaseURL)
	if input.TimeoutSeconds != nil {
		next.TimeoutSeconds = *input.TimeoutSeconds
	}
	if input.CooldownSeconds != nil {
		next.CooldownSeconds = *input.CooldownSeconds
	}
	if input.ForceCooldownSeconds != nil {
		next.ForceCooldownSeconds = *input.ForceCooldownSeconds
	}
	if input.ClearSigningSecret {
		next.SigningSecretRef = ""
	}
	return next, strings.TrimSpace(input.SigningSecret)
}

func (h *Handlers) GetPlatformExternalCertSettings(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !authz.IsPlatformAdmin(user.Role) {
		writeErrorCode(ctx, http.StatusForbidden, "auth.forbidden", "platform admin role required")
		return
	}
	settings, err := externalcert.GetPlatformSettings(ctx.Request.Context(), h.host.DBFor(ctx))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "external_cert.settings_load_failed", "failed to load external certificate settings")
		return
	}
	ctx.JSON(http.StatusOK, PlatformExternalCertSettingsResponseFor(settings))
}

func (h *Handlers) UpdatePlatformExternalCertSettings(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !authz.IsPlatformAdmin(user.Role) {
		writeErrorCode(ctx, http.StatusForbidden, "auth.forbidden", "platform admin role required")
		return
	}
	var input PlatformExternalCertSettingsInput
	if !bindJSON(ctx, &input) {
		return
	}
	existing, err := externalcert.GetPlatformSettings(ctx.Request.Context(), h.host.DBFor(ctx))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "external_cert.settings_load_failed", "failed to load external certificate settings")
		return
	}
	next, rawSecret := PlatformExternalCertSettingsFromInput(existing, input)
	if err := externalcert.ValidatePlatformSettings(next); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "external_cert.settings_invalid", err.Error())
		return
	}
	if rawSecret != "" && !h.secrets.Available() {
		writeErrorCode(ctx, http.StatusInternalServerError, "external_cert.secret_store_failed", "secret store is unavailable")
		return
	}

	var saved model.PlatformExternalCertSettings
	if err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		oldRef := strings.TrimSpace(existing.SigningSecretRef)
		if input.ClearSigningSecret {
			if oldRef != "" {
				if delErr := h.secrets.DeleteRefContextWithDB(ctx.Request.Context(), tx, oldRef, platformExternalCertSecretResource); delErr != nil {
					return delErr
				}
			}
			next.SigningSecretRef = ""
		} else if rawSecret != "" {
			newRef, storeErr := h.secrets.StoreContextWithDB(ctx.Request.Context(), tx, rawSecret, user.ID, platformExternalCertSecretResource)
			if storeErr != nil {
				return storeErr
			}
			if oldRef != "" && oldRef != newRef {
				if delErr := h.secrets.DeleteRefContextWithDB(ctx.Request.Context(), tx, oldRef, platformExternalCertSecretResource); delErr != nil {
					return delErr
				}
			}
			next.SigningSecretRef = newRef
		}
		var saveErr error
		saved, saveErr = externalcert.SavePlatformSettings(ctx.Request.Context(), tx, next)
		return saveErr
	}); err != nil {
		slog.WarnContext(ctx.Request.Context(), "failed to save platform external cert settings", "error", err.Error())
		writeErrorCode(ctx, http.StatusInternalServerError, "external_cert.settings_update_failed", "failed to save external certificate settings")
		return
	}
	h.host.AuditWithContext(user.ID, "external_cert.settings.update", saved.ID, true, "external cert settings updated", ctx.Request.Context())
	ctx.JSON(http.StatusOK, PlatformExternalCertSettingsResponseFor(saved))
}

func (h *Handlers) TestPlatformExternalCertSettings(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	if !authz.IsPlatformAdmin(user.Role) {
		writeErrorCode(ctx, http.StatusForbidden, "auth.forbidden", "platform admin role required")
		return
	}
	settings, err := externalcert.GetPlatformSettings(ctx.Request.Context(), h.host.DBFor(ctx))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "external_cert.settings_load_failed", "failed to load external certificate settings")
		return
	}
	if strings.TrimSpace(settings.BaseURL) == "" {
		writeErrorCode(ctx, http.StatusBadRequest, "external_cert.not_configured", "external cert bridge baseUrl is not configured")
		return
	}
	signingSecret := ""
	if h.secrets.Available() && strings.TrimSpace(settings.SigningSecretRef) != "" {
		signingSecret = strings.TrimSpace(h.secrets.ResolveContext(ctx.Request.Context(), settings.SigningSecretRef))
	}
	cfg := externalcert.EffectiveConfig{
		Scope:         externalcert.ScopePlatform,
		BaseURL:       settings.BaseURL,
		SigningSecret: signingSecret,
		Timeout:       time.Duration(settings.TimeoutSeconds) * time.Second,
		Enabled:       true,
	}
	if err := externalcert.TestConnection(ctx.Request.Context(), cfg); err != nil {
		slog.WarnContext(ctx.Request.Context(), "external cert bridge connection test failed", "error", err.Error())
		if errors.Is(err, externalcert.ErrBridgeAuthFailed) {
			h.host.AuditWithContext(user.ID, "external_cert.settings.test", settings.ID, false, "bridge_auth_failed", ctx.Request.Context())
			writeErrorCode(ctx, http.StatusBadGateway, "external_cert.bridge_auth_failed", "external certificate bridge rejected the HMAC signature")
			return
		}
		h.host.AuditWithContext(user.ID, "external_cert.settings.test", settings.ID, false, "bridge_unreachable", ctx.Request.Context())
		writeErrorCode(ctx, http.StatusBadGateway, "external_cert.bridge_unavailable", "external certificate bridge is unreachable or rejected the probe")
		return
	}
	h.host.AuditWithContext(user.ID, "external_cert.settings.test", settings.ID, true, "ok", ctx.Request.Context())
	ctx.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handlers) TriggerGatewayRouteExternalCertificate(ctx *gin.Context) {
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
	if !route.Enabled {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.external_cert_mode_required", "gateway route must be enabled")
		return
	}
	if strings.TrimSpace(route.TLSMode) != "external" {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway_route.external_cert_mode_required", "gateway route tlsMode must be external")
		return
	}
	var input triggerExternalCertInput
	if ctx.Request.ContentLength > 0 {
		if !bindJSON(ctx, &input) {
			return
		}
	}
	cluster, err := h.runtimeClusterForGatewayRoute(route, ctx.Request.Context())
	if err != nil {
		h.writeGatewayRuntimeClusterError(ctx, err)
		return
	}
	cfg, err := externalcert.ResolveEffectiveConfig(ctx.Request.Context(), h.host.DBFor(ctx), h.secrets, cluster)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "external_cert.settings_load_failed", "failed to load external certificate settings")
		return
	}
	if !cfg.Enabled {
		writeErrorCode(ctx, http.StatusBadRequest, "gateway.external_cert_not_configured", "external certificate bridge is not configured for this cluster")
		return
	}
	cooldownSeconds := cfg.CooldownSeconds
	if input.Force {
		cooldownSeconds = cfg.ForceCooldownSeconds
	}
	if retryAfter, limited := h.claimExternalCertCooldown(route.ID, input.Force, cooldownSeconds); limited {
		ctx.Header("Retry-After", strconv.Itoa(retryAfter))
		writeErrorCode(ctx, http.StatusTooManyRequests, "gateway.external_cert_rate_limited", "external certificate trigger is cooling down")
		return
	}

	domains := gatewayRouteDomains(route)
	payload := externalcert.DomainTLSEventPayload{
		EventType:      externalcert.EventDomainTLSRequested,
		IdempotencyKey: id.New("idem"),
		ClusterID:      cluster.ID,
		ProjectID:      route.ProjectID,
		ApplicationID:  route.ApplicationID,
		RouteID:        route.ID,
		Domains:        domains,
		RemovedDomains: []string{},
		CNAMETarget:    strings.TrimSpace(route.CNAMETarget),
		ContactEmail:   strings.TrimSpace(user.Email),
		Force:          input.Force,
	}
	resp, err := externalcert.PushDomainTLSEvent(ctx.Request.Context(), cfg, payload)
	if err != nil {
		// Release cooldown slot when the bridge request failed so users can retry after fixing DNS/config.
		h.releaseExternalCertCooldown(route.ID, input.Force)
		slog.WarnContext(ctx.Request.Context(), "external cert trigger failed", "route_id", route.ID, "error", err.Error())
		var bridgeErr *externalcert.BridgeError
		if errors.As(err, &bridgeErr) && errors.Is(err, externalcert.ErrDNSFailed) {
			h.host.AuditWithContext(user.ID, "gateway_route.external_cert_trigger", route.ID, false, "dns_verification_failed", ctx.Request.Context())
			writeErrorCode(ctx, http.StatusUnprocessableEntity, "gateway.external_cert_dns_failed", "domain DNS verification failed on external certificate bridge")
			return
		}
		if errors.Is(err, externalcert.ErrBridgeAuthFailed) {
			h.host.AuditWithContext(user.ID, "gateway_route.external_cert_trigger", route.ID, false, "bridge_auth_failed", ctx.Request.Context())
			writeErrorCode(ctx, http.StatusBadGateway, "gateway.external_cert_bridge_auth_failed", "external certificate bridge rejected the HMAC signature")
			return
		}
		if errors.Is(err, externalcert.ErrBridgeBadRequest) {
			h.host.AuditWithContext(user.ID, "gateway_route.external_cert_trigger", route.ID, false, "bridge_bad_request", ctx.Request.Context())
			writeErrorCode(ctx, http.StatusBadRequest, "gateway.external_cert_invalid_request", "external certificate bridge rejected the request parameters")
			return
		}
		h.host.AuditWithContext(user.ID, "gateway_route.external_cert_trigger", route.ID, false, "bridge_unavailable", ctx.Request.Context())
		writeErrorCode(ctx, http.StatusBadGateway, "gateway.external_cert_bridge_unavailable", "external certificate bridge is unreachable or rejected the request")
		return
	}
	h.host.AuditWithContext(user.ID, "gateway_route.external_cert_trigger", route.ID, true, resp.Action, ctx.Request.Context())
	ctx.JSON(http.StatusOK, resp)
}

// claimExternalCertCooldown atomically checks and reserves a cooldown slot
// while pruning expired entries to prevent TOCTOU races and unbounded map growth.
func (h *Handlers) claimExternalCertCooldown(routeID string, force bool, cooldownSeconds int) (int, bool) {
	if cooldownSeconds <= 0 {
		return 0, false
	}
	now := time.Now().UTC()
	window := time.Duration(cooldownSeconds) * time.Second
	key := externalCertCooldownKey(routeID, force)

	h.externalCertCooldownMu.Lock()
	defer h.externalCertCooldownMu.Unlock()
	if h.externalCertCooldown == nil {
		h.externalCertCooldown = make(map[string]time.Time)
	}
	for k, expiresAt := range h.externalCertCooldown {
		if !now.Before(expiresAt) {
			delete(h.externalCertCooldown, k)
		}
	}
	if expiresAt, exists := h.externalCertCooldown[key]; exists && now.Before(expiresAt) {
		remaining := int(expiresAt.Sub(now).Seconds())
		if remaining < 1 {
			remaining = 1
		}
		return remaining, true
	}
	h.externalCertCooldown[key] = now.Add(window)
	return 0, false
}

func (h *Handlers) releaseExternalCertCooldown(routeID string, force bool) {
	h.externalCertCooldownMu.Lock()
	defer h.externalCertCooldownMu.Unlock()
	if h.externalCertCooldown == nil {
		return
	}
	delete(h.externalCertCooldown, externalCertCooldownKey(routeID, force))
}

func (h *Handlers) clearExternalCertCooldown(routeID string) {
	h.externalCertCooldownMu.Lock()
	defer h.externalCertCooldownMu.Unlock()
	if h.externalCertCooldown == nil {
		return
	}
	delete(h.externalCertCooldown, externalCertCooldownKey(routeID, false))
	delete(h.externalCertCooldown, externalCertCooldownKey(routeID, true))
}

func externalCertCooldownKey(routeID string, force bool) string {
	if force {
		return routeID + ":force"
	}
	return routeID + ":normal"
}

func gatewayRouteDomains(route model.GatewayRoute) []string {
	raw := make([]string, 0, 4)
	if host := strings.TrimSpace(route.Host); host != "" {
		raw = append(raw, host)
	}
	if aliases := strings.TrimSpace(route.HostnameAliases); aliases != "" {
		for _, field := range strings.FieldsFunc(aliases, func(r rune) bool {
			return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' '
		}) {
			if trimmed := strings.TrimSpace(field); trimmed != "" {
				raw = append(raw, trimmed)
			}
		}
	}
	return externalcert.NormalizeDomains(raw)
}

func diffRemovedDomains(previous, current []string) []string {
	curSet := make(map[string]struct{}, len(current))
	for _, d := range current {
		curSet[d] = struct{}{}
	}
	var removed []string
	for _, d := range previous {
		if _, ok := curSet[d]; !ok {
			removed = append(removed, d)
		}
	}
	return removed
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (h *Handlers) filterUnusedExternalDomainsOnCluster(ctx context.Context, clusterID, excludeRouteID string, candidates []string) []string {
	if len(candidates) == 0 {
		return nil
	}
	var activeRoutes []model.GatewayRoute
	if err := h.host.DBWithContext(ctx).
		Where("enabled = ? AND tls_mode = ? AND delete_status = ? AND id <> ?", true, "external", "active", excludeRouteID).
		Find(&activeRoutes).Error; err != nil {
		slog.WarnContext(ctx, "failed to check external cert domain reuse; skipping removal to avoid unbinding active domains", "error", err.Error())
		return nil
	}
	inUse := make(map[string]struct{})
	for _, r := range activeRoutes {
		c, err := h.runtimeClusterForGatewayRoute(r, ctx)
		if err != nil {
			if ctx.Err() != nil || !errors.Is(err, gorm.ErrRecordNotFound) {
				slog.WarnContext(ctx, "failed to resolve cluster while checking external cert domain reuse; skipping removal", "route_id", r.ID, "error", err.Error())
				return nil
			}
			continue
		}
		if c.ID != clusterID {
			continue
		}
		for _, d := range gatewayRouteDomains(r) {
			inUse[d] = struct{}{}
		}
	}
	filtered := make([]string, 0, len(candidates))
	for _, d := range candidates {
		if _, used := inUse[d]; !used {
			filtered = append(filtered, d)
		}
	}
	return filtered
}

func (h *Handlers) notifyExternalCertRouteSaved(ctx context.Context, route model.GatewayRoute, previous *model.GatewayRoute, actorEmail string) {
	isExternal := strings.TrimSpace(route.TLSMode) == "external" && route.Enabled
	wasExternal := previous != nil && strings.TrimSpace(previous.TLSMode) == "external" && previous.Enabled
	if !isExternal && !wasExternal {
		return
	}

	curDomains := gatewayRouteDomains(route)
	var prevDomains []string
	if wasExternal && previous != nil {
		prevDomains = gatewayRouteDomains(*previous)
	}
	sameTarget := previous != nil && previous.DeploymentTargetID == route.DeploymentTargetID
	if isExternal && wasExternal && sameTarget && equalStringSlices(prevDomains, curDomains) && strings.TrimSpace(previous.CNAMETarget) == strings.TrimSpace(route.CNAMETarget) {
		return
	}

	baseCtx := context.WithoutCancel(ctx)
	go func() {
		dbCtx, dbCancel := context.WithTimeout(baseCtx, 10*time.Second)
		cluster, clusterErr := h.runtimeClusterForGatewayRoute(route, dbCtx)
		var prevCluster model.RuntimeCluster
		var prevClusterErr error
		if wasExternal && previous != nil && previous.DeploymentTargetID != route.DeploymentTargetID {
			prevCluster, prevClusterErr = h.runtimeClusterForGatewayRoute(*previous, dbCtx)
		}
		dbCancel()

		// If moved from another cluster, notify the previous cluster to remove old domains.
		if wasExternal && previous != nil && prevClusterErr == nil && prevCluster.ID != "" && prevCluster.ID != cluster.ID {
			h.dispatchExternalCertRemoval(baseCtx, prevCluster, *previous, prevDomains, actorEmail)
		}

		if clusterErr != nil {
			slog.WarnContext(baseCtx, "external cert bridge skipped: cluster resolution failed", "error", clusterErr.Error())
			return
		}
		if !isExternal && wasExternal {
			h.dispatchExternalCertRemoval(baseCtx, cluster, route, prevDomains, actorEmail)
			return
		}

		cfgCtx, cfgCancel := context.WithTimeout(baseCtx, 5*time.Second)
		cfg, err := externalcert.ResolveEffectiveConfig(cfgCtx, h.host.DBWithContext(cfgCtx), h.secrets, cluster)
		cfgCancel()
		if err != nil || !cfg.Enabled {
			return
		}

		var removedDomains []string
		if wasExternal && (prevCluster.ID == "" || prevCluster.ID == cluster.ID) {
			removed := diffRemovedDomains(prevDomains, curDomains)
			filterCtx, filterCancel := context.WithTimeout(baseCtx, 5*time.Second)
			removedDomains = h.filterUnusedExternalDomainsOnCluster(filterCtx, cluster.ID, route.ID, removed)
			filterCancel()
		}

		pushTimeout := cfg.Timeout + 5*time.Second
		if pushTimeout < 15*time.Second {
			pushTimeout = 15 * time.Second
		}
		pushCtx, pushCancel := context.WithTimeout(baseCtx, pushTimeout)
		defer pushCancel()

		payload := externalcert.DomainTLSEventPayload{
			EventType:      externalcert.EventDomainTLSRequested,
			IdempotencyKey: id.New("idem"),
			ClusterID:      cluster.ID,
			ProjectID:      route.ProjectID,
			ApplicationID:  route.ApplicationID,
			RouteID:        route.ID,
			Domains:        curDomains,
			RemovedDomains: removedDomains,
			CNAMETarget:    strings.TrimSpace(route.CNAMETarget),
			ContactEmail:   strings.TrimSpace(actorEmail),
			Force:          false,
		}
		if _, pushErr := externalcert.PushDomainTLSEvent(pushCtx, cfg, payload); pushErr != nil {
			slog.WarnContext(pushCtx, "external cert request event failed", "error", pushErr.Error())
		}
	}()
}

func (h *Handlers) notifyExternalCertRouteDeleted(ctx context.Context, route model.GatewayRoute, actorEmail string) {
	h.clearExternalCertCooldown(route.ID)
	if strings.TrimSpace(route.TLSMode) != "external" {
		return
	}
	domains := gatewayRouteDomains(route)
	if len(domains) == 0 {
		return
	}
	baseCtx := context.WithoutCancel(ctx)
	go func() {
		dbCtx, dbCancel := context.WithTimeout(baseCtx, 10*time.Second)
		cluster, err := h.runtimeClusterForGatewayRoute(route, dbCtx)
		dbCancel()
		if err != nil {
			return
		}
		h.dispatchExternalCertRemoval(baseCtx, cluster, route, domains, actorEmail)
	}()
}

func (h *Handlers) dispatchExternalCertRemoval(baseCtx context.Context, cluster model.RuntimeCluster, route model.GatewayRoute, domains []string, actorEmail string) {
	cfgCtx, cfgCancel := context.WithTimeout(baseCtx, 5*time.Second)
	cfg, err := externalcert.ResolveEffectiveConfig(cfgCtx, h.host.DBWithContext(cfgCtx), h.secrets, cluster)
	if err != nil || !cfg.Enabled {
		cfgCancel()
		return
	}
	unused := h.filterUnusedExternalDomainsOnCluster(cfgCtx, cluster.ID, route.ID, domains)
	cfgCancel()
	if len(unused) == 0 {
		return
	}

	pushTimeout := cfg.Timeout + 5*time.Second
	if pushTimeout < 15*time.Second {
		pushTimeout = 15 * time.Second
	}
	pushCtx, pushCancel := context.WithTimeout(baseCtx, pushTimeout)
	defer pushCancel()

	payload := externalcert.DomainTLSEventPayload{
		EventType:      externalcert.EventDomainTLSRemoved,
		IdempotencyKey: id.New("idem"),
		ClusterID:      cluster.ID,
		ProjectID:      route.ProjectID,
		ApplicationID:  route.ApplicationID,
		RouteID:        route.ID,
		Domains:        []string{},
		RemovedDomains: unused,
		CNAMETarget:    strings.TrimSpace(route.CNAMETarget),
		ContactEmail:   strings.TrimSpace(actorEmail),
		Force:          false,
	}
	if _, pushErr := externalcert.PushDomainTLSEvent(pushCtx, cfg, payload); pushErr != nil {
		slog.WarnContext(pushCtx, "external cert remove event failed", "error", pushErr.Error())
	}
}

func certStatusSeverity(status string) int {
	switch status {
	case "failed":
		return 6
	case "expired":
		return 5
	case "unavailable":
		return 4
	case "not-configured":
		return 3
	case "degraded":
		return 2
	case "pending":
		return 1
	case "ready":
		return 0
	default:
		return 4
	}
}

// observeExternalCertificatesBatch batches external certificate status lookups per cluster
// so listing gateway routes avoids N+1 HTTP calls to the external cert bridge.
func (h *Handlers) observeExternalCertificatesBatch(ctx context.Context, routes []model.GatewayRoute) []model.GatewayRoute {
	type clusterGroup struct {
		indices []int
		domains []string
		cluster model.RuntimeCluster
	}
	groups := make(map[string]*clusterGroup)
	for i := range routes {
		if !routes[i].Enabled || strings.TrimSpace(routes[i].TLSMode) != "external" {
			continue
		}
		if routes[i].ObservationCode == "gateway_route.observation_cancelled" || routes[i].ObservationCode == "gateway_route.project_reference_unavailable" {
			continue
		}
		cluster, err := h.runtimeClusterForGatewayRoute(routes[i], ctx)
		if err != nil {
			routes[i].CertificateStatus = observation.StatusUnavailable
			if routes[i].ObservationCode == "" {
				routes[i].ObservationCode = "external_cert_bridge_unavailable"
			}
			continue
		}
		g, ok := groups[cluster.ID]
		if !ok {
			g = &clusterGroup{cluster: cluster}
			groups[cluster.ID] = g
		}
		g.indices = append(g.indices, i)
		g.domains = append(g.domains, gatewayRouteDomains(routes[i])...)
	}

	for _, g := range groups {
		cfg, err := externalcert.ResolveEffectiveConfig(ctx, h.host.DBWithContext(ctx), h.secrets, g.cluster)
		if err != nil {
			for _, idx := range g.indices {
				routes[idx].CertificateStatus = observation.StatusUnavailable
				if routes[idx].ObservationCode == "" {
					routes[idx].ObservationCode = "external_cert_bridge_unavailable"
				}
			}
			continue
		}
		if !cfg.Enabled {
			for _, idx := range g.indices {
				routes[idx].CertificateStatus = observation.StatusNotConfigured
				if routes[idx].ObservationCode == "" {
					routes[idx].ObservationCode = "external_cert_bridge_not_configured"
				}
			}
			continue
		}
		statuses, err := externalcert.BatchObserveStatus(ctx, cfg, g.domains)
		if err != nil {
			for _, idx := range g.indices {
				routes[idx].CertificateStatus = observation.StatusUnavailable
				if routes[idx].ObservationCode == "" {
					routes[idx].ObservationCode = "external_cert_bridge_unavailable"
				}
			}
			continue
		}
		for _, idx := range g.indices {
			routeDomains := gatewayRouteDomains(routes[idx])
			if len(routeDomains) == 0 {
				routes[idx].CertificateStatus = observation.StatusNotConfigured
				continue
			}
			worstStatus := "ready"
			var earliestExpiry *time.Time
			var issuerName string
			var errorMessage string
			var coveredMessage string
			for _, domain := range routeDomains {
				st, found := statuses[domain]
				if !found {
					st = externalcert.DomainCertStatus{Domain: domain, Status: observation.StatusNotConfigured}
				}
				sev := certStatusSeverity(st.Status)
				worstSev := certStatusSeverity(worstStatus)
				if sev > worstSev {
					worstStatus = st.Status
					errorMessage = st.LastErrorCode
				} else if sev == worstSev && errorMessage == "" && st.LastErrorCode != "" {
					errorMessage = st.LastErrorCode
				}
				if st.ExpiresAt != nil && (earliestExpiry == nil || st.ExpiresAt.Before(*earliestExpiry)) {
					exp := *st.ExpiresAt
					earliestExpiry = &exp
				}
				if issuerName == "" {
					if st.Issuer != "" {
						issuerName = st.Issuer
					} else if st.CoveredBy != "" {
						issuerName = st.CoveredBy
					}
				}
				if coveredMessage == "" && st.CoveredBy != "" && st.CoveredBy != domain {
					coveredMessage = "covered_by:" + st.CoveredBy
				}
			}
			message := ""
			if errorMessage != "" && (worstStatus == "failed" || worstStatus == "degraded") {
				message = errorMessage
			} else if coveredMessage != "" && (worstStatus == "ready" || worstStatus == "degraded") {
				message = coveredMessage
			}
			routes[idx].CertificateStatus = worstStatus
			routes[idx].CertificateNotAfter = earliestExpiry
			routes[idx].CertificateIssuerKind = "External"
			routes[idx].CertificateIssuerName = issuerName
			routes[idx].CertificateMessage = message
			if worstStatus == observation.StatusNotConfigured && routes[idx].ObservationCode == "" {
				routes[idx].ObservationCode = "external_cert_not_configured"
			}
		}
	}
	return routes
}
