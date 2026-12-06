package gatewayapi

import (
	"context"
	"errors"
	"github.com/LiteyukiStudio/devops/internal/runtimecluster"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (h *Handlers) ListGatewayRoutes(ctx *gin.Context) {
	markLiveObservationResponse(ctx)
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayRead); !ok {
		return
	}
	query := h.host.DBFor(ctx).Model(&model.GatewayRoute{}).Where("project_id = ?", ctx.Param("projectId"))
	if applicationID := strings.TrimSpace(ctx.Query("applicationId")); applicationID != "" {
		query = query.Where("application_id = ?", applicationID)
	}
	query = applySearch(ctx, query, "host", "path")
	var routes []model.GatewayRoute
	pagination := paginationFromQueryWithSort(ctx, map[string]string{"host": "host", "enabled": "enabled", "createdAt": "created_at"}, "createdAt")
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := query.Order(orderByClause(pagination, map[string]string{
		"host":      "host",
		"enabled":   "enabled",
		"createdAt": "created_at",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&routes).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	routes = h.observeGatewayRoutes(ctx.Request.Context(), routes)
	h.populateGatewayRouteAuthCounts(ctx.Request.Context(), routes)
	ctx.JSON(http.StatusOK, paginatedResponse(h.gatewayRoutesWithAccessURL(routes, ctx.Request.Context()), total, pagination))
}

func (h *Handlers) GetGatewayRoute(ctx *gin.Context) {
	if _, _, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayRead); !ok {
		return
	}
	route, ok := h.findGatewayRoute(ctx)
	if !ok {
		return
	}
	markLiveObservationResponse(ctx)
	routes := h.observeGatewayRoutes(ctx.Request.Context(), []model.GatewayRoute{route})
	if len(routes) == 1 {
		route = routes[0]
	}
	counted := []model.GatewayRoute{route}
	h.populateGatewayRouteAuthCounts(ctx.Request.Context(), counted)
	route = counted[0]
	route, err := h.gatewayRouteWithAccessURL(route, ctx.Request.Context())
	if err != nil {
		h.writeGatewayRuntimeClusterError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, route)
}

func (h *Handlers) CreateGatewayRoute(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayManage)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	var input gatewayRouteInput
	if !bindJSON(ctx, &input) {
		return
	}
	route, ok := h.gatewayRouteFromInput(ctx, project, user, user.ID, input, nil)
	if !ok {
		return
	}
	route.ID = id.New("gwr")
	if !h.ensureGatewayRouteBackendAvailable(ctx, route) {
		return
	}
	var err error
	route, err = h.gatewayRouteWithAccessURL(route, ctx.Request.Context())
	if err != nil {
		h.writeGatewayRuntimeClusterError(ctx, err)
		return
	}
	if err := persistGatewayRouteForTarget(h.host.DBFor(ctx), func(tx *gorm.DB) error {
		if err := h.syncExternalOIDCSecretTx(ctx.Request.Context(), tx, &route, false, user.ID); err != nil {
			return err
		}
		return tx.Create(&route).Error
	}, route.DeploymentTargetID); err != nil {
		if errors.Is(err, errGatewayRouteTargetInternal) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.target_internal", "the deployment target is internal and cannot have gateway routes")
			return
		}
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if !h.enqueueGatewayApply(ctx.Request.Context(), route, user.ID) {
		writeError(ctx, http.StatusServiceUnavailable, "网关任务投递失败，请稍后重试")
		return
	}
	// 持有出站例外的项目空间对外开放入口时可能成为内网跳板，审计中标出例外数量。
	h.host.AuditWithContext(user.ID, "gateway_route.create", route.ID, true, runtimecluster.EgressExceptionAuditMarker(h.host.DBFor(ctx), project.ID), ctx.Request.Context())
	h.notifyExternalCertRouteSaved(ctx.Request.Context(), route, nil, user.Email)
	route.Status = "progressing"
	route.ObservationCode = "gateway_route.apply_queued"
	ctx.JSON(http.StatusCreated, route)
}

