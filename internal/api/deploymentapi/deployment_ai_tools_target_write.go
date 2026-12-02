package deploymentapi

import (
	"net/http"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func targetVerificationRule() []aitool.OperationVerification {
	return []aitool.OperationVerification{{
		OperationID: "delivery_get_target",
		Family:      "deployment_target",
	}}
}

func targetDeleteVerificationRule() []aitool.OperationVerification {
	return []aitool.OperationVerification{{
		OperationID:     "delivery_get_target",
		Family:          "deployment_target",
		Expect:          "absent",
		StatusField:     "deleteStatus",
		PendingStatuses: []string{"deleting"},
		FailureStatuses: []string{"delete_failed"},
	}}
}

// --- Shared nested input/output structs ---

type aiServicePortInput struct {
	Name        string `json:"name,omitempty" desc:"端口名称（小写字母数字与短横线，如 http）"`
	AppProtocol string `json:"appProtocol,omitempty" desc:"可选应用层协议标识（如 http、grpc）"`
	Port        int    `json:"port" required:"true" min:"1" max:"65535" desc:"容器与 Service 监听端口号（1..65535）"`
}

type aiServicePortUpsertInput struct {
	Name        string `json:"name" required:"true" desc:"服务端口名称（如 http、metrics）"`
	AppProtocol string `json:"appProtocol,omitempty" desc:"可选应用层协议标识"`
	Port        int    `json:"port" required:"true" min:"1" max:"65535" desc:"容器与 Service 监听端口号（1..65535）"`
}

type aiSecretRequirementsView struct {
	Build       []string `json:"build"`
	RuntimeEnv  []string `json:"runtimeEnv"`
	RuntimeFile []string `json:"runtimeFile"`
}

func (h *Handler) registerDeliveryTargetWriteAITools(reg *aitool.Registry) {
	aitool.Register(reg, aitool.Spec[deliveryCreateTargetInput, deliveryCreateTargetOutput]{
		Name:           "delivery_create_target",
		Domain:         aitool.DomainDelivery,
		Title:          "创建部署环境目标",
		Summary:        "创建部署环境目标，支持镜像源、代码仓库源或跨环境安全克隆（自动保护持久化卷与密钥隔离）。",
		AliasesZH:      []string{"新建部署环境", "创建部署目标", "克隆环境"},
		AliasesEN:      []string{"create deployment target", "clone stage"},
		Purpose:        aitool.Text("在应用下创建 dev/test/staging/prod 部署目标，支持镜像源、仓库源或从已有阶段安全克隆。", "Create a deployment target stage from an image, repository, or existing stage clone."),
		ApprovalTier:   aitool.ApprovalTierL2,
		RequiredScopes: []string{string(authz.ActionDeploymentUpdate)},
		Effect:         aitool.EffectWrite,
		Verification:   targetVerificationRule(),
		Preview:        h.previewDeliveryCreateTarget,
		Execute:        h.executeDeliveryCreateTarget,
	})

	aitool.Register(reg, aitool.Spec[deliveryUpdateTargetRuntimeInput, deliveryUpdateTargetRuntimeOutput]{
		Name:           "delivery_update_target_runtime",
		Domain:         aitool.DomainDelivery,
		Title:          "增量修改部署目标运行时规格与治理策略",
		Summary:        "纯增量修改部署目标算力、镜像、HPA、命令参数、端口、探针、安全调度与治理策略，完整保留未传字段。",
		AliasesZH:      []string{"修改部署规格", "更新探针端口", "更新HPA配置"},
		AliasesEN:      []string{"update target runtime", "patch deployment spec"},
		Purpose:        aitool.Text("纯增量更新部署目标的容器规格、镜像、自动扩缩容、命令、端口、探针、安全调度或治理开关。", "Incrementally patch runtime spec, image, HPA, command/args, ports, probes, security/scheduling, and governance of a deployment target."),
		ApprovalTier:   aitool.ApprovalTierL2,
		Idempotent:     true,
		RequiredScopes: []string{string(authz.ActionDeploymentUpdate)},
		Effect:         aitool.EffectWrite,
		Verification:   targetVerificationRule(),
		Preview:        h.previewDeliveryUpdateTargetRuntime,
		Execute:        h.executeDeliveryUpdateTargetRuntime,
	})

	aitool.Register(reg, aitool.Spec[deliveryConfigureTargetConfigInput, deliveryConfigureTargetConfigOutput]{
		Name:           "delivery_configure_target_config",
		Domain:         aitool.DomainDelivery,
		Title:          "增量配置部署目标环境变量、密钥、挂载文件与配置集",
		Summary:        "纯增量修改部署目标普通环境变量、加密密钥、明文/加密挂载文件与共享运行配置集绑定，绝不全量覆盖。",
		AliasesZH:      []string{"配置环境变量", "修改运行密钥", "挂载配置文件"},
		AliasesEN:      []string{"configure target env", "update runtime secrets", "mount config files"},
		Purpose:        aitool.Text("纯增量增删改部署目标的环境变量、加密密钥、明文文件、加密文件及运行配置集绑定（需发版生效）。", "Incrementally patch public env vars, encrypted runtime secrets, config files, secret files, and config set bindings of a deployment target."),
		ApprovalTier:   aitool.ApprovalTierL2,
		RequiredScopes: []string{string(authz.ActionDeploymentUpdate), string(authz.ActionSecretUpdate)},
		Effect:         aitool.EffectWrite,
		Verification:   targetVerificationRule(),
		Preview:        h.previewDeliveryConfigureTargetConfig,
		Execute:        h.executeDeliveryConfigureTargetConfig,
	})

	aitool.Register(reg, aitool.Spec[deliveryConfigureTargetVolumesInput, deliveryConfigureTargetVolumesOutput]{
		Name:           "delivery_configure_target_volumes",
		Domain:         aitool.DomainDelivery,
		Title:          "增量配置部署目标持久化数据卷与临时目录挂载",
		Summary:        "增量绑定或解绑部署目标的 ProjectVolume 持久化数据卷与 emptyDir 临时目录。",
		AliasesZH:      []string{"挂载数据卷", "解绑PVC", "配置容器存储"},
		AliasesEN:      []string{"configure target volumes", "mount pvc", "unbind volume"},
		Purpose:        aitool.Text("增量绑定或安全解绑部署目标上的持久化数据卷（PVC）与临时目录（emptyDir）。", "Incrementally bind or unbind persistent project volumes and emptyDir mounts on a deployment target."),
		ApprovalTier:   aitool.ApprovalTierL2,
		RequiredScopes: []string{string(authz.ActionDeploymentUpdate), string(authz.ActionVolumeWrite)},
		Effect:         aitool.EffectWrite,
		Verification:   targetVerificationRule(),
		Preview:        h.previewDeliveryConfigureTargetVolumes,
		Execute:        h.executeDeliveryConfigureTargetVolumes,
	})

	aitool.Register(reg, aitool.Spec[deliveryDeleteTargetInput, deliveryDeleteTargetOutput]{
		Name:           "delivery_delete_target",
		Domain:         aitool.DomainDelivery,
		Title:          "异步删除部署环境目标",
		Summary:        "异步删除单个部署环境目标，前置拦截入站服务依赖并级联清理网关路由、安全解绑数据卷。",
		AliasesZH:      []string{"删除部署环境", "移除部署目标"},
		AliasesEN:      []string{"delete deployment target", "remove stage"},
		Purpose:        aitool.Text("异步删除指定部署环境及其 K8s 工作负载与关联网关路由（保留已解绑的持久化数据卷数据）。", "Asynchronously delete a deployment target and cascade-clean its gateway routes while preserving unbound persistent volumes."),
		ApprovalTier:   aitool.ApprovalTierL2,
		RequiredScopes: []string{string(authz.ActionDeploymentDelete)},
		Effect:         aitool.EffectAsync,
		Verification:   targetDeleteVerificationRule(),
		Preview:        h.previewDeliveryDeleteTarget,
		Execute:        h.executeDeliveryDeleteTarget,
	})
}

func (h *Handler) resolveAIMutableApp(tc *aitool.ToolContext, projectRef, appRef string, action authz.Action) (model.User, model.Project, model.Application, *gorm.DB, error) {
	user, project, err := h.authorizeAIProject(tc, projectRef, action)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, nil, err
	}
	if err := h.ensureAIProjectCanMutate(tc, project); err != nil {
		return model.User{}, model.Project{}, model.Application{}, nil, err
	}
	db := h.aiDB(tc)
	app, err := aitool.ResolveApplication(db, project.ID, appRef)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, nil, err
	}
	if err := ensureAIApplicationCanMutate(app); err != nil {
		return model.User{}, model.Project{}, model.Application{}, nil, err
	}
	if err := h.ensureAIBillingAllowsDeployChange(tc, project.ID); err != nil {
		return model.User{}, model.Project{}, model.Application{}, nil, err
	}
	return user, project, app, db, nil
}

