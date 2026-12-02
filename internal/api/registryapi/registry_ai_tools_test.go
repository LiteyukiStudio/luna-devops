package registryapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/testdb"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type registryHostFallback struct{ Host }

type registryAITestHost struct {
	*apihosttest.TestHost
	registryHostFallback
}

func (h *registryAITestHost) ProjectIDsForUser(_ context.Context, _ string) []string {
	return []string{"prj_a"}
}
func (h *registryAITestHost) AllowRegistrySearch(*gin.Context, string) bool { return true }

func TestRegistryAIToolsCatalogContract(t *testing.T) {
	reg := aitool.NewRegistry()
	h := New(&registryAITestHost{})
	h.RegisterAITools(reg)

	if reg.Len() != 7 {
		t.Fatalf("expected 7 registered registry AI tools, got %d", reg.Len())
	}
	if err := reg.ValidateCrossReferences(); err != nil {
		t.Fatalf("ValidateCrossReferences failed: %v", err)
	}

	expected := map[string]struct {
		tier           string
		effect         string
		sensitivePaths []string
	}{
		"build_list_registries":            {aitool.ApprovalTierL0, aitool.EffectRead, nil},
		"build_search_registry_images":     {aitool.ApprovalTierL0, aitool.EffectRead, nil},
		"build_save_registry":              {aitool.ApprovalTierL2, aitool.EffectWrite, nil},
		"build_delete_registry":            {aitool.ApprovalTierL2, aitool.EffectWrite, nil},
		"build_save_registry_credential":   {aitool.ApprovalTierL2, aitool.EffectWrite, []string{"password", "token"}},
		"build_delete_registry_credential": {aitool.ApprovalTierL2, aitool.EffectWrite, nil},
		"build_register_container_image":   {aitool.ApprovalTierL1, aitool.EffectWrite, nil},
	}

	for name, exp := range expected {
		tool, ok := reg.Get(name)
		if !ok {
			t.Fatalf("missing tool %q", name)
		}
		cat := tool.Catalog
		if cat.Domain != aitool.DomainBuild || cat.ApprovalTier != exp.tier || cat.Effect != exp.effect || cat.AdminOnly {
			t.Fatalf("tool %s metadata mismatch: %+v", name, cat)
		}
		if exp.tier == aitool.ApprovalTierL2 && !tool.HasPreview {
			t.Fatalf("L2 tool %s must provide Preview", name)
		}
		if !slices.Equal(cat.SensitivePaths, exp.sensitivePaths) {
			t.Fatalf("tool %s sensitivePaths = %v, want %v", name, cat.SensitivePaths, exp.sensitivePaths)
		}
		for _, sc := range cat.RequiredScopes {
			if norm := authz.NormalizeOAuthScope(sc); norm != sc || !authz.UserCanAuthorizeOAuthScope(authz.PlatformRoleUser, sc) {
				t.Fatalf("tool %s has invalid OAuth scope %q", name, sc)
			}
		}
	}
}

