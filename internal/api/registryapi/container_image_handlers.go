package registryapi

import (
	"net/http"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handler) ListContainerImages(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	visibility, ok := h.host.ResolveListVisibility(ctx, user)
	if !ok {
		return
	}

	pagination := paginationFromQueryWithSort(ctx, map[string]string{
		"createdAt": "created_at", "repository": "repository", "tag": "tag", "sourceType": "source_type",
		"scanStatus": "scan_status", "sourceCommit": "source_commit",
	}, "createdAt")
	query := h.host.DBFor(ctx)
	if projectID := strings.TrimSpace(ctx.Query("projectId")); projectID != "" {
		if _, ok := h.host.FindProjectForCurrentUserByID(ctx, projectID); !ok {
			return
		}
		query = query.Where("project_id = ?", projectID)
	} else if visibility == projectservice.ListVisibilityAll {
		query = query.Where("created_by = ? or project_id <> ''", user.ID)
	} else if projectIDs := h.host.ProjectIDsForUser(ctx.Request.Context(), user.ID); len(projectIDs) > 0 {
		query = query.Where("((project_id = '' and created_by = ?) or project_id in ?)", user.ID, projectIDs)
	} else {
		query = query.Where("project_id = '' and created_by = ?", user.ID)
	}
	query = applySearch(ctx, query, "image_ref", "repository", "tag", "digest", "source_commit", "build_run_id", "source_type", "scan_status")

	var images []model.ContainerImage
	var total int64
	if err := query.Model(&model.ContainerImage{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := containerImagePageQuery(query, pagination).Find(&images).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, paginatedResponse(images, total, pagination))
}

func containerImagePageQuery(query *gorm.DB, pagination paginationParams) *gorm.DB {
	return query.Order(orderByClause(pagination, map[string]string{
		"createdAt":    "created_at",
		"repository":   "repository",
		"tag":          "tag",
		"sourceType":   "source_type",
		"scanStatus":   "scan_status",
		"sourceCommit": "source_commit",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset())
}

func (h *Handler) CreateContainerImage(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}

	var input containerImageInput
	if !bindJSON(ctx, &input) {
		return
	}
	registry, ok := h.findAccessibleRegistry(ctx, user, input.RegistryID)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(input.ProjectID)
	if projectID != "" {
		if _, _, ok := h.host.AuthorizeProjectByID(ctx, projectID, authz.ActionImageWrite); !ok {
			return
		}
		if !h.registryUsableInProject(h.host.DBFor(ctx), user, registry, projectID, ctx.Request.Context()) {
			writeError(ctx, http.StatusForbidden, "无权在当前项目空间使用该镜像站")
			return
		}
	} else if user.Role != authz.PlatformRoleAdmin {
		writeError(ctx, http.StatusForbidden, "只有平台管理员可以创建未归属项目的镜像记录")
		return
	}

	image := model.ContainerImage{
		ID:            id.New("img"),
		ProjectID:     strings.TrimSpace(input.ProjectID),
		ApplicationID: strings.TrimSpace(input.ApplicationID),
		RegistryID:    registry.ID,
		Repository:    strings.Trim(strings.TrimSpace(input.Repository), "/"),
		Tag:           fallback(strings.TrimSpace(input.Tag), "latest"),
		Digest:        strings.TrimSpace(input.Digest),
		SourceCommit:  strings.TrimSpace(input.SourceCommit),
		BuildRunID:    strings.TrimSpace(input.BuildRunID),
		SourceType:    normalizeImageSourceType(input.SourceType),
		ScanStatus:    normalizeScanStatus(input.ScanStatus),
		CreatedBy:     user.ID,
	}
	if image.Repository == "" {
		writeError(ctx, http.StatusBadRequest, "请输入镜像仓库路径")
		return
	}
	image.ImageRef = imageReference(registry, image.Repository, image.Tag, image.Digest)

	if err := h.host.DBFor(ctx).Create(&image).Error; err != nil {
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	ctx.JSON(http.StatusCreated, image)
}
