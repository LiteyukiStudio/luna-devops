package platformapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/notification"
	projectservice "github.com/LiteyukiStudio/devops/internal/project"
	"github.com/gin-gonic/gin"
)

const (
	SearchTypeProject             = "project"
	SearchTypeApplication         = "application"
	SearchTypeDeploymentTarget    = "deployment_target"
	SearchTypeGatewayRoute        = "gateway_route"
	SearchTypeRepositoryBinding   = "repository_binding"
	SearchTypeProjectVolume       = "project_volume"
	SearchTypeRuntimeConfigSet    = "runtime_config_set"
	SearchTypeBuildVariableSet    = "build_variable_set"
	SearchTypeNotificationChannel = "notification_channel"
	SearchTypeRuntimeCluster      = "runtime_cluster"
	SearchTypeArtifactRegistry    = "artifact_registry"
	SearchTypeBuildRun            = "build_run"
	SearchTypeRelease             = "release"
	SearchTypeUser                = "user"

	defaultSearchLimitPerType = 6
	maxSearchLimitPerType     = 20
	maxSearchQueryRunes       = 160
)

var allSearchResourceTypes = []string{
	SearchTypeApplication,
	SearchTypeGatewayRoute,
	SearchTypeDeploymentTarget,
	SearchTypeProject,
	SearchTypeRepositoryBinding,
	SearchTypeProjectVolume,
	SearchTypeRuntimeConfigSet,
	SearchTypeBuildVariableSet,
	SearchTypeNotificationChannel,
	SearchTypeRuntimeCluster,
	SearchTypeArtifactRegistry,
	SearchTypeBuildRun,
	SearchTypeRelease,
	SearchTypeUser,
}

var defaultKeywordSearchTypes = []string{
	SearchTypeApplication,
	SearchTypeGatewayRoute,
	SearchTypeDeploymentTarget,
	SearchTypeProject,
	SearchTypeRepositoryBinding,
	SearchTypeProjectVolume,
	SearchTypeRuntimeConfigSet,
	SearchTypeBuildVariableSet,
	SearchTypeNotificationChannel,
	SearchTypeRuntimeCluster,
	SearchTypeArtifactRegistry,
	SearchTypeUser,
}

var allowedSearchTypeSet = func() map[string]int {
	out := make(map[string]int, len(allSearchResourceTypes))
	for index, itemType := range allSearchResourceTypes {
		out[itemType] = index + 1
	}
	return out
}()

var inlineSearchPrefixTypes = map[string][]string{
	"proj":     {SearchTypeProject},
	"project":  {SearchTypeProject},
	"space":    {SearchTypeProject},
	"app":      {SearchTypeApplication},
	"apps":     {SearchTypeApplication},
	"host":     {SearchTypeGatewayRoute},
	"domain":   {SearchTypeGatewayRoute},
	"route":    {SearchTypeGatewayRoute},
	"gateway":  {SearchTypeGatewayRoute},
	"deploy":   {SearchTypeDeploymentTarget},
	"target":   {SearchTypeDeploymentTarget},
	"pod":      {SearchTypeDeploymentTarget},
	"image":    {SearchTypeDeploymentTarget},
	"repo":     {SearchTypeRepositoryBinding},
	"git":      {SearchTypeRepositoryBinding},
	"vol":      {SearchTypeProjectVolume},
	"volume":   {SearchTypeProjectVolume},
	"pvc":      {SearchTypeProjectVolume},
	"config":   {SearchTypeRuntimeConfigSet, SearchTypeBuildVariableSet},
	"env":      {SearchTypeRuntimeConfigSet, SearchTypeBuildVariableSet},
	"notify":   {SearchTypeNotificationChannel},
	"channel":  {SearchTypeNotificationChannel},
	"cluster":  {SearchTypeRuntimeCluster},
	"k8s":      {SearchTypeRuntimeCluster},
	"registry": {SearchTypeArtifactRegistry},
	"harbor":   {SearchTypeArtifactRegistry},
	"build":    {SearchTypeBuildRun},
	"release":  {SearchTypeRelease},
	"user":     {SearchTypeUser},
	"member":   {SearchTypeUser},
}

var resourceIDPrefixToSearchType = []struct {
	prefix   string
	itemType string
}{
	{prefix: "prj_", itemType: SearchTypeProject},
	{prefix: "app_", itemType: SearchTypeApplication},
	{prefix: "dplt_", itemType: SearchTypeDeploymentTarget},
	{prefix: "gwr_", itemType: SearchTypeGatewayRoute},
	{prefix: "rpb_", itemType: SearchTypeRepositoryBinding},
	{prefix: "rbnd_", itemType: SearchTypeRepositoryBinding},
	{prefix: "pvol_", itemType: SearchTypeProjectVolume},
	{prefix: "prcs_", itemType: SearchTypeRuntimeConfigSet},
	{prefix: "bvs_", itemType: SearchTypeBuildVariableSet},
	{prefix: "nch_", itemType: SearchTypeNotificationChannel},
	{prefix: "clu_", itemType: SearchTypeRuntimeCluster},
	{prefix: "rcl_", itemType: SearchTypeRuntimeCluster},
	{prefix: "reg_", itemType: SearchTypeArtifactRegistry},
	{prefix: "bldr_", itemType: SearchTypeBuildRun},
	{prefix: "bld_", itemType: SearchTypeBuildRun},
	{prefix: "rel_", itemType: SearchTypeRelease},
	{prefix: "usr_", itemType: SearchTypeUser},
}

type SearchResultItem struct {
	UpdatedAt         time.Time `json:"updatedAt"`
	Type              string    `json:"type"`
	ID                string    `json:"id"`
	Title             string    `json:"title"`
	Subtitle          string    `json:"subtitle,omitempty"`
	Identifier        string    `json:"identifier,omitempty"`
	Scope             string    `json:"scope,omitempty"`
	Status            string    `json:"status,omitempty"`
	ProjectID         string    `json:"projectId,omitempty"`
	ProjectName       string    `json:"projectName,omitempty"`
	ProjectIdentifier string    `json:"projectIdentifier,omitempty"`
	ApplicationID     string    `json:"applicationId,omitempty"`
	ApplicationName   string    `json:"applicationName,omitempty"`
	Related           bool      `json:"related"`
}

