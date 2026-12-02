package apihosttest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const currentUserContextKey = "luna.devops.current_user"

// TestHost provides a reusable test implementation of apihost interfaces and
// common domain host helpers so domain API tests can embed it instead of
// re-implementing 20-35 boilerplate stub methods per file.
type TestHost struct {
	DB         *gorm.DB
	Store      secret.Store
	User       model.User
	Audits     []string
	CanInspect bool
}

func (h *TestHost) DBFor(ctx *gin.Context) *gorm.DB {
	if h == nil || h.DB == nil {
		return nil
	}
	if ctx != nil && ctx.Request != nil {
		return h.DB.WithContext(ctx.Request.Context())
	}
	return h.DB
}

func (h *TestHost) DBWithContext(ctx context.Context) *gorm.DB {
	if h == nil || h.DB == nil {
		return nil
	}
	return h.DB.WithContext(ctx)
}

func (h *TestHost) CurrentUser(ctx *gin.Context) (model.User, bool) {
	if ctx != nil {
		if v, ok := ctx.Get(currentUserContextKey); ok {
			if u, ok := v.(model.User); ok && u.ID != "" {
				return u, true
			}
		}
	}
	if h == nil {
		return model.User{}, false
	}
	return h.User, h.User.ID != ""
}

func (h *TestHost) RequirePlatformAdmin(ctx *gin.Context) bool {
	u, ok := h.CurrentUser(ctx)
	if !ok || !authz.IsPlatformAdmin(u.Role) {
		if ctx != nil {
			transportapi.WriteErrorCode(ctx, http.StatusForbidden, "auth.platform_admin_required", "platform administrator required")
		}
		return false
	}
	return true
}

func (h *TestHost) AuthorizeProject(ctx *gin.Context, action authz.Action) (model.User, model.Project, bool) {
	ref := ""
	if ctx != nil {
		ref = ctx.Param("projectId")
	}
	return h.AuthorizeProjectRef(ctx, ref, action)
}

func (h *TestHost) AuthorizeProjectByID(ctx *gin.Context, projectID string, action authz.Action) (model.User, model.Project, bool) {
	return h.AuthorizeProjectRef(ctx, projectID, action)
}

func (h *TestHost) AuthorizeProjectRef(ctx *gin.Context, projectRef string, _ authz.Action) (model.User, model.Project, bool) {
	u, ok := h.CurrentUser(ctx)
	if !ok {
		if ctx != nil {
			transportapi.WriteErrorCode(ctx, http.StatusUnauthorized, "auth.unauthorized", "unauthorized")
		}
		return model.User{}, model.Project{}, false
	}
	proj, err := aitool.ResolveProject(h.DB, projectRef)
	if err != nil {
		if ctx != nil {
			if te, ok := aitool.AsToolError(err); ok {
				transportapi.WriteErrorCode(ctx, te.Status, te.Code, te.Message)
			} else {
				transportapi.WriteErrorCode(ctx, http.StatusNotFound, "project.not_found", err.Error())
			}
		}
		return model.User{}, model.Project{}, false
	}
	return u, proj, true
}

func (h *TestHost) FindProjectForCurrentUserByID(ctx *gin.Context, projectID string) (model.Project, bool) {
	_, proj, ok := h.AuthorizeProjectByID(ctx, projectID, authz.ActionProjectRead)
	return proj, ok
}

func (h *TestHost) EnsureProjectCanMutate(_ *gin.Context, _ model.Project) bool { return true }

func (h *TestHost) AuditWithContext(_, action, resource string, _ bool, _ string, _ context.Context) {
	if h == nil {
		return
	}
	h.Audits = append(h.Audits, action+":"+resource)
}

func (h *TestHost) ResolveListVisibility(_ *gin.Context, user model.User) (projectservice.ListVisibility, bool) {
	if authz.IsPlatformAdmin(user.Role) {
		return projectservice.ListVisibilityAll, true
	}
	return projectservice.ListVisibilityRelated, true
}

func (h *TestHost) ApplyScopedResourceListVisibility(_ *gin.Context, query *gorm.DB, resourceType string, user model.User, projectID string, visibility projectservice.ListVisibility) (*gorm.DB, bool) {
	if projectID != "" {
		return h.ApplyScopedResourceVisibilityForProject(query, resourceType, user, projectID, context.Background()), true
	}
	if visibility == projectservice.ListVisibilityAll {
		return query, true
	}
	return h.ApplyScopedResourceVisibilityForUser(query, resourceType, user, context.Background()), true
}

