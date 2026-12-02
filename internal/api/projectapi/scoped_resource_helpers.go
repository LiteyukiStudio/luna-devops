package projectapi

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	scopedResourceGitProvider        = "git_provider"
	scopedResourceGitAccount         = "git_account"
	scopedResourceArtifactRegistry   = "artifact_registry"
	scopedResourceRegistryCredential = "registry_credential"
	scopedResourceBuildVariableSet   = "build_variable_set"
	scopedResourceRuntimeCluster     = "runtime_cluster"
)

func (h *Handler) normalizeScopedOwnerWithProjects(ctx *gin.Context, user model.User, rawScope, rawOwnerRef string, rawProjectIDs []string, globalError string) (string, string, []string, bool) {
	scope := normalizeOwnerScope(rawScope)
	ownerRef := strings.TrimSpace(rawOwnerRef)
	switch scope {
	case "global":
		if !authz.IsPlatformAdmin(user.Role) {
			writeError(ctx, http.StatusForbidden, globalError)
			return "", "", nil, false
		}
		return scope, "", nil, true
	case "user":
		return scope, user.ID, nil, true
	case "project":
		projectIDs := normalizeStringList(rawProjectIDs)
		if len(projectIDs) == 0 {
			writeError(ctx, http.StatusBadRequest, "请选择项目空间")
			return "", "", nil, false
		}
		if !h.canManageAllScopedProjects(ctx, user, projectIDs) {
			return "", "", nil, false
		}
		return scope, "", projectIDs, true
	default:
		return scope, ownerRef, nil, true
	}
}

func (h *Handler) normalizeCredentialScopeWithinParent(ctx *gin.Context, user model.User, rawScope string, rawProjectIDs []string, parentScope string, parentProjectIDs []string, globalError string) (string, string, []string, bool) {
	scope, ownerRef, projectIDs, ok := h.normalizeScopedOwnerWithProjects(ctx, user, rawScope, "", rawProjectIDs, globalError)
	if !ok {
		return "", "", nil, false
	}
	parentScope = normalizeOwnerScope(parentScope)
	if parentScope == "user" && scope != "user" {
		writeError(ctx, http.StatusBadRequest, "个人级资源下的凭据只能设为个人使用")
		return "", "", nil, false
	}
	if parentScope == "project" {
		if scope == "global" {
			writeError(ctx, http.StatusBadRequest, "项目级资源下的凭据不能设为全局使用")
			return "", "", nil, false
		}
		if scope == "project" {
			allowed := make(map[string]struct{}, len(parentProjectIDs))
			for _, projectID := range normalizeStringList(parentProjectIDs) {
				allowed[projectID] = struct{}{}
			}
			for _, projectID := range projectIDs {
				if _, exists := allowed[projectID]; !exists {
					writeError(ctx, http.StatusBadRequest, "凭据不能共享给父级资源范围之外的项目空间")
					return "", "", nil, false
				}
			}
		}
	}
	return scope, ownerRef, projectIDs, true
}

func (h *Handler) canManageScopedResourceByID(ctx *gin.Context, user model.User, scope, ownerRef, resourceType, resourceID, errorMessage string) bool {
	switch normalizeOwnerScope(scope) {
	case "global":
		if authz.IsPlatformAdmin(user.Role) {
			return true
		}
	case "user":
		if ownerRef == user.ID {
			return true
		}
	case "project":
		if authz.IsPlatformAdmin(user.Role) {
			return true
		}
		projectIDs, err := h.scopedResourceProjectIDsResult(resourceType, resourceID, ctx.Request.Context())
		if err != nil {
			writeProjectAuthorizationError(ctx, fmt.Errorf("%w: scoped resource bindings: %v", authz.ErrProjectAuthorizationUnavailable, err))
			return false
		}
		if h.canManageAllScopedProjects(ctx, user, projectIDs) {
			return true
		}
	}
	if ctx.IsAborted() {
		return false
	}
	writeError(ctx, http.StatusForbidden, errorMessage)
	return false
}

func (h *Handler) canInspectScopedResourceConfigByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) (bool, error) {
	switch normalizeOwnerScope(scope) {
	case "global":
		return authz.IsPlatformAdmin(user.Role), nil
	case "user":
		return ownerRef == user.ID, nil
	case "project":
		if authz.IsPlatformAdmin(user.Role) {
			return true, nil
		}
		projectIDs, err := h.scopedResourceProjectIDsResult(resourceType, resourceID, ctx)
		if err != nil {
			return false, fmt.Errorf("%w: scoped resource bindings: %v", authz.ErrProjectAuthorizationUnavailable, err)
		}
		for _, projectID := range projectIDs {
			allowed, err := h.projectRoleActionAllowed(ctx, user, projectID, authz.ActionProjectManage)
			if err != nil {
				return false, err
			}
			if allowed {
				return true, nil
			}
		}
		return false, nil
	default:
		return false, nil
	}
}