type SearchResponse struct {
	Query      string             `json:"query"`
	Visibility string             `json:"visibility"`
	Items      []SearchResultItem `json:"items"`
}

type parsedSearchQuery struct {
	raw           string
	term          string
	lowerTerm     string
	escapedLower  string
	urlHostLower  string
	idMatchedType string
	inlineTypes   []string
	commitSHA     bool
	emptyTerm     bool
}

type searchExecutionScope struct {
	conversationProjectID  string
	user                   model.User
	relatedProjectIDs      []string
	notificationProjectIDs []string
	limitPerType           int
	platformAdmin          bool
	allProjects            bool
}

type searchSQLBranch struct {
	sql  string
	args []any
}

type searchSQLRow struct {
	UpdatedAt         time.Time `gorm:"column:updated_at"`
	ItemType          string    `gorm:"column:item_type"`
	ID                string    `gorm:"column:id"`
	Title             string    `gorm:"column:title"`
	Subtitle          string    `gorm:"column:subtitle"`
	Identifier        string    `gorm:"column:identifier"`
	Scope             string    `gorm:"column:scope"`
	Status            string    `gorm:"column:status"`
	ProjectID         string    `gorm:"column:project_id"`
	ProjectName       string    `gorm:"column:project_name"`
	ProjectIdentifier string    `gorm:"column:project_identifier"`
	ApplicationID     string    `gorm:"column:application_id"`
	ApplicationName   string    `gorm:"column:application_name"`
	MatchRank         int       `gorm:"column:match_rank"`
	KindOrder         int       `gorm:"column:kind_order"`
	IsRelated         bool      `gorm:"column:is_related"`
}

func (h *Handlers) SearchGlobal(ctx *gin.Context) {
	transportapi.MarkLiveObservationResponse(ctx)
	user, ok := h.host.CurrentUser(ctx)
	if !ok {
		return
	}
	visibility, ok := h.host.ResolveListVisibility(ctx, user)
	if !ok {
		return
	}

	rawQuery := strings.TrimSpace(ctx.Query("q"))
	if rawQuery == "" {
		writeErrorCode(ctx, http.StatusBadRequest, "search.query_required", "q is required")
		return
	}
	if utf8.RuneCountInString(rawQuery) > maxSearchQueryRunes {
		writeErrorCode(ctx, http.StatusBadRequest, "search.query_too_long", "q must be at most 160 characters")
		return
	}

	explicitTypes, ok := parseRequestedSearchTypes(ctx)
	if !ok {
		return
	}
	limitPerType, ok := parseSearchLimitPerType(ctx)
	if !ok {
		return
	}

	parsed := parseSearchQuery(rawQuery)
	effectiveVisibility := visibility
	conversationProjectID := strings.TrimSpace(h.host.AIConversationProjectID(ctx))
	if conversationProjectID != "" {
		effectiveVisibility = projectservice.ListVisibilityRelated
	}

	if parsed.emptyTerm {
		ctx.JSON(http.StatusOK, SearchResponse{
			Query:      rawQuery,
			Visibility: string(effectiveVisibility),
			Items:      []SearchResultItem{},
		})
		return
	}

	execScope, err := h.resolveSearchExecutionScope(ctx, user, effectiveVisibility, conversationProjectID, limitPerType)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "search.load_failed", err.Error())
		return
	}

	selectedTypes := resolveCandidateSearchTypes(parsed, explicitTypes)
	branches := make([]searchSQLBranch, 0, len(selectedTypes))
	for _, itemType := range selectedTypes {
		if !h.searchTypeAllowedByRequestScope(ctx, execScope, itemType) {
			continue
		}
		branch, include := buildSearchBranch(itemType, parsed, execScope)
		if include {
			branches = append(branches, branch)
		}
	}

	if len(branches) == 0 {
		ctx.JSON(http.StatusOK, SearchResponse{
			Query:      rawQuery,
			Visibility: string(effectiveVisibility),
			Items:      []SearchResultItem{},
		})
		return
	}

	unionParts := make([]string, 0, len(branches))
	unionArgs := make([]any, 0, len(branches)*8)
	for index, branch := range branches {
		unionParts = append(unionParts, fmt.Sprintf("SELECT * FROM (%s) AS search_branch_%d", branch.sql, index))
		unionArgs = append(unionArgs, branch.args...)
	}
	finalSQL := fmt.Sprintf(
		"SELECT * FROM (%s) AS search_union ORDER BY is_related DESC, match_rank ASC, kind_order ASC, updated_at DESC, id ASC",
		strings.Join(unionParts, " UNION ALL "),
	)

	var rows []searchSQLRow
	if err := h.host.DBFor(ctx).Raw(finalSQL, unionArgs...).Scan(&rows).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "search.load_failed", err.Error())
		return
	}

	items := make([]SearchResultItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, SearchResultItem{
			Type:              row.ItemType,
			ID:                row.ID,
			Title:             row.Title,
			Subtitle:          row.Subtitle,
			Identifier:        row.Identifier,
			Scope:             row.Scope,
			Status:            row.Status,
			Related:           row.IsRelated,
			ProjectID:         row.ProjectID,
			ProjectName:       row.ProjectName,
			ProjectIdentifier: row.ProjectIdentifier,
			ApplicationID:     row.ApplicationID,
			ApplicationName:   row.ApplicationName,
			UpdatedAt:         row.UpdatedAt,
		})
	}

	ctx.JSON(http.StatusOK, SearchResponse{
		Query:      rawQuery,
		Visibility: string(effectiveVisibility),
		Items:      items,
	})
}

