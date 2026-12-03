package externalcert

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	SettingsID = "default"

	ScopePlatform = "platform"
	ScopeCluster  = "cluster"
	ScopeDisabled = "disabled"

	EventDomainTLSRequested = "domain.tls.requested"
	EventDomainTLSRemoved   = "domain.tls.removed"

	DefaultTimeoutSeconds       = 15
	DefaultCooldownSeconds      = 60
	DefaultForceCooldownSeconds = 300
	MaxTimeoutSeconds           = 60
	MaxCooldownSeconds          = 86400

	HeaderTimestamp = "X-Luna-Timestamp"
	HeaderSignature = "X-Luna-Signature"

	maxResponseBodyBytes      = 1 << 20 // 1 MiB
	maxObserveDomainsPerBatch = 50
)

var (
	ErrNotConfigured    = errors.New("external certificate bridge is not configured")
	ErrDNSFailed        = errors.New("external certificate bridge reported dns verification failure")
	ErrBridgeAuthFailed = errors.New("external certificate bridge rejected authentication")
	ErrBridgeBadRequest = errors.New("external certificate bridge rejected invalid request")
)

type EffectiveConfig struct {
	Scope                string
	BaseURL              string
	SigningSecret        string
	Timeout              time.Duration
	CooldownSeconds      int
	ForceCooldownSeconds int
	Enabled              bool
}

type DomainTLSEventPayload struct {
	OccurredAt     time.Time `json:"occurredAt"`
	EventID        string    `json:"eventId"`
	EventType      string    `json:"eventType"`
	IdempotencyKey string    `json:"idempotencyKey"`
	ClusterID      string    `json:"clusterId"`
	ProjectID      string    `json:"projectId"`
	ApplicationID  string    `json:"applicationId"`
	RouteID        string    `json:"routeId"`
	CNAMETarget    string    `json:"cnameTarget,omitempty"`
	ContactEmail   string    `json:"contactEmail,omitempty"`
	Domains        []string  `json:"domains"`
	RemovedDomains []string  `json:"removedDomains"`
	Force          bool      `json:"force"`
}

type DomainEventResult struct {
	Domain      string     `json:"domain"`
	Status      string     `json:"status"`
	CoveredBy   string     `json:"coveredBy,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	MessageCode string     `json:"messageCode,omitempty"`
	ReasonCode  string     `json:"reasonCode,omitempty"`
	Expected    string     `json:"expected,omitempty"`
	Observed    string     `json:"observed,omitempty"`
}

type DomainTLSEventResponse struct {
	Action  string              `json:"action"`
	Code    string              `json:"code,omitempty"`
	Domains []DomainEventResult `json:"domains"`
}

type DomainCertStatus struct {
	Domain        string     `json:"domain"`
	Status        string     `json:"status"`
	CoveredBy     string     `json:"coveredBy,omitempty"`
	Issuer        string     `json:"issuer,omitempty"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
	LastErrorCode string     `json:"lastErrorCode,omitempty"`
}

type BatchStatusResponse struct {
	ObservedAt *time.Time         `json:"observedAt,omitempty"`
	Items      []DomainCertStatus `json:"items"`
}

type BridgeError struct {
	Code       string
	Message    string
	Domains    []DomainEventResult
	StatusCode int
}

func (e *BridgeError) Error() string {
	if e == nil {
		return ""
	}
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("external cert bridge error (%d %s): %s", e.StatusCode, e.Code, e.Message)
	}
	if e.Code != "" {
		return fmt.Sprintf("external cert bridge error (%d %s)", e.StatusCode, e.Code)
	}
	return fmt.Sprintf("external cert bridge error (%d)", e.StatusCode)
}

func (e *BridgeError) Unwrap() error {
	if e == nil {
		return nil
	}
	if e.StatusCode == http.StatusUnprocessableEntity || e.Code == "dns_verification_failed" {
		return ErrDNSFailed
	}
	if e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden {
		return ErrBridgeAuthFailed
	}
	if e.StatusCode == http.StatusBadRequest || e.StatusCode == http.StatusRequestEntityTooLarge {
		return ErrBridgeBadRequest
	}
	return nil
}

func DefaultPlatformSettings() model.PlatformExternalCertSettings {
	return model.PlatformExternalCertSettings{
		ID:                   SettingsID,
		Enabled:              false,
		BaseURL:              "",
		TimeoutSeconds:       DefaultTimeoutSeconds,
		CooldownSeconds:      DefaultCooldownSeconds,
		ForceCooldownSeconds: DefaultForceCooldownSeconds,
	}
}

func NormalizeScope(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ScopeCluster:
		return ScopeCluster
	case ScopeDisabled:
		return ScopeDisabled
	default:
		return ScopePlatform
	}
}

func NormalizeBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

func ValidateBaseURL(raw string) error {
	trimmed := NormalizeBaseURL(raw)
	if trimmed == "" {
		return errors.New("baseUrl is required")
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return errors.New("baseUrl must not contain control characters")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid baseUrl: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("baseUrl must start with http:// or https://")
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return errors.New("baseUrl must include a host")
	}
	if parsed.User != nil {
		return errors.New("baseUrl must not include userinfo credentials")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("baseUrl must not include query parameters or fragments")
	}
	return nil
}

func NormalizePlatformSettings(settings model.PlatformExternalCertSettings) model.PlatformExternalCertSettings {
	settings.ID = SettingsID
	settings.BaseURL = NormalizeBaseURL(settings.BaseURL)
	if settings.TimeoutSeconds <= 0 {
		settings.TimeoutSeconds = DefaultTimeoutSeconds
	}
	if settings.CooldownSeconds < 0 {
		settings.CooldownSeconds = DefaultCooldownSeconds
	}
	if settings.ForceCooldownSeconds < 0 {
		settings.ForceCooldownSeconds = DefaultForceCooldownSeconds
	}
	return settings
}

func ValidatePlatformSettings(settings model.PlatformExternalCertSettings) error {
	if settings.TimeoutSeconds < 1 || settings.TimeoutSeconds > MaxTimeoutSeconds {
		return fmt.Errorf("timeoutSeconds must be between 1 and %d", MaxTimeoutSeconds)
	}
	if settings.CooldownSeconds < 0 || settings.CooldownSeconds > MaxCooldownSeconds {
		return fmt.Errorf("cooldownSeconds must be between 0 and %d", MaxCooldownSeconds)
	}
	if settings.ForceCooldownSeconds < 0 || settings.ForceCooldownSeconds > MaxCooldownSeconds {
		return fmt.Errorf("forceCooldownSeconds must be between 0 and %d", MaxCooldownSeconds)
	}
	if settings.Enabled || settings.BaseURL != "" {
		if err := ValidateBaseURL(settings.BaseURL); err != nil {
			return err
		}
	}
	return nil
}

func GetPlatformSettings(ctx context.Context, db *gorm.DB) (model.PlatformExternalCertSettings, error) {
	if db == nil {
		return DefaultPlatformSettings(), nil
	}
	var settings model.PlatformExternalCertSettings
	err := db.WithContext(ctx).First(&settings, "id = ?", SettingsID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return DefaultPlatformSettings(), nil
	}
	if err != nil {
		return model.PlatformExternalCertSettings{}, err
	}
	return NormalizePlatformSettings(settings), nil
}

func SavePlatformSettings(ctx context.Context, db *gorm.DB, settings model.PlatformExternalCertSettings) (model.PlatformExternalCertSettings, error) {
	if db == nil {
		return model.PlatformExternalCertSettings{}, errors.New("external cert settings database is required")
	}
	settings = NormalizePlatformSettings(settings)
	if err := ValidatePlatformSettings(settings); err != nil {
		return model.PlatformExternalCertSettings{}, err
	}
	if err := db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"enabled",
			"base_url",
			"signing_secret_ref",
			"timeout_seconds",
			"cooldown_seconds",
			"force_cooldown_seconds",
			"updated_at",
		}),
	}).Create(&settings).Error; err != nil {
		return model.PlatformExternalCertSettings{}, err
	}
	return settings, nil
}

