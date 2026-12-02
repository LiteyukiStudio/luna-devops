package buildapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/buildenv"
	"github.com/LiteyukiStudio/devops/internal/buildtemplate"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/repository"
	"github.com/gin-gonic/gin"
)

type buildRunRequestError struct {
	code             string
	message          string
	publicMessageKey string
	status           int
}

const (
	buildPushCredentialRequiredCode = "build.registry_push_credential_required"
	buildImageRepositoryClaimedCode = "build.image_repository_claimed"
)

func (e buildRunRequestError) Error() string {
	return e.message
}

func buildRunBadRequest(message string) error {
	return buildRunRequestError{status: http.StatusBadRequest, message: message}
}

func buildRunConflict(code string, message string) error {
	return buildRunRequestError{status: http.StatusConflict, code: code, message: message}
}

func buildRunPublicConflict(code string, message string) error {
	return buildRunRequestError{
		status:           http.StatusConflict,
		code:             code,
		message:          message,
		publicMessageKey: code,
	}
}

func firstPositiveInt(values ...int) int {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

func (h *Handlers) validateBuildRunRequest(ctx *gin.Context, user model.User, run *model.BuildRun) bool {
	if err := h.prepareBuildRunRequest(user, run, ctx.Request.Context()); err != nil {
		writeBuildRunRequestError(ctx, err)
		return false
	}
	return true
}

func writeBuildRunRequestError(ctx *gin.Context, err error) {
	var requestErr buildRunRequestError
	if !errors.As(err, &requestErr) {
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if requestErr.publicMessageKey != "" {
		writeLocalizedErrorCode(ctx, requestErr.status, requestErr.code, requestErr.message, requestErr.publicMessageKey)
		return
	}
	if requestErr.code != "" {
		writeErrorCode(ctx, requestErr.status, requestErr.code, requestErr.message)
		return
	}
	writeError(ctx, requestErr.status, requestErr.message)
}

func (h *Handlers) prepareBuildRunRequest(user model.User, run *model.BuildRun, ctx context.Context) error {
	return h.prepareBuildRunRequestWithOptions(user, run, false, ctx)
}

func (h *Handlers) prepareBuildRunRequestWithOptions(user model.User, run *model.BuildRun, preserveExplicitTargetTag bool, ctx context.Context) error {
	isRetry := strings.EqualFold(strings.TrimSpace(run.TriggerType), "retry")
	explicitTag := ""
	if preserveExplicitTargetTag {
		explicitTag = strings.TrimSpace(run.TargetTag)
	}

	var project model.Project
	if err := h.host.DBWithContext(ctx).First(&project, "id = ?", run.ProjectID).Error; err != nil {
		return buildRunBadRequest("项目空间不存在")
	}
	if !model.DeleteStatusActive(project.DeleteStatus) {
		return buildRunConflict("project.delete_in_progress", "项目空间正在删除中，不能触发构建")
	}
	var app model.Application
	if err := h.host.DBWithContext(ctx).First(&app, "id = ? and project_id = ?", run.ApplicationID, run.ProjectID).Error; err != nil {
		return buildRunBadRequest("应用不存在")
	}
	if !h.host.ApplicationCanMutate(app) {
		return buildRunConflict("application.delete_in_progress", "应用正在删除中，不能触发构建")
	}
	config, err := h.deploymentTargetForBuildRun(app, run.DeploymentTargetID, ctx)
	if err != nil {
		return buildRunBadRequest("部署配置不存在或不可用")
	}
	run.DeploymentTargetID = config.ID
	if h.host.NormalizeDeploymentSourceType(config.SourceType) != "repository" {
		return buildRunBadRequest("镜像直部署配置不能触发构建")
	}
	if !isRetry {
		if strings.TrimSpace(run.BuildVariableSetIDs) == "" {
			run.BuildVariableSetIDs = strings.TrimSpace(config.BuildVariableSetIDs)
		}
		run.BuildDefinitionMode = buildtemplate.DefinitionModeRepository
		run.BuildTemplateID = ""
		run.BuildTemplateVersion = ""
		run.BuildTemplateValues = "{}"
		run.BuildTemplateDockerfile = ""
		run.BuildTemplateChecksum = ""
		if strings.TrimSpace(config.BuildDefinitionMode) == buildtemplate.DefinitionModeTemplate {
			definition, ok := buildtemplate.Find(config.BuildTemplateID, config.BuildTemplateVersion)
			if !ok {
				return buildRunBadRequest("部署配置引用的构建模板不存在")
			}
			values, normErr := buildtemplate.NormalizeValues(definition, config.BuildTemplateValues)
			if normErr != nil {
				return buildRunBadRequest(normErr.Error())
			}
			preview, renderErr := buildtemplate.Render(definition.ID, definition.Version, values)
			if renderErr != nil {
				return buildRunBadRequest(renderErr.Error())
			}
			run.BuildDefinitionMode = buildtemplate.DefinitionModeTemplate
			run.BuildTemplateID = preview.TemplateID
			run.BuildTemplateVersion = preview.Version
			run.BuildTemplateValues = buildtemplate.EncodeValues(preview.Values)
			run.BuildTemplateDockerfile = preview.Dockerfile
			run.BuildTemplateChecksum = preview.Checksum
		}
		run.DockerfilePath = fallback(strings.TrimSpace(config.DockerfilePath), "Dockerfile")
		run.BuildContext = fallback(strings.TrimSpace(config.BuildContext), ".")
		run.BuildDirectory = strings.TrimSpace(config.BuildDirectory)
		if strings.TrimSpace(run.BuildArgs) == "" {
			run.BuildArgs = strings.TrimSpace(config.BuildArgs)
		}
		run.BuildEnvironmentID = strings.TrimSpace(config.BuildEnvironmentID)
	} else {
		run.BuildDefinitionMode = fallback(strings.TrimSpace(run.BuildDefinitionMode), buildtemplate.DefinitionModeRepository)
		run.DockerfilePath = fallback(strings.TrimSpace(run.DockerfilePath), fallback(strings.TrimSpace(config.DockerfilePath), "Dockerfile"))
		run.BuildContext = fallback(strings.TrimSpace(run.BuildContext), fallback(strings.TrimSpace(config.BuildContext), "."))
	}
	buildCPURequest, err := h.host.NormalizeBuildResourceQuantityValue(firstNonEmpty(run.BuildCPURequest, config.BuildCPURequest), model.DefaultBuildCPURequest, "构建 CPU")
	if err != nil {
		return buildRunBadRequest(err.Error())
	}
	buildMemoryRequest, err := h.host.NormalizeBuildResourceQuantityValue(firstNonEmpty(run.BuildMemoryRequest, config.BuildMemoryRequest), model.DefaultBuildMemoryRequest, "构建内存")
	if err != nil {
		return buildRunBadRequest(err.Error())
	}
	run.BuildCPURequest = buildCPURequest
	run.BuildMemoryRequest = buildMemoryRequest
	buildTimeoutSeconds := h.host.NormalizeBuildTimeoutSecondsValue(firstPositiveInt(run.BuildTimeoutSeconds, config.BuildTimeoutSeconds))
	if buildTimeoutSeconds < 60 || buildTimeoutSeconds > 24*60*60 {
		return buildRunBadRequest("构建超时时间必须在 1 分钟到 24 小时之间")
	}
	run.BuildTimeoutSeconds = buildTimeoutSeconds
	if strings.TrimSpace(config.RepositoryBindingID) != "" {
		var binding model.RepositoryBinding
		if err := h.host.DBWithContext(ctx).First(&binding, "id = ? and project_id = ? and application_id = ?", config.RepositoryBindingID, run.ProjectID, run.ApplicationID).Error; err != nil {
			return buildRunBadRequest("部署配置绑定的代码仓库不存在")
		}
	} else {
		return buildRunBadRequest("部署配置未绑定代码仓库")
	}
	if strings.TrimSpace(run.TargetRegistryID) == "" {
		run.TargetRegistryID = strings.TrimSpace(config.TargetRegistryID)
	}
	if strings.TrimSpace(run.TargetRegistryID) == "" {
		return buildRunBadRequest("目标镜像站不能为空")
	}
	var registry model.ArtifactRegistry
	if err := h.host.DBWithContext(ctx).First(&registry, "id = ?", run.TargetRegistryID).Error; err != nil {
		return buildRunBadRequest("目标镜像站不存在")
	}
	credential, hasCredential := h.host.RegistryPushCredentialForProject(user, registry, run.ProjectID, ctx)
	if strings.TrimSpace(run.TargetRepository) == "" {
		run.TargetRepository = strings.Trim(strings.TrimSpace(config.TargetRepository), "/")
		run.TargetTag = strings.TrimSpace(config.TargetTag)
	}
	if strings.TrimSpace(run.TargetRepository) == "" {
		repositoryRef := buildTargetImageRepository(registry, project, app)
		if hasCredential {
			repositoryRef = buildTargetImageRepositoryForCredential(registry, credential, project, app, config)
			run.TargetTag = buildTargetImageTagTemplateForCredential(credential)
		}
		repoPath, tag := splitTargetImageRef(repositoryRef)
		run.TargetRepository = repoPath
		if strings.TrimSpace(run.TargetTag) == "" {
			run.TargetTag = tag
		}
	}
	if explicitTag != "" {
		run.TargetTag = explicitTag
	}
	run.TargetRepository = strings.Trim(strings.TrimSpace(run.TargetRepository), "/")
	run.TargetTag = fallback(strings.TrimSpace(run.TargetTag), "latest")
	run.ImageRef = fallback(strings.TrimSpace(run.ImageRef), buildImageRef(registry, *run))
	if !hasCredential {
		return buildRunPublicConflict(buildPushCredentialRequiredCode, "目标镜像站缺少可用推送凭据")
	}
	claimed, err := repository.ImageRepositoryClaimedByOtherProject(ctx, h.host.DBWithContext(ctx), run.ProjectID, registry, run.TargetRepository)
	if err != nil {
		return buildRunRequestError{status: http.StatusInternalServerError, message: "目标镜像仓库占用检查失败"}
	}
	if claimed {
		return buildRunPublicConflict(buildImageRepositoryClaimedCode, "目标镜像仓库已被其它项目空间使用")
	}
	if !isRetry {
		if _, err := h.buildVariablesForRunByIDs(h.host.DBWithContext(ctx), user, run.ProjectID, buildVariableSetIDs(run.BuildVariableSetIDs), ctx); err != nil {
			return buildRunBadRequest(err.Error())
		}
	}
	if strings.TrimSpace(run.BuildVariablesSnapshot) == "" && strings.TrimSpace(run.BuildSecretRefsSnapshot) == "" {
		snapshot, err := h.buildEnvironmentSnapshotForRun(h.host.DBWithContext(ctx), user, *run, ctx)
		if err != nil {
			return buildRunBadRequest("构建变量和密钥不可用")
		}
		run.BuildVariablesSnapshot = buildenv.Encode(snapshot.Variables)
		run.BuildSecretRefsSnapshot = buildenv.Encode(snapshot.SecretRefs)
	}
	return nil
}

func (h *Handlers) deploymentTargetForBuildRun(app model.Application, targetID string, ctx context.Context) (model.DeploymentTarget, error) {
	var config model.DeploymentTarget
	query := h.host.DBWithContext(ctx).Where("project_id = ? and application_id = ? and enabled = ? and delete_status in ?", app.ProjectID, app.ID, true, model.ActiveDeleteStatuses)
	if strings.TrimSpace(targetID) != "" {
		query = query.Where("id = ?", strings.TrimSpace(targetID))
	} else {
		query = query.Order("created_at asc")
	}
	return config, query.First(&config).Error
}

func (h *Handlers) deploymentTargetForRun(ctx *gin.Context, app model.Application, targetID string) (model.DeploymentTarget, bool) {
	config, err := h.deploymentTargetForBuildRun(app, targetID, ctx.Request.Context())
	if err != nil {
		writeError(ctx, http.StatusBadRequest, "部署配置不存在或不可用")
		return config, false
	}
	return config, true
}
