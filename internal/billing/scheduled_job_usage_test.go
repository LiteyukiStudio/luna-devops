package billing

import (
	"context"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSettleScheduledJobRunBillsByExactSecondsAndIdempotently(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.Project{},
		&model.UserWallet{},
		&model.BillingRateRule{},
		&model.BillingUsageRecord{},
		&model.BillingLedgerEntry{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	user := model.User{ID: "usr_sjob", Name: "sjob", Email: "sjob@example.com"}
	project := model.Project{ID: "prj_sjob", Name: "sjob", Identifier: "sjob", BillingOwnerUserID: user.ID}
	db.Create(&user)
	db.Create(&project)

	svc := Service{DB: db}
	if err := svc.EnsureDefaultRateRules(); err != nil {
		t.Fatalf("ensure default rates: %v", err)
	}
	start := time.Date(2026, 5, 1, 3, 0, 0, 0, time.UTC)
	end := start.Add(90 * time.Second) // 90 seconds = 0.025 hours
	run := model.ScheduledJobRun{
		ID:             "sjrun_1",
		ScheduledJobID: "sjob_1",
		ProjectID:      project.ID,
		JobName:        "nightly-backup",
		JobType:        model.ScheduledJobTypeScriptJob,
		Status:         model.ScheduledJobRunStatusSucceeded,
		CPURequest:     "1000m",
		MemoryRequest:  "2Gi",
		StartedAt:      &start,
		FinishedAt:     &end,
		TriggeredBy:    user.ID,
	}
	if err := svc.SettleScheduledJobRun(ScheduledJobUsageInput{
		Context:    context.Background(),
		Run:        run,
		FinishedAt: end,
		ActorID:    user.ID,
	}); err != nil {
		t.Fatalf("SettleScheduledJobRun: %v", err)
	}
	// Idempotent second call
	if err := svc.SettleScheduledJobRun(ScheduledJobUsageInput{
		Context:    context.Background(),
		Run:        run,
		FinishedAt: end,
		ActorID:    user.ID,
	}); err != nil {
		t.Fatalf("second SettleScheduledJobRun: %v", err)
	}

	var usages []model.BillingUsageRecord
	if err := db.Where("resource_type = ? AND resource_id = ?", ResourceTypeScheduledJobRun, run.ID).Order("meter ASC").Find(&usages).Error; err != nil {
		t.Fatalf("query usages: %v", err)
	}
	if len(usages) != 2 {
		t.Fatalf("expected 2 usage records (cpu + memory), got %d", len(usages))
	}
	// 1 vCPU * 0.025h * 30 = 0.75 credits; 2 GiB * 0.025h * 6 = 0.30 credits
	wantCPU := decimal.RequireFromString("0.75")
	wantMem := decimal.RequireFromString("0.3")
	if !usages[0].AmountCredits.Equal(wantCPU) {
		t.Fatalf("cpu amount = %s, want %s", usages[0].AmountCredits, wantCPU)
	}
	if !usages[1].AmountCredits.Equal(wantMem) {
		t.Fatalf("memory amount = %s, want %s", usages[1].AmountCredits, wantMem)
	}

	// container_exec should not bill additional pod runtime
	execRun := run
	execRun.ID = "sjrun_exec"
	execRun.JobType = model.ScheduledJobTypeContainerExec
	if err := svc.SettleScheduledJobRun(ScheduledJobUsageInput{
		Context:    context.Background(),
		Run:        execRun,
		FinishedAt: end,
		ActorID:    user.ID,
	}); err != nil {
		t.Fatalf("exec settle: %v", err)
	}
	var execCount int64
	db.Model(&model.BillingUsageRecord{}).Where("resource_id = ?", execRun.ID).Count(&execCount)
	if execCount != 0 {
		t.Fatalf("expected 0 usage records for container_exec, got %d", execCount)
	}
}
