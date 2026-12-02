package gitapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/buildtemplate"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	gitprovider "github.com/LiteyukiStudio/devops/internal/provider/git"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	errGitClientResponseWritten      = errors.New("git client response written")
	errRepositoryWebhookPersistence  = errors.New("repository webhook persistence failed")
	errRepositoryWebhookCompensation = errors.New("repository webhook compensation failed")
	errRepositoryBindingInUse        = errors.New("repository binding is referenced by deployment targets")
)

const (
	repositoryWebhookAuditTimeout        = 5 * time.Second
	repositoryWebhookCompensationTimeout = 15 * time.Second
)

func (h *Handlers) ListGitRepositories(ctx *gin.Context) {
	accountID := ctx.Param("accountId")
	client, ok := h.gitClientForCurrentUserAccount(ctx, accountID)
	if !ok {
		return
	}
	pagination := gitRepositoryPagination(ctx)
	search := strings.TrimSpace(ctx.Query("search"))
	if accountID == anonymousGitAccountID {
		// 匿名访问无法列举“当前用户仓库”，仅支持按关键词搜索公开仓库
		if search == "" {
			ctx.JSON(http.StatusOK, paginatedResponse([]any{}, 0, pagination))
			return
		}
		repos, searchErr := client.SearchPublicRepositories(ctx.Request.Context(), search, pagination.Page, pagination.PageSize)
		if searchErr != nil {
			writeGitUpstreamError(ctx, searchErr)
			return
		}
		ctx.JSON(http.StatusOK, paginatedResponse(repos, remotePageTotal(pagination, len(repos)), pagination))
		return
	}
	repos, err := client.ListRepositories(ctx.Request.Context(), ctx.Query("search"), pagination.Page, pagination.PageSize)
	if err != nil {
		writeGitUpstreamError(ctx, err)
		return
	}
	if len(repos) == 0 && boolQuery(ctx, "includePublic") && search != "" {
		repos, err = client.SearchPublicRepositories(ctx.Request.Context(), search, pagination.Page, pagination.PageSize)
		if err != nil {
			writeGitUpstreamError(ctx, err)
			return
		}
	}
	ctx.JSON(http.StatusOK, paginatedResponse(repos, remotePageTotal(pagination, len(repos)), pagination))
}

func gitRepositoryPagination(ctx *gin.Context) paginationParams {
	pagination := paginationFromQueryWithSort(ctx, map[string]string{"updatedAt": "updated_at"}, "updatedAt")
	// GitHub and Gitea expose this list in updated-descending order. Do not
	// advertise a sort direction that the upstream request cannot guarantee.
	pagination.SortOrder = "desc"
	return pagination
}

func remotePageTotal(pagination paginationParams, itemCount int) int64 {
	total := int64(pagination.Offset() + itemCount)
	if itemCount == pagination.PageSize {
		// Upstream repository lists do not consistently expose an exact total.
		// A full page advertises one bounded next page instead of claiming that
		// the current page is terminal.
		total++
	}
	return total
}

func boolQuery(ctx *gin.Context, key string) bool {
	value := strings.ToLower(strings.TrimSpace(ctx.Query(key)))
	return value == "true" || value == "1" || value == "yes"
}

func (h *Handlers) ListGitBranches(ctx *gin.Context) {
	client, ok := h.gitClientForCurrentUserAccount(ctx, ctx.Param("accountId"))
	if !ok {
		return
	}
	branches, err := client.ListBranches(ctx.Request.Context(), ctx.Param("owner"), ctx.Param("repo"))
	if err != nil {
		writeGitUpstreamError(ctx, err)
		return
	}
	limit := positiveInt(ctx.DefaultQuery("limit", "50"), 50)
	result := filterGitBranches(branches, ctx.Query("search"), limit)
	ctx.JSON(http.StatusOK, gin.H{
		"items":        result.items,
		"total":        len(branches),
		"matchedTotal": result.matchedTotal,
		"limited":      len(result.items) < result.matchedTotal,
	})
}

func (h *Handlers) ReadGitFile(ctx *gin.Context) {
	client, ok := h.gitClientForCurrentUserAccount(ctx, ctx.Param("accountId"))
	if !ok {
		return
	}
	filePath := strings.TrimSpace(ctx.Query("path"))
	if filePath == "" {
		writeError(ctx, http.StatusBadRequest, "file path is required")
		return
	}
	file, err := client.ReadFile(ctx.Request.Context(), ctx.Param("owner"), ctx.Param("repo"), filePath, ctx.Query("ref"))
	if err != nil {
		writeGitUpstreamError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, file)
}

