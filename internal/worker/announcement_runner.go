package worker

import (
	"context"
	"encoding/json"

	"github.com/LiteyukiStudio/devops/internal/announcement"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/hibiken/asynq"
)

func (r *Runner) handleAnnouncementDeliver(ctx context.Context, task *asynq.Task) error {
	var payload tasks.AnnouncementDeliverPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return err
	}
	_, err := announcement.Deliver(ctx, r.db, r.secrets, r.publicBaseURL, payload.DeliveryID, nil)
	return err
}
