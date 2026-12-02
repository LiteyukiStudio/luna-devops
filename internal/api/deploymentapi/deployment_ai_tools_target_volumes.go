package deploymentapi

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/runtimecluster"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"gorm.io/gorm"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

// --- Tool 7: delivery_configure_target_volumes ---

type aiTargetVolumeMountUpsertInput struct {
	LogicalName       string `json:"logicalName,omitempty" desc:"挂载逻辑名称（小写 DNS label；省略时优先继承同路径存量挂载名，否则按路径 basename 生成）"`
	SourceType        string `json:"sourceType" required:"true" enum:"projectVolume|emptyDir" desc:"卷来源类型：projectVolume 或 emptyDir"`
	ProjectVolume     string `json:"projectVolume,omitempty" desc:"项目数据卷 ID（pvol_xxx）或 displayName（sourceType=projectVolume 时必填）"`
	MountPath         string `json:"mountPath,omitempty" desc:"Filesystem 卷或 emptyDir 的容器内非根绝对挂载路径"`
	DevicePath        string `json:"devicePath,omitempty" desc:"Block 块设备卷的容器内非根绝对设备路径"`
	ReadOnly          *bool  `json:"readOnly,omitempty" desc:"是否只读挂载（emptyDir 禁止设为 true）"`
	EmptyDirMedium    string `json:"emptyDirMedium,omitempty" desc:"emptyDir 介质：省略或空串表示默认磁盘，Memory 表示内存盘"`
	EmptyDirSizeLimit string `json:"emptyDirSizeLimit,omitempty" desc:"可选 emptyDir 容量上限（如 512Mi）"`
}

type deliveryConfigureTargetVolumesInput struct {
	Project      string                           `json:"project" required:"true" desc:"项目 ID（prj_xxx）或唯一标识（identifier）"`
	Application  string                           `json:"application" required:"true" desc:"应用 ID（app_xxx）、唯一标识或唯一名称"`
	Target       string                           `json:"target" required:"true" desc:"部署目标 ID（dplt_xxx）、stage 或同应用唯一名称"`
	UpsertMounts []aiTargetVolumeMountUpsertInput `json:"upsertMounts,omitempty" desc:"增量新增或恢复的数据卷/临时目录挂载项"`
	RemoveMounts []string                         `json:"removeMounts,omitempty" desc:"按 logicalName、mountPath 或 devicePath 解绑的数据卷挂载项"`
}

type deliveryConfigureTargetVolumesOutput struct {
	ID                 string                               `json:"id"`
	DeploymentTargetID string                               `json:"deploymentTargetId"`
	ProjectID          string                               `json:"projectId"`
	ApplicationID      string                               `json:"applicationId"`
	Stage              string                               `json:"stage"`
	ClusterID          string                               `json:"clusterId"`
	Volumes            []deploymentTargetDataVolumeResponse `json:"volumes"`
	RequiresRelease    bool                                 `json:"requiresRelease"`
}

// ============================================================================
// Tool 7 Implementation: delivery_configure_target_volumes
// ============================================================================

type preparedVolumePatchPlan struct {
	app                model.Application
	effectiveClusterID string
	user               model.User
	upserts            []deploymentTargetDataVolumeInput
	removeMountIDs     []string
	changes            []aitool.PreviewChange
	project            model.Project
	target             model.DeploymentTarget
}