func parseRequestedSearchTypes(ctx *gin.Context) ([]string, bool) {
	rawValues := ctx.QueryArray("types")
	if len(rawValues) == 0 {
		return nil, true
	}
	seen := make(map[string]bool, len(rawValues))
	out := make([]string, 0, len(rawValues))
	for _, rawValue := range rawValues {
		for _, part := range strings.Split(rawValue, ",") {
			normalized := strings.ToLower(strings.TrimSpace(part))
			if normalized == "" {
				continue
			}
			if _, valid := allowedSearchTypeSet[normalized]; !valid {
				writeErrorCode(ctx, http.StatusBadRequest, "search.invalid_type", fmt.Sprintf("unsupported search type %q", normalized))
				return nil, false
			}
			if !seen[normalized] {
				seen[normalized] = true
				out = append(out, normalized)
			}
		}
	}
	return out, true
}

func parseSearchLimitPerType(ctx *gin.Context) (int, bool) {
	raw := strings.TrimSpace(ctx.Query("limitPerType"))
	if raw == "" {
		return defaultSearchLimitPerType, true
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 || parsed > maxSearchLimitPerType {
		writeErrorCode(ctx, http.StatusBadRequest, "search.invalid_limit", "limitPerType must be an integer between 1 and 20")
		return 0, false
	}
	return parsed, true
}

func parseSearchQuery(raw string) parsedSearchQuery {
	trimmed := strings.TrimSpace(raw)
	result := parsedSearchQuery{
		raw:  trimmed,
		term: trimmed,
	}

	if prefix, remainder, hasColon := strings.Cut(trimmed, ":"); hasColon && !strings.HasPrefix(remainder, "//") {
		if inlineTypes, ok := inlineSearchPrefixTypes[strings.ToLower(strings.TrimSpace(prefix))]; ok {
			result.inlineTypes = inlineTypes
			result.term = strings.TrimSpace(remainder)
			if result.term == "" {
				result.emptyTerm = true
				return result
			}
		}
	}

	result.lowerTerm = strings.ToLower(result.term)
	result.escapedLower = escapeSQLLikeLiteral(result.lowerTerm)
	result.urlHostLower = extractURLHostLower(result.term)

	for _, candidate := range resourceIDPrefixToSearchType {
		if strings.HasPrefix(result.lowerTerm, candidate.prefix) && len(result.lowerTerm) > len(candidate.prefix) {
			result.idMatchedType = candidate.itemType
			break
		}
	}

	result.commitSHA = isCommitSHACandidate(result.lowerTerm)
	return result
}

func escapeSQLLikeLiteral(value string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`%`, `\%`,
		`_`, `\_`,
	)
	return replacer.Replace(value)
}

func extractURLHostLower(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return ""
	}
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parsed.Hostname()))
}

func isCommitSHACandidate(lower string) bool {
	if len(lower) < 7 || len(lower) > 40 {
		return false
	}
	for index := 0; index < len(lower); index++ {
		ch := lower[index]
		isHex := (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')
		if !isHex {
			return false
		}
	}
	return true
}

func resolveCandidateSearchTypes(parsed parsedSearchQuery, explicitTypes []string) []string {
	var base []string
	switch {
	case parsed.idMatchedType != "":
		base = []string{parsed.idMatchedType}
	case len(parsed.inlineTypes) > 0:
		base = append([]string(nil), parsed.inlineTypes...)
	case len(explicitTypes) > 0:
		base = append([]string(nil), explicitTypes...)
	default:
		base = append([]string(nil), defaultKeywordSearchTypes...)
		if parsed.commitSHA {
			base = append(base, SearchTypeBuildRun)
		}
	}

	if len(parsed.inlineTypes) > 0 && parsed.idMatchedType != "" {
		base = intersectSearchTypes(base, parsed.inlineTypes)
	}
	if len(explicitTypes) > 0 {
		base = intersectSearchTypes(base, explicitTypes)
	}
	return base
}

func intersectSearchTypes(primary, filter []string) []string {
	allowed := make(map[string]bool, len(filter))
	for _, item := range filter {
		allowed[item] = true
	}
	out := make([]string, 0, len(primary))
	for _, item := range primary {
		if allowed[item] {
			out = append(out, item)
		}
	}
	return out
}

func (h *Handlers) resolveSearchExecutionScope(
	ctx *gin.Context,
	user model.User,
	visibility projectservice.ListVisibility,
	conversationProjectID string,
	limitPerType int,
) (searchExecutionScope, error) {
	platformAdmin := authz.IsPlatformAdmin(user.Role)
	scope := searchExecutionScope{
		user:                  user,
		platformAdmin:         platformAdmin,
		allProjects:           visibility == projectservice.ListVisibilityAll && conversationProjectID == "",
		conversationProjectID: conversationProjectID,
		limitPerType:          limitPerType,
	}

	type memberRow struct {
		ProjectID string
		Role      string
	}
	var memberships []memberRow
	if err := h.host.DBFor(ctx).
		Model(&model.ProjectMember{}).
		Select("project_id, role").
		Where("user_id = ?", user.ID).
		Find(&memberships).Error; err != nil {
		return scope, err
	}

	memberRoles := make(map[string]string, len(memberships))
	for _, row := range memberships {
		projectID := strings.TrimSpace(row.ProjectID)
		if projectID == "" {
			continue
		}
		memberRoles[projectID] = strings.TrimSpace(row.Role)
	}

	if conversationProjectID != "" {
		role, isMember := memberRoles[conversationProjectID]
		if platformAdmin {
			var count int64
			if err := h.host.DBFor(ctx).
				Model(&model.Project{}).
				Where("id = ? AND deleted_at IS NULL AND delete_status IN ?", conversationProjectID, model.ActiveDeleteStatuses).
				Count(&count).Error; err != nil {
				return scope, err
			}
			if count > 0 {
				scope.relatedProjectIDs = []string{conversationProjectID}
				scope.notificationProjectIDs = []string{conversationProjectID}
			}
			return scope, nil
		}
		if isMember && authz.ProjectRoleAllows(role, authz.ActionProjectRead) {
			scope.relatedProjectIDs = []string{conversationProjectID}
			if authz.ProjectRoleAllows(role, authz.ActionNotificationRead) {
				scope.notificationProjectIDs = []string{conversationProjectID}
			}
		}
		return scope, nil
	}

	related := make([]string, 0, len(memberRoles))
	notifReadable := make([]string, 0, len(memberRoles))
	for projectID, role := range memberRoles {
		if authz.ProjectRoleAllows(role, authz.ActionProjectRead) {
			related = append(related, projectID)
		}
		if authz.ProjectRoleAllows(role, authz.ActionNotificationRead) {
			notifReadable = append(notifReadable, projectID)
		}
	}
	scope.relatedProjectIDs = related
	scope.notificationProjectIDs = notifReadable
	return scope, nil
}

func (h *Handlers) searchTypeAllowedByRequestScope(ctx *gin.Context, execScope searchExecutionScope, itemType string) bool {
	switch itemType {
	case SearchTypeProject:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionProjectRead))
	case SearchTypeApplication:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionApplicationRead))
	case SearchTypeDeploymentTarget:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionDeploymentRead))
	case SearchTypeGatewayRoute:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionGatewayRead))
	case SearchTypeRepositoryBinding:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionGitRead))
	case SearchTypeProjectVolume:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionVolumeRead))
	case SearchTypeRuntimeConfigSet, SearchTypeBuildVariableSet:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionSecretReadSummary))
	case SearchTypeNotificationChannel:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionNotificationRead))
	case SearchTypeRuntimeCluster:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionClusterRead)) || h.host.RequestAllowsScope(ctx, string(authz.ActionClusterManage))
	case SearchTypeArtifactRegistry:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionRegistryRead))
	case SearchTypeBuildRun:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionBuildRead))
	case SearchTypeRelease:
		return h.host.RequestAllowsScope(ctx, string(authz.ActionDeploymentRead))
	case SearchTypeUser:
		if !execScope.platformAdmin || execScope.conversationProjectID != "" {
			return false
		}
		return h.host.RequestAllowsScope(ctx, string(authz.ActionUserRead)) || h.host.RequestAllowsScope(ctx, string(authz.ActionUserManage))
	default:
		return false
	}
}