func (h *Handlers) ListGitContents(ctx *gin.Context) {
	client, ok := h.gitClientForCurrentUserAccount(ctx, ctx.Param("accountId"))
	if !ok {
		return
	}
	items, err := client.ListContents(ctx.Request.Context(), ctx.Param("owner"), ctx.Param("repo"), ctx.Query("path"), ctx.Query("ref"))
	if err != nil {
		writeGitUpstreamError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, items)
}

func (h *Handlers) GetGitRepositoryBuildOptions(ctx *gin.Context) {
	client, ok := h.gitClientForCurrentUserAccount(ctx, ctx.Param("accountId"))
	if !ok {
		return
	}
	started := time.Now()
	options, err := client.DiscoverBuildOptions(ctx.Request.Context(), ctx.Param("owner"), ctx.Param("repo"), ctx.Query("ref"))
	if err != nil {
		writeGitUpstreamError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"dockerfiles":            options.Dockerfiles,
		"directories":            options.Directories,
		"detectedFiles":          options.DetectedFiles,
		"recommendedTemplateIds": buildtemplate.Recommend(options.DetectedFiles),
		"exposedPorts":           options.ExposedPorts,
		"strategy":               options.Strategy,
		"truncated":              options.Truncated,
		"durationMs":             time.Since(started).Milliseconds(),
	})
}

func (h *Handlers) ListRepositoryBindings(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	user, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGitRead)
	if !ok {
		return
	}

	var bindings []repositoryBindingResponse
	query := h.host.DBFor(ctx).Table("repository_bindings").
		Select("repository_bindings.*, git_providers.name as provider_name, git_providers.type as provider_type, git_accounts.username as account_username, users.email as account_owner_email, users.name as account_owner_name, applications.name as application_name").
		Joins("join git_providers on git_providers.id = repository_bindings.git_provider_id and git_providers.deleted_at is null").
		Joins("join git_accounts on git_accounts.id = repository_bindings.git_account_id and git_accounts.deleted_at is null").
		Joins("join users on users.id = git_accounts.user_id and users.deleted_at is null").
		Joins("join applications on applications.id = repository_bindings.application_id and applications.deleted_at is null").
		Where("repository_bindings.project_id = ? and repository_bindings.deleted_at is null", ctx.Param("projectId"))
	if applicationID := strings.TrimSpace(ctx.Query("applicationId")); applicationID != "" {
		query = query.Where("repository_bindings.application_id = ?", applicationID)
	}
	query = applySearch(ctx, query, "repository_bindings.owner", "repository_bindings.repo", "applications.name", "git_accounts.username")
	pagination := paginationFromQueryWithSort(ctx, map[string]string{
		"repo": "repository_bindings.repo", "owner": "repository_bindings.owner", "createdAt": "repository_bindings.created_at",
	}, "createdAt")
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := query.Order(orderByClause(pagination, map[string]string{
		"repo":      "repository_bindings.repo",
		"owner":     "repository_bindings.owner",
		"createdAt": "repository_bindings.created_at",
	}, "repository_bindings.created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Scan(&bindings).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	for index := range bindings {
		bindings[index].CredentialRef = ""
		bindings[index].WebhookCallbackURL = h.gitWebhookURL(ctx, bindings[index].ID)
	}
	h.observeRepositoryBindings(ctx.Request.Context(), user, bindings)
	ctx.JSON(http.StatusOK, paginatedResponse(bindings, total, pagination))
}

func (h *Handlers) CreateRepositoryBinding(ctx *gin.Context) {
	user, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGitWrite)
	if !ok {
		return
	}

	var input repositoryBindingInput
	if !bindJSON(ctx, &input) {
		return
	}

	binding, ok := h.repositoryBindingFromInput(ctx, user, input)
	if !ok {
		return
	}
	if !h.ensureRepositoryBindingUnique(ctx, binding, "") {
		return
	}

	if binding.WebhookEnabled {
		if err := h.configureRepositoryWebhook(ctx, user, &binding, false); err != nil {
			writeRepositoryWebhookError(ctx, err)
			return
		}
	} else if err := h.host.DBFor(ctx).Create(&binding).Error; err != nil {
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	h.syncApplicationRepositoryURL(binding)
	binding.CredentialRef = ""
	response := repositoryBindingResponse{RepositoryBinding: binding, WebhookCallbackURL: h.gitWebhookURL(ctx, binding.ID)}
	h.observeRepositoryBinding(ctx.Request.Context(), user, &response)
	ctx.JSON(http.StatusCreated, response)
}

