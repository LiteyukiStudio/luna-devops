package deploymentapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/api/applicationapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/buildenv"
	"github.com/LiteyukiStudio/devops/internal/buildtemplate"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/resourceidentifier"
	"github.com/LiteyukiStudio/devops/internal/volume"
	"gorm.io/gorm"
)

type deliveryCreateTargetInput struct {
	VolumeOverrides     map[string]string    `json:"volumeOverrides,omitempty" desc:"配合 cloneFromStage 使用：按源挂载 logicalName 映射目标环境独占的新 projectVolume（ID 或 displayName）"`
	OmitProjectVolumes  *bool                `json:"omitProjectVolumes,omitempty" desc:"配合 cloneFromStage 使用：显式跳过源环境的持久化卷挂载"`
	BuildTemplateValues map[string]string    `json:"buildTemplateValues,omitempty" desc:"配合 buildTemplate 传入的模板参数键值对"`
	Replicas            *int                 `json:"replicas,omitempty" min:"0" default:"1" desc:"初始期望副本数（>= 0）"`
	InternalOnly        *bool                `json:"internalOnly,omitempty" default:"false" desc:"是否仅限集群内网访问"`
	Project             string               `json:"project" required:"true" desc:"项目 ID（prj_xxx）或唯一标识（identifier）"`
	Application         string               `json:"application" required:"true" desc:"应用 ID（app_xxx）、唯一标识或唯一名称"`
	Stage               string               `json:"stage" required:"true" enum:"dev|test|staging|prod" desc:"目标部署环境阶段（同应用每环境最多 1 个活跃目标）"`
	Name                string               `json:"name,omitempty" desc:"环境显示名称（省略默认同 stage）"`
	CloneFromStage      string               `json:"cloneFromStage,omitempty" enum:"dev|test|staging|prod" desc:"可选从同应用已有环境安全克隆非敏感配置"`
	Cluster             string               `json:"cluster,omitempty" desc:"运行集群 ID 或名称（省略自动解析并持久化项目默认集群）"`
	WorkloadType        string               `json:"workloadType,omitempty" enum:"Deployment|StatefulSet" default:"Deployment" desc:"工作负载控制器类型"`
	SourceType          string               `json:"sourceType,omitempty" enum:"image|repository" desc:"制品来源类型（未传 cloneFromStage 时必填）"`
	ImageRef            string               `json:"imageRef,omitempty" desc:"容器镜像地址（sourceType=image 时必填）"`
	RepositoryBinding   string               `json:"repositoryBinding,omitempty" desc:"绑定代码仓库 ID 或 owner/repo（sourceType=repository 时必填）"`
	TargetRegistry      string               `json:"targetRegistry,omitempty" desc:"目标制品库 ID 或名称（sourceType=repository 时必填）"`
	DockerfilePath      string               `json:"dockerfilePath,omitempty" default:"Dockerfile" desc:"仓库内相对 Dockerfile 路径"`
	BuildContext        string               `json:"buildContext,omitempty" default:"." desc:"仓库内相对构建上下文路径"`
	BuildTemplate       string               `json:"buildTemplate,omitempty" desc:"可选构建模板 ID（传入时自动启用 template 构建模式）"`
	CPURequest          string               `json:"cpuRequest,omitempty" default:"1" desc:"容器 CPU 请求量（如 250m、1）"`
	MemoryRequest       string               `json:"memoryRequest,omitempty" default:"1Gi" desc:"容器内存请求量（如 512Mi、1Gi）"`
	ServicePorts        []aiServicePortInput `json:"servicePorts,omitempty" desc:"服务端口列表（省略默认 [{name: http, port: 8080}]）"`
}

type deliveryCreateTargetOutput struct {
	ID                 string                        `json:"id"`
	DeploymentTargetID string                        `json:"deploymentTargetId"`
	ProjectID          string                        `json:"projectId"`
	ApplicationID      string                        `json:"applicationId"`
	Name               string                        `json:"name"`
	Stage              string                        `json:"stage"`
	ClusterID          string                        `json:"clusterId"`
	EffectiveClusterID string                        `json:"effectiveClusterId"`
	WorkloadType       string                        `json:"workloadType"`
	SourceType         string                        `json:"sourceType"`
	ImageRef           string                        `json:"imageRef,omitempty"`
	CPURequest         string                        `json:"cpuRequest"`
	MemoryRequest      string                        `json:"memoryRequest"`
	SecretRequirements aiSecretRequirementsView      `json:"secretRequirements"`
	ServicePorts       []model.DeploymentServicePort `json:"servicePorts"`
	Warnings           []string                      `json:"warnings,omitempty"`
	Replicas           int                           `json:"replicas"`
	InternalOnly       bool                          `json:"internalOnly"`
	AutoDeploy         bool                          `json:"autoDeploy"`
	RequiresRelease    bool                          `json:"requiresRelease"`
}