func (h *TestHost) ApplyScopedResourceVisibilityForUser(query *gorm.DB, _ string, user model.User, _ context.Context) *gorm.DB {
	return query.Where("scope = 'global' OR (scope = 'user' AND owner_ref = ?) OR scope = 'project'", user.ID)
}

func (h *TestHost) ApplyScopedResourceVisibilityForProject(query *gorm.DB, resourceType string, user model.User, projectID string, _ context.Context) *gorm.DB {
	sub := h.DB.Model(&model.ScopedResourceProjectBinding{}).
		Select("resource_id").
		Where("resource_type = ? AND project_id = ?", resourceType, projectID)
	return query.Where("scope = 'global' OR (scope = 'user' AND owner_ref = ?) OR (scope = 'project' AND id IN (?))", user.ID, sub)
}

func (h *TestHost) NormalizeScopedOwnerWithProjects(ctx *gin.Context, user model.User, rawScope, rawOwnerRef string, rawProjectIDs []string, globalError string) (string, string, []string, bool) {
	switch strings.ToLower(strings.TrimSpace(rawScope)) {
	case "global":
		if !authz.IsPlatformAdmin(user.Role) {
			if ctx != nil {
				transportapi.WriteError(ctx, http.StatusForbidden, globalError)
			}
			return "", "", nil, false
		}
		return "global", "", nil, true
	case "project":
		if len(rawProjectIDs) == 0 {
			if ctx != nil {
				transportapi.WriteError(ctx, http.StatusBadRequest, "projectIds required")
			}
			return "", "", nil, false
		}
		return "project", "", sortedUniqueStrings(rawProjectIDs), true
	case "", "user":
		if rawOwnerRef == "" {
			rawOwnerRef = user.ID
		}
		return "user", rawOwnerRef, nil, true
	default:
		if ctx != nil {
			transportapi.WriteErrorCode(ctx, http.StatusBadRequest, "argument_invalid", "invalid scope")
		}
		return "", "", nil, false
	}
}

func (h *TestHost) NormalizeCredentialScopeWithinParent(ctx *gin.Context, user model.User, rawScope string, rawProjectIDs []string, _ string, _ []string, globalError string) (string, string, []string, bool) {
	return h.NormalizeScopedOwnerWithProjects(ctx, user, rawScope, user.ID, rawProjectIDs, globalError)
}

func (h *TestHost) CanManageScopedResourceByID(ctx *gin.Context, user model.User, scope, ownerRef, _, _, errMsg string) bool {
	if authz.IsPlatformAdmin(user.Role) || (scope == "user" && ownerRef == user.ID) || scope == "project" {
		return true
	}
	if ctx != nil {
		transportapi.WriteError(ctx, http.StatusForbidden, errMsg)
	}
	return false
}

func (h *TestHost) CanInspectScopedResourceConfigByID(_ model.User, _, _, _, _ string, _ context.Context) (bool, error) {
	return h.CanInspect, nil
}

func (h *TestHost) CanUseScopedResourceByID(user model.User, scope, ownerRef, resourceType, resourceID string, _ context.Context) bool {
	if scope == "global" || (scope == "user" && ownerRef == user.ID) {
		return true
	}
	if scope == "project" {
		var cnt int64
		_ = h.DB.Model(&model.ScopedResourceProjectBinding{}).Where("resource_type = ? AND resource_id = ?", resourceType, resourceID).Count(&cnt).Error
		return cnt > 0
	}
	return false
}

