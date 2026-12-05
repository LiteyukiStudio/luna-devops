package billingapi

import (
	"net/http"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/billing"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func (h *Handler) ListBillingLedgerEntries(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	scope, ok := h.billingScopeForUser(ctx, user)
	if !ok {
		return
	}
	pagination := paginationFromQuery(ctx)
	period, ok := billingPeriodFromQuery(ctx)
	if !ok {
		return
	}
	entryType := strings.TrimSpace(ctx.Query("type"))
	category := strings.TrimSpace(ctx.Query("category"))
	if scope.ProjectScoped {
		if entryType != "" && entryType != "debit" {
			writeErrorCode(ctx, http.StatusBadRequest, "billing.argument_invalid", "scopeMode=project only supports debit ledger entries")
			return
		}
		if category == "ai" || category == "adjustment" {
			writeErrorCode(ctx, http.StatusBadRequest, "billing.argument_invalid", "ai and adjustment categories do not belong to project billing")
			return
		}
	}
	if (scope.ProjectScoped && len(scope.ProjectIDs) == 0) || (!scope.ProjectScoped && len(scope.UserIDs) == 0) {
		ctx.JSON(http.StatusOK, paginatedResponse([]billingLedgerEntryItem{}, 0, pagination))
		return
	}
	query := h.host.DBFor(ctx).Table("billing_ledger_entries as ledger").
		Joins("LEFT JOIN billing_usage_records AS usage ON usage.id = ledger.usage_record_id")
	if scope.ProjectScoped {
		query = query.Where("ledger.project_id in ? AND ledger.type = ?", scope.ProjectIDs, "debit")
	} else {
		query = query.Where("ledger.user_id in ?", scope.UserIDs)
		if scope.FilterProjectIDs {
			query = query.Where("ledger.project_id in ?", scope.ProjectIDs)
		}
		if entryType != "" {
			query = query.Where("ledger.type = ?", entryType)
		}
	}
	if applicationID := strings.TrimSpace(ctx.Query("applicationId")); applicationID != "" {
		query = query.Where("usage.application_id = ?", applicationID)
	}
	if category != "" {
		categorySQL, categoryArgs, valid := billing.LedgerCategoryWhereSQL(category)
		if !valid {
			writeErrorCode(ctx, http.StatusBadRequest, "billing.category_invalid", "invalid billing category")
			return
		}
		query = query.Where(categorySQL, categoryArgs...)
	}
	query = applyBillingOccurredPeriod(query, billing.OccurredAtSQL, period)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var entries []billingLedgerEntryItem
	orderBy := orderByClause(pagination, map[string]string{
		"createdAt":     "ledger.created_at",
		"occurredAt":    billing.OccurredAtSQL,
		"amountCredits": "ledger.amount_credits",
		"reason":        "ledger.reason",
	}, "ledger.created_at")
	if err := query.Select(`
			ledger.id,
			ledger.user_id,
			ledger.project_id,
			ledger.type,
			ledger.amount_credits,
			ledger.balance_after_credits,
			ledger.reason,
			ledger.meter,
			ledger.usage_record_id,
			usage.quantity AS usage_quantity,
			COALESCE(usage.unit, '') AS usage_unit,
			ledger.resource_type,
			ledger.resource_id,
			ledger.description,
			ledger.created_by,
			ledger.created_at,
			` + billing.OccurredAtSQL + ` AS occurred_at,
			COALESCE(usage.application_id, '') AS application_id,
			COALESCE(applications.name, '') AS application_name,
			COALESCE(applications.identifier, '') AS application_identifier
		`).
		Joins("LEFT JOIN applications ON applications.id = usage.application_id").
		Order(orderBy).
		Limit(pagination.PageSize).
		Offset(pagination.Offset()).
		Find(&entries).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if scope.ProjectScoped {
		for index := range entries {
			entries[index].UserID = ""
			entries[index].BalanceAfterCredits = decimal.Zero
		}
	}
	ctx.JSON(http.StatusOK, paginatedResponse(entries, total, pagination))
}

