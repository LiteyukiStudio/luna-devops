package authz

import (
	"strings"
	"unicode"
)

type Action string

const (
	ActionUserRead   Action = "user:read"
	ActionUserWrite  Action = "user:write"
	ActionUserManage Action = "user:manage"

	ActionAuthManage Action = "auth:manage"

	ActionConfigRead  Action = "config:read"
	ActionConfigWrite Action = "config:write"

	ActionProjectRead   Action = "project:read"
	ActionProjectWrite  Action = "project:write"
	ActionProjectManage Action = "project:manage"
	ActionProjectDelete Action = "project:delete"
	// ActionProjectOwnerOnly requires an Owner membership from non-platform
	// administrators and is also used as an internal membership sub-rule.
	ActionProjectOwnerOnly Action = "project:owner_only"
	// ActionProjectPin lets every member maintain their own dashboard preference.
	ActionProjectPin Action = "project:pin"

	ActionApplicationRead   Action = "application:read"
	ActionApplicationCreate Action = "application:create"
	ActionApplicationUpdate Action = "application:update"
	ActionApplicationDelete Action = "application:delete"

	ActionDeploymentRead     Action = "deployment:read"
	ActionDeploymentUpdate   Action = "deployment:update"
	ActionDeploymentRelease  Action = "deployment:release"
	ActionDeploymentRestart  Action = "deployment:restart"
	ActionDeploymentRollback Action = "deployment:rollback"
	ActionDeploymentDelete   Action = "deployment:delete"
	ActionDeploymentExec     Action = "deployment:exec"

	ActionBuildRead    Action = "build:read"
	ActionBuildTrigger Action = "build:trigger"
	ActionBuildCancel  Action = "build:cancel"
	ActionBuildDelete  Action = "build:delete"

	ActionGatewayRead   Action = "gateway:read"
	ActionGatewayManage Action = "gateway:manage"
	// ActionGatewayDelete keeps the restrictive Owner/Admin rule explicit.
	ActionGatewayDelete Action = "gateway:delete"

	ActionSecretReadSummary Action = "secret:read_summary"
	ActionSecretViewValue   Action = "secret:view_value"
	ActionSecretUpdate      Action = "secret:update"

	ActionClusterRead   Action = "cluster:read"
	ActionClusterUse    Action = "cluster:use"
	ActionClusterManage Action = "cluster:manage"

	ActionBillingRead   Action = "billing:read"
	ActionBillingAdjust Action = "billing:write"
	ActionEventRead     Action = "event:read"

	ActionNotificationRead   Action = "notification:read"
	ActionNotificationManage Action = "notification:manage"

	ActionDashboardRead          Action = "dashboard:read"
	ActionAgentObservabilityRead Action = "agent-observability:read"
	ActionDataRetentionRead      Action = "retention:read"
	ActionDataRetentionManage    Action = "retention:manage"

	ActionGitRead  Action = "git:read"
	ActionGitWrite Action = "git:write"

	ActionRegistryRead  Action = "registry:read"
	ActionRegistryWrite Action = "registry:write"
	// ActionRegistryUse requires a role that may attach a registry-derived image
	// to project delivery configuration.
	ActionRegistryUse Action = "registry:use"

	ActionImageRead  Action = "image:read"
	ActionImageWrite Action = "image:write"

	ActionVolumeRead   Action = "volume:read"
	ActionVolumeWrite  Action = "volume:write"
	ActionVolumeImport Action = "volume:import"
	ActionVolumeExport Action = "volume:export"
	ActionVolumeDelete Action = "volume:delete"

	ActionScheduledJobRead    Action = "scheduled_job:read"
	ActionScheduledJobWrite   Action = "scheduled_job:write"
	ActionScheduledJobTrigger Action = "scheduled_job:trigger"

	ActionTokenManage Action = "token:manage"
)

func AccessTokenAllows(scopeText, required string) bool {
	if required == "" {
		return true
	}
	scopes := splitCSV(strings.ReplaceAll(scopeText, " ", ","))
	if contains(scopes, "*") || contains(scopes, required) {
		return true
	}
	requiredPrefix, _, _ := strings.Cut(required, ":")
	return contains(scopes, requiredPrefix+":*")
}