func (h *TestHost) ReplaceScopedResourceProjectBindings(tx *gorm.DB, resourceType, resourceID string, projectIDs, defaultProjectIDs []string) error {
	if err := tx.Where("resource_type = ? AND resource_id = ?", resourceType, resourceID).Delete(&model.ScopedResourceProjectBinding{}).Error; err != nil {
		return err
	}
	defSet := make(map[string]bool, len(defaultProjectIDs))
	for _, d := range defaultProjectIDs {
		defSet[d] = true
	}
	for _, pid := range sortedUniqueStrings(projectIDs) {
		row := model.ScopedResourceProjectBinding{
			ID:           resourceType + ":" + resourceID + ":" + pid,
			ResourceType: resourceType,
			ResourceID:   resourceID,
			ProjectID:    pid,
			IsDefault:    defSet[pid],
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (h *TestHost) ScopedResourceProjectIDs(resourceType, resourceID string, _ context.Context) []string {
	var rows []model.ScopedResourceProjectBinding
	_ = h.DB.Where("resource_type = ? AND resource_id = ?", resourceType, resourceID).Order("project_id ASC").Find(&rows).Error
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ProjectID)
	}
	return out
}

func (h *TestHost) ScopedResourceProjectIDMap(resourceType string, resourceIDs []string, _ context.Context) map[string][]string {
	out := map[string][]string{}
	if len(resourceIDs) == 0 {
		return out
	}
	var rows []model.ScopedResourceProjectBinding
	_ = h.DB.Where("resource_type = ? AND resource_id IN ?", resourceType, resourceIDs).Order("project_id ASC").Find(&rows).Error
	for _, r := range rows {
		out[r.ResourceID] = append(out[r.ResourceID], r.ProjectID)
	}
	return out
}

func (h *TestHost) ScopedResourceDefaultProjectIDMap(resourceType string, resourceIDs []string, _ context.Context) map[string][]string {
	out := map[string][]string{}
	if len(resourceIDs) == 0 {
		return out
	}
	var rows []model.ScopedResourceProjectBinding
	_ = h.DB.Where("resource_type = ? AND resource_id IN ? AND is_default = ?", resourceType, resourceIDs, true).Find(&rows).Error
	for _, r := range rows {
		out[r.ResourceID] = append(out[r.ResourceID], r.ProjectID)
	}
	return out
}

func (h *TestHost) ProjectRoleActionAllowed(_ context.Context, user model.User, _ string, _ authz.Action) (bool, error) {
	return authz.IsPlatformAdmin(user.Role) || h.CanInspect, nil
}

func (h *TestHost) ProjectMemberActionAllowed(_ *gin.Context, _, _ string, _ authz.Action) (bool, bool) {
	return true, true
}

func (h *TestHost) WriteProjectAuthorizationError(ctx *gin.Context, err error) {
	if ctx != nil {
		transportapi.WriteError(ctx, http.StatusForbidden, err.Error())
	}
}

func (h *TestHost) SecretStore() secret.Store {
	if h == nil {
		return secret.Store{}
	}
	return h.Store
}

func (h *TestHost) SecretAvailable() bool { return h != nil && h.Store.Available() }

func (h *TestHost) StoreSecret(ctx context.Context, value, userID, resource string) string {
	return h.Store.StoreContext(ctx, value, userID, resource)
}

func (h *TestHost) StoreSecretWithDB(ctx context.Context, db *gorm.DB, value, userID, resource string) (string, error) {
	return h.Store.StoreContextWithDB(ctx, db, value, userID, resource)
}

func (h *TestHost) DeleteSecretRefWithDB(ctx context.Context, db *gorm.DB, ref, resource string) error {
	return h.Store.DeleteRefContextWithDB(ctx, db, ref, resource)
}

func (h *TestHost) ResolveSecret(ctx context.Context, ref string) string {
	if h == nil || !h.Store.Available() {
		return ""
	}
	return h.Store.ResolveContext(ctx, ref)
}

func (h *TestHost) EgressPolicyForUser(model.User, context.Context) security.EgressPolicy {
	return security.AdminEgressPolicy()
}

func (h *TestHost) ResourceCanMutateDuringDelete(status string) bool {
	return status == "" || status == "active" || status == "delete_failed"
}

func (h *TestHost) DeleteStatusCanStart(status string) bool {
	return status == "" || status == "active" || status == "delete_failed"
}

func (h *TestHost) ResourceDeleteAlreadyStarted(error) bool { return false }

func (h *TestHost) MarkResourceDeleting(tx *gorm.DB, resource any, resourceID string) error {
	return tx.Model(resource).Where("id = ?", resourceID).Update("delete_status", "deleting").Error
}

func (h *TestHost) MarkResourceDeleteFailed(db *gorm.DB, resource any, resourceID, message string) error {
	return db.Model(resource).Where("id = ?", resourceID).Updates(map[string]any{"delete_status": "delete_failed", "delete_message": message}).Error
}

// NewToolContext constructs a gin-backed aitool.ToolContext for unit tests.
func NewToolContext(t *testing.T, db *gorm.DB, user model.User, convProjectID string, locked any) *aitool.ToolContext {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/internal/v1/ai/tools/execute", nil)
	var lockedRaw json.RawMessage
	if locked != nil {
		b, err := json.Marshal(locked)
		if err != nil {
			t.Fatalf("marshal locked payload: %v", err)
		}
		lockedRaw = b
	}
	return aitool.NewToolContext(c, db, user, "sess_test", "conv_test", convProjectID, "run_test", "call_test", "aiidem_test", "model", lockedRaw)
}

func sortedUniqueStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}