func (h *Handler) ListBillingUsageRecords(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	scope, ok := h.billingScopeForUser(ctx, user)
	if !ok {
		return
	}
	pagination := paginationFromQuery(ctx)
	period, ok := billingPeriodFromQuery(ctx)
	if !ok {
		return
	}
	meter := strings.TrimSpace(ctx.Query("meter"))
	if scope.ProjectScoped && strings.HasPrefix(strings.ToLower(meter), "ai.") {
		writeErrorCode(ctx, http.StatusBadRequest, "billing.ai_meter_not_project_scoped", "ai usage meters are billed to personal wallets and cannot be queried in project scope")
		return
	}
	if (scope.ProjectScoped && len(scope.ProjectIDs) == 0) || (!scope.ProjectScoped && len(scope.UserIDs) == 0) {
		ctx.JSON(http.StatusOK, paginatedResponse([]billingUsageRecordItem{}, 0, pagination))
		return
	}
	query := h.host.DBFor(ctx).Table("billing_usage_records as usage")
	if scope.ProjectScoped {
		query = query.Where("usage.project_id in ?", scope.ProjectIDs)
	} else {
		query = query.Where("usage.billed_user_id in ?", scope.UserIDs)
		if scope.FilterProjectIDs {
			query = query.Where("usage.project_id in ?", scope.ProjectIDs)
		}
	}
	if meter != "" {
		query = query.Where("usage.meter = ?", meter)
	}
	query = applyBillingOccurredPeriod(query, "usage.period_start", period)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	var records []billingUsageRecordItem
	orderBy := orderByClause(pagination, map[string]string{
		"createdAt":     "usage.created_at",
		"periodStart":   "usage.period_start",
		"amountCredits": "usage.amount_credits",
		"meter":         "usage.meter",
	}, "usage.created_at")
	if err := query.Select(`
			usage.id,
			usage.project_id,
			usage.billed_user_id,
			usage.application_id,
			COALESCE(applications.name, '') AS application_name,
			COALESCE(applications.identifier, '') AS application_identifier,
			usage.meter,
			usage.quantity,
			usage.unit,
			usage.amount_credits,
			usage.resource_type,
			usage.resource_id,
			usage.period_start,
			usage.period_end,
			usage.status,
			usage.metadata,
			usage.settled_at,
			usage.created_at,
			usage.updated_at
		`).
		Joins("LEFT JOIN applications ON applications.id = usage.application_id").
		Order(orderBy).
		Limit(pagination.PageSize).
		Offset(pagination.Offset()).
		Find(&records).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	if scope.ProjectScoped {
		for index := range records {
			records[index].BilledUserID = ""
		}
	}
	ctx.JSON(http.StatusOK, paginatedResponse(records, total, pagination))
}

