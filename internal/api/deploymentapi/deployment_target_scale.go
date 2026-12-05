package deploymentapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

func nextPreviousReplicas(currentReplicas, currentPrevious, desiredReplicas int) int {
	if desiredReplicas == 0 && currentReplicas > 0 {
		return currentReplicas
	}
	if desiredReplicas > 0 {
		return 0
	}
	return currentPrevious
}

func (h *Handlers) ScaleDeploymentTarget(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionDeploymentUpdate)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	var input struct {
		Replicas *int `json:"replicas"`
	}
	if !bindJSON(ctx, &input) {
		return
	}
	if input.Replicas == nil || *input.Replicas < 0 || *input.Replicas > 100 {
		writeArgumentErrorCode(ctx, http.StatusBadRequest, "deployment_target.invalid_replicas", "replicas must be between 0 and 100", "replicas", nil, false)
		return
	}
	desired := *input.Replicas

	var existing model.DeploymentTarget
	if err := h.host.DBFor(ctx).First(&existing, "id = ? AND project_id = ? AND application_id = ?",
		ctx.Param("targetId"), project.ID, ctx.Param("applicationId")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "deployment_target.not_found", "deployment target not found")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.host.EnsureDeploymentTargetCanMutate(ctx, existing) {
		return
	}
	if desired > 0 && existing.Replicas == 0 {
		if !h.host.EnsureBillingAllowsDeployChange(ctx, project.ID) {
			return
		}
	}

	nextPrev := nextPreviousReplicas(existing.Replicas, existing.PreviousReplicas, desired)
	scaleOutcome := deploymentTargetScaleOutcome{}
	err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.DeploymentTarget{}).
			Where("id = ? AND project_id = ?", existing.ID, project.ID).
			Updates(map[string]any{
				"replicas":          desired,
				"previous_replicas": nextPrev,
			}).Error; err != nil {
			return err
		}
		if existing.Replicas == desired {
			return nil
		}
		scaleOutcome.attempted = true
		var scaleErr error
		scaleOutcome.workloadFound, scaleErr = h.scaleDeploymentTargetReplicas(ctx.Request.Context(), project, existing, desired)
		return scaleErr
	})
	if err != nil {
		var scaleErr *deploymentTargetScaleError
		if errors.As(err, &scaleErr) {
			h.host.AuditWithContext(user.ID, "deployment_target.scale", existing.ID, false, scaleErr.Error(), ctx.Request.Context())
			writeDeploymentTargetScaleError(ctx, scaleErr)
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if scaleOutcome.attempted {
		message := "workload_not_found"
		if scaleOutcome.workloadFound {
			if desired == 0 {
				message = "scaled_to_zero"
			} else {
				message = "scaled_to_positive"
			}
		}
		h.host.AuditWithContext(user.ID, "deployment_target.scale", existing.ID, true, message, ctx.Request.Context())
	}
	existing.Replicas = desired
	existing.PreviousReplicas = nextPrev
	existing, _ = h.deploymentTargetWithHookBindings(existing, ctx.Request.Context())
	existing = h.observeDeploymentTarget(ctx.Request.Context(), project, existing)
	mountsByTarget, err := h.deploymentTargetVolumeMountsByTarget(ctx.Request.Context(), []model.DeploymentTarget{existing})
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, deploymentTargetResponseFromModel(existing, mountsByTarget[existing.ID]))
}

const deploymentTargetScaleTimeout = 10 * time.Second

type applicationWorkloadScaler interface {
	ScaleApplicationWorkload(ctx context.Context, spec kubeprovider.ApplicationResourcesSpec, replicas int32) error
}

type deploymentTargetScaleError struct {
	cause error
}

func (e *deploymentTargetScaleError) Error() string { return e.cause.Error() }
func (e *deploymentTargetScaleError) Unwrap() error { return e.cause }

type deploymentTargetScaleOutcome struct {
	attempted     bool
	workloadFound bool
}

func (h *Handlers) scaleDeploymentTargetReplicas(ctx context.Context, project model.Project, current model.DeploymentTarget, desired int) (bool, error) {
	cluster, err := h.host.RuntimeClusterForDeploymentTargetValue(current, ctx)
	if err != nil {
		return false, &deploymentTargetScaleError{cause: fmt.Errorf("resolve runtime cluster: %w", err)}
	}
	kubeconfig := h.secrets.ResolveContext(ctx, cluster.KubeconfigRef)
	if strings.TrimSpace(kubeconfig) == "" {
		return false, &deploymentTargetScaleError{cause: errors.New("runtime cluster kubeconfig is not configured")}
	}
	client, err := kubeprovider.NewClientFromKubeconfig(kubeconfig)
	if err != nil {
		return false, &deploymentTargetScaleError{cause: fmt.Errorf("create runtime cluster client: %w", err)}
	}
	scaleCtx, cancel := context.WithTimeout(ctx, deploymentTargetScaleTimeout)
	defer cancel()
	found, err := scaleDeploymentTargetWorkload(scaleCtx, client, deploymentTargetNamespace(project, current), current, desired)
	if err != nil {
		return false, &deploymentTargetScaleError{cause: err}
	}
	return found, nil
}

func scaleDeploymentTargetWorkload(ctx context.Context, scaler applicationWorkloadScaler, namespace string, target model.DeploymentTarget, desired int) (bool, error) {
	if desired < 0 {
		return false, errors.New("deployment replicas cannot be negative")
	}
	err := scaler.ScaleApplicationWorkload(ctx, kubeprovider.ApplicationResourcesSpec{
		Name:               deploymentTargetResourceName(target),
		Namespace:          namespace,
		ProjectID:          target.ProjectID,
		ApplicationID:      target.ApplicationID,
		DeploymentTargetID: target.ID,
		WorkloadType:       normalizeWorkloadType(target.WorkloadType),
	}, int32(desired))
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

func writeDeploymentTargetScaleError(ctx *gin.Context, err error) {
	var ownershipError *kubeprovider.ResourceOwnershipConflictError
	if errors.As(err, &ownershipError) {
		writeErrorCode(ctx, http.StatusConflict, kubeprovider.ResourceOwnershipConflictCode, "The runtime workload belongs to another resource lifecycle.")
		return
	}
	status := http.StatusBadGateway
	if apierrors.IsConflict(err) {
		status = http.StatusConflict
	} else if errors.Is(err, context.DeadlineExceeded) {
		status = http.StatusGatewayTimeout
	}
	writeArgumentErrorCode(ctx, status, "deployment_target.scale_failed", "The deployment replica count could not be applied to the runtime cluster.", "replicas", nil, true)
}
