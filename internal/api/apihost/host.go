package apihost

import (
	"context"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Core provides the request-scoped DB, identity, and audit primitives required
// by every domain API handler package.
type Core interface {
	DBFor(ctx *gin.Context) *gorm.DB
	DBWithContext(ctx context.Context) *gorm.DB
	CurrentUser(ctx *gin.Context) (model.User, bool)
	AuditWithContext(userID, action, resource string, success bool, message string, ctx context.Context)
}

// ProjectAuth provides project-scoped RBAC entry points shared across domain APIs.
type ProjectAuth interface {
	AuthorizeProject(ctx *gin.Context, action authz.Action) (model.User, model.Project, bool)
	AuthorizeProjectByID(ctx *gin.Context, projectID string, action authz.Action) (model.User, model.Project, bool)
	AuthorizeProjectRef(ctx *gin.Context, projectRef string, action authz.Action) (model.User, model.Project, bool)
}

// ScopedResources provides global/project/user scoped-resource visibility and binding checks.
type ScopedResources interface {
	ResolveListVisibility(ctx *gin.Context, user model.User) (projectservice.ListVisibility, bool)
	ApplyScopedResourceListVisibility(ctx *gin.Context, query *gorm.DB, resourceType string, user model.User, projectID string, visibility projectservice.ListVisibility) (*gorm.DB, bool)
	NormalizeScopedOwnerWithProjects(ctx *gin.Context, user model.User, scope, ownerRef string, projectIDs []string, globalError string) (string, string, []string, bool)
	CanManageScopedResourceByID(ctx *gin.Context, user model.User, scope, ownerRef, resourceType, resourceID, errorMessage string) bool
	CanInspectScopedResourceConfigByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) (bool, error)
	CanUseScopedResourceByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) bool
	ReplaceScopedResourceProjectBindings(tx *gorm.DB, resourceType, resourceID string, projectIDs, defaultProjectIDs []string) error
	ScopedResourceProjectIDs(resourceType, resourceID string, ctx context.Context) []string
	ScopedResourceProjectIDMap(resourceType string, resourceIDs []string, ctx context.Context) map[string][]string
}

// SecretOps provides write-only secret storage helpers shared by domain handlers.
type SecretOps interface {
	SecretAvailable() bool
	StoreSecret(ctx context.Context, value, userID, resource string) string
	StoreSecretWithDB(ctx context.Context, db *gorm.DB, value, userID, resource string) (string, error)
	DeleteSecretRefWithDB(ctx context.Context, db *gorm.DB, ref, resource string) error
	ResolveSecret(ctx context.Context, ref string) string
}

// ResourceDelete provides asynchronous resource deletion state-machine hooks.
type ResourceDelete interface {
	DeleteStatusCanStart(status string) bool
	MarkResourceDeleting(tx *gorm.DB, resource any, resourceID string) error
	MarkResourceDeleteFailed(db *gorm.DB, resource any, resourceID, message string) error
	EnqueueResourceCleanup(ctx context.Context, resourceType, resourceID, projectID, actorID string) bool
}
