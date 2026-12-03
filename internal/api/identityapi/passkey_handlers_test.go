package identityapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/testdb"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
	"sync"
)

func TestMemoryPasskeyStoreConsumeOnceAndExpire(t *testing.T) {
	store := newMemoryPasskeyStore()
	ctx := context.Background()
	if err := store.SavePasskey(ctx, "chg_1", PasskeyStateValue{UserID: "usr_1", Name: "Touch ID", SessionDataJSON: "{}"}, time.Minute); err != nil {
		t.Fatalf("save passkey challenge: %v", err)
	}
	got, ok, err := store.ConsumePasskey(ctx, "chg_1")
	if err != nil || !ok || got.UserID != "usr_1" || got.Name != "Touch ID" {
		t.Fatalf("unexpected consume result: got=%+v ok=%v err=%v", got, ok, err)
	}
	if _, ok, err := store.ConsumePasskey(ctx, "chg_1"); err != nil || ok {
		t.Fatalf("expected second consume to fail (replay protection), ok=%v err=%v", ok, err)
	}

	if err := store.SavePasskey(ctx, "chg_expired", PasskeyStateValue{UserID: "usr_1"}, -time.Second); err != nil {
		t.Fatalf("save expired challenge: %v", err)
	}
	if _, ok, err := store.ConsumePasskey(ctx, "chg_expired"); err != nil || ok {
		t.Fatalf("expected expired challenge to be rejected, ok=%v err=%v", ok, err)
	}
}

func TestWebAuthnForRequestOriginValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/passkey/login/begin", nil)

	hValid := &Handlers{config: handlerConfig{PublicBaseURL: "https://devops.example.com"}}
	wa, err := hValid.webAuthnForRequest(ctx)
	if err != nil || wa == nil {
		t.Fatalf("expected valid domain origin to succeed, err=%v", err)
	}

	hLocalhost := &Handlers{config: handlerConfig{PublicBaseURL: "http://localhost:5173"}}
	wa, err = hLocalhost.webAuthnForRequest(ctx)
	if err != nil || wa == nil {
		t.Fatalf("expected localhost origin to succeed, err=%v", err)
	}

	hIP := &Handlers{config: handlerConfig{PublicBaseURL: "http://127.0.0.1:8080"}}
	if _, err := hIP.webAuthnForRequest(ctx); err == nil {
		t.Fatal("expected raw IP origin to be rejected for passkey")
	}
}