func (h *Handler) canUseScopedResourceByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) bool {
	switch normalizeOwnerScope(scope) {
	case "global":
		return true
	case "user":
		return ownerRef == user.ID
	case "project":
		authorizer := h.projectAuthorizer(ctx)
		subject := authz.ProjectSubject{UserID: user.ID, PlatformRole: user.Role}
		for _, projectID := range h.scopedResourceProjectIDs(resourceType, resourceID, ctx) {
			if _, err := authorizer.AuthorizeProject(ctx, subject, projectID, authz.ActionProjectRead); err == nil {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func normalizeOwnerScope(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "project", "user":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "global"
	}
}

func (h *Handler) applyScopedResourceVisibility(ctx *gin.Context, query *gorm.DB, resourceType string, user model.User, projectID string) (*gorm.DB, bool) {
	projectID = strings.TrimSpace(projectID)
	if projectID != "" {
		if _, ok := h.findProjectForCurrentUserByID(ctx, projectID); !ok {
			return query, false
		}
	}
	includeAllProjects := projectID == "" && authz.IsPlatformAdmin(user.Role)
	var projectIDs []string
	if projectID == "" && !includeAllProjects {
		projectIDs = h.projectIDsForUser(ctx.Request.Context(), user.ID)
	}
	return applyScopedResourceVisibilityQuery(query, h.host.DBFor(ctx), resourceType, user.ID, projectID, projectIDs, includeAllProjects, false), true
}

// applyScopedResourceListVisibility applies discovery visibility without
// changing the authorization rules for callers that already know a resource
// identifier. An explicit project filter remains narrower than visibility.
func (h *Handler) applyScopedResourceListVisibility(ctx *gin.Context, query *gorm.DB, resourceType string, user model.User, projectID string, visibility projectservice.ListVisibility) (*gorm.DB, bool) {
	projectID = strings.TrimSpace(projectID)
	if projectID != "" {
		if _, ok := h.findProjectForCurrentUserByID(ctx, projectID); !ok {
			return query, false
		}
	}

	includeAllProjects := projectID == "" && visibility == projectservice.ListVisibilityAll
	var projectIDs []string
	if projectID == "" && !includeAllProjects {
		projectIDs = h.projectIDsForUser(ctx.Request.Context(), user.ID)
	}
	return applyScopedResourceVisibilityQuery(query, h.host.DBFor(ctx), resourceType, user.ID, projectID, projectIDs, includeAllProjects, includeAllProjects), true
}

func (h *Handler) applyScopedResourceVisibilityForUser(query *gorm.DB, resourceType string, user model.User, ctx context.Context) *gorm.DB {
	includeAllProjects := authz.IsPlatformAdmin(user.Role)
	var projectIDs []string
	if !includeAllProjects {
		projectIDs = h.projectIDsForUser(ctx, user.ID)
	}
	return applyScopedResourceVisibilityQuery(query, h.host.DBWithContext(ctx), resourceType, user.ID, "", projectIDs, includeAllProjects, false)
}

func (h *Handler) applyScopedResourceVisibilityForProject(query *gorm.DB, resourceType string, user model.User, projectID string, ctx context.Context) *gorm.DB {
	return applyScopedResourceVisibilityQuery(query, h.host.DBWithContext(ctx), resourceType, user.ID, projectID, nil, false, false)
}

func applyScopedResourceVisibilityQuery(query *gorm.DB, bindingDB *gorm.DB, resourceType, userID, projectID string, projectIDs []string, includeAllProjects, includeUnboundProjectScope bool) *gorm.DB {
	conditions := []string{"scope = 'global'", "(scope = 'user' and owner_ref = ?)"}
	args := []any{strings.TrimSpace(userID)}
	projectID = strings.TrimSpace(projectID)
	if projectID != "" {
		projectSubquery := bindingDB.Model(&model.ScopedResourceProjectBinding{}).
			Select("resource_id").
			Where("resource_type = ? and project_id = ?", resourceType, projectID)
		conditions = append(conditions, "(scope = 'project' and id in (?))")
		args = append(args, projectSubquery)
	} else if includeAllProjects {
		if includeUnboundProjectScope {
			conditions = append(conditions, "scope = 'project'")
		} else {
			projectSubquery := bindingDB.Model(&model.ScopedResourceProjectBinding{}).
				Select("resource_id").
				Where("resource_type = ?", resourceType)
			conditions = append(conditions, "(scope = 'project' and id in (?))")
			args = append(args, projectSubquery)
		}
	} else if projectIDs = normalizeStringList(projectIDs); len(projectIDs) > 0 {
		projectSubquery := bindingDB.Model(&model.ScopedResourceProjectBinding{}).
			Select("resource_id").
			Where("resource_type = ? and project_id in ?", resourceType, projectIDs)
		conditions = append(conditions, "(scope = 'project' and id in (?))")
		args = append(args, projectSubquery)
	}
	return query.Where(strings.Join(conditions, " or "), args...)
}

func (h *Handler) replaceScopedResourceProjectBindings(tx *gorm.DB, resourceType, resourceID string, projectIDs []string, defaultProjectIDs []string) error {
	if err := tx.Where("resource_type = ? and resource_id = ?", resourceType, resourceID).Delete(&model.ScopedResourceProjectBinding{}).Error; err != nil {
		return err
	}
	defaults := map[string]bool{}
	for _, projectID := range normalizeStringList(defaultProjectIDs) {
		defaults[projectID] = true
	}
	for _, projectID := range normalizeStringList(projectIDs) {
		binding := model.ScopedResourceProjectBinding{
			ID:           id.New("srpb"),
			ResourceType: resourceType,
			ResourceID:   resourceID,
			ProjectID:    projectID,
			IsDefault:    defaults[projectID],
		}
		if err := tx.Create(&binding).Error; err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) scopedResourceProjectIDs(resourceType, resourceID string, ctx context.Context) []string {
	result, _ := h.scopedResourceProjectIDsResult(resourceType, resourceID, ctx)
	return result
}

func (h *Handler) scopedResourceProjectIDsResult(resourceType, resourceID string, ctx context.Context) ([]string, error) {
	var bindings []model.ScopedResourceProjectBinding
	if err := h.host.DBWithContext(ctx).Where("resource_type = ? and resource_id = ?", resourceType, resourceID).Order("project_id asc").Find(&bindings).Error; err != nil {
		return nil, err
	}
	result := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		result = append(result, binding.ProjectID)
	}
	return result, nil
}

func (h *Handler) scopedResourceProjectIDMap(resourceType string, resourceIDs []string, ctx context.Context) map[string][]string {
	result := map[string][]string{}
	resourceIDs = normalizeStringList(resourceIDs)
	if len(resourceIDs) == 0 {
		return result
	}
	var bindings []model.ScopedResourceProjectBinding
	if err := h.host.DBWithContext(ctx).Where("resource_type = ? and resource_id in ?", resourceType, resourceIDs).Order("project_id asc").Find(&bindings).Error; err != nil {
		return result
	}
	for _, binding := range bindings {
		result[binding.ResourceID] = append(result[binding.ResourceID], binding.ProjectID)
	}
	return result
}

func (h *Handler) scopedResourceDefaultProjectIDMap(resourceType string, resourceIDs []string, ctx context.Context) map[string][]string {
	result := map[string][]string{}
	resourceIDs = normalizeStringList(resourceIDs)
	if len(resourceIDs) == 0 {
		return result
	}
	var bindings []model.ScopedResourceProjectBinding
	if err := h.host.DBWithContext(ctx).Where("resource_type = ? and resource_id in ? and is_default = ?", resourceType, resourceIDs, true).Order("project_id asc").Find(&bindings).Error; err != nil {
		return result
	}
	for _, binding := range bindings {
		result[binding.ResourceID] = append(result[binding.ResourceID], binding.ProjectID)
	}
	return result
}

func (h *Handler) canManageAllScopedProjects(ctx *gin.Context, user model.User, projectIDs []string) bool {
	projectIDs = normalizeStringList(projectIDs)
	if len(projectIDs) == 0 {
		return false
	}
	for _, projectID := range projectIDs {
		if authz.IsPlatformAdmin(user.Role) {
			var project model.Project
			if err := h.host.DBFor(ctx).First(&project, "id = ?", projectID).Error; err != nil {
				writeError(ctx, http.StatusNotFound, "project not found")
				return false
			}
			continue
		}
		var project model.Project
		if err := h.host.DBFor(ctx).First(&project, "id = ?", projectID).Error; err != nil {
			writeError(ctx, http.StatusNotFound, "project not found")
			return false
		}
		allowed, available := h.projectMemberActionAllowed(ctx, projectID, user.ID, authz.ActionProjectManage)
		if !available {
			return false
		}
		if !allowed {
			writeErrorCode(ctx, http.StatusForbidden, "auth.forbidden", "你没有执行该项目操作的权限")
			return false
		}
	}
	return true
}

func sortedProjectIDs(projectIDs []string) []string {
	result := normalizeStringList(projectIDs)
	sort.Strings(result)
	return result
}