func ResolveEffectiveConfig(
	ctx context.Context,
	db *gorm.DB,
	secrets secret.Store,
	cluster model.RuntimeCluster,
) (EffectiveConfig, error) {
	platform, err := GetPlatformSettings(ctx, db)
	if err != nil {
		return EffectiveConfig{}, err
	}
	scope := NormalizeScope(cluster.GatewayExternalCertScope)
	switch scope {
	case ScopeDisabled:
		return EffectiveConfig{
			Scope:                ScopeDisabled,
			Enabled:              false,
			CooldownSeconds:      platform.CooldownSeconds,
			ForceCooldownSeconds: platform.ForceCooldownSeconds,
		}, nil
	case ScopeCluster:
		baseURL := NormalizeBaseURL(cluster.GatewayExternalCertBaseURL)
		if baseURL == "" {
			return EffectiveConfig{
				Scope:                ScopeCluster,
				Enabled:              false,
				CooldownSeconds:      platform.CooldownSeconds,
				ForceCooldownSeconds: platform.ForceCooldownSeconds,
			}, nil
		}
		timeoutSeconds := cluster.GatewayExternalCertTimeoutSeconds
		if timeoutSeconds <= 0 {
			timeoutSeconds = platform.TimeoutSeconds
		}
		if timeoutSeconds <= 0 {
			timeoutSeconds = DefaultTimeoutSeconds
		}
		signingSecret := ""
		if secrets.Available() && strings.TrimSpace(cluster.GatewayExternalCertSecretRef) != "" {
			signingSecret = strings.TrimSpace(secrets.ResolveContext(ctx, cluster.GatewayExternalCertSecretRef))
		}
		return EffectiveConfig{
			Scope:                ScopeCluster,
			BaseURL:              baseURL,
			SigningSecret:        signingSecret,
			Timeout:              time.Duration(timeoutSeconds) * time.Second,
			CooldownSeconds:      platform.CooldownSeconds,
			ForceCooldownSeconds: platform.ForceCooldownSeconds,
			Enabled:              true,
		}, nil
	default:
		if !platform.Enabled || platform.BaseURL == "" {
			return EffectiveConfig{
				Scope:                ScopePlatform,
				Enabled:              false,
				CooldownSeconds:      platform.CooldownSeconds,
				ForceCooldownSeconds: platform.ForceCooldownSeconds,
			}, nil
		}
		signingSecret := ""
		if secrets.Available() && strings.TrimSpace(platform.SigningSecretRef) != "" {
			signingSecret = strings.TrimSpace(secrets.ResolveContext(ctx, platform.SigningSecretRef))
		}
		timeoutSeconds := platform.TimeoutSeconds
		if timeoutSeconds <= 0 {
			timeoutSeconds = DefaultTimeoutSeconds
		}
		return EffectiveConfig{
			Scope:                ScopePlatform,
			BaseURL:              platform.BaseURL,
			SigningSecret:        signingSecret,
			Timeout:              time.Duration(timeoutSeconds) * time.Second,
			CooldownSeconds:      platform.CooldownSeconds,
			ForceCooldownSeconds: platform.ForceCooldownSeconds,
			Enabled:              true,
		}, nil
	}
}

func SignRequest(secretValue string, timestamp int64, method, requestURI string, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(secretValue))
	_, _ = mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write([]byte(strings.ToUpper(strings.TrimSpace(method))))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write([]byte(requestURI))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(rawBody)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func newBridgeHTTPClient(timeout time.Duration) *http.Client {
	policy := security.AdminEgressPolicy()
	policy.IPBlockList = append(policy.IPBlockList, "169.254.0.0/16", "fe80::/10")
	client := security.NewHTTPClient(policy, effectiveTimeout(timeout))
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return client
}

func PushDomainTLSEvent(ctx context.Context, cfg EffectiveConfig, payload DomainTLSEventPayload) (DomainTLSEventResponse, error) {
	if !cfg.Enabled || strings.TrimSpace(cfg.BaseURL) == "" {
		return DomainTLSEventResponse{}, ErrNotConfigured
	}
	if payload.EventID == "" {
		payload.EventID = id.New("evt")
	}
	if payload.OccurredAt.IsZero() {
		payload.OccurredAt = time.Now().UTC()
	}
	if payload.Domains == nil {
		payload.Domains = []string{}
	}
	if payload.RemovedDomains == nil {
		payload.RemovedDomains = []string{}
	}

	spanCtx, end := telemetry.StartOperationWithKind(
		ctx,
		"external_cert",
		"push_event",
		trace.SpanKindClient,
		attribute.String("external_cert.scope", cfg.Scope),
		attribute.String("external_cert.event_type", payload.EventType),
	)
	var opErr error
	defer func() {
		end(opErr)
	}()

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		opErr = err
		return DomainTLSEventResponse{}, err
	}
	endpoint := NormalizeBaseURL(cfg.BaseURL) + "/v1/events/domain-tls"
	req, err := http.NewRequestWithContext(spanCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		opErr = err
		return DomainTLSEventResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	attachRequestHeaders(spanCtx, req, cfg.SigningSecret, bodyBytes)

	client := newBridgeHTTPClient(cfg.Timeout)
	resp, err := client.Do(req)
	if err != nil {
		opErr = err
		return DomainTLSEventResponse{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		opErr = err
		return DomainTLSEventResponse{}, err
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var parsed DomainTLSEventResponse
		if len(bytes.TrimSpace(respBytes)) > 0 {
			if err := json.Unmarshal(respBytes, &parsed); err != nil {
				opErr = err
				return DomainTLSEventResponse{}, fmt.Errorf("decode external cert event response: %w", err)
			}
		}
		if parsed.Action == "" {
			if resp.StatusCode == http.StatusAccepted {
				parsed.Action = "issuance_queued"
			} else {
				parsed.Action = "accepted"
			}
		}
		return parsed, nil
	}

	bridgeErr := parseBridgeError(resp.StatusCode, respBytes)
	opErr = bridgeErr
	return DomainTLSEventResponse{}, bridgeErr
}

func BatchObserveStatus(ctx context.Context, cfg EffectiveConfig, domains []string) (map[string]DomainCertStatus, error) {
	if !cfg.Enabled || strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, ErrNotConfigured
	}
	unique := NormalizeDomains(domains)
	spanCtx, end := telemetry.StartOperationWithKind(
		ctx,
		"external_cert",
		"observe_status",
		trace.SpanKindClient,
		attribute.String("external_cert.scope", cfg.Scope),
		attribute.Int("external_cert.domain_count", len(unique)),
	)
	var opErr error
	defer func() {
		end(opErr)
	}()

	client := newBridgeHTTPClient(cfg.Timeout)
	out := make(map[string]DomainCertStatus, len(unique))
	if len(unique) == 0 {
		if err := observeStatusBatchChunk(spanCtx, client, cfg, nil, out); err != nil {
			opErr = err
			return nil, err
		}
		return out, nil
	}
	for start := 0; start < len(unique); start += maxObserveDomainsPerBatch {
		endIdx := start + maxObserveDomainsPerBatch
		if endIdx > len(unique) {
			endIdx = len(unique)
		}
		if err := observeStatusBatchChunk(spanCtx, client, cfg, unique[start:endIdx], out); err != nil {
			opErr = err
			return nil, err
		}
	}
	return out, nil
}