func (h *Handler) prepareVolumePatchPlan(tc *aitool.ToolContext, in deliveryConfigureTargetVolumesInput) (preparedVolumePatchPlan, error) {
	user, project, app, target, db, err := h.resolveAIMutableTarget(tc, in.Project, in.Application, in.Target, authz.ActionDeploymentUpdate, authz.ActionVolumeWrite, "volume:write permission is required")
	if err != nil {
		return preparedVolumePatchPlan{}, err
	}
	if len(in.UpsertMounts) == 0 && len(in.RemoveMounts) == 0 {
		return preparedVolumePatchPlan{}, aitool.BadRequest("argument_invalid", "specify at least one item in upsertMounts or removeMounts")
	}

	// Resolve effective cluster ID (backfilling historical empty target.ClusterID)
	effectiveClusterID := strings.TrimSpace(target.ClusterID)
	if effectiveClusterID == "" {
		resolvedCluster, cErr := runtimecluster.ResolveForTarget(db, "")
		if cErr != nil {
			return preparedVolumePatchPlan{}, aitool.BadRequest("runtime_cluster.not_configured", "no active runtime cluster is configured for this deployment target")
		}
		effectiveClusterID = resolvedCluster.ID
	}

	volSvc := volume.NewGormService(db)
	existingMounts, err := volSvc.ListDeploymentTargetMounts(tc.Context(), project.ID, target.ID)
	if err != nil {
		return preparedVolumePatchPlan{}, mapVolumeDomainError(err)
	}

	var changes []aitool.PreviewChange
	removeIDSet := map[string]bool{}
	var removeMountIDs []string
	for _, rawRem := range in.RemoveMounts {
		rem := strings.TrimSpace(rawRem)
		if rem == "" {
			continue
		}
		cleanedPath := ""
		if strings.HasPrefix(rem, "/") {
			cleanedPath = path.Clean(rem)
		}
		var matched *model.DeploymentVolumeMount
		for i := range existingMounts {
			m := &existingMounts[i]
			if m.ActivationState == model.DeploymentVolumeActivationReleasePending {
				continue
			}
			if m.LogicalName == rem ||
				(cleanedPath != "" && (optionalStringValue(m.MountPath) == cleanedPath || optionalStringValue(m.DevicePath) == cleanedPath)) {
				matched = m
				break
			}
		}
		if matched == nil {
			return preparedVolumePatchPlan{}, aitool.NotFound("volume.mount_not_found", fmt.Sprintf("volume mount %q was not found on this deployment target", rem))
		}
		if !removeIDSet[matched.ID] {
			removeIDSet[matched.ID] = true
			removeMountIDs = append(removeMountIDs, matched.ID)
			changes = append(changes, aitool.PreviewChange{
				Field:  "volumeMount:" + matched.LogicalName,
				Before: firstNonEmpty(optionalStringValue(matched.MountPath), optionalStringValue(matched.DevicePath)),
				Action: "unbind",
			})
		}
	}

	// Build normalized upsert inputs, inheriting existing logicalName by path if omitted!
	rawUpserts := make([]deploymentTargetDataVolumeInput, 0, len(in.UpsertMounts))
	for idx, item := range in.UpsertMounts {
		st := strings.TrimSpace(item.SourceType)
		if st != "projectVolume" && st != "emptyDir" {
			return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", "sourceType must be projectVolume or emptyDir")
		}
		rawLogical := strings.TrimSpace(item.LogicalName)
		if rawLogical != "" {
			if len(rawLogical) > 63 || !aiDNSLabelPattern.MatchString(rawLogical) {
				return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", fmt.Sprintf("logicalName %q must be a lowercase DNS label (^[a-z0-9]([-a-z0-9]*[a-z0-9])?$)", rawLogical))
			}
		}

		scratchCtx, rec := newScratchGin(tc)
		mountPath := strings.TrimSpace(item.MountPath)
		devicePath := strings.TrimSpace(item.DevicePath)
		var pvID string

		if st == "projectVolume" {
			vol, vErr := resolveProjectVolume(db, project.ID, item.ProjectVolume)
			if vErr != nil {
				return preparedVolumePatchPlan{}, vErr
			}
			if !volume.CanAttachProjectVolume(vol) {
				return preparedVolumePatchPlan{}, aitool.Conflict("volume.state_conflict", fmt.Sprintf("projectVolume %s (%s) is not attachable", vol.ID, vol.LifecycleState))
			}
			if strings.TrimSpace(vol.ClusterID) != effectiveClusterID {
				return preparedVolumePatchPlan{}, aitool.Conflict("volume.incompatible_cluster", fmt.Sprintf("projectVolume %s belongs to cluster %s, but target uses cluster %s", vol.ID, vol.ClusterID, effectiveClusterID))
			}
			if strings.EqualFold(strings.TrimSpace(vol.VolumeMode), string(corev1.PersistentVolumeBlock)) {
				if devicePath == "" || mountPath != "" {
					return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", fmt.Sprintf("Block volume %s requires devicePath and forbids mountPath", vol.DisplayName))
				}
				var ok bool
				devicePath, ok = normalizeDataDevicePath(scratchCtx, devicePath)
				if !ok {
					return preparedVolumePatchPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "volume.invalid_input", "invalid devicePath")
				}
			} else {
				if mountPath == "" || devicePath != "" {
					return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", fmt.Sprintf("Filesystem volume %s requires mountPath and forbids devicePath", vol.DisplayName))
				}
				var ok bool
				mountPath, ok = normalizeDataMountPath(scratchCtx, mountPath)
				if !ok {
					return preparedVolumePatchPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "volume.invalid_input", "invalid mountPath")
				}
			}
			if strings.TrimSpace(item.EmptyDirMedium) != "" || strings.TrimSpace(item.EmptyDirSizeLimit) != "" {
				return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", "projectVolume mount cannot set emptyDirMedium or emptyDirSizeLimit")
			}
			pvID = vol.ID
		} else {
			if strings.TrimSpace(item.ProjectVolume) != "" || devicePath != "" || boolVal(item.ReadOnly, false) {
				return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", "emptyDir mount requires mountPath and forbids projectVolume, devicePath, and readOnly=true")
			}
			var ok bool
			mountPath, ok = normalizeDataMountPath(scratchCtx, mountPath)
			if !ok {
				return preparedVolumePatchPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "volume.invalid_input", "invalid mountPath")
			}
			med := strings.TrimSpace(item.EmptyDirMedium)
			if med != "" && med != string(corev1.StorageMediumMemory) {
				return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", "emptyDirMedium must be empty or Memory")
			}
			if lim := strings.TrimSpace(item.EmptyDirSizeLimit); lim != "" {
				q, qErr := resource.ParseQuantity(lim)
				if qErr != nil || q.Sign() <= 0 {
					return preparedVolumePatchPlan{}, aitool.BadRequest("volume.invalid_input", "emptyDirSizeLimit must be a positive Kubernetes quantity")
				}
			}
		}

		// Inherit existing logicalName by normalized mountPath/devicePath when omitted!
		if rawLogical == "" {
			for _, em := range existingMounts {
				if removeIDSet[em.ID] {
					continue
				}
				if (mountPath != "" && optionalStringValue(em.MountPath) == mountPath) ||
					(devicePath != "" && optionalStringValue(em.DevicePath) == devicePath) {
					rawLogical = em.LogicalName
					break
				}
			}
			if rawLogical == "" {
				rawLogical = normalizeDataVolumeName("", firstNonEmpty(mountPath, devicePath), len(existingMounts)+idx)
			}
		}

		var emptyDir *deploymentTargetEmptyDirInput
		if st == "emptyDir" {
			emptyDir = &deploymentTargetEmptyDirInput{
				Medium:    normalizeEmptyDirMedium(item.EmptyDirMedium),
				SizeLimit: strings.TrimSpace(item.EmptyDirSizeLimit),
			}
		}
		dv := deploymentTargetDataVolumeInput{
			LogicalName:     rawLogical,
			SourceType:      st,
			ProjectVolumeID: pvID,
			MountPath:       mountPath,
			DevicePath:      devicePath,
			ReadOnly:        boolVal(item.ReadOnly, false),
			EmptyDir:        emptyDir,
		}
		rawUpserts = append(rawUpserts, dv)
		changes = append(changes, aitool.PreviewChange{
			Field:  "volumeMount:" + rawLogical,
			After:  fmt.Sprintf("%s -> %s", firstNonEmpty(pvID, "emptyDir"), firstNonEmpty(mountPath, devicePath)),
			Action: "bind",
		})
	}

	// Build combined desired mounts (surviving existing + upserts) to validate pairwise conflicts & active volume replacement
	var resultingMountPaths []string
	seenLogical := map[string]bool{}
	seenDevice := map[string]bool{}

	for _, em := range existingMounts {
		if removeIDSet[em.ID] || em.ActivationState == model.DeploymentVolumeActivationReleasePending {
			continue
		}
		overriddenByUpsert := false
		for _, up := range rawUpserts {
			if up.LogicalName == em.LogicalName ||
				(up.MountPath != "" && optionalStringValue(em.MountPath) == up.MountPath) ||
				(up.DevicePath != "" && optionalStringValue(em.DevicePath) == up.DevicePath) {
				// Check if identical; if not identical, reject replacing an active/reserved mount without unbinding first!
				wanted, _ := volumeReserveInputFromDTO(target, up)
				if !deploymentVolumeMountMatches(em, wanted) {
					return preparedVolumePatchPlan{}, aitool.NewErrorWithHint(
						http.StatusConflict,
						volume.CodeBindingConflict,
						fmt.Sprintf("existing volume mount %q (%s) cannot be replaced in-place while %s", em.LogicalName, firstNonEmpty(optionalStringValue(em.MountPath), optionalStringValue(em.DevicePath)), em.ActivationState),
						"First remove the existing mount via `removeMounts` (and call `delivery_deploy_target` if active to detach the PVC), then bind the new volume.",
					)
				}
				overriddenByUpsert = true
				break
			}
		}
		if overriddenByUpsert {
			continue
		}
		seenLogical[em.LogicalName] = true
		if mp := optionalStringValue(em.MountPath); mp != "" {
			resultingMountPaths = append(resultingMountPaths, mp)
		}
		if dp := optionalStringValue(em.DevicePath); dp != "" {
			seenDevice[dp] = true
		}
	}

	for _, up := range rawUpserts {
		if seenLogical[up.LogicalName] {
			return preparedVolumePatchPlan{}, aitool.Conflict(volume.CodeBindingConflict, fmt.Sprintf("duplicate volume logicalName %q", up.LogicalName))
		}
		seenLogical[up.LogicalName] = true
		if up.MountPath != "" {
			for _, cur := range resultingMountPaths {
				if pathsOverlapOrNest(up.MountPath, cur) {
					return preparedVolumePatchPlan{}, aitool.Conflict(volume.CodeBindingConflict, fmt.Sprintf("volume mountPath %q conflicts with %q", up.MountPath, cur))
				}
			}
			resultingMountPaths = append(resultingMountPaths, up.MountPath)
		} else if up.DevicePath != "" {
			if seenDevice[up.DevicePath] {
				return preparedVolumePatchPlan{}, aitool.Conflict(volume.CodeBindingConflict, fmt.Sprintf("duplicate volume devicePath %q", up.DevicePath))
			}
			seenDevice[up.DevicePath] = true
		}
	}

	if len(seenLogical) > maxDeploymentDataVolumes {
		return preparedVolumePatchPlan{}, aitool.BadRequest(volume.CodeInvalidInput, "deployment dataVolumes exceeds the maximum item count (32)")
	}

	// Symmetric path conflict check against target & enabled ConfigSet configFiles + secretFiles!
	if err := validateTargetEffectiveFilesAndEnvForTarget(db, project.ID, target, resultingMountPaths); err != nil {
		return preparedVolumePatchPlan{}, err
	}

	return preparedVolumePatchPlan{
		user:               user,
		project:            project,
		app:                app,
		target:             target,
		effectiveClusterID: effectiveClusterID,
		upserts:            rawUpserts,
		removeMountIDs:     removeMountIDs,
		changes:            changes,
	}, nil
}

