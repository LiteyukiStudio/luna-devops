package api

import (
	"context"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/runtimeapi"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/tasks"
	"github.com/gin-gonic/gin"
)

type gatewayHost struct {
	domainHost
}

func (host gatewayHost) EnsureGatewayRouteCanMutate(ctx *gin.Context, route model.GatewayRoute) bool {
	return host.handlers.ensureGatewayRouteCanMutate(ctx, route)
}

func (host gatewayHost) EnqueueGatewayApply(ctx context.Context, route model.GatewayRoute, actorID string) bool {
	if host.handlers.taskClient == nil {
		return false
	}
	_, err := host.handlers.taskClient.EnqueueGatewayApply(ctx, tasks.GatewayApplyPayload{
		GatewayRouteID:          route.ID,
		ProjectID:               route.ProjectID,
		ActorID:                 actorID,
		RouteUpdatedAtUnixMicro: route.UpdatedAt.UTC().UnixMicro(),
	})
	return err == nil
}

func (gatewayHost) NormalizeStage(value string) string { return normalizeStage(value) }

func (gatewayHost) NormalizeGatewayPublicScheme(value string) string {
	return runtimeapi.NormalizeGatewayPublicScheme(value)
}

func (gatewayHost) NormalizePort(value, fallbackValue int) int {
	return runtimeapi.NormalizePort(value, fallbackValue)
}

func (host gatewayHost) RuntimeClusterForDeploymentTarget(ctx context.Context, target model.DeploymentTarget) (model.RuntimeCluster, error) {
	return runtimeapi.RuntimeClusterForDeploymentTargetDB(host.handlers.dbWithContext(ctx), target)
}

func (host gatewayHost) CurrentSessionFromCookie(ctx *gin.Context) (model.UserSession, bool) {
	if host.handlers == nil || host.handlers.domains.identity == nil {
		return model.UserSession{}, false
	}
	return host.handlers.domains.identity.CurrentSessionFromCookie(ctx)
}

func (host gatewayHost) AllowGatewayForwardAuthAttempt(ctx *gin.Context, key string, limit int, window time.Duration) (bool, error) {
	if host.handlers == nil {
		return true, nil
	}
	if host.handlers.rateLimiter == nil {
		host.handlers.rateLimiter = newRateLimiter()
	}
	allowed, err := host.handlers.rateLimiter.allow(ctx.Request.Context(), key, limit, window)
	if err != nil && host.handlers.mode == "development" {
		return true, nil
	}
	return allowed, err
}

func (host gatewayHost) PeekGatewayForwardAuthRateLimit(ctx *gin.Context, key string, limit int) (bool, error) {
	if host.handlers == nil {
		return true, nil
	}
	if host.handlers.rateLimiter == nil {
		host.handlers.rateLimiter = newRateLimiter()
	}
	allowed, err := host.handlers.rateLimiter.Peek(ctx.Request.Context(), key, limit)
	if err != nil && host.handlers.mode == "development" {
		return true, nil
	}
	return allowed, err
}
