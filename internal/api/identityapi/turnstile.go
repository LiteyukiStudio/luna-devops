package identityapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	TurnstileEnabledConfigKey   = "security.captcha.turnstile.enabled"
	TurnstileSiteKeyConfigKey   = "security.captcha.turnstile.siteKey"
	TurnstileSecretKeyConfigKey = "security.captcha.turnstile.secretKey"

	defaultTurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	turnstileLoginAction      = "login"
	turnstileVerifyTimeout    = 10 * time.Second
	turnstileMaxTokenLength   = 2048
	turnstileMaxResponseBytes = 64 * 1024
)

type turnstileVerifyResponse struct {
	Success    bool     `json:"success"`
	Action     string   `json:"action"`
	ErrorCodes []string `json:"error-codes"`
}

func (h *Handlers) verifyLoginTurnstile(ctx *gin.Context, token string) bool {
	var rows []model.AppConfig
	if err := h.host.DBFor(ctx).
		Where("key IN ?", []string{TurnstileEnabledConfigKey, TurnstileSecretKeyConfigKey}).
		Find(&rows).Error; err != nil {
		telemetry.LogError(ctx.Request.Context(), "Failed to load Cloudflare Turnstile configuration",
			"auth.captcha.config_unavailable", "auth.captcha.verify",
			"dependency.postgres.unavailable", err,
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}

	configMap := make(map[string]string, len(rows))
	for _, row := range rows {
		configMap[row.Key] = row.Value
	}
	if !strings.EqualFold(strings.TrimSpace(configMap[TurnstileEnabledConfigKey]), "true") {
		return true
	}

	token = strings.TrimSpace(token)
	if token == "" || len(token) > turnstileMaxTokenLength {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.captcha.required", "captcha verification is required")
		return false
	}

	secretRef := strings.TrimSpace(configMap[TurnstileSecretKeyConfigKey])
	secretKey := ""
	if secretRef != "" {
		secretKey = strings.TrimSpace(h.secrets.ResolveContext(ctx.Request.Context(), secretRef))
	}
	if secretKey == "" {
		telemetry.LogError(ctx.Request.Context(), "Cloudflare Turnstile enabled without resolvable secret key",
			"auth.captcha.secret_missing", "auth.captcha.verify",
			"config.captcha.secret_missing", fmt.Errorf("turnstile secret key is missing"),
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}

	verifyURL := strings.TrimSpace(h.turnstileVerifyURL)
	if verifyURL == "" {
		verifyURL = defaultTurnstileVerifyURL
	}

	form := url.Values{}
	form.Set("secret", secretKey)
	form.Set("response", token)
	if clientIP := strings.TrimSpace(ctx.ClientIP()); clientIP != "" {
		form.Set("remoteip", clientIP)
	}

	egressCtx := h.host.AdminConfiguredEgressContext(ctx.Request.Context(), turnstileVerifyTimeout)
	client, ok := egressCtx.Value(oauth2.HTTPClient).(*http.Client)
	if !ok || client == nil {
		client = &http.Client{Timeout: turnstileVerifyTimeout}
	}

	req, err := http.NewRequestWithContext(egressCtx, http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		telemetry.LogError(ctx.Request.Context(), "Failed to build Cloudflare Turnstile verify request",
			"auth.captcha.request_build_failed", "auth.captcha.verify",
			"dependency.turnstile.request_invalid", err,
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		telemetry.LogError(ctx.Request.Context(), "Cloudflare Turnstile verification request failed",
			"auth.captcha.upstream_failed", "auth.captcha.verify",
			"dependency.turnstile.unavailable", err,
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		telemetry.LogError(ctx.Request.Context(), "Cloudflare Turnstile verification returned non-200 status",
			"auth.captcha.upstream_status", "auth.captcha.verify",
			"dependency.turnstile.unexpected_status", fmt.Errorf("status %d", resp.StatusCode),
			slog.String("request_id", requestID(ctx)),
			slog.Int("upstream_status_code", resp.StatusCode))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, turnstileMaxResponseBytes))
	if err != nil {
		telemetry.LogError(ctx.Request.Context(), "Failed to read Cloudflare Turnstile verification response",
			"auth.captcha.upstream_read_failed", "auth.captcha.verify",
			"dependency.turnstile.read_failed", err,
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}

	var result turnstileVerifyResponse
	if err := json.Unmarshal(body, &result); err != nil {
		telemetry.LogError(ctx.Request.Context(), "Failed to decode Cloudflare Turnstile verification response",
			"auth.captcha.upstream_decode_failed", "auth.captcha.verify",
			"dependency.turnstile.decode_failed", err,
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusServiceUnavailable, "auth.captcha.unavailable", "captcha verification is temporarily unavailable")
		return false
	}

	if !result.Success || strings.TrimSpace(result.Action) != turnstileLoginAction {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.captcha.invalid", "captcha verification failed")
		return false
	}
	return true
}
