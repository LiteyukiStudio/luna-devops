package tasks

import (
	"context"
	"encoding/json"

	"github.com/hibiken/asynq"
)

const (
	TypeScheduledJobScan = "scheduled_job:scan"
	TypeScheduledJobRun  = "scheduled_job:run"
)

type ScheduledJobScanPayload struct{}

type ScheduledJobRunPayload struct {
	RunID          string `json:"runId"`
	ScheduledJobID string `json:"scheduledJobId"`
	ProjectID      string `json:"projectId"`
	ActorID        string `json:"actorId"`
}

func NewScheduledJobScanTask(payload ScheduledJobScanPayload) (*asynq.Task, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return asynq.NewTask(TypeScheduledJobScan, body), nil
}

func NewScheduledJobRunTask(payload ScheduledJobRunPayload) (*asynq.Task, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return asynq.NewTask(TypeScheduledJobRun, body), nil
}

func (c *Client) EnqueueScheduledJobRun(ctx context.Context, payload ScheduledJobRunPayload) (*asynq.TaskInfo, error) {
	task, err := NewScheduledJobRunTask(payload)
	if err != nil {
		return nil, err
	}
	return c.enqueueWithPolicy(ctx, task, PolicyForType(TypeScheduledJobRun), asynq.TaskID("sjobrun-"+payload.RunID))
}
