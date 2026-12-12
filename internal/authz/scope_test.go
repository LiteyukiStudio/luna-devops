package authz

import "testing"

func TestOAuthScopeCatalogIncludesOAuthOnlyScopesAndReflectsUserAuthority(t *testing.T) {
	userCatalog := OAuthScopeCatalog(PlatformRoleUser)
	byValue := make(map[string]AccessTokenScopeDefinition, len(userCatalog))
	for _, item := range userCatalog {
		byValue[item.Value] = item
	}

	volImport, ok := byValue[string(ActionVolumeImport)]
	if !ok {
		t.Fatalf("OAuthScopeCatalog missing OAuth-only scope %q", ActionVolumeImport)
	}
	if volImport.RequiresAdminRole || !volImport.CreatableByUser {
		t.Fatalf("expected %q to be authorizable by normal user, got %+v", ActionVolumeImport, volImport)
	}

	cfgWrite, ok := byValue[string(ActionConfigWrite)]
	if !ok {
		t.Fatalf("OAuthScopeCatalog missing admin scope %q", ActionConfigWrite)
	}
	if !cfgWrite.RequiresAdminRole || cfgWrite.CreatableByUser {
		t.Fatalf("expected %q to require admin role for normal user, got %+v", ActionConfigWrite, cfgWrite)
	}

	adminCatalog := OAuthScopeCatalog(PlatformRoleAdmin)
	for _, item := range adminCatalog {
		if item.Value == string(ActionConfigWrite) && item.RequiresAdminRole {
			t.Fatalf("expected %q to be available for platform admin, got %+v", ActionConfigWrite, item)
		}
	}
}

func TestOAuthDiscoveryScopesAndAliasExpansion(t *testing.T) {
	discovery := OAuthDiscoveryScopes()
	if len(discovery) != 2+len(OAuthScopeGroupNames()) {
		t.Fatalf("OAuthDiscoveryScopes() len = %d, want %d", len(discovery), 2+len(OAuthScopeGroupNames()))
	}
	if discovery[0] != OAuthScopeAll || discovery[1] != OAuthScopeRead {
		t.Fatalf("OAuthDiscoveryScopes() prefix = %v, want [all read]", discovery[:2])
	}
	// Discovery list must stay compact compared to all atomic scopes.
	if len(discovery) >= len(SupportedOAuthScopes()) {
		t.Fatalf("expected discovery scopes (%d) to be smaller than atomic scopes (%d)", len(discovery), len(SupportedOAuthScopes()))
	}

	allExpanded := NormalizeOAuthScope(OAuthScopeAll)
	if len(splitCSV(allExpanded)) != len(SupportedOAuthScopes()) {
		t.Fatalf("NormalizeOAuthScope(all) expanded to %d scopes, want %d", len(splitCSV(allExpanded)), len(SupportedOAuthScopes()))
	}

	readExpanded := splitCSV(NormalizeOAuthScope(OAuthScopeRead))
	if !contains(readExpanded, string(ActionProjectRead)) || !contains(readExpanded, string(ActionSecretReadSummary)) {
		t.Fatalf("NormalizeOAuthScope(read) missing expected read scopes: %v", readExpanded)
	}
	if contains(readExpanded, string(ActionSecretViewValue)) || contains(readExpanded, string(ActionProjectWrite)) {
		t.Fatalf("NormalizeOAuthScope(read) must not include sensitive or write scopes: %v", readExpanded)
	}

	// Group "system" groups config:*, auth:manage, and token:manage even though prefixes differ.
	systemExpanded := splitCSV(NormalizeOAuthScope("system"))
	for _, expected := range []Action{ActionConfigRead, ActionConfigWrite, ActionAuthManage, ActionTokenManage} {
		if !contains(systemExpanded, string(expected)) {
			t.Fatalf("NormalizeOAuthScope(system) missing %q: %v", expected, systemExpanded)
		}
	}

	// User-scoped expansion narrows aliases for regular users while rejecting admin-only groups and preserving explicit admin scopes.
	userAll := splitCSV(NormalizeOAuthScopeForUser(PlatformRoleUser, OAuthScopeAll))
	if contains(userAll, string(ActionConfigWrite)) || contains(userAll, string(ActionUserManage)) {
		t.Fatalf("NormalizeOAuthScopeForUser(user, all) leaked admin scopes: %v", userAll)
	}
	if !contains(userAll, string(ActionProjectRead)) || !contains(userAll, string(ActionTokenManage)) {
		t.Fatalf("NormalizeOAuthScopeForUser(user, all) missing user scopes: %v", userAll)
	}
	if got := NormalizeOAuthScopeForUser(PlatformRoleUser, "retention"); got != "" {
		t.Fatalf("NormalizeOAuthScopeForUser(user, retention) = %q, want empty", got)
	}
	if got := NormalizeOAuthScopeForUser(PlatformRoleUser, "project:read config:write"); got != "project:read,config:write" {
		t.Fatalf("NormalizeOAuthScopeForUser must preserve explicit admin scope for downstream rejection, got %q", got)
	}
	if got := NormalizeOAuthScopeForUser(PlatformRoleAdmin, "retention"); got != "retention:read,retention:manage" {
		t.Fatalf("NormalizeOAuthScopeForUser(admin, retention) = %q", got)
	}

	// ExpandOAuthScopeAlias returns a defensive copy so caller mutation cannot corrupt catalog state.
	projectCopy, ok := ExpandOAuthScopeAlias("project")
	if !ok || len(projectCopy) == 0 {
		t.Fatalf("ExpandOAuthScopeAlias(project) = (%v, %v)", projectCopy, ok)
	}
	originalFirst := projectCopy[0]
	projectCopy[0] = "tampered:scope"
	projectAgain, _ := ExpandOAuthScopeAlias("project")
	if projectAgain[0] != originalFirst {
		t.Fatalf("ExpandOAuthScopeAlias mutated internal slice: got %q, want %q", projectAgain[0], originalFirst)
	}
}
