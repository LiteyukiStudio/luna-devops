package gatewayapi

import (
	"reflect"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/model"
)

func TestPlatformExternalCertSettingsSecretHandling(t *testing.T) {
	existing := model.PlatformExternalCertSettings{
		Enabled:          true,
		BaseURL:          "https://bridge.example.com",
		SigningSecretRef: "secret:ref-1",
		TimeoutSeconds:   10,
	}

	resp := PlatformExternalCertSettingsResponseFor(existing)
	if !resp.SigningSecretSet {
		t.Fatal("expected signingSecretSet=true")
	}

	// Blank input preserves stored secret ref
	next, rawSecret := PlatformExternalCertSettingsFromInput(existing, PlatformExternalCertSettingsInput{
		Enabled: true,
		BaseURL: "https://bridge2.example.com/",
	})
	if rawSecret != "" || next.SigningSecretRef != "secret:ref-1" {
		t.Fatalf("expected secret ref preserved, got ref=%q raw=%q", next.SigningSecretRef, rawSecret)
	}
	if next.BaseURL != "https://bridge2.example.com" {
		t.Fatalf("expected trimmed baseUrl, got %q", next.BaseURL)
	}

	// ClearSigningSecret clears stored secret ref
	next, rawSecret = PlatformExternalCertSettingsFromInput(existing, PlatformExternalCertSettingsInput{
		Enabled:            true,
		BaseURL:            "https://bridge2.example.com",
		ClearSigningSecret: true,
	})
	if next.SigningSecretRef != "" || rawSecret != "" {
		t.Fatalf("expected cleared secret ref, got ref=%q raw=%q", next.SigningSecretRef, rawSecret)
	}
}

func TestGatewayRouteDomainsAndDiff(t *testing.T) {
	route := model.GatewayRoute{
		Host:            "Blog.Example.com",
		HostnameAliases: "www.blog.example.com, alt.example.com\nblog.example.com",
	}
	domains := gatewayRouteDomains(route)
	want := []string{"blog.example.com", "www.blog.example.com", "alt.example.com"}
	if !reflect.DeepEqual(domains, want) {
		t.Fatalf("got domains %v, want %v", domains, want)
	}

	removed := diffRemovedDomains(domains, []string{"blog.example.com", "new.example.com"})
	wantRemoved := []string{"www.blog.example.com", "alt.example.com"}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Fatalf("got removed %v, want %v", removed, wantRemoved)
	}
}

func TestExternalCertCooldownIsolation(t *testing.T) {
	h := &Handler{}
	if retry, limited := h.claimExternalCertCooldown("gwr_1", false, 60); limited || retry != 0 {
		t.Fatalf("should not be limited on first claim, got limited=%v retry=%d", limited, retry)
	}
	if retry, limited := h.claimExternalCertCooldown("gwr_1", false, 60); !limited || retry <= 0 {
		t.Fatalf("expected second normal claim limited, got limited=%v retry=%d", limited, retry)
	}
	// Force trigger uses independent bucket
	if retry, limited := h.claimExternalCertCooldown("gwr_1", true, 300); limited || retry != 0 {
		t.Fatalf("force trigger should not be blocked by normal trigger bucket, got limited=%v retry=%d", limited, retry)
	}
	h.clearExternalCertCooldown("gwr_1")
	if _, limited := h.claimExternalCertCooldown("gwr_1", false, 60); limited {
		t.Fatal("should not be limited after clear")
	}
}

func TestGatewayRouteAccessURLExternalTLSNormalizesPort80(t *testing.T) {
	route := model.GatewayRoute{
		Host:    "blog.example.com",
		Path:    "/",
		TLSMode: "external",
	}
	got := gatewayRouteAccessURL(route, "http", 80)
	if got != "https://blog.example.com" {
		t.Fatalf("expected https://blog.example.com, got %q", got)
	}
}