func (h *Handlers) UpdateRepositoryBinding(ctx *gin.Context) {
	user, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGitWrite)
	if !ok {
		return
	}

	var existing model.RepositoryBinding
	if err := h.host.DBFor(ctx).First(&existing, "id = ? and project_id = ?", ctx.Param("bindingId"), ctx.Param("projectId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "repository binding not found")
		return
	}

	var input repositoryBindingInput
	if !bindJSON(ctx, &input) {
		return
	}

	binding, ok := h.repositoryBindingFromInput(ctx, user, input)
	if !ok {
		return
	}
	if !h.ensureRepositoryBindingUnique(ctx, binding, existing.ID) {
		return
	}
	if strings.TrimSpace(existing.ApplicationID) != "" && existing.ApplicationID != binding.ApplicationID {
		var targetCount int64
		if err := h.host.DBFor(ctx).Model(&model.DeploymentTarget{}).
			Where("project_id = ? and application_id = ? and repository_binding_id = ?", existing.ProjectID, existing.ApplicationID, existing.ID).
			Count(&targetCount).Error; err != nil {
			writeError(ctx, http.StatusInternalServerError, err.Error())
			return
		}
		if targetCount > 0 {
			writeErrorCode(ctx, http.StatusConflict, "git.repository_binding_in_use", "repository binding is referenced by deployment targets")
			return
		}
	}
	previousAppID := existing.ApplicationID
	webhookTargetChanged := repositoryBindingWebhookTargetChanged(existing, binding)
	existing.ApplicationID = binding.ApplicationID
	existing.GitProviderID = binding.GitProviderID
	existing.GitAccountID = binding.GitAccountID
	existing.Owner = binding.Owner
	existing.Repo = binding.Repo
	existing.CloneURL = binding.CloneURL
	existing.DefaultBranch = binding.DefaultBranch
	existing.WebhookEnabled = binding.WebhookEnabled
	if webhookTargetChanged {
		existing.WebhookID = ""
		existing.WebhookSecret = ""
		existing.LastEvent = ""
		existing.LastCommitSHA = ""
		existing.LastWebhookAt = nil
	}
	existing.CredentialRef = ""

	if existing.WebhookEnabled && (webhookTargetChanged || strings.TrimSpace(existing.WebhookID) == "") {
		if err := h.configureRepositoryWebhookWithGuard(ctx, user, &existing, false, true); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(ctx, http.StatusNotFound, "repository binding not found")
				return
			}
			if errors.Is(err, errRepositoryBindingInUse) {
				writeErrorCode(ctx, http.StatusConflict, "git.repository_binding_in_use", "repository binding is referenced by deployment targets")
				return
			}
			writeRepositoryWebhookError(ctx, err)
			return
		}
	} else {
		err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
			var locked model.RepositoryBinding
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, "id = ? and project_id = ?", existing.ID, existing.ProjectID).Error; err != nil {
				return err
			}
			prevApp := strings.TrimSpace(locked.ApplicationID)
			if prevApp == "" {
				prevApp = strings.TrimSpace(previousAppID)
			}
			if prevApp != "" && prevApp != existing.ApplicationID {
				var targetCount int64
				if err := tx.Model(&model.DeploymentTarget{}).
					Where("project_id = ? and application_id = ? and repository_binding_id = ?", existing.ProjectID, prevApp, existing.ID).
					Count(&targetCount).Error; err != nil {
					return err
				}
				if targetCount > 0 {
					return errRepositoryBindingInUse
				}
			}
			if strings.TrimSpace(locked.WebhookSecret) != "" && strings.TrimSpace(existing.WebhookSecret) == "" {
				if err := h.secrets.DeleteRefContextWithDB(ctx.Request.Context(), tx, locked.WebhookSecret, "repository_binding:"+locked.ID+":webhook"); err != nil {
					return err
				}
			}
			return tx.Save(&existing).Error
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(ctx, http.StatusNotFound, "repository binding not found")
			return
		}
		if errors.Is(err, errRepositoryBindingInUse) {
			writeErrorCode(ctx, http.StatusConflict, "git.repository_binding_in_use", "repository binding is referenced by deployment targets")
			return
		}
		if err != nil {
			writeError(ctx, http.StatusBadRequest, err.Error())
			return
		}
	}
	h.syncApplicationRepositoryURL(existing)
	existing.CredentialRef = ""
	response := repositoryBindingResponse{RepositoryBinding: existing, WebhookCallbackURL: h.gitWebhookURL(ctx, existing.ID)}
	h.observeRepositoryBinding(ctx.Request.Context(), user, &response)
	ctx.JSON(http.StatusOK, response)
}