// --- Tool 8: delivery_delete_target ---

type deliveryDeleteTargetInput struct {
	Project     string `json:"project" required:"true" desc:"项目 ID（prj_xxx）或唯一标识（identifier）"`
	Application string `json:"application" required:"true" desc:"应用 ID（app_xxx）、唯一标识或唯一名称"`
	Target      string `json:"target" required:"true" desc:"部署目标 ID（dplt_xxx）、stage 或同应用唯一名称"`
}

type deliveryDeleteTargetOutput struct {
	ID                 string `json:"id"`
	DeploymentTargetID string `json:"deploymentTargetId"`
	ApplicationID      string `json:"applicationId"`
	ProjectID          string `json:"projectId"`
	Stage              string `json:"stage"`
	DeleteStatus       string `json:"deleteStatus"`
}

// ============================================================================
// Tool 4 Implementation: delivery_create_target
// ============================================================================

type preparedCreateTargetPlan struct {
	buildEnvironment   *model.BuildEnvironmentConfig
	app                model.Application
	user               model.User
	secretRequirements aiSecretRequirementsView
	dataVolumes        []deploymentTargetDataVolumeInput
	hookInputs         []deploymentTargetHookBindingInput
	warnings           []string
	previewChanges     []aitool.PreviewChange
	project            model.Project
	target             model.DeploymentTarget
}

