package identityapi

import (
	"net/http"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/credential"
	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/gin-gonic/gin"
)

func (h *Handlers) ListAccessTokens(ctx *gin.Context) {
	user, ok := h.currentUser(ctx)
	if !ok {
		return
	}
	if !rejectOAuthTokenManagement(ctx) {
		return
	}

	pagination := paginationFromQuery(ctx)
	var tokens []model.AccessToken
	query := h.host.DBFor(ctx).Model(&model.AccessToken{}).Where("user_id = ? and source = ? and revoked_at is null", user.ID, model.AccessTokenSourcePersonal)
	query = applySearch(ctx, query, "name", "scope")
	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if err := query.Order(orderByClause(pagination, map[string]string{
		"createdAt": "created_at",
		"expiresAt": "expires_at",
		"name":      "name",
		"scope":     "scope",
		"status":    "revoked_at",
	}, "created_at")).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&tokens).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, paginatedResponse(tokens, total, pagination))
}

func (h *Handlers) ListAccessTokenScopes(ctx *gin.Context) {
	user, ok := h.currentUser(ctx)
	if !ok {
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"items": authz.AccessTokenScopeCatalog(user.Role),
	})
}

func (h *Handlers) CreateAccessToken(ctx *gin.Context) {
	user, ok := h.currentUser(ctx)
	if !ok {
		return
	}
	if !rejectOAuthTokenManagement(ctx) {
		return
	}

	var input accessTokenInput
	if !bindJSON(ctx, &input) {
		return
	}

	scope := authz.NormalizeAccessTokenScope(input.Scope)
	if scope == "" {
		writeError(ctx, http.StatusBadRequest, "Access Token scope 不受支持")
		return
	}
	if !authz.UserCanCreateAccessTokenScope(user.Role, scope) {
		writeError(ctx, http.StatusForbidden, "无权创建该 Access Token scope")
		return
	}
	if !validAccessTokenLifetimeDays(input.ExpiresInDays) {
		writeErrorCode(ctx, http.StatusBadRequest, "access_token.expires_in_days_invalid", "Access Token 有效期不受支持")
		return
	}

	plainToken, tokenHash := credential.Generate("lyd_", 24)
	token := model.AccessToken{
		ID:        id.New("tok"),
		UserID:    user.ID,
		Name:      input.Name,
		Scope:     scope,
		TokenHash: tokenHash,
		Source:    model.AccessTokenSourcePersonal,
	}

	if input.ExpiresInDays > 0 {
		expiresAt := time.Now().Add(time.Duration(input.ExpiresInDays) * 24 * time.Hour)
		token.ExpiresAt = &expiresAt
	}

	if err := h.host.DBFor(ctx).Create(&token).Error; err != nil {
		writeError(ctx, http.StatusBadRequest, err.Error())
		return
	}
	h.auditWithContext(user.ID, "access_token.create", token.ID, true, scope, ctx.Request.Context())

	ctx.JSON(http.StatusCreated, gin.H{
		"token":       token,
		"accessToken": plainToken,
	})
}

func (h *Handlers) RevokeAccessToken(ctx *gin.Context) {
	user, ok := h.currentUser(ctx)
	if !ok {
		return
	}
	if !rejectOAuthTokenManagement(ctx) {
		return
	}

	var token model.AccessToken
	if err := h.host.DBFor(ctx).First(&token, "id = ? and user_id = ? and source = ?", ctx.Param("tokenId"), user.ID, model.AccessTokenSourcePersonal).Error; err != nil {
		writeError(ctx, http.StatusNotFound, "token not found")
		return
	}
	now := time.Now()
	token.RevokedAt = &now
	if err := h.host.DBFor(ctx).Save(&token).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	h.auditWithContext(user.ID, "access_token.revoke", token.ID, true, "", ctx.Request.Context())
	ctx.JSON(http.StatusOK, token)
}

type accessTokenInput struct {
	Name          string `json:"name" binding:"required"`
	Scope         string `json:"scope"`
	ExpiresInDays int    `json:"expiresInDays"`
}

func rejectOAuthTokenManagement(ctx *gin.Context) bool {
	if token, ok := currentAccessTokenFromContext(ctx); ok && token.Source == model.AccessTokenSourceOAuth {
		writeErrorCode(ctx, http.StatusForbidden, "auth.token.oauth_forbidden", "Personal access tokens cannot be managed using an OAuth token")
		return false
	}
	return true
}

func validAccessTokenLifetimeDays(days int) bool {
	switch days {
	case 0, 7, 15, 30, 90:
		return true
	default:
		return false
	}
}