func (h *Handlers) DeleteRepositoryBinding(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGitWrite); !ok {
		return
	}

	err := h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		var locked model.RepositoryBinding
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, "id = ? and project_id = ?", ctx.Param("bindingId"), ctx.Param("projectId")).Error; err != nil {
			return err
		}
		var targetCount int64
		if err := tx.Model(&model.DeploymentTarget{}).
			Where("project_id = ? and repository_binding_id = ?", locked.ProjectID, locked.ID).
			Count(&targetCount).Error; err != nil {
			return err
		}
		if targetCount > 0 {
			return errRepositoryBindingInUse
		}
		if err := h.secrets.DeleteRefContextWithDB(ctx.Request.Context(), tx, locked.WebhookSecret, "repository_binding:"+locked.ID+":webhook"); err != nil {
			return err
		}
		return tx.Delete(&locked).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(ctx, http.StatusNotFound, "repository binding not found")
		return
	}
	if errors.Is(err, errRepositoryBindingInUse) {
		writeErrorCode(ctx, http.StatusConflict, "git.repository_binding_in_use", "repository binding is referenced by deployment targets")
		return
	}
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (h *Handlers) CreateRepositoryWebhook(ctx *gin.Context) {
	h.configureRepositoryWebhookFromRequest(ctx)
}

func (h *Handlers) ReconfigureRepositoryWebhook(ctx *gin.Context) {
	h.configureRepositoryWebhookFromRequest(ctx)
}

func (h *Handlers) configureRepositoryWebhookFromRequest(ctx *gin.Context) {
	user, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGitWrite)
	if !ok {
		return
	}
	var binding model.RepositoryBinding
	if err := h.host.DBFor(ctx).First(&binding, "id = ? and project_id = ?", ctx.Param("bindingId"), ctx.Param("projectId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "repository binding not found")
		return
	}
	if err := h.configureRepositoryWebhookWithGuard(ctx, user, &binding, true, true); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(ctx, http.StatusNotFound, "repository binding not found")
			return
		}
		writeRepositoryWebhookError(ctx, err)
		return
	}
	response := repositoryBindingResponse{RepositoryBinding: binding, WebhookCallbackURL: h.gitWebhookURL(ctx, binding.ID)}
	h.observeRepositoryBinding(ctx.Request.Context(), user, &response)
	ctx.JSON(http.StatusOK, response)
}

