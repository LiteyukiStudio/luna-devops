package billing

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/shopspring/decimal"
)

type ScheduledJobUsageInput struct {
	Context    context.Context
	Run        model.ScheduledJobRun
	FinishedAt time.Time
	ActorID    string
}

// SettleScheduledJobRun bills a script_job run by exact elapsed seconds using
// runtime CPU/memory hourly rates (falling back to build minute rates * 60 if
// runtime rates are disabled/zero).
func (s Service) SettleScheduledJobRun(input ScheduledJobUsageInput) error {
	service := s
	if input.Context != nil {
		service.DB = s.DB.WithContext(input.Context)
	}
	if input.Run.ID == "" || input.Run.ProjectID == "" || input.Run.StartedAt == nil {
		return nil
	}
	if input.Run.JobType != model.ScheduledJobTypeScriptJob {
		return nil
	}
	periodStart := *input.Run.StartedAt
	periodEnd := input.FinishedAt
	if input.Run.FinishedAt != nil {
		periodEnd = *input.Run.FinishedAt
	}
	if !periodEnd.After(periodStart) {
		periodEnd = periodStart.Add(time.Second)
	}
	durationSeconds := int64(periodEnd.Sub(periodStart) / time.Second)
	if durationSeconds < 1 {
		durationSeconds = 1
	}
	durationHours := decimal.NewFromInt(durationSeconds).Div(decimal.NewFromInt(3600))
	cpuCores := cpuCoresFromQuantity(input.Run.CPURequest)
	memoryGiB := memoryGiBFromQuantity(input.Run.MemoryRequest)
	cpuCoreHours := cpuCores.Mul(durationHours)
	memoryGiBHours := memoryGiB.Mul(durationHours)

	cpuRate, err := service.rate(MeterRuntimeCPU)
	if err != nil {
		return err
	}
	if !cpuRate.IsPositive() {
		if buildCPURate, bErr := service.rate("build.cpu_vcpu_minute"); bErr == nil && buildCPURate.IsPositive() {
			cpuRate = buildCPURate.Mul(decimal.NewFromInt(60))
		}
	}
	memoryRate, err := service.rate(MeterRuntimeMemory)
	if err != nil {
		return err
	}
	if !memoryRate.IsPositive() {
		if buildMemRate, bErr := service.rate("build.memory_gib_minute"); bErr == nil && buildMemRate.IsPositive() {
			memoryRate = buildMemRate.Mul(decimal.NewFromInt(60))
		}
	}

	metadata, _ := json.Marshal(map[string]any{
		"scheduledJobId":     input.Run.ScheduledJobID,
		"scheduledJobRunId":  input.Run.ID,
		"jobName":            input.Run.JobName,
		"deploymentTargetId": input.Run.DeploymentTargetID,
		"durationSeconds":    durationSeconds,
		"cpuRequest":         input.Run.CPURequest,
		"memoryRequest":      input.Run.MemoryRequest,
		"cpuCores":           cpuCores.String(),
		"memoryGiB":          memoryGiB.String(),
		"status":             input.Run.Status,
	})
	now := time.Now().UTC()
	records := make([]model.BillingUsageRecord, 0, 2)
	if cpuCoreHours.IsPositive() {
		records = append(records, model.BillingUsageRecord{
			ID:            id.New("busg"),
			ProjectID:     input.Run.ProjectID,
			ApplicationID: input.Run.ApplicationID,
			Meter:         MeterRuntimeCPU,
			Quantity:      cpuCoreHours,
			Unit:          "vcpu_hour",
			AmountCredits: cpuCoreHours.Mul(cpuRate),
			ResourceType:  ResourceTypeScheduledJobRun,
			ResourceID:    input.Run.ID,
			PeriodStart:   periodStart,
			PeriodEnd:     periodEnd,
			Status:        "settled",
			Metadata:      string(metadata),
			SettledAt:     &now,
		})
	}
	if memoryGiBHours.IsPositive() {
		records = append(records, model.BillingUsageRecord{
			ID:            id.New("busg"),
			ProjectID:     input.Run.ProjectID,
			ApplicationID: input.Run.ApplicationID,
			Meter:         MeterRuntimeMemory,
			Quantity:      memoryGiBHours,
			Unit:          "gib_hour",
			AmountCredits: memoryGiBHours.Mul(memoryRate),
			ResourceType:  ResourceTypeScheduledJobRun,
			ResourceID:    input.Run.ID,
			PeriodStart:   periodStart,
			PeriodEnd:     periodEnd,
			Status:        "settled",
			Metadata:      string(metadata),
			SettledAt:     &now,
		})
	}
	actorID := input.ActorID
	if actorID == "" {
		actorID = input.Run.TriggeredBy
	}
	if err := service.debitUsages(records, ReasonScheduledJobUsage, "Scheduled job runtime usage", actorID); err != nil && !errors.Is(err, ErrAlreadySettled) {
		return err
	}
	return nil
}