func TestPasskeyManagementRejectsBearerAndImpersonation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t, testdb.Options{
		SchemaPrefix: "passkey_handlers",
		Migrate: func(db *gorm.DB) error {
			return db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.UserPasskey{}, &model.AuditLog{}, &model.AuthAdmissionPolicy{})
		},
	})
	baseHost := &apihosttest.TestHost{DB: db}
	user := model.User{ID: "usr_pk_1", Email: "pk@example.com", Name: "PK User", Role: "user"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	primaryToken := "primary-session-token"
	impersonatedToken := "impersonated-session-token"
	if err := db.Create(&model.UserSession{
		ID:        "ses_primary",
		UserID:    user.ID,
		TokenHash: hashToken(primaryToken),
		ExpiresAt: time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("create primary session: %v", err)
	}
	if err := db.Create(&model.UserSession{
		ID:             "ses_imp",
		UserID:         user.ID,
		ImpersonatorID: "usr_admin",
		TokenHash:      hashToken(impersonatedToken),
		ExpiresAt:      time.Now().Add(time.Hour),
	}).Error; err != nil {
		t.Fatalf("create impersonation session: %v", err)
	}

	handler := New(&stubIdentityHost{TestHost: baseHost})
	router := gin.New()
	router.GET("/me/passkeys", handler.ListMyPasskeys)
	router.POST("/me/passkeys/register/begin", handler.BeginPasskeyRegistration)
	router.PATCH("/me/passkeys/:passkeyId", handler.RenameMyPasskey)
	router.DELETE("/me/passkeys/:passkeyId", handler.DeleteMyPasskey)
	router.POST("/auth/passkey/login/begin", handler.BeginPasskeyLogin)

	// 1. Bearer header must be rejected with 403 even if cookie is present.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/me/passkeys/register/begin", bytes.NewBufferString(`{"name":"Laptop"}`))
	req.Header.Set("Authorization", "Bearer lyd_fake_pat")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: primaryToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bearer request, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Impersonation session must be rejected with 401.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/me/passkeys/register/begin", bytes.NewBufferString(`{"name":"Laptop"}`))
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: impersonatedToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for impersonation session, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Primary cookie session with chunked body (ContentLength = -1) succeeds.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/me/passkeys/register/begin", bytes.NewBufferString(`{"name":"MacBook Touch ID"}`))
	req.ContentLength = -1
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: primaryToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for primary session begin registration, got %d (%s)", rec.Code, rec.Body.String())
	}
	var beginResp struct {
		ChallengeID string         `json:"challengeId"`
		Options     map[string]any `json:"options"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &beginResp); err != nil || beginResp.ChallengeID == "" || beginResp.Options == nil {
		t.Fatalf("unexpected begin registration response: %s", rec.Body.String())
	}

	// 4. Rename & Delete enforce ownership (cross-user returns 404).
	otherPK := model.UserPasskey{
		ID:             "pk_other",
		UserID:         "usr_other",
		Name:           "Other",
		CredentialID:   []byte("cred_other"),
		PublicKey:      []byte("pub_other"),
		TransportsJSON: "[]",
	}
	ownPK := model.UserPasskey{
		ID:             "pk_own",
		UserID:         user.ID,
		Name:           "Old Name",
		CredentialID:   []byte("cred_own"),
		PublicKey:      []byte("pub_own"),
		TransportsJSON: "[]",
	}
	if err := db.Create(&otherPK).Error; err != nil {
		t.Fatalf("seed other passkey: %v", err)
	}
	if err := db.Create(&ownPK).Error; err != nil {
		t.Fatalf("seed own passkey: %v", err)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/me/passkeys/pk_other", bytes.NewBufferString(`{"name":"Stolen"}`))
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: primaryToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user rename, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPatch, "/me/passkeys/pk_own", bytes.NewBufferString(`{"name":"New Name"}`))
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: primaryToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for own rename, got %d (%s)", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/me/passkeys/pk_own", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: primaryToken})
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for own delete, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. AdmissionPolicy AllowLocalLogin=false blocks Passkey login.
	if err := db.Create(&model.AuthAdmissionPolicy{ID: "auth_admission_policy_default"}).Error; err != nil {
		t.Fatalf("seed admission policy: %v", err)
	}
	if err := db.Model(&model.AuthAdmissionPolicy{}).Where("id = ?", "auth_admission_policy_default").Update("allow_local_login", false).Error; err != nil {
		t.Fatalf("disable local login: %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/auth/passkey/login/begin", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when AllowLocalLogin is false, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestUserPasskeyGORMColumnsMatchMigration(t *testing.T) {
	parsed, err := schema.Parse(&model.UserPasskey{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatalf("parse UserPasskey schema: %v", err)
	}
	expected := map[string]bool{
		"id":               true,
		"user_id":          true,
		"name":             true,
		"credential_id":    true,
		"public_key":       true,
		"attestation_type": true,
		"aaguid":           true,
		"sign_count":       true,
		"transports_json":  true,
		"backup_eligible":  true,
		"backup_state":     true,
		"last_used_at":     true,
		"created_at":       true,
		"updated_at":       true,
	}
	actual := make(map[string]bool, len(parsed.Fields))
	for _, field := range parsed.Fields {
		if field.DBName == "" {
			continue
		}
		actual[field.DBName] = true
		if !expected[field.DBName] {
			t.Fatalf("unexpected GORM column %q on UserPasskey (not in 000148 migration)", field.DBName)
		}
	}
	for col := range expected {
		if !actual[col] {
			t.Fatalf("expected GORM column %q on UserPasskey, got %v", col, actual)
		}
	}
}
