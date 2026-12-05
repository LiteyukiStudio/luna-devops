package scheduledjob

import (
	"testing"
	"time"
)

func TestParseAndPreviewNextRuns(t *testing.T) {
	base := time.Date(2026, 5, 1, 2, 30, 0, 0, time.FixedZone("CST", 8*3600))
	runs, err := PreviewNextRuns("0 3 * * *", "Asia/Shanghai", base, 3)
	if err != nil {
		t.Fatalf("PreviewNextRuns returned error: %v", err)
	}
	if len(runs) != 3 {
		t.Fatalf("expected 3 runs, got %d", len(runs))
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	if got := runs[0].In(loc).Format("2006-01-02 15:04"); got != "2026-05-01 03:00" {
		t.Fatalf("first run = %s, want 2026-05-01 03:00", got)
	}
	if got := runs[1].In(loc).Format("2006-01-02 15:04"); got != "2026-05-02 03:00" {
		t.Fatalf("second run = %s, want 2026-05-02 03:00", got)
	}
}

func TestParseScheduleRejectsInvalid(t *testing.T) {
	if _, _, err := ParseSchedule("@every 5m", "UTC"); err == nil {
		t.Fatal("expected descriptor expression to be rejected")
	}
	if _, _, err := ParseSchedule("0 3 * * *", "Invalid/Zone"); err == nil {
		t.Fatal("expected invalid timezone to be rejected")
	}
}
