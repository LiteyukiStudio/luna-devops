package identityapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/LiteyukiStudio/devops/internal/api/apihosttest"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/testdb"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

func TestLoginCloudflareTurnstile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t, testdb.Options{
		SchemaPrefix: "turnstile_login",
		Migrate: func(db *gorm.DB) error {
			return db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.AppConfig{}, &model.AuthAdmissionPolicy{}, &model.SecretValue{})
		},
	})
	codec, err := secret.NewCodec("test-turnstile-master-key-32bytes!")
	if err != nil {
		t.Fatalf("new secret codec: %v", err)
	}
	secrets := secret.NewStore(db, nil, codec)
	host := &stubIdentityHost{TestHost: &apihosttest.TestHost{DB: db, Store: secrets}}
	handler := New(host)

	passwordHash, err := bcrypt.GenerateFromPassword([]byte("strong-password-123"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	user := model.User{
		ID:       "usr_turnstile",
		Email:    "turnstile@example.com",
		Name:     "Turnstile User",
		Role:     "user",
		Language: "zh-CN",
		Password: string(passwordHash),
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}

	router := gin.New()
	router.POST("/auth/login", handler.Login)

	postLogin := func(payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	// 1. Disabled by default: login succeeds without captchaToken.
	rec := postLogin(map[string]any{"email": user.Email, "password": "strong-password-123"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when turnstile is disabled, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Enable Turnstile with a stored secret and mock Cloudflare siteverify server.
	secretRef := host.SecretStore().StoreContext(context.Background(), "cf-secret-test-key", "usr_admin", "security:captcha:turnstile:secret_key")
	if secretRef == "" {
		t.Fatal("expected secretRef to be created")
	}
	for _, cfg := range []model.AppConfig{
		{Key: TurnstileEnabledConfigKey, Value: "true"},
		{Key: TurnstileSiteKeyConfigKey, Value: "0x4AAAAAAA_site_key"},
		{Key: TurnstileSecretKeyConfigKey, Value: secretRef},
	} {
		if err := db.Save(&cfg).Error; err != nil {
			t.Fatalf("seed app config %s: %v", cfg.Key, err)
		}
	}

	var (
		mu             sync.Mutex
		upstreamStatus = http.StatusOK
		upstreamOK     = true
		upstreamAction = turnstileLoginAction
		lastSecret     string
		lastToken      string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		lastSecret = r.FormValue("secret")
		lastToken = r.FormValue("response")
		status := upstreamStatus
		ok := upstreamOK
		action := upstreamAction
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": ok, "action": action})
	}))
	defer server.Close()
	handler.turnstileVerifyURL = server.URL

	// 2. Enabled + missing captchaToken -> 400 auth.captcha.required.
	rec = postLogin(map[string]any{"email": user.Email, "password": "strong-password-123"})
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("auth.captcha.required")) {
		t.Fatalf("expected 400 auth.captcha.required, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Enabled + invalid token -> 400 auth.captcha.invalid.
	mu.Lock()
	upstreamStatus = http.StatusOK
	upstreamOK = false
	mu.Unlock()
	rec = postLogin(map[string]any{"email": user.Email, "password": "strong-password-123", "captchaToken": "bad-token"})
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("auth.captcha.invalid")) {
		t.Fatalf("expected 400 auth.captcha.invalid, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 4. Enabled + upstream 500 -> 503 auth.captcha.unavailable.
	mu.Lock()
	upstreamStatus = http.StatusInternalServerError
	upstreamOK = false
	mu.Unlock()
	rec = postLogin(map[string]any{"email": user.Email, "password": "strong-password-123", "captchaToken": "any-token"})
	if rec.Code != http.StatusServiceUnavailable || !bytes.Contains(rec.Body.Bytes(), []byte("auth.captcha.unavailable")) {
		t.Fatalf("expected 503 auth.captcha.unavailable, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. Enabled + valid token -> 200 login succeeds.
	mu.Lock()
	upstreamStatus = http.StatusOK
	upstreamOK = true
	mu.Unlock()
	rec = postLogin(map[string]any{"email": user.Email, "password": "strong-password-123", "captchaToken": "valid-cf-token"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid turnstile token, got %d (%s)", rec.Code, rec.Body.String())
	}
	mu.Lock()
	gotSecret, gotToken := lastSecret, lastToken
	mu.Unlock()
	if gotSecret != "cf-secret-test-key" || gotToken != "valid-cf-token" {
		t.Fatalf("unexpected siteverify form values: secret=%q token=%q", gotSecret, gotToken)
	}
}