func TestRegistryAIToolsLifecycleAndDefaultPreservation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t, testdb.Options{
		SchemaPrefix: "registry_ai_tools_test",
		Migrate: func(db *gorm.DB) error {
			return db.AutoMigrate(
				&model.User{},
				&model.Project{},
				&model.ProjectMember{},
				&model.Application{},
				&model.DeploymentTarget{},
				&model.ArtifactRegistry{},
				&model.RegistryCredential{},
				&model.ContainerImage{},
				&model.ScopedResourceProjectBinding{},
				&model.SecretValue{},
			)
		},
	})
	codec, err := secret.NewCodec("registry-ai-tools-test-secret-key")
	if err != nil {
		t.Fatal(err)
	}
	store := secret.NewStore(db, nil, codec)

	mockReg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/":
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/v2/team/api/tags/list":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"team/api","tags":["v1.0.0","v1.2.0","v2.0.0-rc1"]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockReg.Close()

	host := &registryAITestHost{TestHost: &apihosttest.TestHost{DB: db, Store: store, CanInspect: false}}
	h := New(host)
	reg := aitool.NewRegistry()
	h.RegisterAITools(reg)

	owner := model.User{ID: "usr_owner", Email: "owner@example.test", Role: authz.PlatformRoleUser}
	prjA := model.Project{ID: "prj_a", Identifier: "alpha", Name: "Alpha", DeleteStatus: "active"}
	prjB := model.Project{ID: "prj_b", Identifier: "beta", Name: "Beta", DeleteStatus: "active"}
	app := model.Application{ID: "app_a", ProjectID: prjA.ID, Identifier: "api", Name: "API"}
	for _, row := range []any{&owner, &prjA, &prjB, &app} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	makeTC := func(convProj string) *aitool.ToolContext {
		parentRec := httptest.NewRecorder()
		parentGin, _ := gin.CreateTestContext(parentRec)
		parentGin.Request = httptest.NewRequest(http.MethodPost, "/internal/v1/ai/tools/execute", nil)
		return aitool.NewToolContext(parentGin, db, owner, "ses_1", "conv_1", convProj, "run_1", "call_1", "", "model", nil)
	}

	saveRegTool, _ := reg.Get("build_save_registry")
	// Reject embedded credentials in endpoint
	if _, err := saveRegTool.Preview(makeTC(""), json.RawMessage(`{"name":"Bad","endpoint":"https://user:pass@registry.example.com"}`)); err == nil {
		t.Fatal("expected embedded endpoint credentials to be rejected")
	}

	// Create project-scoped default registry on prj_a & prj_b
	regCreateRaw, err := saveRegTool.Execute(makeTC(""), json.RawMessage(`{
		"name":"SharedHarbor","provider":"generic-oci","endpoint":"`+mockReg.URL+`",
		"scope":"project","addProjects":["alpha","beta"],"isDefault":true
	}`))
	if err != nil {
		t.Fatalf("build_save_registry create failed: %v", err)
	}
	registryID := regCreateRaw.(map[string]any)["id"].(string)

	// Partial update omitting `isDefault` while removing `beta` MUST preserve `isDefault` on `alpha`!
	if _, err := saveRegTool.Execute(makeTC(""), json.RawMessage(`{
		"registry":"SharedHarbor","name":"AlphaHarbor","removeProjects":["beta"]
	}`)); err != nil {
		t.Fatalf("build_save_registry partial patch failed: %v", err)
	}
	defMap := host.ScopedResourceDefaultProjectIDMap(scopedResourceArtifactRegistry, []string{registryID}, t.Context())
	if !slices.Equal(defMap[registryID], []string{"prj_a"}) {
		t.Fatalf("expected DefaultProjectIDs=[prj_a] preserved after partial patch omitting isDefault, got %v", defMap[registryID])
	}

	// Create & patch credential preserving secret when omitted
	saveCredTool, _ := reg.Get("build_save_registry_credential")
	credCreateRaw, err := saveCredTool.Execute(makeTC("prj_a"), json.RawMessage(`{
		"registry":"AlphaHarbor","name":"push-bot","username":"bot","password":"secret-password","scope":"project","addProjects":["alpha"]
	}`))
	if err != nil {
		t.Fatalf("build_save_registry_credential create failed: %v", err)
	}
	credID := credCreateRaw.(map[string]any)["id"].(string)

	credUpdRaw, err := saveCredTool.Execute(makeTC("prj_a"), json.RawMessage(`{
		"registry":"AlphaHarbor","credential":"`+credID+`","tagTemplate":"{branch}-{short_sha}"
	}`))
	if err != nil {
		t.Fatalf("build_save_registry_credential partial patch failed: %v", err)
	}
	credUpd := credUpdRaw.(map[string]any)
	if credUpd["passwordSet"] != true || credUpd["scope"] != "project" {
		t.Fatalf("partial credential patch wiped password or scope: %#v", credUpd)
	}

	// build_list_registries with testRegistry redacts endpoint when canInspect == false
	listRegTool, _ := reg.Get("build_list_registries")
	listRaw, err := listRegTool.Execute(makeTC("prj_a"), json.RawMessage(`{
		"project":"alpha","application":"api","testRegistry":"AlphaHarbor"
	}`))
	if err != nil {
		t.Fatalf("build_list_registries failed: %v", err)
	}
	listMap := listRaw.(map[string]any)
	if listMap["projectId"] != "prj_a" || listMap["defaultRegistryId"] != registryID {
		t.Fatalf("expected projectId and defaultRegistryId in list output: %#v", listMap)
	}
	testRes := listMap["testResult"].(map[string]any)
	if testRes["success"] != true || testRes["endpoint"] != "" {
		t.Fatalf("expected successful ping with redacted endpoint, got %#v", testRes)
	}

	// build_register_container_image + build_search_registry_images (recorded_images & remote_tags substring filter)
	regImgTool, _ := reg.Get("build_register_container_image")
	imgOutRaw, err := regImgTool.Execute(makeTC("prj_a"), json.RawMessage(`{
		"project":"alpha","application":"api","registry":"AlphaHarbor","repository":"team/api","tag":"v1.2.0"
	}`))
	if err != nil {
		t.Fatalf("build_register_container_image failed: %v", err)
	}
	imgOut := imgOutRaw.(model.ContainerImage)
	if imgOut.ProjectID != "prj_a" || imgOut.ApplicationID != "app_a" {
		t.Fatalf("unexpected registered image: %+v", imgOut)
	}

	searchImgTool, _ := reg.Get("build_search_registry_images")
	recSearchRaw, err := searchImgTool.Execute(makeTC("prj_a"), json.RawMessage(`{
		"project":"alpha","imageId":"`+imgOut.ID+`","repository":"/team/api/"
	}`))
	if err != nil || recSearchRaw.(map[string]any)["total"] != int64(1) {
		t.Fatalf("recorded_images search failed: %v %#v", err, recSearchRaw)
	}

	remoteTagsRaw, err := searchImgTool.Execute(makeTC("prj_a"), json.RawMessage(`{
		"source":"remote_tags","registry":"AlphaHarbor","repository":"team/api","search":"v1."
	}`))
	if err != nil || remoteTagsRaw.(map[string]any)["total"] != 2 {
		t.Fatalf("remote_tags substring search failed: %v %#v", err, remoteTagsRaw)
	}

	// Referenced registry blocks deletion with 409 registry.in_use
	target := model.DeploymentTarget{
		ID: "dplt_reg", ProjectID: prjA.ID, ApplicationID: app.ID, Name: "Dev", Stage: "dev",
		KubernetesName: "api-dev", TargetRegistryID: registryID, SourceType: "repository", Enabled: true, DeleteStatus: "active",
	}
	_ = db.Create(&target).Error
	delCredTool, _ := reg.Get("build_delete_registry_credential")
	if _, err := delCredTool.Preview(makeTC("prj_a"), json.RawMessage(`{"registry":"AlphaHarbor","credential":"`+credID+`"}`)); err == nil {
		t.Fatal("expected 409 registry.credential_in_use when deleting sole push credential for active deployment target")
	}
	delRegTool, _ := reg.Get("build_delete_registry")
	if _, err := delRegTool.Preview(makeTC("prj_a"), json.RawMessage(`{"registry":"AlphaHarbor"}`)); err == nil {
		t.Fatal("expected 409 registry.in_use when deleting referenced registry")
	}

	_ = db.Delete(&target).Error
	delRegOut, err := delRegTool.Execute(makeTC("prj_a"), json.RawMessage(`{"registry":"AlphaHarbor"}`))
	if err != nil || delRegOut.(map[string]any)["deleted"] != true {
		t.Fatalf("build_delete_registry failed: %v %#v", err, delRegOut)
	}
}