func NormalizeAccessTokenScope(scopeText string) string {
	scopes := normalizeList(strings.Split(strings.ReplaceAll(scopeText, " ", ","), ","))
	if len(scopes) == 0 {
		return string(ActionProjectRead)
	}
	for _, scope := range scopes {
		if scope == "*" || !allowedAccessTokenScopes[scope] {
			return ""
		}
	}
	return strings.Join(scopes, ",")
}

func NormalizeOAuthScope(scopeText string) string {
	return normalizeOAuthScopeWithFilter(scopeText, "", false)
}

// NormalizeOAuthScopeForUser expands coarse OAuth aliases ("all", "read", and
// group names) to the subset of scopes that userRole is permitted to authorize,
// while preserving explicit atomic scopes as-is so unauthorized explicit scopes
// are never silently dropped.
func NormalizeOAuthScopeForUser(userRole, scopeText string) string {
	return normalizeOAuthScopeWithFilter(scopeText, userRole, true)
}

func normalizeOAuthScopeWithFilter(scopeText, userRole string, filterAliasesByRole bool) string {
	tokens := splitOAuthScopeTokens(scopeText)
	if len(tokens) == 0 {
		return ""
	}
	maxScopes := len(allowedOAuthScopes)
	scopeCap := min(len(tokens), maxScopes)
	tokenCap := min(len(tokens), maxScopes+len(oauthGroupOrder)+2)
	seenTokens := make(map[string]bool, tokenCap)
	seen := make(map[string]bool, scopeCap)
	output := make([]string, 0, scopeCap)
	for _, token := range tokens {
		if seenTokens[token] {
			continue
		}
		if token == "*" {
			return ""
		}
		if expanded, ok := expandOAuthScopeAlias(token); ok {
			matched := 0
			for _, item := range expanded {
				if filterAliasesByRole && !IsPlatformAdmin(userRole) && !userAuthorizableOAuthScopes[item] {
					continue
				}
				matched++
				if !seen[item] {
					seen[item] = true
					output = append(output, item)
				}
			}
			if matched == 0 {
				return ""
			}
			seenTokens[token] = true
			continue
		}
		if !allowedOAuthScopes[token] {
			return ""
		}
		seenTokens[token] = true
		if !seen[token] {
			seen[token] = true
			output = append(output, token)
		}
	}
	if len(output) == 0 {
		return ""
	}
	return strings.Join(output, ",")
}

func splitOAuthScopeTokens(scopeText string) []string {
	return strings.FieldsFunc(scopeText, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
}

func UserCanCreateAccessTokenScope(userRole, scopeText string) bool {
	if IsPlatformAdmin(userRole) {
		return true
	}
	for _, scope := range splitCSV(scopeText) {
		if !userCreatableAccessTokenScopes[scope] {
			return false
		}
	}
	return true
}

func UserCanAuthorizeOAuthScope(userRole, scopeText string) bool {
	if IsPlatformAdmin(userRole) {
		return true
	}
	for _, scope := range splitCSV(scopeText) {
		if !userAuthorizableOAuthScopes[scope] {
			return false
		}
	}
	return true
}

func FilterUserAuthorizableOAuthScope(userRole, scopeText string) string {
	normalized := NormalizeOAuthScope(scopeText)
	if normalized == "" {
		return ""
	}
	if IsPlatformAdmin(userRole) {
		return normalized
	}
	filtered := make([]string, 0)
	for _, scope := range splitCSV(normalized) {
		if userAuthorizableOAuthScopes[scope] {
			filtered = append(filtered, scope)
		}
	}
	return strings.Join(filtered, ",")
}

func normalizeList(values []string) []string {
	seen := map[string]bool{}
	output := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		output = append(output, value)
	}
	return output
}

func splitCSV(value string) []string {
	return normalizeList(strings.Split(value, ","))
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