func observeStatusBatchChunk(
	ctx context.Context,
	client *http.Client,
	cfg EffectiveConfig,
	chunk []string,
	out map[string]DomainCertStatus,
) error {
	endpoint := NormalizeBaseURL(cfg.BaseURL) + "/v1/certificates/status"
	if len(chunk) > 0 {
		q := url.Values{}
		q.Set("domains", strings.Join(chunk, ","))
		endpoint += "?" + q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	attachRequestHeaders(ctx, req, cfg.SigningSecret, nil)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseBridgeError(resp.StatusCode, respBytes)
	}

	var parsed BatchStatusResponse
	if len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, &parsed); err != nil {
			return fmt.Errorf("decode external cert status response: %w", err)
		}
	}
	for _, item := range parsed.Items {
		key := strings.TrimRight(strings.ToLower(strings.TrimSpace(item.Domain)), ".")
		if key == "" {
			continue
		}
		item.Domain = key
		item.Status = NormalizeCertStatus(item.Status)
		out[key] = item
	}
	return nil
}

func TestConnection(ctx context.Context, cfg EffectiveConfig) error {
	_, err := BatchObserveStatus(ctx, cfg, nil)
	return err
}

func NormalizeDomains(domains []string) []string {
	seen := make(map[string]struct{}, len(domains))
	out := make([]string, 0, len(domains))
	for _, d := range domains {
		cleaned := strings.TrimRight(strings.ToLower(strings.TrimSpace(d)), ".")
		if cleaned == "" {
			continue
		}
		if _, ok := seen[cleaned]; ok {
			continue
		}
		seen[cleaned] = struct{}{}
		out = append(out, cleaned)
	}
	return out
}

func NormalizeCertStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ready", "issued", "active":
		return "ready"
	case "pending", "issuing", "progressing":
		return "pending"
	case "not-configured", "not_configured", "unconfigured":
		return "not-configured"
	case "degraded", "expiring":
		return "degraded"
	case "expired":
		return "expired"
	case "failed", "error":
		return "failed"
	default:
		return "unavailable"
	}
}

func attachRequestHeaders(ctx context.Context, req *http.Request, signingSecret string, rawBody []byte) {
	ts := time.Now().UTC().Unix()
	req.Header.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	if strings.TrimSpace(signingSecret) != "" {
		req.Header.Set(HeaderSignature, SignRequest(signingSecret, ts, req.Method, req.URL.RequestURI(), rawBody))
	}
	for k, v := range telemetry.InjectMap(ctx) {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
}

func effectiveTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return time.Duration(DefaultTimeoutSeconds) * time.Second
	}
	return d
}

func parseBridgeError(statusCode int, body []byte) *BridgeError {
	var parsed struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Error   string              `json:"error"`
		Detail  string              `json:"detail"`
		Domains []DomainEventResult `json:"domains"`
	}
	_ = json.Unmarshal(body, &parsed)
	msg := strings.TrimSpace(parsed.Message)
	if msg == "" {
		msg = strings.TrimSpace(parsed.Error)
	}
	if msg == "" {
		msg = strings.TrimSpace(parsed.Detail)
	}
	return &BridgeError{
		StatusCode: statusCode,
		Code:       strings.TrimSpace(parsed.Code),
		Message:    msg,
		Domains:    parsed.Domains,
	}
}