func projectVisibilityClause(column string, execScope searchExecutionScope) (whereSQL string, relatedExpr string, argsWhere []any, argsRelated []any, ok bool) {
	if execScope.allProjects {
		if len(execScope.relatedProjectIDs) == 0 {
			return "1 = 1", "FALSE", nil, nil, true
		}
		return "1 = 1", fmt.Sprintf("(%s IN ?)", column), nil, []any{execScope.relatedProjectIDs}, true
	}
	if len(execScope.relatedProjectIDs) == 0 {
		return "", "", nil, nil, false
	}
	return fmt.Sprintf("%s IN ?", column), "TRUE", []any{execScope.relatedProjectIDs}, nil, true
}

type searchSQLSpec struct {
	itemType         string
	idExpr           string
	titleExpr        string
	subtitleExpr     string
	identifierExpr   string
	scopeExpr        string
	statusExpr       string
	isRelatedExpr    string
	projectIDExpr    string
	projectNameExpr  string
	projectIdentExpr string
	appIDExpr        string
	appNameExpr      string
	updatedAtExpr    string
	rankExactCols    []string
	rankPrefixCols   []string
	rankArgs         []any // optional override; if nil, derived from exact/prefix
	fromJoinSQL      string
	whereSQL         string
	args             []any // args for fromJoinSQL + whereSQL (before matchFilter + limit)
	relatedArgs      []any
	matchFilter      string
	matchArgs        []any
	kindOrder        int
	limit            int
}

func sqlOrDefault(expr string) string {
	if expr == "" {
		return "CAST('' AS TEXT)"
	}
	return expr
}

func buildMatchRankClause(exactCols, prefixCols []string) string {
	exactParts := make([]string, len(exactCols))
	for i, c := range exactCols {
		exactParts[i] = "LOWER(" + c + ") = ?"
	}
	prefixParts := make([]string, len(prefixCols))
	for i, c := range prefixCols {
		prefixParts[i] = `LOWER(` + c + `) LIKE ? ESCAPE '\'`
	}
	return fmt.Sprintf("CASE WHEN %s THEN 0 WHEN %s THEN 1 ELSE 2 END",
		strings.Join(exactParts, " OR "),
		strings.Join(prefixParts, " OR "),
	)
}