func (h *Handlers) ReceiveGitWebhook(ctx *gin.Context) {
	var binding model.RepositoryBinding
	if err := h.host.DBFor(ctx).First(&binding, "id = ?", ctx.Param("bindingId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "repository binding not found")
		return
	}
	body, err := io.ReadAll(io.LimitReader(ctx.Request.Body, 2*1024*1024))
	if err != nil {
		writeError(ctx, http.StatusBadRequest, "invalid webhook body")
		return
	}
	if !verifyGitWebhookSignature(ctx.Request.Header, body, h.secrets.ResolveContext(ctx.Request.Context(), binding.WebhookSecret)) {
		writeError(ctx, http.StatusUnauthorized, "invalid webhook signature")
		return
	}
	event := gitWebhookEvent(ctx.Request.Header)
	commitSHA := gitWebhookCommitSHA(body)
	pushPayload, isPush := parseGitWebhookPushPayload(ctx.Request.Header, body)
	if pushPayload.CommitSHA != "" {
		commitSHA = pushPayload.CommitSHA
	}
	now := time.Now()
	binding.LastEvent = event
	binding.LastCommitSHA = commitSHA
	binding.LastWebhookAt = &now
	if err := h.host.DBFor(ctx).Save(&binding).Error; err != nil {
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	result := h.enqueueBuildRunsForWebhook(ctx, binding, pushPayload, isPush, gitWebhookDeliveryID(ctx.Request.Header))
	ctx.JSON(http.StatusOK, gin.H{
		"accepted":      true,
		"event":         event,
		"commitSha":     commitSHA,
		"matched":       result.Matched,
		"queued":        result.Queued,
		"queuedRunIds":  result.QueuedRunIDs,
		"failed":        result.Failed,
		"skipped":       result.Skipped,
		"duplicate":     result.Duplicate,
		"ignoredReason": result.IgnoredReason,
	})
}

func webhookBuildRunFromTarget(binding model.RepositoryBinding, target model.DeploymentTarget, actor model.User, payload gitWebhookPushPayload, actorName string) model.BuildRun {
	triggeredByName := firstNonEmpty(payload.TriggeredByName, actorName, "Git webhook")
	triggeredByEmail := firstNonEmpty(payload.TriggeredByEmail, actor.Email)
	triggerType := "push"
	if payload.SourceTag != "" && payload.SourceBranch == "" {
		triggerType = "tag"
	}
	return model.BuildRun{
		ID:                  id.New("bldr"),
		ProjectID:           binding.ProjectID,
		ApplicationID:       binding.ApplicationID,
		DeploymentTargetID:  target.ID,
		BuildVariableSetIDs: strings.TrimSpace(target.BuildVariableSetIDs),
		Status:              "queued",
		TriggerType:         triggerType,
		SourceBranch:        payload.SourceBranch,
		SourceTag:           payload.SourceTag,
		SourceCommit:        payload.CommitSHA,
		DockerfilePath:      fallback(strings.TrimSpace(target.DockerfilePath), "Dockerfile"),
		BuildContext:        fallback(strings.TrimSpace(target.BuildContext), "."),
		BuildDirectory:      strings.TrimSpace(target.BuildDirectory),
		BuildArgs:           strings.TrimSpace(target.BuildArgs),
		TargetRegistryID:    strings.TrimSpace(target.TargetRegistryID),
		TargetRepository:    strings.Trim(strings.TrimSpace(target.TargetRepository), "/"),
		TargetTag:           fallback(strings.TrimSpace(target.TargetTag), "latest"),
		CreatedBy:           actor.ID,
		TriggeredByName:     triggeredByName,
		TriggeredByEmail:    triggeredByEmail,
		SourceAuthorName:    payload.SourceAuthorName,
		SourceAuthorEmail:   payload.SourceAuthorEmail,
		SourceCommitMessage: payload.CommitMessage,
	}
}

func (h *Handlers) repositoryBindingFromInput(ctx *gin.Context, user model.User, input repositoryBindingInput) (model.RepositoryBinding, bool) {
	projectID := strings.TrimSpace(ctx.Param("projectId"))
	account, ok := h.findGitAccountForUser(ctx, user.ID, input.GitAccountID)
	if !ok {
		return model.RepositoryBinding{}, false
	}
	if !h.gitAccountUsableInProject(h.host.DBFor(ctx), user, account, projectID, ctx.Request.Context()) {
		writeError(ctx, http.StatusForbidden, "无权在当前项目空间使用该 Git 凭据")
		return model.RepositoryBinding{}, false
	}
	provider, ok := h.findEnabledGitProvider(ctx, account.ProviderID)
	if !ok {
		return model.RepositoryBinding{}, false
	}
	if !h.gitProviderUsableInProject(h.host.DBFor(ctx), user, provider, projectID, ctx.Request.Context()) {
		writeError(ctx, http.StatusForbidden, "无权在当前项目空间使用该 Git Provider")
		return model.RepositoryBinding{}, false
	}

	app, ok := h.findApplicationByID(ctx, input.ApplicationID)
	if !ok {
		return model.RepositoryBinding{}, false
	}

	owner, err := validateSafeGitIdentifierSegment(input.Owner, "owner")
	if err != nil {
		writeError(ctx, http.StatusBadRequest, "请输入有效的仓库 owner")
		return model.RepositoryBinding{}, false
	}
	repo, err := validateSafeGitIdentifierSegment(input.Repo, "repo")
	if err != nil {
		writeError(ctx, http.StatusBadRequest, "请输入有效的仓库 repo")
		return model.RepositoryBinding{}, false
	}
	defaultBranch, err := validateSafeGitBranch(input.DefaultBranch)
	if err != nil {
		writeError(ctx, http.StatusBadRequest, "请输入有效的默认分支名称")
		return model.RepositoryBinding{}, false
	}

	webhookEnabled := shouldAutoConfigureWebhook(input)
	if provider.Type == "gitlab" {
		if webhookEnabled {
			writeErrorCode(ctx, http.StatusBadRequest, "git.webhook_unsupported_for_gitlab", "GitLab providers do not support automatic webhook registration")
			return model.RepositoryBinding{}, false
		}
		if strings.TrimSpace(input.CloneURL) == "" {
			writeErrorCode(ctx, http.StatusBadRequest, "git.clone_url_required", "cloneUrl is required when binding a GitLab repository")
			return model.RepositoryBinding{}, false
		}
	}

	rawCloneURL := strings.TrimSpace(input.CloneURL)
	if rawCloneURL == "" {
		rawCloneURL = defaultCloneURL(provider, owner, repo)
	}
	safeCloneURL, urlErr := validateSafeSameOriginCloneURL(rawCloneURL, provider, h.egressPolicyForProvider(user, provider, ctx.Request.Context()))
	if urlErr != nil {
		var toolErr *aitool.ToolError
		if errors.As(urlErr, &toolErr) {
			writeErrorCode(ctx, toolErr.Status, toolErr.Code, toolErr.Message)
		} else {
			writeError(ctx, http.StatusBadRequest, urlErr.Error())
		}
		return model.RepositoryBinding{}, false
	}

	return model.RepositoryBinding{
		ID:             id.New("rpb"),
		ProjectID:      ctx.Param("projectId"),
		ApplicationID:  app.ID,
		GitProviderID:  provider.ID,
		GitAccountID:   account.ID,
		Owner:          owner,
		Repo:           repo,
		CloneURL:       safeCloneURL,
		DefaultBranch:  defaultBranch,
		WebhookEnabled: webhookEnabled,
		CredentialRef:  "",
	}, true
}

func (h *Handlers) ensureRepositoryBindingUnique(ctx *gin.Context, binding model.RepositoryBinding, excludeID string) bool {
	query := h.host.DBFor(ctx).Model(&model.RepositoryBinding{}).
		Where("project_id = ? and application_id = ? and git_provider_id = ? and lower(owner) = ? and lower(repo) = ?",
			binding.ProjectID,
			binding.ApplicationID,
			binding.GitProviderID,
			normalizeRepositoryBindingOwner(binding.Owner),
			normalizeRepositoryBindingRepo(binding.Repo),
		)
	if strings.TrimSpace(excludeID) != "" {
		query = query.Where("id <> ?", excludeID)
	}

	var count int64
	if err := query.Count(&count).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return false
	}
	if count > 0 {
		writeError(ctx, http.StatusConflict, "该应用已绑定同一个仓库")
		return false
	}
	return true
}

func normalizeRepositoryBindingOwner(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func normalizeRepositoryBindingRepo(value string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".git")
}

func shouldAutoConfigureWebhook(input repositoryBindingInput) bool {
	return input.AutoConfigureWebhook == nil || *input.AutoConfigureWebhook
}

func repositoryBindingWebhookTargetChanged(current, next model.RepositoryBinding) bool {
	return current.GitProviderID != next.GitProviderID ||
		current.GitAccountID != next.GitAccountID ||
		current.Owner != next.Owner ||
		current.Repo != next.Repo
}

func writeRepositoryWebhookError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, errGitClientResponseWritten):
		return
	case errors.Is(err, errRepositoryWebhookCompensation):
		writeErrorCode(ctx, http.StatusBadGateway, "git.webhook_compensation_failed", err.Error())
	case errors.Is(err, errRepositoryWebhookPersistence):
		writeErrorCode(ctx, http.StatusInternalServerError, "git.webhook_persistence_failed", err.Error())
	default:
		writeGitUpstreamError(ctx, err)
	}
}