func (h *Handler) prepareCreateTargetPlan(tc *aitool.ToolContext, in deliveryCreateTargetInput) (preparedCreateTargetPlan, error) {
	user, project, app, db, err := h.resolveAIMutableApp(tc, in.Project, in.Application, authz.ActionDeploymentUpdate)
	if err != nil {
		return preparedCreateTargetPlan{}, err
	}

	stage, validStage := normalizePublicStage(in.Stage)
	if !validStage {
		return preparedCreateTargetPlan{}, aitool.BadRequest("deployment.stage_invalid", "stage must be dev, test, staging, or prod")
	}
	if err := resourceidentifier.Validate(stage, stageIdentifierMinLength, stageIdentifierMaxLength); err != nil {
		return preparedCreateTargetPlan{}, aitool.BadRequest("deployment.stage_invalid", err.Error())
	}
	if err := checkDeploymentStageAvailable(db, app.ID, stage, ""); err != nil {
		return preparedCreateTargetPlan{}, err
	}

	targetID := id.New("dplt")
	kubernetesName := resourceidentifier.DeploymentTargetName(app.Identifier, stage)

	secretReqs := aiSecretRequirementsView{
		Build:       []string{},
		RuntimeEnv:  []string{},
		RuntimeFile: []string{},
	}
	var (
		warnings         []string
		rawInput         deploymentTargetInput
		hookInputs       []deploymentTargetHookBindingInput
		buildEnvironment *model.BuildEnvironmentConfig
	)

	cloneStage := strings.TrimSpace(in.CloneFromStage)
	if cloneStage != "" {
		normClone, ok := normalizePublicStage(cloneStage)
		if !ok {
			return preparedCreateTargetPlan{}, aitool.BadRequest("argument_invalid", "cloneFromStage must be dev, test, staging, or prod")
		}
		if normClone == stage {
			return preparedCreateTargetPlan{}, aitool.BadRequest("argument_invalid", "cloneFromStage must differ from destination stage")
		}
		var srcTarget model.DeploymentTarget
		if err := db.First(&srcTarget, "project_id = ? AND application_id = ? AND stage = ? AND deleted_at IS NULL", project.ID, app.ID, normClone).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return preparedCreateTargetPlan{}, aitool.NotFound("deployment_target.source_not_found", fmt.Sprintf("source stage %q was not found in this application", normClone))
			}
			return preparedCreateTargetPlan{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
		}

		srcWithHooks, hErr := h.deploymentTargetWithHookBindings(srcTarget, tc.Context())
		if hErr != nil {
			return preparedCreateTargetPlan{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", hErr.Error())
		}
		mountsMap, mErr := h.deploymentTargetVolumeMountsByTarget(tc.Context(), []model.DeploymentTarget{srcWithHooks})
		if mErr != nil {
			return preparedCreateTargetPlan{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", mErr.Error())
		}
		srcMounts := mountsMap[srcWithHooks.ID]

		// Resolve destination cluster (explicit > source cluster > default cluster)
		clusterRef := strings.TrimSpace(in.Cluster)
		if clusterRef == "" {
			clusterRef = strings.TrimSpace(srcWithHooks.ClusterID)
		}
		destCluster, cErr := h.resolveRuntimeClusterForProject(tc, user, project.ID, clusterRef)
		if cErr != nil {
			return preparedCreateTargetPlan{}, cErr
		}

		// Handle source persistent volumes safely
		var srcPVMounts []model.DeploymentVolumeMount
		var clonedVolumes []deploymentTargetDataVolumeInput
		for _, m := range srcMounts {
			if m.ActivationState == model.DeploymentVolumeActivationReleasePending {
				continue
			}
			if m.SourceType == model.DeploymentVolumeSourceProjectVolume {
				srcPVMounts = append(srcPVMounts, m)
			} else if m.SourceType == model.DeploymentVolumeSourceEmptyDir {
				clonedVolumes = append(clonedVolumes, deploymentTargetDataVolumeInput{
					LogicalName: m.LogicalName,
					SourceType:  "emptyDir",
					MountPath:   optionalStringValue(m.MountPath),
					EmptyDir:    &deploymentTargetEmptyDirInput{Medium: m.EmptyDirMedium, SizeLimit: m.EmptyDirSizeLimit},
				})
			}
		}

		omitPV := boolVal(in.OmitProjectVolumes, false)
		if omitPV && len(in.VolumeOverrides) > 0 {
			return preparedCreateTargetPlan{}, aitool.BadRequest("argument_invalid", "omitProjectVolumes=true cannot be combined with volumeOverrides")
		}
		if len(srcPVMounts) > 0 && !omitPV {
			requiredNames := make([]string, 0, len(srcPVMounts))
			srcByName := make(map[string]model.DeploymentVolumeMount, len(srcPVMounts))
			for _, m := range srcPVMounts {
				requiredNames = append(requiredNames, m.LogicalName)
				srcByName[m.LogicalName] = m
			}
			var missing []string
			for _, reqName := range requiredNames {
				if strings.TrimSpace(in.VolumeOverrides[reqName]) == "" {
					missing = append(missing, reqName)
				}
			}
			if len(missing) > 0 {
				tErr := aitool.NewErrorWithHint(
					http.StatusBadRequest,
					"deployment_target.volume_mapping_required",
					fmt.Sprintf("source stage %q mounts persistent projectVolume(s) %v; provide distinct destination volumes via volumeOverrides or set omitProjectVolumes=true", normClone, missing),
					"Create or pick target-stage volumes via `runtime_list_volumes` / `runtime_create_volume`, then pass `volumeOverrides` keyed by logicalName.",
				)
				tErr.Details = map[string]any{"requiredLogicalNames": requiredNames, "missingLogicalNames": missing}
				return preparedCreateTargetPlan{}, tErr
			}
			for k := range in.VolumeOverrides {
				if _, ok := srcByName[k]; !ok {
					return preparedCreateTargetPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("volumeOverrides contains unknown logicalName %q", k))
				}
			}
			seenVolIDs := map[string]bool{}
			for _, m := range srcPVMounts {
				vol, vErr := resolveProjectVolume(db, project.ID, in.VolumeOverrides[m.LogicalName])
				if vErr != nil {
					return preparedCreateTargetPlan{}, vErr
				}
				if seenVolIDs[vol.ID] {
					return preparedCreateTargetPlan{}, aitool.Conflict("volume.binding_conflict", fmt.Sprintf("projectVolume %s cannot be bound to multiple mounts", vol.ID))
				}
				seenVolIDs[vol.ID] = true
				if !volume.CanAttachProjectVolume(vol) {
					return preparedCreateTargetPlan{}, aitool.Conflict("volume.state_conflict", fmt.Sprintf("projectVolume %s (%s) is not attachable", vol.ID, vol.LifecycleState))
				}
				if vol.ClusterID != destCluster.ID {
					return preparedCreateTargetPlan{}, aitool.Conflict("volume.incompatible_cluster", fmt.Sprintf("projectVolume %s belongs to cluster %s, but destination target uses cluster %s", vol.ID, vol.ClusterID, destCluster.ID))
				}
				clonedVolumes = append(clonedVolumes, deploymentTargetDataVolumeInput{
					LogicalName:     m.LogicalName,
					SourceType:      "projectVolume",
					ProjectVolumeID: vol.ID,
					MountPath:       optionalStringValue(m.MountPath),
					DevicePath:      optionalStringValue(m.DevicePath),
					ReadOnly:        m.ReadOnly,
				})
			}
		} else if len(in.VolumeOverrides) > 0 {
			return preparedCreateTargetPlan{}, aitool.BadRequest("argument_invalid", "source stage has no persistent projectVolume mounts for volumeOverrides")
		}

		// Gate deployment-scoped BuildEnvironmentConfig behind ActionSecretViewValue
		srcBuildEnv, becErr := h.host.FindBuildEnvironmentConfig(db, model.BuildEnvironmentScopeDeployment, srcWithHooks.ID)
		if becErr != nil && !errors.Is(becErr, gorm.ErrRecordNotFound) {
			return preparedCreateTargetPlan{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", becErr.Error())
		}
		srcBuildVars := buildenv.Decode(srcBuildEnv.Variables)
		srcBuildSecrets := buildenv.Decode(srcBuildEnv.SecretRefs)
		if len(srcBuildVars) > 0 || len(srcBuildSecrets) > 0 {
			canViewBuildSecrets, _ := h.host.ProjectRoleActionAllowed(tc.Context(), user, project.ID, authz.ActionSecretViewValue)
			if canViewBuildSecrets {
				if len(srcBuildVars) > 0 {
					buildEnvironment = &model.BuildEnvironmentConfig{
						ID:         id.New("bec"),
						Scope:      model.BuildEnvironmentScopeDeployment,
						ScopeRef:   targetID,
						Variables:  buildenv.Encode(srcBuildVars),
						SecretRefs: "{}",
						UpdatedBy:  user.ID,
					}
				}
				for k, ref := range srcBuildSecrets {
					if strings.TrimSpace(k) != "" && strings.TrimSpace(ref) != "" {
						secretReqs.Build = append(secretReqs.Build, strings.TrimSpace(k))
					}
				}
				sort.Strings(secretReqs.Build)
			} else {
				warnings = append(warnings, "Skipped deployment-scoped build environment variables because caller lacks secret:view_value permission; a project owner/admin may configure them if needed.")
			}
		}

		secretReqs.RuntimeEnv = runtimeSecretKeys(srcWithHooks.SecretRefs)
		if secretReqs.RuntimeEnv == nil {
			secretReqs.RuntimeEnv = []string{}
		}
		secretReqs.RuntimeFile = sortedSecretFilePaths(srcWithHooks.SecretFiles)
		if secretReqs.RuntimeFile == nil {
			secretReqs.RuntimeFile = []string{}
		}

		baseCfg, cfgErr := deploymentBundleConfiguration(srcWithHooks, nil, model.BuildEnvironmentConfig{})
		if cfgErr != nil {
			return preparedCreateTargetPlan{}, aitool.NewError(http.StatusInternalServerError, "deployment_target.clone_failed", cfgErr.Error())
		}
		if shouldResetGeneratedTargetRepository(tc.Context(), h, project, app, srcWithHooks) {
			baseCfg.TargetRepository = ""
			baseCfg.TargetTag = ""
			baseCfg.TargetImageRef = ""
		}

		rawInput = baseCfg
		rawInput.Stage = stage
		rawInput.Name = fallback(strings.TrimSpace(in.Name), stage)
		rawInput.ClusterID = destCluster.ID
		rawInput.Enabled = true
		rawInput.AutoDeploy = false // Prevent premature auto-deploy before secrets are configured
		rawInput.RepositoryBindingID = srcWithHooks.RepositoryBindingID
		rawInput.BuildEnvironmentID = srcWithHooks.BuildEnvironmentID
		rawInput.TargetRegistryID = srcWithHooks.TargetRegistryID
		rawInput.BuildVariableSetIDs = buildVariableSetIDs(srcWithHooks.BuildVariableSetIDs)
		rawInput.DataVolumes = clonedVolumes

		// Preserve RuntimeConfigRefs while forcing fresh snapshot capture from live ProjectRuntimeConfigSet
		for _, r := range model.DecodeDeploymentRuntimeConfigRefs(srcWithHooks.RuntimeConfigRefs) {
			rawInput.RuntimeConfigRefs = append(rawInput.RuntimeConfigRefs, deploymentRuntimeConfigRefInput{
				SetID: r.SetID,
				Mode:  model.RuntimeConfigRefMode(r.Mode),
			})
		}
		for _, hb := range srcWithHooks.BuildHookBindings {
			hookInputs = append(hookInputs, deploymentTargetHookBindingInput{
				HookConfigID: hb.HookConfigID,
				Phase:        hb.Phase,
				RunOrder:     hb.RunOrder,
			})
		}

		// Apply optional caller overrides on top of cloned configuration
		if err := h.applyCreateOverrides(tc, user, project, app, &rawInput, in, false); err != nil {
			return preparedCreateTargetPlan{}, err
		}

		if len(secretReqs.Build) > 0 || len(secretReqs.RuntimeEnv) > 0 || len(secretReqs.RuntimeFile) > 0 {
			warnings = append(warnings, "Cloned target has autoDeploy=false and requires configuring missing secrets via `delivery_configure_target_config` / `build_configure_scoped_env` before deploying.")
		}
	} else {
		if len(in.VolumeOverrides) > 0 || in.OmitProjectVolumes != nil {
			return preparedCreateTargetPlan{}, aitool.BadRequest("argument_invalid", "volumeOverrides and omitProjectVolumes are only valid with cloneFromStage")
		}
		if strings.TrimSpace(in.SourceType) == "" {
			return preparedCreateTargetPlan{}, aitool.BadRequest("deployment_target.source_type_required", "sourceType (`image` or `repository`) is required when cloneFromStage is not set")
		}
		destCluster, cErr := h.resolveRuntimeClusterForProject(tc, user, project.ID, in.Cluster)
		if cErr != nil {
			return preparedCreateTargetPlan{}, cErr
		}
		defaultHooks := true
		rawInput = deploymentTargetInput{
			Name:              fallback(strings.TrimSpace(in.Name), stage),
			Stage:             stage,
			ClusterID:         destCluster.ID,
			WorkloadType:      fallback(strings.TrimSpace(in.WorkloadType), "Deployment"),
			CPURequest:        fallback(strings.TrimSpace(in.CPURequest), model.DefaultDeploymentCPURequest),
			MemoryRequest:     fallback(strings.TrimSpace(in.MemoryRequest), model.DefaultDeploymentMemoryRequest),
			BuildHooksEnabled: &defaultHooks,
			Enabled:           true,
		}
		if err := h.applyCreateOverrides(tc, user, project, app, &rawInput, in, true); err != nil {
			return preparedCreateTargetPlan{}, err
		}
	}

	scratchCtx, rec := newScratchGin(tc)
	// Pass existingRuntimeConfigRefs = "" so any snapshot-mode configSet captures a fresh snapshot from DB.
	targetModel, normVolumes, _, ok := h.deploymentTargetFromInput(scratchCtx, user, app, rawInput, targetID, kubernetesName, nil, "")
	if !ok {
		return preparedCreateTargetPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "deployment_target.invalid", "deployment target configuration is invalid")
	}

	previewChanges := []aitool.PreviewChange{
		{Field: "stage", After: targetModel.Stage, Action: "create"},
		{Field: "clusterId", After: targetModel.ClusterID, Action: "create"},
		{Field: "workloadType", After: targetModel.WorkloadType, Action: "create"},
		{Field: "sourceType", After: targetModel.SourceType, Action: "create"},
		{Field: "replicas", After: targetModel.Replicas, Action: "create"},
		{Field: "resources", After: targetModel.CPURequest + " / " + targetModel.MemoryRequest, Action: "create"},
	}
	if targetModel.ImageRef != "" {
		previewChanges = append(previewChanges, aitool.PreviewChange{Field: "imageRef", After: targetModel.ImageRef, Action: "create"})
	}
	if cloneStage != "" {
		previewChanges = append(previewChanges, aitool.PreviewChange{Field: "cloneFromStage", After: cloneStage, Action: "clone"})
	}

	return preparedCreateTargetPlan{
		user:               user,
		project:            project,
		app:                app,
		target:             targetModel,
		dataVolumes:        normVolumes,
		hookInputs:         hookInputs,
		buildEnvironment:   buildEnvironment,
		secretRequirements: secretReqs,
		warnings:           warnings,
		previewChanges:     previewChanges,
	}, nil
}