func mapVolumeDomainError(err error) *aitool.ToolError {
	if te, ok := aitool.AsToolError(err); ok {
		return te
	}
	code := volume.ErrorCode(err)
	switch code {
	case volume.CodeNotFound:
		return aitool.NotFound(code, err.Error())
	case volume.CodeBindingConflict, volume.CodeStateConflict, volume.CodeIncompatibleCluster, volume.CodeInUse, volume.CodeNameConflict, volume.CodeClaimConflict, volume.CodeRevisionConflict:
		return aitool.Conflict(code, err.Error())
	case "":
		return aitool.BadRequest("volume.operation_failed", err.Error())
	default:
		return aitool.BadRequest(code, err.Error())
	}
}

func (h *Handler) previewDeliveryConfigureTargetVolumes(tc *aitool.ToolContext, in deliveryConfigureTargetVolumesInput) (*aitool.PreviewResult, error) {
	plan, err := h.prepareVolumePatchPlan(tc, in)
	if err != nil {
		return nil, err
	}
	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("增量更新部署目标 %s/%s 的数据卷挂载", plan.app.Identifier, plan.target.Stage),
			TargetResource: fmt.Sprintf("%s/%s", plan.app.Identifier, plan.target.Stage),
			TargetID:       plan.target.ID,
			ProjectID:      plan.project.ID,
			Changes:        plan.changes,
			Warnings:       []string{"Volume mount changes take effect on live Pods after calling `delivery_deploy_target`."},
		},
	}, nil
}