func (h *Handlers) auditRepositoryWebhook(ctx context.Context, userID, bindingID string, success bool, message string) {
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), repositoryWebhookAuditTimeout)
	defer cancel()
	h.host.AuditWithContext(userID, "git_webhook.create", bindingID, success, message, auditCtx)
}

func (h *Handlers) configureRepositoryWebhook(ctx *gin.Context, user model.User, binding *model.RepositoryBinding, writeClientErrors bool) error {
	return h.configureRepositoryWebhookWithGuard(ctx, user, binding, writeClientErrors, false)
}

func (h *Handlers) configureRepositoryWebhookWithGuard(ctx *gin.Context, user model.User, binding *model.RepositoryBinding, writeClientErrors bool, requireExisting bool) error {
	if !h.secrets.Available() {
		h.auditRepositoryWebhook(ctx.Request.Context(), user.ID, binding.ID, false, "secret store unavailable")
		return fmt.Errorf("%w: secret store unavailable", errRepositoryWebhookPersistence)
	}
	client, err := h.gitClientForUserBinding(ctx, user, *binding, writeClientErrors)
	if err != nil {
		h.auditRepositoryWebhook(ctx.Request.Context(), user.ID, binding.ID, false, "git client unavailable")
		return err
	}
	secret := randomHex(32)
	result, err := client.CreateWebhook(ctx.Request.Context(), binding.Owner, binding.Repo, h.gitWebhookURL(ctx, binding.ID), secret)
	if err != nil {
		h.auditRepositoryWebhook(ctx.Request.Context(), user.ID, binding.ID, false, "upstream create failed")
		return err
	}
	resource := "repository_binding:" + binding.ID + ":webhook"
	candidate := *binding
	err = h.host.DBFor(ctx).Transaction(func(tx *gorm.DB) error {
		var persisted model.RepositoryBinding
		var lookupErr error
		if requireExisting {
			lookupErr = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&persisted, "id = ? and project_id = ?", binding.ID, binding.ProjectID).Error
			if lookupErr != nil {
				return lookupErr
			}
			if strings.TrimSpace(persisted.ApplicationID) != "" && persisted.ApplicationID != candidate.ApplicationID {
				var targetCount int64
				if countErr := tx.Model(&model.DeploymentTarget{}).
					Where("project_id = ? and application_id = ? and repository_binding_id = ?", persisted.ProjectID, persisted.ApplicationID, persisted.ID).
					Count(&targetCount).Error; countErr != nil {
					return countErr
				}
				if targetCount > 0 {
					return errRepositoryBindingInUse
				}
			}
		} else {
			lookupErr = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&persisted, "id = ?", binding.ID).Error
			if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
				return lookupErr
			}
		}
		secretRef, storeErr := h.secrets.StoreContextWithDB(ctx.Request.Context(), tx, secret, user.ID, resource)
		if storeErr != nil {
			return storeErr
		}
		if lookupErr == nil && persisted.WebhookSecret != "" && persisted.WebhookSecret != secretRef {
			if deleteErr := h.secrets.DeleteRefContextWithDB(ctx.Request.Context(), tx, persisted.WebhookSecret, resource); deleteErr != nil {
				return deleteErr
			}
		}
		candidate.WebhookEnabled = true
		candidate.WebhookID = result.ID
		candidate.WebhookSecret = secretRef
		return tx.Save(&candidate).Error
	})
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), repositoryWebhookCompensationTimeout)
		cleanupErr := client.DeleteWebhook(cleanupCtx, binding.Owner, binding.Repo, result.ID)
		cancel()
		message := "persist failed"
		if cleanupErr != nil {
			message = "persist and compensation failed"
			h.auditRepositoryWebhook(ctx.Request.Context(), user.ID, binding.ID, false, message)
			return fmt.Errorf("%w: persist: %v; cleanup: %v", errRepositoryWebhookCompensation, err, cleanupErr)
		}
		h.auditRepositoryWebhook(ctx.Request.Context(), user.ID, binding.ID, false, message)
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, errRepositoryBindingInUse) {
			return err
		}
		return fmt.Errorf("%w: %v", errRepositoryWebhookPersistence, err)
	}
	*binding = candidate
	h.auditRepositoryWebhook(ctx.Request.Context(), user.ID, binding.ID, true, binding.WebhookID)
	return nil
}