func (h *Handler) applyCreateOverrides(
	tc *aitool.ToolContext,
	user model.User,
	project model.Project,
	app model.Application,
	dst *deploymentTargetInput,
	in deliveryCreateTargetInput,
	freshCreate bool,
) error {
	db := h.aiDB(tc)
	if strings.TrimSpace(in.WorkloadType) != "" {
		dst.WorkloadType = strings.TrimSpace(in.WorkloadType)
	}
	if strings.TrimSpace(in.SourceType) != "" {
		st := strings.ToLower(strings.TrimSpace(in.SourceType))
		if st != "image" && st != "repository" {
			return aitool.BadRequest("argument_invalid", "sourceType must be image or repository")
		}
		dst.SourceType = st
	}
	if in.Replicas != nil {
		dst.Replicas = in.Replicas
	} else if freshCreate {
		defRep := 1
		dst.Replicas = &defRep
	}
	if strings.TrimSpace(in.CPURequest) != "" {
		dst.CPURequest = strings.TrimSpace(in.CPURequest)
	}
	if strings.TrimSpace(in.MemoryRequest) != "" {
		dst.MemoryRequest = strings.TrimSpace(in.MemoryRequest)
	}
	if in.InternalOnly != nil {
		dst.InternalOnly = *in.InternalOnly
	}
	if len(in.ServicePorts) > 0 {
		ports := make([]model.DeploymentServicePort, 0, len(in.ServicePorts))
		for _, p := range in.ServicePorts {
			ports = append(ports, model.DeploymentServicePort{Name: p.Name, Port: p.Port, AppProtocol: p.AppProtocol})
		}
		dst.ServicePorts = ports
	}

	sourceType := normalizeDeploymentSourceType(dst.SourceType)
	if sourceType == "image" {
		if strings.TrimSpace(in.ImageRef) != "" {
			dst.ImageRef = strings.TrimSpace(in.ImageRef)
		}
		if strings.TrimSpace(dst.ImageRef) == "" {
			return aitool.BadRequest("deployment_target.image_ref_required", "imageRef is required when sourceType=image")
		}
	} else {
		if strings.TrimSpace(in.RepositoryBinding) != "" {
			binding, err := resolveRepositoryBindingForApp(db, project.ID, app.ID, in.RepositoryBinding)
			if err != nil {
				return err
			}
			dst.RepositoryBindingID = binding.ID
		} else if freshCreate && strings.TrimSpace(dst.RepositoryBindingID) == "" {
			return aitool.BadRequest("deployment_target.repository_binding_required", "repositoryBinding is required when sourceType=repository")
		}

		if strings.TrimSpace(in.TargetRegistry) != "" {
			reg, err := h.resolveArtifactRegistryForProject(tc, user, project.ID, in.TargetRegistry)
			if err != nil {
				return err
			}
			dst.TargetRegistryID = reg.ID
		} else if freshCreate && strings.TrimSpace(dst.TargetRegistryID) == "" {
			return aitool.BadRequest("deployment_target.target_registry_required", "targetRegistry is required when sourceType=repository")
		}

		if strings.TrimSpace(in.DockerfilePath) != "" {
			cleaned, err := validateRelativeRepoPath(in.DockerfilePath, "dockerfilePath", false)
			if err != nil {
				return err
			}
			dst.DockerfilePath = cleaned
		} else if strings.TrimSpace(dst.DockerfilePath) == "" {
			dst.DockerfilePath = "Dockerfile"
		}

		if strings.TrimSpace(in.BuildContext) != "" {
			cleaned, err := validateRelativeRepoPath(in.BuildContext, "buildContext", true)
			if err != nil {
				return err
			}
			dst.BuildContext = cleaned
		} else if strings.TrimSpace(dst.BuildContext) == "" {
			dst.BuildContext = "."
		}

		if strings.TrimSpace(in.BuildTemplate) != "" {
			dst.BuildDefinitionMode = buildtemplate.DefinitionModeTemplate
			dst.BuildTemplateID = strings.TrimSpace(in.BuildTemplate)
			dst.BuildTemplateVersion = ""
			if len(in.BuildTemplateValues) > 0 {
				encoded, _ := json.Marshal(in.BuildTemplateValues)
				dst.BuildTemplateValues = string(encoded)
			} else {
				dst.BuildTemplateValues = "{}"
			}
		} else if len(in.BuildTemplateValues) > 0 {
			if strings.TrimSpace(dst.BuildTemplateID) == "" {
				return aitool.BadRequest("argument_invalid", "buildTemplateValues requires buildTemplate")
			}
			encoded, _ := json.Marshal(in.BuildTemplateValues)
			dst.BuildTemplateValues = string(encoded)
		}
	}
	return nil
}