func (h *Handler) resolveAIMutableTarget(tc *aitool.ToolContext, projectRef, appRef, targetRef string, action authz.Action, extraAction authz.Action, extraDenyMsg string) (model.User, model.Project, model.Application, model.DeploymentTarget, *gorm.DB, error) {
	user, project, err := h.authorizeAIProject(tc, projectRef, action)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if err := h.ensureAIProjectCanMutate(tc, project); err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if extraAction != "" {
		allowed, authErr := h.host.ProjectRoleActionAllowed(tc.Context(), user, project.ID, extraAction)
		if authErr != nil || !allowed {
			return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, aitool.Forbidden("project.access_denied", extraDenyMsg)
		}
	}
	db := h.aiDB(tc)
	app, err := aitool.ResolveApplication(db, project.ID, appRef)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if err := ensureAIApplicationCanMutate(app); err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	target, err := aitool.ResolveDeploymentTarget(db, project.ID, app.ID, targetRef)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if err := h.ensureAIDeploymentTargetCanMutate(tc, target); err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if err := h.ensureAIBillingAllowsDeployChange(tc, project.ID); err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	return user, project, app, target, db, nil
}

func (h *Handler) resolveAIDeletableTarget(tc *aitool.ToolContext, projectRef, appRef, targetRef string) (model.User, model.Project, model.Application, model.DeploymentTarget, *gorm.DB, error) {
	user, project, err := h.authorizeAIProject(tc, projectRef, authz.ActionDeploymentDelete)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if err := h.ensureAIProjectCanMutate(tc, project); err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	db := h.aiDB(tc)
	app, err := aitool.ResolveApplication(db, project.ID, appRef)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	target, err := aitool.ResolveDeploymentTarget(db, project.ID, app.ID, targetRef)
	if err != nil {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, err
	}
	if !h.host.DeleteStatusCanStart(target.DeleteStatus) {
		return model.User{}, model.Project{}, model.Application{}, model.DeploymentTarget{}, nil, aitool.Conflict("deployment_target.delete_in_progress", "deployment target deletion is already in progress")
	}
	return user, project, app, target, db, nil
}