func (h *Handlers) gitClientForUserBinding(ctx *gin.Context, user model.User, binding model.RepositoryBinding, writeClientErrors bool) (gitprovider.Client, error) {
	projectID := strings.TrimSpace(binding.ProjectID)
	if writeClientErrors {
		account, ok := h.findGitAccountForUser(ctx, user.ID, binding.GitAccountID)
		if !ok {
			return gitprovider.Client{}, fmt.Errorf("%w: git account unavailable", errGitClientResponseWritten)
		}
		if !h.gitAccountUsableInProject(h.host.DBFor(ctx), user, account, projectID, ctx.Request.Context()) {
			writeError(ctx, http.StatusForbidden, "无权在当前项目空间使用该 Git 凭据")
			return gitprovider.Client{}, fmt.Errorf("%w: git account forbidden in project", errGitClientResponseWritten)
		}
		provider, ok := h.findEnabledGitProvider(ctx, binding.GitProviderID)
		if !ok {
			return gitprovider.Client{}, fmt.Errorf("%w: git provider unavailable", errGitClientResponseWritten)
		}
		if !h.gitProviderUsableInProject(h.host.DBFor(ctx), user, provider, projectID, ctx.Request.Context()) {
			writeError(ctx, http.StatusForbidden, "无权在当前项目空间使用该 Git Provider")
			return gitprovider.Client{}, fmt.Errorf("%w: git provider forbidden in project", errGitClientResponseWritten)
		}
		if account.ProviderID != provider.ID {
			writeError(ctx, http.StatusBadRequest, "Git 凭据与 Provider 不匹配")
			return gitprovider.Client{}, fmt.Errorf("%w: git provider mismatch", errGitClientResponseWritten)
		}
		if gitAccountNeedsRefresh(account) {
			account, ok = h.refreshGitAccountForUser(ctx, user, account, provider)
			if !ok {
				return gitprovider.Client{}, fmt.Errorf("%w: git account refresh failed", errGitClientResponseWritten)
			}
		}
		token := h.secrets.ResolveContext(ctx.Request.Context(), account.AccessTokenRef)
		if token == "" {
			writeError(ctx, http.StatusBadRequest, "git account has no access token")
			return gitprovider.Client{}, fmt.Errorf("%w: git account has no access token", errGitClientResponseWritten)
		}
		return gitprovider.NewClientWithPolicy(provider, token, h.egressPolicyForProvider(user, provider, ctx.Request.Context())), nil
	}

	var account model.GitAccount
	if err := h.host.DBFor(ctx).First(&account, "id = ?", strings.TrimSpace(binding.GitAccountID)).Error; err != nil {
		return gitprovider.Client{}, fmt.Errorf("%w: git account lookup: %v", errRepositoryWebhookPersistence, err)
	}
	if !h.gitAccountUsableInProject(h.host.DBFor(ctx), user, account, projectID, ctx.Request.Context()) {
		return gitprovider.Client{}, fmt.Errorf("git account forbidden")
	}
	var provider model.GitProvider
	if err := h.host.DBFor(ctx).First(&provider, "id = ? and enabled = ?", strings.TrimSpace(binding.GitProviderID), true).Error; err != nil {
		return gitprovider.Client{}, fmt.Errorf("%w: git provider lookup: %v", errRepositoryWebhookPersistence, err)
	}
	if account.ProviderID != provider.ID {
		return gitprovider.Client{}, fmt.Errorf("git provider mismatch")
	}
	if !h.gitProviderUsableInProject(h.host.DBFor(ctx), user, provider, projectID, ctx.Request.Context()) {
		return gitprovider.Client{}, fmt.Errorf("git provider forbidden")
	}
	token := h.secrets.ResolveContext(ctx.Request.Context(), account.AccessTokenRef)
	if token == "" {
		return gitprovider.Client{}, fmt.Errorf("%w: git account access token unavailable", errRepositoryWebhookPersistence)
	}
	return gitprovider.NewClientWithPolicy(provider, token, h.egressPolicyForProvider(user, provider, ctx.Request.Context())), nil
}