func (h *Handler) previewDeliveryCreateTarget(tc *aitool.ToolContext, in deliveryCreateTargetInput) (*aitool.PreviewResult, error) {
	plan, err := h.prepareCreateTargetPlan(tc, in)
	if err != nil {
		return nil, err
	}
	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("在应用 %s 下创建 %s 环境部署目标", plan.app.Identifier, plan.target.Stage),
			TargetResource: fmt.Sprintf("%s/%s", plan.app.Identifier, plan.target.Stage),
			ProjectID:      plan.project.ID,
			Changes:        plan.previewChanges,
			Warnings:       plan.warnings,
		},
	}, nil
}

func (h *Handler) executeDeliveryCreateTarget(tc *aitool.ToolContext, in deliveryCreateTargetInput) (deliveryCreateTargetOutput, error) {
	plan, err := h.prepareCreateTargetPlan(tc, in)
	if err != nil {
		return deliveryCreateTargetOutput{}, err
	}
	ctx := tc.Context()
	target := plan.target
	changes, persistErr := h.persistDeploymentTargetWithAfterPersist(
		target,
		plan.dataVolumes,
		nil,
		plan.buildEnvironment,
		nil,
		true,
		func(tx *gorm.DB, _ model.DeploymentTarget) error {
			if len(plan.hookInputs) > 0 {
				if _, hErr := h.replaceDeploymentTargetHookBindingsPreserveOrder(tx, target, plan.hookInputs); hErr != nil {
					return hErr
				}
			}
			return nil
		},
		ctx,
	)
	if errors.Is(persistErr, errDeploymentStageExists) {
		return deliveryCreateTargetOutput{}, aitool.Conflict("deployment.stage_exists", "deployment stage already exists in this application")
	}
	if persistErr != nil {
		h.auditDeploymentVolumeMountFailure(ctx, plan.user.ID, changes, persistErr)
		if vCode := volume.ErrorCode(persistErr); vCode != "" {
			return deliveryCreateTargetOutput{}, mapVolumeDomainError(persistErr)
		}
		return deliveryCreateTargetOutput{}, aitool.BadRequest("deployment_target.create_failed", persistErr.Error())
	}

	h.auditDeploymentVolumeMountChanges(ctx, plan.user.ID, target, changes)
	h.host.AuditWithContext(plan.user.ID, "deployment_target.create", target.ID, true, target.Stage, ctx)
	observed := h.observeDeploymentTarget(ctx, plan.project, target)

	return deliveryCreateTargetOutput{
		ID:                 target.ID,
		DeploymentTargetID: target.ID,
		ProjectID:          plan.project.ID,
		ApplicationID:      plan.app.ID,
		Name:               target.Name,
		Stage:              target.Stage,
		ClusterID:          target.ClusterID,
		EffectiveClusterID: observed.EffectiveClusterID,
		WorkloadType:       normalizeWorkloadType(target.WorkloadType),
		SourceType:         normalizeDeploymentSourceType(target.SourceType),
		ImageRef:           target.ImageRef,
		Replicas:           target.Replicas,
		CPURequest:         target.CPURequest,
		MemoryRequest:      target.MemoryRequest,
		ServicePorts:       model.DeploymentTargetServicePorts(target),
		InternalOnly:       target.InternalOnly,
		AutoDeploy:         target.AutoDeploy,
		RequiresRelease:    true,
		SecretRequirements: plan.secretRequirements,
		Warnings:           plan.warnings,
	}, nil
}