func (h *Handler) lockMutableTargetTx(tx *gorm.DB, projectID, targetID string) (model.DeploymentTarget, error) {
	var locked model.DeploymentTarget
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&locked, "id = ? AND project_id = ?", targetID, projectID).Error; err != nil {
		return model.DeploymentTarget{}, err
	}
	if !h.host.ResourceCanMutateDuringDelete(locked.DeleteStatus) {
		return model.DeploymentTarget{}, aitool.Conflict("deployment_target.delete_in_progress", "deployment target deletion is in progress")
	}
	return locked, nil
}

func ensureNoActiveGatewayRoutesTx(db *gorm.DB, targetID, conflictCode, conflictMsg string) error {
	var activeRoutes int64
	if err := db.Model(&model.GatewayRoute{}).Where("deployment_target_id = ? AND delete_status = ?", targetID, "active").Count(&activeRoutes).Error; err != nil {
		return aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	if activeRoutes > 0 {
		return aitool.Conflict(conflictCode, conflictMsg)
	}
	return nil
}

func activeVolumeMountPathsFromMounts(mounts []model.DeploymentVolumeMount) []string {
	var paths []string
	for _, m := range mounts {
		if m.ActivationState == model.DeploymentVolumeActivationReleasePending {
			continue
		}
		if mp := optionalStringValue(m.MountPath); mp != "" {
			paths = append(paths, mp)
		}
	}
	return paths
}

func validateTargetEffectiveFilesAndEnvForTarget(db *gorm.DB, projectID string, target model.DeploymentTarget, volMountPaths []string) error {
	secKeySet := map[string]struct{}{}
	for _, k := range runtimeSecretKeys(target.SecretRefs) {
		secKeySet[k] = struct{}{}
	}
	cfgFiles := decodeConfigFilesList(target.ConfigFiles)
	cfgPaths := make([]string, 0, len(cfgFiles))
	for _, f := range cfgFiles {
		cfgPaths = append(cfgPaths, f.Path)
	}
	return validateTargetEffectiveFilesAndEnv(
		db,
		projectID,
		target.ID,
		runtimeConfigMap(target.EnvVars),
		secKeySet,
		cfgPaths,
		sortedSecretFilePaths(target.SecretFiles),
		model.DecodeDeploymentRuntimeConfigRefs(target.RuntimeConfigRefs),
		volMountPaths,
	)
}