func (h *Handler) executeDeliveryConfigureTargetVolumes(tc *aitool.ToolContext, in deliveryConfigureTargetVolumesInput) (deliveryConfigureTargetVolumesOutput, error) {
	plan, err := h.prepareVolumePatchPlan(tc, in)
	if err != nil {
		return deliveryConfigureTargetVolumesOutput{}, err
	}
	ctx := tc.Context()
	db := h.aiDB(tc)
	changes := deploymentVolumeMountChanges{}
	requiresRelease := false

	txErr := db.Transaction(func(tx *gorm.DB) error {
		volRepo := volume.NewGormRepository(tx)
		lockedTarget, lockErr := volRepo.LockDeploymentTarget(ctx, plan.project.ID, plan.target.ID)
		if lockErr != nil {
			return lockErr
		}
		if !h.host.ResourceCanMutateDuringDelete(lockedTarget.DeleteStatus) {
			return aitool.Conflict("deployment_target.delete_in_progress", "deployment target deletion is in progress")
		}

		// Backfill empty ClusterID before ReserveDeploymentVolumeMount
		if strings.TrimSpace(lockedTarget.ClusterID) == "" {
			if err := tx.Model(&model.DeploymentTarget{}).Where("id = ?", lockedTarget.ID).Update("cluster_id", plan.effectiveClusterID).Error; err != nil {
				return err
			}
			lockedTarget.ClusterID = plan.effectiveClusterID
		}

		var releaseCount int64
		if err := tx.Model(&model.Release{}).
			Where("project_id = ? AND application_id = ? AND deployment_target_id = ?", plan.project.ID, plan.app.ID, lockedTarget.ID).
			Count(&releaseCount).Error; err != nil {
			return err
		}

		volSvc := volume.NewGormService(tx)
		existingMounts, listErr := volSvc.ListDeploymentTargetMounts(ctx, plan.project.ID, lockedTarget.ID)
		if listErr != nil {
			return listErr
		}
		byID := make(map[string]model.DeploymentVolumeMount, len(existingMounts))
		for _, m := range existingMounts {
			byID[m.ID] = m
		}

		// 1. Process removals with RWO exclusive lock safety!
		for _, remID := range plan.removeMountIDs {
			cur, exists := byID[remID]
			if !exists || cur.ActivationState == model.DeploymentVolumeActivationReleasePending {
				continue
			}
			prevState := cur.ActivationState
			changes.Attempted = append(changes.Attempted, deploymentVolumeAuditRecordForMount("deployment_volume.unbind", lockedTarget, cur))
			unbound, uErr := volSvc.BeginDeploymentVolumeUnbind(ctx, plan.project.ID, cur.ID)
			if uErr != nil {
				return uErr
			}
			if prevState == model.DeploymentVolumeActivationReserved && releaseCount == 0 {
				// Target has never had any Release, so no Pod could ever hold this RWO PVC — safe to release immediately!
				if cErr := volSvc.CompleteDeploymentVolumeUnbind(ctx, plan.project.ID, cur.ID); cErr != nil {
					return cErr
				}
			} else {
				requiresRelease = true
			}
			changes.Unbound = append(changes.Unbound, unbound)
		}

		// Refresh mounts after removals
		currentMounts, listErr := volSvc.ListDeploymentTargetMounts(ctx, plan.project.ID, lockedTarget.ID)
		if listErr != nil {
			return listErr
		}

		// 2. Process upserts
		for _, up := range plan.upserts {
			wanted, ok := volumeReserveInputFromDTO(lockedTarget, up)
			if !ok {
				continue
			}
			_, needRel, upsertErr := upsertDeploymentVolumeMountTx(ctx, volSvc, lockedTarget, currentMounts, wanted, &changes)
			if upsertErr != nil {
				return upsertErr
			}
			if needRel {
				requiresRelease = true
			}
		}
		return nil
	})
	if txErr != nil {
		h.auditDeploymentVolumeMountFailure(ctx, plan.user.ID, changes, txErr)
		return deliveryConfigureTargetVolumesOutput{}, mapVolumeDomainError(txErr)
	}

	h.auditDeploymentVolumeMountChanges(ctx, plan.user.ID, plan.target, changes)
	mountsMap, err := h.deploymentTargetVolumeMountsByTarget(ctx, []model.DeploymentTarget{plan.target})
	if err != nil {
		return deliveryConfigureTargetVolumesOutput{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}

	return deliveryConfigureTargetVolumesOutput{
		ID:                 plan.target.ID,
		DeploymentTargetID: plan.target.ID,
		ProjectID:          plan.project.ID,
		ApplicationID:      plan.app.ID,
		Stage:              plan.target.Stage,
		ClusterID:          plan.effectiveClusterID,
		Volumes:            deploymentTargetDataVolumeResponses(mountsMap[plan.target.ID]),
		RequiresRelease:    requiresRelease,
	}, nil
}
