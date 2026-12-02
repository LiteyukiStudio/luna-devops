package announcement

import (
	"testing"

	"github.com/LiteyukiStudio/devops/internal/inbox"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
)

func TestSummaryExcerpt(t *testing.T) {
	if got := SummaryExcerpt("  Planned maintenance tonight  ", "# Ignored"); got != "Planned maintenance tonight" {
		t.Fatalf("expected explicit summary, got %q", got)
	}
	if got := SummaryExcerpt("", "# Release v2.4\n\n- Added announcements\n- Third line"); got != "Release v2.4 Added announcements" {
		t.Fatalf("unexpected markdown excerpt: %q", got)
	}
}

func TestToneAndStatusValidation(t *testing.T) {
	for _, tone := range []string{model.AnnouncementToneInfo, model.AnnouncementToneWarning, model.AnnouncementToneDanger, model.AnnouncementTonePromo} {
		if !ValidTone(tone) {
			t.Fatalf("expected tone %q to be valid", tone)
		}
	}
	if ValidTone("unknown") {
		t.Fatal("expected unknown tone to be invalid")
	}
	for _, status := range []string{model.AnnouncementStatusDraft, model.AnnouncementStatusPublished, model.AnnouncementStatusArchived} {
		if !ValidStatus(status) {
			t.Fatalf("expected status %q to be valid", status)
		}
	}
	if ValidStatus("deleted") {
		t.Fatal("expected deleted status to be invalid")
	}
	if got := toneToInboxPriority(model.AnnouncementToneDanger); got != inbox.PriorityCritical {
		t.Fatalf("expected critical priority, got %q", got)
	}
	if got := toneToNotificationSeverity(model.AnnouncementToneWarning); got != notification.SeverityWarning {
		t.Fatalf("expected warning severity, got %q", got)
	}
}