func (h *Handlers) UpdateGatewayRoute(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayManage)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	route, ok := h.findGatewayRoute(ctx)
	if !ok {
		return
	}
	if !h.host.EnsureGatewayRouteCanMutate(ctx, route) {
		return
	}
	var input gatewayRouteInput
	if !bindJSON(ctx, &input) {
		return
	}
	if strings.TrimSpace(input.AuthMode) == "" {
		input.AuthMode = route.AuthMode
	}
	if input.AuthConfig == nil && strings.EqualFold(strings.TrimSpace(input.AuthMode), strings.TrimSpace(route.AuthMode)) {
		existingCfg := model.DecodeGatewayRouteAuthConfig(route.AuthConfigJSON)
		input.AuthConfig = &existingCfg
	}
	next, ok := h.gatewayRouteFromInput(ctx, project, user, route.CreatedBy, input, &route)
	if !ok {
		return
	}
	if !h.ensureGatewayRouteBackendAvailable(ctx, next) {
		return
	}
	var err error
	next, err = h.gatewayRouteWithAccessURL(next, ctx.Request.Context())
	if err != nil {
		h.writeGatewayRuntimeClusterError(ctx, err)
		return
	}
	previousRoute := route
	route.ApplicationID = next.ApplicationID
	route.DeploymentTargetID = next.DeploymentTargetID
	route.Host = next.Host
	route.DomainSuffix = next.DomainSuffix
	route.Path = next.Path
	route.ServicePort = next.ServicePort
	route.TLSMode = next.TLSMode
	route.AuthMode = next.AuthMode
	route.AuthConfigJSON = next.AuthConfigJSON
	route.AuthConfig = next.AuthConfig
	route.CNAMEName = next.CNAMEName
	route.CNAMETarget = next.CNAMETarget
	route.Enabled = next.Enabled
	route.IsDefault = next.IsDefault
	route.ParentGatewayName = next.ParentGatewayName
	route.ParentGatewayNamespace = next.ParentGatewayNamespace
	route.SectionName = next.SectionName
	route.PathMatchType = next.PathMatchType
	route.RequestHeaders = next.RequestHeaders
	route.ResponseHeaders = next.ResponseHeaders
	route.URLRewrite = next.URLRewrite
	route.RequestRedirect = next.RequestRedirect
	route.BackendWeight = next.BackendWeight
	route.HostnameAliases = next.HostnameAliases
	route.AccessURL = next.AccessURL
	if err := persistGatewayRouteForTarget(h.host.DBFor(ctx), func(tx *gorm.DB) error {
		if err := h.syncExternalOIDCSecretTx(ctx.Request.Context(), tx, &route, true, user.ID); err != nil {
			return err
		}
		if err := tx.Save(&route).Error; err != nil {
			return err
		}
		if shouldRevokeGatewaySSOSessions(previousRoute, route) {
			if err := revokeGatewayRouteSSOSessionsTx(tx, route.ID, time.Now().UTC()); err != nil {
				return err
			}
		}
		return nil
	}, route.DeploymentTargetID); err != nil {
		if errors.Is(err, errGatewayRouteTargetInternal) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.target_internal", "the deployment target is internal and cannot have gateway routes")
			return
		}
		if errors.Is(err, errExternalOIDCSecretMissing) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.auth_oidc_client_secret_required", "external OIDC clientSecret is required")
			return
		}
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if !h.enqueueGatewayApply(ctx.Request.Context(), route, user.ID) {
		writeError(ctx, http.StatusServiceUnavailable, "网关任务投递失败，请稍后重试")
		return
	}
	h.host.AuditWithContext(user.ID, "gateway_route.update", route.ID, true, runtimecluster.EgressExceptionAuditMarker(h.host.DBFor(ctx), project.ID), ctx.Request.Context())
	h.notifyExternalCertRouteSaved(ctx.Request.Context(), route, &previousRoute, user.Email)
	counted := []model.GatewayRoute{route}
	h.populateGatewayRouteAuthCounts(ctx.Request.Context(), counted)
	route = counted[0]
	route.Status = "progressing"
	route.ObservationCode = "gateway_route.apply_queued"
	ctx.JSON(http.StatusOK, route)
}

func (h *Handlers) DeleteGatewayRoute(ctx *gin.Context) {
	user, project, ok := h.host.AuthorizeProject(ctx, authz.ActionGatewayDelete)
	if !ok {
		return
	}
	if !h.host.EnsureProjectCanMutate(ctx, project) {
		return
	}
	route, ok := h.findGatewayRoute(ctx)
	if !ok {
		return
	}
	if !h.host.DeleteStatusCanStart(route.DeleteStatus) {
		writeError(ctx, http.StatusConflict, "访问入口正在删除中，请等待资源清理完成")
		return
	}
	if err := h.host.MarkResourceDeleting(h.host.DBFor(ctx), &model.GatewayRoute{}, route.ID); err != nil {
		if h.host.ResourceDeleteAlreadyStarted(err) {
			writeErrorCode(ctx, http.StatusConflict, "gateway_route.delete_in_progress", "访问入口正在删除中，请等待资源清理完成")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if !h.host.EnqueueResourceCleanup(ctx.Request.Context(), "gateway_route", route.ID, route.ProjectID, user.ID) {
		_ = h.host.MarkResourceDeleteFailed(h.host.DBFor(ctx), &model.GatewayRoute{}, route.ID, "资源清理任务投递失败，请稍后重试")
		h.host.AuditWithContext(user.ID, "gateway.delete", route.ID, false, "cleanup_enqueue_failed", ctx.Request.Context())
		writeError(ctx, http.StatusServiceUnavailable, "资源清理任务投递失败，请稍后重试")
		return
	}
	h.host.AuditWithContext(user.ID, "gateway.delete", route.ID, true, "cleanup_queued", ctx.Request.Context())
	h.notifyExternalCertRouteDeleted(ctx.Request.Context(), route, user.Email)
	ctx.Status(http.StatusNoContent)
}

func (h *Handlers) findGatewayRoute(ctx *gin.Context) (model.GatewayRoute, bool) {
	var route model.GatewayRoute
	if err := h.host.DBFor(ctx).First(&route, "id = ? and project_id = ?", ctx.Param("routeId"), ctx.Param("projectId")).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "gateway route not found")
		return route, false
	}
	return route, true
}

func (h *Handlers) enqueueGatewayApply(ctx context.Context, route model.GatewayRoute, actorID string) bool {
	return h.host.EnqueueGatewayApply(ctx, route, strings.TrimSpace(actorID))
}

var errGatewayRouteTargetInternal = errors.New("gateway route target is internal")

// persistGatewayRouteForTarget 在部署配置行锁内复核“内部服务”后写入访问入口，
// 与部署配置开启内部服务时的复核串行化，避免并发产生带访问入口的内部服务。
func persistGatewayRouteForTarget(db *gorm.DB, write func(tx *gorm.DB) error, targetID string) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var target model.DeploymentTarget
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "internal_only").First(&target, "id = ?", targetID).Error; err != nil {
			return err
		}
		if target.InternalOnly {
			return errGatewayRouteTargetInternal
		}
		return write(tx)
	})
}