// anonymousGitAccountID 是只读公开仓库访问的账号占位符：选择它时不绑定 Git 账号，
// 使用匿名方式读取公开资源；匿名访问失败（需认证）时由前端引导绑定凭据。
const anonymousGitAccountID = "anonymous"

func (h *Handlers) gitClientForCurrentUserAccount(ctx *gin.Context, accountID string) (gitprovider.Client, bool) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return gitprovider.Client{}, false
	}
	if accountID == anonymousGitAccountID {
		return h.anonymousGitClient(ctx, user)
	}
	account, ok := h.findGitAccountForUser(ctx, user.ID, accountID)
	if !ok {
		return gitprovider.Client{}, false
	}
	provider, ok := h.findEnabledGitProvider(ctx, account.ProviderID)
	if !ok {
		return gitprovider.Client{}, false
	}
	if gitAccountNeedsRefresh(account) {
		account, ok = h.refreshGitAccountForUser(ctx, user, account, provider)
		if !ok {
			return gitprovider.Client{}, false
		}
	}
	token := h.secrets.ResolveContext(ctx.Request.Context(), account.AccessTokenRef)
	if token == "" {
		writeError(ctx, http.StatusBadRequest, "git account has no access token")
		return gitprovider.Client{}, false
	}
	return gitprovider.NewClientWithPolicy(provider, token, h.egressPolicyForProvider(user, provider, ctx.Request.Context())), true
}

// anonymousGitClient 构造不带凭据的 Git 只读 client，用于访问公开仓库。
// provider 由 ?providerId= 查询参数指定；匿名访问仍走用户级 egress 策略（SSRF 防护不变）。
func (h *Handlers) anonymousGitClient(ctx *gin.Context, user model.User) (gitprovider.Client, bool) {
	providerID := strings.TrimSpace(ctx.Query("providerId"))
	if providerID == "" {
		writeErrorCode(ctx, http.StatusBadRequest, "git.provider_required", "providerId is required for anonymous access")
		return gitprovider.Client{}, false
	}
	provider, ok := h.findEnabledGitProvider(ctx, providerID)
	if !ok {
		writeErrorCode(ctx, http.StatusNotFound, "git.provider_not_found", "git provider not found")
		return gitprovider.Client{}, false
	}
	return gitprovider.NewClientWithPolicy(provider, "", h.egressPolicyForProvider(user, provider, ctx.Request.Context())), true
}
