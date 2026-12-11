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