func (h *Handler) ListBillingDeploymentSpend(ctx *gin.Context) {
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	scope, ok := h.billingScopeForUser(ctx, user)
	if !ok {
		return
	}
	pagination := paginationFromQuery(ctx)
	period, ok := billingPeriodFromQuery(ctx)
	if !ok {
		return
	}
	if (scope.ProjectScoped && len(scope.ProjectIDs) == 0) || (!scope.ProjectScoped && len(scope.UserIDs) == 0) {
		ctx.JSON(http.StatusOK, paginatedResponse([]billingDeploymentSpendItem{}, 0, pagination))
		return
	}

	applicationID := strings.TrimSpace(ctx.Query("applicationId"))
	stage := strings.TrimSpace(ctx.Query("stage"))

	deploymentTargetIDSQL := billingDeploymentTargetIDSQL()
	spendGroupSQL := billingSpendGroupSQL()
	grouped := h.host.DBFor(ctx).Table("billing_usage_records as usage").
		Select("usage.project_id, usage.application_id, "+deploymentTargetIDSQL+" AS deployment_target_id, "+spendGroupSQL+" AS spend_group").
		Joins("JOIN projects ON projects.id = usage.project_id").
		Joins("LEFT JOIN build_runs ON build_runs.id = usage.resource_id AND usage.resource_type = ?", billing.ResourceTypeBuildRun).
		Joins("LEFT JOIN gateway_routes ON gateway_routes.id = split_part(usage.resource_id, ':', 1) AND usage.resource_type = ?", billing.ResourceTypeGateway).
		Joins("LEFT JOIN scheduled_job_runs ON scheduled_job_runs.id = usage.resource_id AND usage.resource_type = ?", billing.ResourceTypeScheduledJobRun).
		Where("usage.status = ?", "settled")
	if scope.ProjectScoped {
		grouped = grouped.Where("usage.project_id in ?", scope.ProjectIDs)
	} else {
		grouped = grouped.Where("usage.billed_user_id in ?", scope.UserIDs)
		if scope.FilterProjectIDs {
			grouped = grouped.Where("usage.project_id in ?", scope.ProjectIDs)
		}
	}
	if applicationID != "" {
		grouped = grouped.Where("usage.application_id = ?", applicationID)
	}
	if stage != "" {
		grouped = grouped.Joins("LEFT JOIN deployment_targets ON deployment_targets.id = "+deploymentTargetIDSQL).
			Where("COALESCE(deployment_targets.stage, '') = ?", stage)
	}
	grouped = applyBillingOccurredPeriod(grouped, "usage.period_start", period).
		Group("usage.project_id, usage.application_id, " + deploymentTargetIDSQL + ", " + spendGroupSQL)
	var total int64
	if err := h.host.DBFor(ctx).Table("(?) as grouped", grouped).Count(&total).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}

	var items []billingDeploymentSpendItem
	query := h.host.DBFor(ctx).Table("billing_usage_records as usage").
		Select(`
			usage.project_id,
			projects.name AS project_name,
			projects.identifier AS project_identifier,
			usage.application_id,
			COALESCE(applications.name, '') AS application_name,
			COALESCE(applications.identifier, '') AS application_identifier,
			`+deploymentTargetIDSQL+` AS deployment_target_id,
			`+spendGroupSQL+` AS spend_group,
			COALESCE(deployment_targets.name, '') AS deployment_target_name,
			COALESCE(deployment_targets.stage, '') AS deployment_target_stage,
			COALESCE(SUM(usage.amount_credits), 0) AS amount_credits,
			COALESCE(SUM(CASE WHEN usage.meter LIKE 'build.%' THEN usage.amount_credits ELSE 0 END), 0) AS build_credits,
			COALESCE(SUM(CASE WHEN usage.meter LIKE 'runtime.%' THEN usage.amount_credits ELSE 0 END), 0) AS runtime_credits,
			COALESCE(SUM(CASE WHEN usage.meter LIKE 'storage.%' THEN usage.amount_credits ELSE 0 END), 0) AS storage_credits,
			COALESCE(SUM(CASE WHEN usage.meter LIKE 'gateway.%' THEN usage.amount_credits ELSE 0 END), 0) AS gateway_credits,
			COALESCE(SUM(CASE WHEN usage.meter NOT LIKE 'build.%' AND usage.meter NOT LIKE 'runtime.%' AND usage.meter NOT LIKE 'storage.%' AND usage.meter NOT LIKE 'gateway.%' THEN usage.amount_credits ELSE 0 END), 0) AS other_credits
		`).
		Joins("JOIN projects ON projects.id = usage.project_id").
		Joins("LEFT JOIN applications ON applications.id = usage.application_id").
		Joins("LEFT JOIN build_runs ON build_runs.id = usage.resource_id AND usage.resource_type = ?", billing.ResourceTypeBuildRun).
		Joins("LEFT JOIN gateway_routes ON gateway_routes.id = split_part(usage.resource_id, ':', 1) AND usage.resource_type = ?", billing.ResourceTypeGateway).
		Joins("LEFT JOIN scheduled_job_runs ON scheduled_job_runs.id = usage.resource_id AND usage.resource_type = ?", billing.ResourceTypeScheduledJobRun).
		Joins("LEFT JOIN deployment_targets ON deployment_targets.id = "+deploymentTargetIDSQL).
		Where("usage.status = ?", "settled")
	if scope.ProjectScoped {
		query = query.Where("usage.project_id in ?", scope.ProjectIDs)
	} else {
		query = query.Where("usage.billed_user_id in ?", scope.UserIDs)
		if scope.FilterProjectIDs {
			query = query.Where("usage.project_id in ?", scope.ProjectIDs)
		}
	}
	if applicationID != "" {
		query = query.Where("usage.application_id = ?", applicationID)
	}
	if stage != "" {
		query = query.Where("COALESCE(deployment_targets.stage, '') = ?", stage)
	}
	query = query.Group("usage.project_id, projects.name, projects.identifier, usage.application_id, applications.name, applications.identifier, " + deploymentTargetIDSQL + ", " + spendGroupSQL + ", deployment_targets.name, deployment_targets.stage")
	query = applyBillingOccurredPeriod(query, "usage.period_start", period)
	orderBy := orderByClause(pagination, map[string]string{
		"amountCredits":        "amount_credits",
		"projectName":          "project_name",
		"applicationName":      "application_name",
		"deploymentTargetName": "deployment_target_name",
	}, "amount_credits")
	if err := query.Order(orderBy).Limit(pagination.PageSize).Offset(pagination.Offset()).Find(&items).Error; err != nil {
		writeError(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	ctx.JSON(http.StatusOK, paginatedResponse(items, total, pagination))
}