// ============================================================================
// Tool 8 Implementation: delivery_delete_target
// ============================================================================

func (h *Handler) previewDeliveryDeleteTarget(tc *aitool.ToolContext, in deliveryDeleteTargetInput) (*aitool.PreviewResult, error) {
	_, project, app, target, db, err := h.resolveAIDeletableTarget(tc, in.Project, in.Application, in.Target)
	if err != nil {
		return nil, err
	}

	// Precheck incoming ServiceBindings so we never pop up a doomed approval card!
	if sbErr := applicationapi.EnsureNoIncomingServiceBindingsTx(db, project.ID, app.ID, target.ID); sbErr != nil {
		scratchCtx, rec := newScratchGin(tc)
		if applicationapi.WriteServiceBindingInUseError(scratchCtx, sbErr) {
			return nil, toolErrorFromRecorder(rec, http.StatusConflict, "service_binding_in_use", "deployment target is referenced by active inbound service bindings")
		}
		return nil, aitool.Conflict("service_binding_in_use", sbErr.Error())
	}

	var routes []model.GatewayRoute
	if err := db.Where("deployment_target_id = ? AND delete_status = ?", target.ID, "active").Order("created_at asc").Find(&routes).Error; err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	mountsMap, err := h.deploymentTargetVolumeMountsByTarget(tc.Context(), []model.DeploymentTarget{target})
	if err != nil {
		return nil, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}

	var impact []string
	impact = append(impact, fmt.Sprintf("Delete Kubernetes workload and runtime resources for %s/%s (%s).", app.Identifier, target.Stage, target.ID))
	if len(routes) > 0 {
		hosts := make([]string, 0, len(routes))
		for _, r := range routes {
			hosts = append(hosts, r.Host+r.Path)
		}
		impact = append(impact, fmt.Sprintf("Cascade-delete %d gateway route(s): %s", len(routes), strings.Join(hosts, ", ")))
	}
	var pvIDs []string
	for _, m := range mountsMap[target.ID] {
		if m.SourceType == model.DeploymentVolumeSourceProjectVolume && m.ProjectVolumeID != nil && *m.ProjectVolumeID != "" {
			pvIDs = append(pvIDs, *m.ProjectVolumeID)
		}
	}
	if len(pvIDs) > 0 {
		impact = append(impact, fmt.Sprintf("Unbind %d persistent ProjectVolume(s) while retaining underlying PVC data: %s", len(pvIDs), strings.Join(pvIDs, ", ")))
	}

	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("异步删除部署目标 %s/%s", app.Identifier, target.Stage),
			TargetResource: fmt.Sprintf("%s/%s", app.Identifier, target.Stage),
			TargetID:       target.ID,
			ProjectID:      project.ID,
			Changes:        []aitool.PreviewChange{{Field: "deleteStatus", Before: target.DeleteStatus, After: "deleting", Action: "delete"}},
			Impact:         impact,
		},
	}, nil
}