func buildLikeMatchFilter(idCol string, idMatched bool, prefix, contains string, containsCols []string, extraPrefixCols ...string) (string, []any) {
	if idMatched {
		return `LOWER(` + idCol + `) LIKE ? ESCAPE '\'`, []any{prefix}
	}
	parts := make([]string, 0, len(containsCols)+len(extraPrefixCols)+1)
	args := make([]any, 0, len(containsCols)+len(extraPrefixCols)+1)
	for _, c := range extraPrefixCols {
		parts = append(parts, `LOWER(`+c+`) LIKE ? ESCAPE '\'`)
		args = append(args, prefix)
	}
	for _, c := range containsCols {
		parts = append(parts, `LOWER(`+c+`) LIKE ? ESCAPE '\'`)
		args = append(args, contains)
	}
	if idCol != "" {
		parts = append(parts, `LOWER(`+idCol+`) LIKE ? ESCAPE '\'`)
		args = append(args, prefix)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args
}

func renderStandardSearchBranch(spec searchSQLSpec, exact, prefix string) searchSQLBranch {
	rankArgs := spec.rankArgs
	if rankArgs == nil {
		rankArgs = make([]any, 0, len(spec.rankExactCols)+len(spec.rankPrefixCols))
		for range spec.rankExactCols {
			rankArgs = append(rankArgs, exact)
		}
		for range spec.rankPrefixCols {
			rankArgs = append(rankArgs, prefix)
		}
	}
	args := make([]any, 0, len(spec.relatedArgs)+len(rankArgs)+len(spec.args)+len(spec.matchArgs)+1)
	args = append(args, spec.relatedArgs...)
	args = append(args, rankArgs...)
	args = append(args, spec.args...)
	args = append(args, spec.matchArgs...)
	args = append(args, spec.limit)

	sql := fmt.Sprintf(`
		SELECT
			CAST('%s' AS TEXT) AS item_type,
			%s AS id,
			%s AS title,
			%s AS subtitle,
			%s AS identifier,
			%s AS scope,
			%s AS status,
			%s AS is_related,
			%s AS project_id,
			%s AS project_name,
			%s AS project_identifier,
			%s AS application_id,
			%s AS application_name,
			%s AS updated_at,
			%s AS match_rank,
			%d AS kind_order
		FROM %s
		WHERE %s AND %s
		ORDER BY is_related DESC, match_rank ASC, %s DESC
		LIMIT ?`,
		spec.itemType,
		spec.idExpr,
		spec.titleExpr,
		sqlOrDefault(spec.subtitleExpr),
		sqlOrDefault(spec.identifierExpr),
		sqlOrDefault(spec.scopeExpr),
		sqlOrDefault(spec.statusExpr),
		spec.isRelatedExpr,
		sqlOrDefault(spec.projectIDExpr),
		sqlOrDefault(spec.projectNameExpr),
		sqlOrDefault(spec.projectIdentExpr),
		sqlOrDefault(spec.appIDExpr),
		sqlOrDefault(spec.appNameExpr),
		spec.updatedAtExpr,
		buildMatchRankClause(spec.rankExactCols, spec.rankPrefixCols),
		spec.kindOrder,
		spec.fromJoinSQL,
		spec.whereSQL,
		spec.matchFilter,
		spec.updatedAtExpr,
	)
	return searchSQLBranch{sql: sql, args: args}
}

type scopedLateralSearchSpec struct {
	itemType       string
	resourceType   string
	table          string
	alias          string
	projectIDs     []string
	extraWhere     string
	innerCols      string
	subtitleExpr   string
	identifierExpr string
	containsCols   []string
	kindOrder      int
	allowUserScope bool
}

func buildScopedLateralSearchBranch(spec scopedLateralSearchSpec, exact, prefix, contains string, parsed parsedSearchQuery, execScope searchExecutionScope) (searchSQLBranch, bool) {
	visWhere, relatedExpr, visArgs, relatedArgs := scopedVisibilityClauses(
		spec.alias, spec.resourceType, execScope.user.ID, spec.projectIDs, spec.allowUserScope, execScope.allProjects,
	)
	matchFilter, matchArgs := buildLikeMatchFilter(spec.alias+".id", parsed.idMatchedType == spec.itemType, prefix, contains, spec.containsCols)

	lateralProjectFilter := ""
	lateralArgs := []any{model.ActiveDeleteStatuses, spec.resourceType}
	if !execScope.allProjects && len(spec.projectIDs) > 0 {
		lateralProjectFilter = "AND b.project_id IN ?"
		lateralArgs = append(lateralArgs, spec.projectIDs)
	}

	args := make([]any, 0, len(relatedArgs)+4+len(visArgs)+len(matchArgs)+1+len(lateralArgs))
	args = append(args, relatedArgs...)
	args = append(args, exact, exact, prefix, prefix)
	args = append(args, visArgs...)
	args = append(args, matchArgs...)
	args = append(args, execScope.limitPerType)
	args = append(args, lateralArgs...)

	whereParts := []string{spec.alias + ".deleted_at IS NULL"}
	if spec.extraWhere != "" {
		whereParts = append(whereParts, spec.extraWhere)
	}
	whereParts = append(whereParts, visWhere, matchFilter)

	sql := fmt.Sprintf(`
		SELECT
			CAST('%s' AS TEXT) AS item_type,
			matched.id AS id,
			matched.name AS title,
			%s AS subtitle,
			%s AS identifier,
			matched.scope AS scope,
			CASE WHEN matched.enabled THEN CAST('enabled' AS TEXT) ELSE CAST('disabled' AS TEXT) END AS status,
			matched.is_related AS is_related,
			COALESCE(bp.id, CAST('' AS TEXT)) AS project_id,
			COALESCE(bp.name, CAST('' AS TEXT)) AS project_name,
			COALESCE(bp.identifier, CAST('' AS TEXT)) AS project_identifier,
			CAST('' AS TEXT) AS application_id,
			CAST('' AS TEXT) AS application_name,
			matched.updated_at AS updated_at,
			matched.match_rank AS match_rank,
			%d AS kind_order
		FROM (
			SELECT
				%s,
				%s AS is_related,
				%s AS match_rank
			FROM %s %s
			WHERE %s
			ORDER BY is_related DESC, match_rank ASC, %s.updated_at DESC
			LIMIT ?
		) AS matched
		LEFT JOIN LATERAL (
			SELECT p.id, p.name, p.identifier
			FROM scoped_resource_project_bindings b
			JOIN projects p ON p.id = b.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?
			WHERE b.resource_type = ? AND b.resource_id = matched.id %s
			ORDER BY b.is_default DESC, b.project_id ASC
			LIMIT 1
		) bp ON matched.scope = 'project'`,
		spec.itemType,
		sqlOrDefault(spec.subtitleExpr),
		spec.identifierExpr,
		spec.kindOrder,
		spec.innerCols,
		relatedExpr,
		buildMatchRankClause([]string{spec.alias + ".id", spec.alias + ".name"}, []string{spec.alias + ".id", spec.alias + ".name"}),
		spec.table, spec.alias,
		strings.Join(whereParts, " AND "),
		spec.alias,
		lateralProjectFilter,
	)
	return searchSQLBranch{sql: sql, args: args}, true
}

func buildSearchBranch(itemType string, parsed parsedSearchQuery, execScope searchExecutionScope) (searchSQLBranch, bool) {
	kindOrder := allowedSearchTypeSet[itemType]
	exact := parsed.lowerTerm
	prefix := parsed.escapedLower + "%"
	contains := "%" + parsed.escapedLower + "%"

	withProject := func(spec searchSQLSpec, fromJoin string, extraWhere string, leadingArgs ...any) (searchSQLBranch, bool) {
		projWhere, relatedExpr, whereArgs, relatedArgs, ok := projectVisibilityClause("p.id", execScope)
		if !ok {
			return searchSQLBranch{}, false
		}
		spec.itemType = itemType
		spec.kindOrder = kindOrder
		spec.isRelatedExpr = relatedExpr
		spec.projectIDExpr = "p.id"
		spec.projectNameExpr = "p.name"
		spec.projectIdentExpr = "p.identifier"
		spec.fromJoinSQL = fromJoin
		spec.whereSQL = extraWhere + " AND " + projWhere
		spec.relatedArgs = relatedArgs
		spec.args = append(leadingArgs, whereArgs...)
		spec.limit = execScope.limitPerType
		return renderStandardSearchBranch(spec, exact, prefix), true
	}

	switch itemType {
	case SearchTypeProject:
		mf, ma := buildLikeMatchFilter("p.id", parsed.idMatchedType == SearchTypeProject, prefix, contains,
			[]string{"p.name", "p.identifier", "p.kubernetes_namespace"})
		return withProject(searchSQLSpec{
			idExpr: "p.id", titleExpr: "p.name", subtitleExpr: "p.kubernetes_namespace", identifierExpr: "p.identifier",
			updatedAtExpr:  "p.updated_at",
			rankExactCols:  []string{"p.id", "p.name", "p.identifier"},
			rankPrefixCols: []string{"p.id", "p.name", "p.identifier"},
			matchFilter:    mf, matchArgs: ma,
		}, "projects p", "p.deleted_at IS NULL AND p.delete_status IN ?", model.ActiveDeleteStatuses)

	case SearchTypeApplication:
		mf, ma := buildLikeMatchFilter("a.id", parsed.idMatchedType == SearchTypeApplication, prefix, contains,
			[]string{"a.name", "a.identifier"})
		return withProject(searchSQLSpec{
			idExpr: "a.id", titleExpr: "a.name", identifierExpr: "a.identifier",
			appIDExpr: "a.id", appNameExpr: "a.name", updatedAtExpr: "a.updated_at",
			rankExactCols:  []string{"a.id", "a.name", "a.identifier"},
			rankPrefixCols: []string{"a.id", "a.name", "a.identifier"},
			matchFilter:    mf, matchArgs: ma,
		}, "applications a JOIN projects p ON p.id = a.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?",
			"a.deleted_at IS NULL AND a.delete_status IN ?", model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeDeploymentTarget:
		mf, ma := buildLikeMatchFilter("dt.id", parsed.idMatchedType == SearchTypeDeploymentTarget, prefix, contains,
			[]string{"dt.name", "dt.stage", "dt.kubernetes_name", "dt.image_ref"})
		return withProject(searchSQLSpec{
			idExpr: "dt.id", titleExpr: "dt.name",
			subtitleExpr:   "CASE WHEN dt.image_ref <> '' THEN dt.image_ref ELSE dt.kubernetes_name END",
			identifierExpr: "dt.stage", scopeExpr: "dt.workload_type",
			appIDExpr: "a.id", appNameExpr: "a.name", updatedAtExpr: "dt.updated_at",
			rankExactCols:  []string{"dt.id", "dt.name", "dt.kubernetes_name", "dt.stage"},
			rankPrefixCols: []string{"dt.id", "dt.name", "dt.kubernetes_name"},
			matchFilter:    mf, matchArgs: ma,
		}, `deployment_targets dt
			JOIN applications a ON a.id = dt.application_id AND a.deleted_at IS NULL AND a.delete_status IN ?
			JOIN projects p ON p.id = dt.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?`,
			"dt.deleted_at IS NULL AND dt.delete_status IN ?",
			model.ActiveDeleteStatuses, model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeGatewayRoute:
		hostExact := exact
		if parsed.urlHostLower != "" {
			hostExact = parsed.urlHostLower
		}
		mf, ma := buildLikeMatchFilter("gr.id", parsed.idMatchedType == SearchTypeGatewayRoute, prefix, contains,
			[]string{"gr.host", "gr.path", "gr.hostname_aliases"})
		if parsed.urlHostLower != "" {
			urlHostContains := "%" + escapeSQLLikeLiteral(parsed.urlHostLower) + "%"
			mf = `(LOWER(gr.host) = ? OR LOWER(gr.host) LIKE ? ESCAPE '\' OR LOWER(gr.hostname_aliases) LIKE ? ESCAPE '\')`
			ma = []any{parsed.urlHostLower, urlHostContains, urlHostContains}
		}
		return withProject(searchSQLSpec{
			idExpr:       "gr.id",
			titleExpr:    `CASE WHEN gr.path <> '' AND gr.path <> '/' THEN gr.host || gr.path ELSE gr.host END`,
			subtitleExpr: "gr.tls_mode", identifierExpr: "gr.path",
			statusExpr: `CASE WHEN gr.enabled THEN CAST('enabled' AS TEXT) ELSE CAST('disabled' AS TEXT) END`,
			appIDExpr:  "a.id", appNameExpr: "a.name", updatedAtExpr: "gr.updated_at",
			rankExactCols:  []string{"gr.id", "gr.host"},
			rankPrefixCols: []string{"gr.id", "gr.host"},
			rankArgs:       []any{exact, hostExact, prefix, escapeSQLLikeLiteral(hostExact) + "%"},
			matchFilter:    mf, matchArgs: ma,
		}, `gateway_routes gr
			JOIN applications a ON a.id = gr.application_id AND a.deleted_at IS NULL AND a.delete_status IN ?
			JOIN projects p ON p.id = gr.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?`,
			"gr.deleted_at IS NULL AND gr.delete_status IN ?",
			model.ActiveDeleteStatuses, model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeRepositoryBinding:
		mf, ma := buildLikeMatchFilter("rb.id", parsed.idMatchedType == SearchTypeRepositoryBinding, prefix, contains,
			[]string{"rb.owner || '/' || rb.repo", "rb.clone_url"})
		return withProject(searchSQLSpec{
			idExpr: "rb.id", titleExpr: "rb.owner || '/' || rb.repo", subtitleExpr: "rb.clone_url", identifierExpr: "rb.default_branch",
			appIDExpr: "a.id", appNameExpr: "a.name", updatedAtExpr: "rb.updated_at",
			rankExactCols:  []string{"rb.id", "rb.repo", "rb.owner || '/' || rb.repo"},
			rankPrefixCols: []string{"rb.repo", "rb.owner || '/' || rb.repo"},
			matchFilter:    mf, matchArgs: ma,
		}, `repository_bindings rb
			JOIN applications a ON a.id = rb.application_id AND a.deleted_at IS NULL AND a.delete_status IN ?
			JOIN projects p ON p.id = rb.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?`,
			"rb.deleted_at IS NULL",
			model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeProjectVolume:
		mf, ma := buildLikeMatchFilter("pv.id", parsed.idMatchedType == SearchTypeProjectVolume, prefix, contains,
			[]string{"pv.display_name", "pv.claim_name"})
		return withProject(searchSQLSpec{
			idExpr: "pv.id", titleExpr: "pv.display_name", subtitleExpr: "pv.capacity_request",
			identifierExpr: "pv.claim_name", scopeExpr: "pv.access_mode", statusExpr: "pv.lifecycle_state",
			updatedAtExpr:  "pv.updated_at",
			rankExactCols:  []string{"pv.id", "pv.display_name", "pv.claim_name"},
			rankPrefixCols: []string{"pv.id", "pv.display_name", "pv.claim_name"},
			matchFilter:    mf, matchArgs: ma,
		}, "project_volumes pv JOIN projects p ON p.id = pv.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?",
			"pv.deleted_at IS NULL AND pv.lifecycle_state <> ?",
			model.ActiveDeleteStatuses, model.ProjectVolumeLifecycleDeleting)

	case SearchTypeRuntimeConfigSet:
		mf, ma := buildLikeMatchFilter("rcs.id", parsed.idMatchedType == SearchTypeRuntimeConfigSet, prefix, contains,
			[]string{"rcs.name"})
		return withProject(searchSQLSpec{
			idExpr: "rcs.id", titleExpr: "rcs.name", identifierExpr: "rcs.id",
			scopeExpr:      "CAST('project' AS TEXT)",
			statusExpr:     `CASE WHEN rcs.enabled THEN CAST('enabled' AS TEXT) ELSE CAST('disabled' AS TEXT) END`,
			updatedAtExpr:  "rcs.updated_at",
			rankExactCols:  []string{"rcs.id", "rcs.name"},
			rankPrefixCols: []string{"rcs.id", "rcs.name"},
			matchFilter:    mf, matchArgs: ma,
		}, "project_runtime_config_sets rcs JOIN projects p ON p.id = rcs.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?",
			"rcs.deleted_at IS NULL AND rcs.delete_status IN ?",
			model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeBuildVariableSet:
		return buildScopedLateralSearchBranch(scopedLateralSearchSpec{
			itemType: SearchTypeBuildVariableSet, kindOrder: kindOrder,
			resourceType: "build_variable_set", table: "build_variable_sets", alias: "bvs",
			allowUserScope: true, projectIDs: execScope.relatedProjectIDs,
			innerCols:      "bvs.id, bvs.name, bvs.scope, bvs.enabled, bvs.updated_at",
			identifierExpr: "matched.id", containsCols: []string{"bvs.name"},
		}, exact, prefix, contains, parsed, execScope)

	case SearchTypeNotificationChannel:
		return buildScopedLateralSearchBranch(scopedLateralSearchSpec{
			itemType: SearchTypeNotificationChannel, kindOrder: kindOrder,
			resourceType: notification.ScopedResourceChannelType, table: "notification_channels", alias: "nc",
			allowUserScope: false, projectIDs: execScope.notificationProjectIDs,
			extraWhere:   "nc.owner_user_id = ''",
			innerCols:    "nc.id, nc.name, nc.adapter_kind, nc.preset_id, nc.scope, nc.enabled, nc.updated_at",
			subtitleExpr: "matched.adapter_kind", identifierExpr: "matched.preset_id",
			containsCols: []string{"nc.name", "nc.adapter_kind", "nc.preset_id"},
		}, exact, prefix, contains, parsed, execScope)

	case SearchTypeRuntimeCluster:
		visWhere, relatedExpr, visArgs, relatedArgs := scopedVisibilityClauses(
			"rc", "runtime_cluster", execScope.user.ID, execScope.relatedProjectIDs, true, execScope.allProjects,
		)
		mf, ma := buildLikeMatchFilter("rc.id", parsed.idMatchedType == SearchTypeRuntimeCluster, prefix, contains,
			[]string{"rc.name", "rc.endpoint"})
		return renderStandardSearchBranch(searchSQLSpec{
			itemType: itemType, kindOrder: kindOrder,
			idExpr: "rc.id", titleExpr: "rc.name", subtitleExpr: "rc.endpoint", identifierExpr: "rc.id", scopeExpr: "rc.scope",
			isRelatedExpr: relatedExpr, updatedAtExpr: "rc.updated_at",
			rankExactCols: []string{"rc.id", "rc.name"}, rankPrefixCols: []string{"rc.id", "rc.name"},
			fromJoinSQL: "runtime_clusters rc",
			whereSQL:    "rc.deleted_at IS NULL AND rc.delete_status = 'active' AND " + visWhere,
			args:        visArgs, relatedArgs: relatedArgs, matchFilter: mf, matchArgs: ma, limit: execScope.limitPerType,
		}, exact, prefix), true

	case SearchTypeArtifactRegistry:
		visWhere, relatedExpr, visArgs, relatedArgs := scopedVisibilityClauses(
			"ar", "artifact_registry", execScope.user.ID, execScope.relatedProjectIDs, true, execScope.allProjects,
		)
		mf, ma := buildLikeMatchFilter("ar.id", parsed.idMatchedType == SearchTypeArtifactRegistry, prefix, contains,
			[]string{"ar.name", "ar.endpoint", "ar.namespace"})
		return renderStandardSearchBranch(searchSQLSpec{
			itemType: itemType, kindOrder: kindOrder,
			idExpr: "ar.id", titleExpr: "ar.name", subtitleExpr: "ar.endpoint", identifierExpr: "ar.provider", scopeExpr: "ar.scope",
			isRelatedExpr: relatedExpr, updatedAtExpr: "ar.updated_at",
			rankExactCols: []string{"ar.id", "ar.name"}, rankPrefixCols: []string{"ar.id", "ar.name"},
			fromJoinSQL: "artifact_registries ar",
			whereSQL:    "ar.deleted_at IS NULL AND " + visWhere,
			args:        visArgs, relatedArgs: relatedArgs, matchFilter: mf, matchArgs: ma, limit: execScope.limitPerType,
		}, exact, prefix), true

	case SearchTypeBuildRun:
		mf, ma := buildLikeMatchFilter("", false, prefix, contains, []string{"br.image_ref"}, "br.id", "br.source_commit")
		if parsed.idMatchedType == SearchTypeBuildRun {
			mf, ma = `LOWER(br.id) LIKE ? ESCAPE '\'`, []any{prefix}
		} else if parsed.commitSHA && len(parsed.inlineTypes) == 0 {
			mf, ma = `LOWER(br.source_commit) LIKE ? ESCAPE '\'`, []any{prefix}
		}
		return withProject(searchSQLSpec{
			idExpr: "br.id", titleExpr: "br.id", subtitleExpr: "br.image_ref",
			identifierExpr: `CASE WHEN br.source_commit <> '' THEN SUBSTR(br.source_commit, 1, 12) ELSE br.source_branch END`,
			scopeExpr:      "br.source_branch", statusExpr: "br.status",
			appIDExpr: "a.id", appNameExpr: "a.name", updatedAtExpr: "br.updated_at",
			rankExactCols:  []string{"br.id", "br.source_commit"},
			rankPrefixCols: []string{"br.id", "br.source_commit"},
			matchFilter:    mf, matchArgs: ma,
		}, `build_runs br
			JOIN applications a ON a.id = br.application_id AND a.deleted_at IS NULL AND a.delete_status IN ?
			JOIN projects p ON p.id = br.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?`,
			"br.deleted_at IS NULL",
			model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeRelease:
		mf, ma := buildLikeMatchFilter("", false, prefix, contains, []string{"rel.image_ref"}, "rel.id")
		if parsed.idMatchedType == SearchTypeRelease {
			mf, ma = `LOWER(rel.id) LIKE ? ESCAPE '\'`, []any{prefix}
		}
		return withProject(searchSQLSpec{
			idExpr: "rel.id", titleExpr: "rel.id", subtitleExpr: "rel.image_ref",
			identifierExpr: "rel.type", statusExpr: "rel.status",
			appIDExpr: "a.id", appNameExpr: "a.name", updatedAtExpr: "rel.updated_at",
			rankExactCols:  []string{"rel.id"},
			rankPrefixCols: []string{"rel.id"},
			matchFilter:    mf, matchArgs: ma,
		}, `releases rel
			JOIN applications a ON a.id = rel.application_id AND a.deleted_at IS NULL AND a.delete_status IN ?
			JOIN projects p ON p.id = rel.project_id AND p.deleted_at IS NULL AND p.delete_status IN ?`,
			"rel.deleted_at IS NULL",
			model.ActiveDeleteStatuses, model.ActiveDeleteStatuses)

	case SearchTypeUser:
		if !execScope.platformAdmin || execScope.conversationProjectID != "" {
			return searchSQLBranch{}, false
		}
		mf, ma := buildLikeMatchFilter("u.id", parsed.idMatchedType == SearchTypeUser, prefix, contains,
			[]string{"u.name", "u.email"})
		return renderStandardSearchBranch(searchSQLSpec{
			itemType: itemType, kindOrder: kindOrder,
			idExpr: "u.id", titleExpr: "u.name", subtitleExpr: "u.email", identifierExpr: "u.role",
			statusExpr:    `CASE WHEN u.disabled THEN CAST('disabled' AS TEXT) ELSE CAST('active' AS TEXT) END`,
			isRelatedExpr: "TRUE", updatedAtExpr: "u.updated_at",
			rankExactCols: []string{"u.id", "u.name", "u.email"}, rankPrefixCols: []string{"u.id", "u.name", "u.email"},
			fromJoinSQL: "users u",
			whereSQL:    "u.deleted_at IS NULL",
			matchFilter: mf, matchArgs: ma, limit: execScope.limitPerType,
		}, exact, prefix), true

	default:
		return searchSQLBranch{}, false
	}
}

func scopedVisibilityClauses(
	alias string,
	resourceType string,
	userID string,
	projectIDs []string,
	allowUserScope bool,
	allProjects bool,
) (whereSQL string, relatedExpr string, whereArgs []any, relatedArgs []any) {
	whereParts := []string{fmt.Sprintf("%s.scope = 'global'", alias)}
	relatedParts := []string{fmt.Sprintf("%s.scope = 'global'", alias)}

	if allowUserScope {
		whereParts = append(whereParts, fmt.Sprintf("(%s.scope = 'user' AND %s.owner_ref = ?)", alias, alias))
		whereArgs = append(whereArgs, userID)
		relatedParts = append(relatedParts, fmt.Sprintf("(%s.scope = 'user' AND %s.owner_ref = ?)", alias, alias))
		relatedArgs = append(relatedArgs, userID)
	}

	if allProjects {
		whereParts = append(whereParts, fmt.Sprintf("%s.scope = 'project'", alias))
		if len(projectIDs) > 0 {
			relatedParts = append(relatedParts, fmt.Sprintf(
				"(%s.scope = 'project' AND EXISTS (SELECT 1 FROM scoped_resource_project_bindings b WHERE b.resource_type = ? AND b.resource_id = %s.id AND b.project_id IN ?))",
				alias, alias,
			))
			relatedArgs = append(relatedArgs, resourceType, projectIDs)
		}
	} else if len(projectIDs) > 0 {
		whereParts = append(whereParts, fmt.Sprintf(
			"(%s.scope = 'project' AND EXISTS (SELECT 1 FROM scoped_resource_project_bindings b WHERE b.resource_type = ? AND b.resource_id = %s.id AND b.project_id IN ?))",
			alias, alias,
		))
		whereArgs = append(whereArgs, resourceType, projectIDs)
		relatedParts = []string{"TRUE"}
		relatedArgs = nil
	} else {
		relatedParts = []string{"TRUE"}
		relatedArgs = nil
	}

	return "(" + strings.Join(whereParts, " OR ") + ")", "(" + strings.Join(relatedParts, " OR ") + ")", whereArgs, relatedArgs
}
