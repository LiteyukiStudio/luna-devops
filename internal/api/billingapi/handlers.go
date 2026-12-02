package billingapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/billing"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func (h *Handler) GetBillingSummary(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	scope, ok := h.billingScopeForUser(ctx, user)
	if !ok {
		return
	}
	platformTotal := !scope.ProjectScoped && user.Role == authz.PlatformRoleAdmin && scope.SelectedUserID == ""
	if !scope.ProjectScoped && strings.TrimSpace(ctx.Query("accountScope")) == "current" {
		platformTotal = false
		accountUserID := user.ID
		if user.Role == authz.PlatformRoleAdmin && scope.SelectedUserID != "" {
			accountUserID = scope.SelectedUserID
		}
		scope.UserIDs = []string{accountUserID}
		scope.ProjectIDs = nil
		scope.FilterProjectIDs = false
	}
	lowBalanceLimit := decimal.RequireFromString("100")
	if configuredLimit, err := decimal.NewFromString(strings.TrimSpace(h.host.ConfigValues([]string{"billing.lowBalanceThresholdCredits"})["billing.lowBalanceThresholdCredits"])); err == nil && !configuredLimit.IsNegative() {
		lowBalanceLimit = configuredLimit
	}
	period, ok := billingPeriodFromQuery(ctx)
	if !ok {
		return
	}
	location, ok := billingTimeZoneFromQuery(ctx)
	if !ok {
		return
	}
	summary, err := (billing.Service{DB: h.host.DBFor(ctx)}).Summary(billing.SummaryInput{
		UserIDs: scope.UserIDs, ProjectIDs: scope.ProjectIDs, Now: time.Now().In(location),
		LowBalanceLimit: lowBalanceLimit, PeriodStart: period.Start, PeriodEnd: period.End,
		PlatformTotal: platformTotal, ProjectScoped: scope.ProjectScoped,
	})
	if err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, summary)
}

func (h *Handler) GetBillingSpendTimeseries(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	scope, ok := h.billingScopeForUser(ctx, user)
	if !ok {
		return
	}
	period, ok := billingPeriodFromQuery(ctx)
	if !ok {
		return
	}
	location, ok := billingTimeZoneFromQuery(ctx)
	if !ok {
		return
	}
	granularity := strings.TrimSpace(ctx.Query("granularity"))
	if granularity == "" {
		granularity = billing.GranularityDay
	}
	if !billing.ValidGranularity(granularity) {
		writeErrorCode(ctx, http.StatusBadRequest, "billing.granularity_invalid", "granularity must be hour, day, or month")
		return
	}
	series, err := (billing.Service{DB: h.host.DBFor(ctx)}).SpendTimeseries(billing.SpendTimeseriesInput{
		UserIDs:       scope.UserIDs,
		ProjectIDs:    scope.ProjectIDs,
		Now:           time.Now().In(location),
		PeriodStart:   period.Start,
		PeriodEnd:     period.End,
		Granularity:   granularity,
		ProjectScoped: scope.ProjectScoped,
	})
	if err != nil {
		if errors.Is(err, billing.ErrPeriodTooWideForGranularity) {
			writeErrorCode(ctx, http.StatusBadRequest, "billing.period_too_wide_for_granularity", "requested period produces too many buckets for the selected granularity")
			return
		}
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, series)
}