func (h *Handler) executeDeliveryDeleteTarget(tc *aitool.ToolContext, in deliveryDeleteTargetInput) (deliveryDeleteTargetOutput, error) {
	user, project, app, target, db, err := h.resolveAIDeletableTarget(tc, in.Project, in.Application, in.Target)
	if err != nil {
		return deliveryDeleteTargetOutput{}, err
	}
	volumeChanges, enqueueFailed, txErr := h.initiateDeploymentTargetDelete(tc.Context(), db, user, target)
	if txErr != nil {
		scratchCtx, rec := newScratchGin(tc)
		if applicationapi.WriteServiceBindingInUseError(scratchCtx, txErr) {
			return deliveryDeleteTargetOutput{}, toolErrorFromRecorder(rec, http.StatusConflict, "service_binding_in_use", "deployment target is referenced by active inbound service bindings")
		}
		if h.host.IsResourceDeleteAlreadyStarted(txErr) {
			return deliveryDeleteTargetOutput{}, aitool.Conflict("deployment_target.delete_in_progress", "deployment target deletion is already in progress")
		}
		h.auditDeploymentVolumeMountFailure(tc.Context(), user.ID, volumeChanges, txErr)
		if volume.ErrorCode(txErr) != "" {
			return deliveryDeleteTargetOutput{}, mapVolumeDomainError(txErr)
		}
		return deliveryDeleteTargetOutput{}, aitool.NewError(http.StatusInternalServerError, "deployment_target.delete_failed", txErr.Error())
	}
	if enqueueFailed {
		return deliveryDeleteTargetOutput{}, aitool.NewError(http.StatusServiceUnavailable, deploymentTargetDeleteEnqueueFailedCode, "deployment target cleanup task enqueue failed")
	}

	return deliveryDeleteTargetOutput{
		ID:                 target.ID,
		DeploymentTargetID: target.ID,
		ApplicationID:      app.ID,
		ProjectID:          project.ID,
		Stage:              target.Stage,
		DeleteStatus:       "deleting",
	}, nil
}
