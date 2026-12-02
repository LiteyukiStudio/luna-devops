package externalcert

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/testdb"
	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testdb.Open(t, testdb.Options{
		SchemaPrefix: "external_cert_test",
		Migrate: func(db *gorm.DB) error {
			return db.AutoMigrate(&model.PlatformExternalCertSettings{})
		},
	})
}

func TestResolveEffectiveConfigScopes(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	saved, err := SavePlatformSettings(ctx, db, model.PlatformExternalCertSettings{
		Enabled:              true,
		BaseURL:              "https://cert-bridge.example.com/",
		TimeoutSeconds:       8,
		CooldownSeconds:      45,
		ForceCooldownSeconds: 240,
	})
	if err != nil {
		t.Fatalf("save platform settings: %v", err)
	}
	if saved.BaseURL != "https://cert-bridge.example.com" {
		t.Fatalf("expected trimmed baseURL, got %q", saved.BaseURL)
	}

	// Default / platform scope inherits platform settings
	cfg, err := ResolveEffectiveConfig(ctx, db, secret.Store{}, model.RuntimeCluster{
		GatewayExternalCertScope: "",
	})
	if err != nil {
		t.Fatalf("resolve platform scope: %v", err)
	}
	if !cfg.Enabled || cfg.Scope != ScopePlatform || cfg.BaseURL != "https://cert-bridge.example.com" || cfg.Timeout != 8*time.Second {
		t.Fatalf("unexpected platform config: %+v", cfg)
	}

	// Cluster scope overrides base URL and timeout
	cfg, err = ResolveEffectiveConfig(ctx, db, secret.Store{}, model.RuntimeCluster{
		GatewayExternalCertScope:          ScopeCluster,
		GatewayExternalCertBaseURL:        "https://cluster-bridge.example.com/",
		GatewayExternalCertTimeoutSeconds: 12,
	})
	if err != nil {
		t.Fatalf("resolve cluster scope: %v", err)
	}
	if !cfg.Enabled || cfg.Scope != ScopeCluster || cfg.BaseURL != "https://cluster-bridge.example.com" || cfg.Timeout != 12*time.Second {
		t.Fatalf("unexpected cluster config: %+v", cfg)
	}

	// Disabled scope disables even when platform is enabled
	cfg, err = ResolveEffectiveConfig(ctx, db, secret.Store{}, model.RuntimeCluster{
		GatewayExternalCertScope: ScopeDisabled,
	})
	if err != nil {
		t.Fatalf("resolve disabled scope: %v", err)
	}
	if cfg.Enabled || cfg.Scope != ScopeDisabled {
		t.Fatalf("expected disabled config, got %+v", cfg)
	}
}

func TestPushDomainTLSEventSignsPayloadAndHandlesSuccessAndDNSFailure(t *testing.T) {
	const testSecret = "super-secret-signing-key"
	var gotSig string
	var gotTS string
	var gotBody []byte

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/events/domain-tls" {
			http.NotFound(w, r)
			return
		}
		gotSig = r.Header.Get(HeaderSignature)
		gotTS = r.Header.Get(HeaderTimestamp)
		gotBody, _ = io.ReadAll(r.Body)

		var payload DomainTLSEventPayload
		_ = json.Unmarshal(gotBody, &payload)
		if len(payload.Domains) > 0 && payload.Domains[0] == "bad.example.com" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": "dns_verification_failed",
				"domains": []map[string]any{
					{"domain": "bad.example.com", "status": "failed", "reasonCode": "cname_mismatch"},
				},
			})
			return
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(DomainTLSEventResponse{
			Action: "skipped_covered",
			Domains: []DomainEventResult{
				{Domain: "app.liteyuki.org", Status: "ready", CoveredBy: "*.liteyuki.org"},
			},
		})
	}))
	defer server.Close()

	cfg := EffectiveConfig{
		Scope:         ScopePlatform,
		BaseURL:       server.URL,
		SigningSecret: testSecret,
		Timeout:       3 * time.Second,
		Enabled:       true,
	}

	resp, err := PushDomainTLSEvent(context.Background(), cfg, DomainTLSEventPayload{
		EventType:    EventDomainTLSRequested,
		RouteID:      "gwr_1",
		Domains:      []string{"app.liteyuki.org"},
		ContactEmail: "owner@example.com",
	})
	if err != nil {
		t.Fatalf("push event failed: %v", err)
	}
	if resp.Action != "skipped_covered" || len(resp.Domains) != 1 || resp.Domains[0].CoveredBy != "*.liteyuki.org" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	ts, err := strconv.ParseInt(gotTS, 10, 64)
	if err != nil {
		t.Fatalf("invalid timestamp header %q: %v", gotTS, err)
	}
	if expected := SignRequest(testSecret, ts, http.MethodPost, "/v1/events/domain-tls", gotBody); gotSig != expected {
		t.Fatalf("signature mismatch: got %q want %q", gotSig, expected)
	}

	_, err = PushDomainTLSEvent(context.Background(), cfg, DomainTLSEventPayload{
		EventType: EventDomainTLSRequested,
		RouteID:   "gwr_2",
		Domains:   []string{"bad.example.com"},
	})
	if !errors.Is(err, ErrDNSFailed) {
		t.Fatalf("expected ErrDNSFailed, got %v", err)
	}
}

func TestBatchObserveStatus(t *testing.T) {
	expires := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/certificates/status" {
			http.NotFound(w, r)
			return
		}
		domains := r.URL.Query().Get("domains")
		if !strings.Contains(domains, "a.example.com") {
			t.Fatalf("expected a.example.com in query, got %q", domains)
		}
		_ = json.NewEncoder(w).Encode(BatchStatusResponse{
			Items: []DomainCertStatus{
				{Domain: "A.EXAMPLE.COM", Status: "ready", CoveredBy: "*.example.com", Issuer: "Let's Encrypt", ExpiresAt: &expires},
			},
		})
	}))
	defer server.Close()

	cfg := EffectiveConfig{
		Scope:   ScopePlatform,
		BaseURL: server.URL,
		Timeout: 3 * time.Second,
		Enabled: true,
	}
	statuses, err := BatchObserveStatus(context.Background(), cfg, []string{"a.example.com", "a.example.com"})
	if err != nil {
		t.Fatalf("batch observe failed: %v", err)
	}
	st, ok := statuses["a.example.com"]
	if !ok || st.Status != "ready" || st.CoveredBy != "*.example.com" || st.ExpiresAt == nil {
		t.Fatalf("unexpected status map: %+v", statuses)
	}
}
