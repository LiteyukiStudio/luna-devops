package identityapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/gin-gonic/gin"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

const (
	passkeyChallengeTTL      = 5 * time.Minute
	passkeyMaxNameRunes      = 80
	passkeyMaxPerUser        = 20
	passkeyRPDisplayName     = "Luna DevOps"
	passkeyDefaultDeviceName = "Passkey"
)

type memoryPasskeyEntry struct {
	expiresAt time.Time
	value     PasskeyStateValue
}

type memoryPasskeyStore struct {
	entries map[string]memoryPasskeyEntry
	mu      sync.Mutex
}

func newMemoryPasskeyStore() *memoryPasskeyStore {
	return &memoryPasskeyStore{entries: make(map[string]memoryPasskeyEntry)}
}

func (s *memoryPasskeyStore) SavePasskey(_ context.Context, state string, value PasskeyStateValue, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, entry := range s.entries {
		if now.After(entry.expiresAt) {
			delete(s.entries, k)
		}
	}
	s.entries[hashToken(state)] = memoryPasskeyEntry{
		value:     value,
		expiresAt: now.Add(ttl),
	}
	return nil
}

func (s *memoryPasskeyStore) ConsumePasskey(_ context.Context, state string) (PasskeyStateValue, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := hashToken(state)
	entry, ok := s.entries[key]
	if !ok {
		return PasskeyStateValue{}, false, nil
	}
	delete(s.entries, key)
	if time.Now().After(entry.expiresAt) {
		return PasskeyStateValue{}, false, nil
	}
	return entry.value, true, nil
}

type passkeyResponse struct {
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	LastUsedAt     *time.Time `json:"lastUsedAt"`
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Transports     []string   `json:"transports"`
	BackupEligible bool       `json:"backupEligible"`
	BackupState    bool       `json:"backupState"`
}

type passkeyRegisterBeginInput struct {
	Name string `json:"name"`
}

type passkeyRegisterFinishInput struct {
	ChallengeID string          `json:"challengeId"`
	Name        string          `json:"name"`
	Credential  json.RawMessage `json:"credential"`
}

type passkeyRenameInput struct {
	Name string `json:"name"`
}

type passkeyLoginFinishInput struct {
	ChallengeID string          `json:"challengeId"`
	Credential  json.RawMessage `json:"credential"`
}

type webAuthnUser struct {
	passkeys []model.UserPasskey
	user     model.User
}

func (u webAuthnUser) WebAuthnID() []byte {
	return []byte(u.user.ID)
}

func (u webAuthnUser) WebAuthnName() string {
	return u.user.Email
}

func (u webAuthnUser) WebAuthnDisplayName() string {
	return fallback(strings.TrimSpace(u.user.Name), u.user.Email)
}

func (u webAuthnUser) WebAuthnCredentials() []webauthn.Credential {
	creds := make([]webauthn.Credential, 0, len(u.passkeys))
	for _, pk := range u.passkeys {
		var rawTransports []string
		_ = json.Unmarshal([]byte(pk.TransportsJSON), &rawTransports)
		transports := make([]protocol.AuthenticatorTransport, 0, len(rawTransports))
		for _, item := range rawTransports {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				transports = append(transports, protocol.AuthenticatorTransport(trimmed))
			}
		}
		creds = append(creds, webauthn.Credential{
			ID:              pk.CredentialID,
			PublicKey:       pk.PublicKey,
			AttestationType: pk.AttestationType,
			Transport:       transports,
			Flags: webauthn.CredentialFlags{
				BackupEligible: pk.BackupEligible,
				BackupState:    pk.BackupState,
			},
			Authenticator: webauthn.Authenticator{
				AAGUID:    pk.AAGUID,
				SignCount: pk.SignCount,
			},
		})
	}
	return creds
}

func toPasskeyResponse(item model.UserPasskey) passkeyResponse {
	var transports []string
	if err := json.Unmarshal([]byte(item.TransportsJSON), &transports); err != nil || transports == nil {
		transports = []string{}
	}
	return passkeyResponse{
		ID:             item.ID,
		Name:           item.Name,
		Transports:     transports,
		BackupEligible: item.BackupEligible,
		BackupState:    item.BackupState,
		LastUsedAt:     item.LastUsedAt,
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
}

func (h *Handlers) passkeyStore() passkeySessionStore {
	if store, ok := h.oauthStates.(passkeySessionStore); ok && store != nil {
		return store
	}
	if h.passkeyFallback == nil {
		h.passkeyFallback = newMemoryPasskeyStore()
	}
	return h.passkeyFallback
}

func (h *Handlers) webAuthnForRequest(ctx *gin.Context) (*webauthn.WebAuthn, error) {
	baseURL := strings.TrimSpace(h.config.PublicBaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(h.host.ExternalBaseURL(ctx))
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, errors.New("invalid public origin for passkey")
	}
	host := parsed.Hostname()
	if host == "" || net.ParseIP(host) != nil {
		return nil, errors.New("passkey requires a domain name or localhost")
	}
	origin := parsed.Scheme + "://" + parsed.Host
	return webauthn.New(&webauthn.Config{
		RPID:          host,
		RPDisplayName: passkeyRPDisplayName,
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		},
		Timeouts: webauthn.TimeoutsConfig{
			Login: webauthn.TimeoutConfig{
				Enforce: true,
				Timeout: passkeyChallengeTTL,
			},
			Registration: webauthn.TimeoutConfig{
				Enforce: true,
				Timeout: passkeyChallengeTTL,
			},
		},
	})
}

func (h *Handlers) requirePasskeyCookieUser(ctx *gin.Context) (model.User, bool) {
	if strings.TrimSpace(ctx.GetHeader("Authorization")) != "" {
		writeErrorCode(ctx, http.StatusForbidden, "auth.passkey.session_required", "passkey management requires a primary browser session")
		return model.User{}, false
	}
	return h.oauthCookieUser(ctx)
}

func isPasskeyUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (h *Handlers) ListMyPasskeys(ctx *gin.Context) {
	user, ok := h.requirePasskeyCookieUser(ctx)
	if !ok {
		return
	}
	var items []model.UserPasskey
	if err := h.host.DBFor(ctx).
		Where("user_id = ?", user.ID).
		Order("created_at DESC, id DESC").
		Find(&items).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.list_failed", "failed to list passkeys")
		return
	}
	response := make([]passkeyResponse, 0, len(items))
	for _, item := range items {
		response = append(response, toPasskeyResponse(item))
	}
	ctx.JSON(http.StatusOK, gin.H{"items": response})
}

func (h *Handlers) BeginPasskeyRegistration(ctx *gin.Context) {
	user, ok := h.requirePasskeyCookieUser(ctx)
	if !ok {
		return
	}
	var input passkeyRegisterBeginInput
	if ctx.Request.Body != nil {
		if err := ctx.ShouldBindJSON(&input); err != nil && !errors.Is(err, io.EOF) {
			writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.invalid_payload", "invalid passkey payload")
			return
		}
	}
	name := strings.TrimSpace(input.Name)
	if utf8.RuneCountInString(name) > passkeyMaxNameRunes {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.name_too_long", "passkey name is too long")
		return
	}

	var existing []model.UserPasskey
	if err := h.host.DBFor(ctx).Where("user_id = ?", user.ID).Find(&existing).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.load_failed", "failed to load existing passkeys")
		return
	}
	if len(existing) >= passkeyMaxPerUser {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.limit_reached", "maximum passkeys per user reached")
		return
	}

	wa, err := h.webAuthnForRequest(ctx)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.origin_invalid", err.Error())
		return
	}

	waUser := webAuthnUser{user: user, passkeys: existing}
	excludeList := make([]protocol.CredentialDescriptor, 0, len(existing))
	for _, pk := range existing {
		excludeList = append(excludeList, protocol.CredentialDescriptor{
			Type:         protocol.PublicKeyCredentialType,
			CredentialID: pk.CredentialID,
		})
	}
	creation, sessionData, err := wa.BeginRegistration(
		waUser,
		webauthn.WithExclusions(excludeList),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
	)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.begin_failed", err.Error())
		return
	}

	sessionBytes, err := json.Marshal(sessionData)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.begin_failed", "failed to serialize session")
		return
	}
	challengeID := id.New("pkchg")
	if err := h.passkeyStore().SavePasskey(ctx.Request.Context(), challengeID, PasskeyStateValue{
		SessionDataJSON: string(sessionBytes),
		UserID:          user.ID,
		Name:            name,
	}, passkeyChallengeTTL); err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.begin_failed", "failed to store challenge")
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"challengeId": challengeID,
		"options":     creation.Response,
	})
}

func (h *Handlers) FinishPasskeyRegistration(ctx *gin.Context) {
	user, ok := h.requirePasskeyCookieUser(ctx)
	if !ok {
		return
	}
	var input passkeyRegisterFinishInput
	if err := ctx.ShouldBindJSON(&input); err != nil || strings.TrimSpace(input.ChallengeID) == "" || len(input.Credential) == 0 {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.invalid_payload", "invalid passkey registration payload")
		return
	}

	state, found, err := h.passkeyStore().ConsumePasskey(ctx.Request.Context(), strings.TrimSpace(input.ChallengeID))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.verify_failed", "failed to read challenge")
		return
	}
	if !found || state.UserID != user.ID {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.challenge_expired", "passkey challenge expired or invalid")
		return
	}

	var sessionData webauthn.SessionData
	if err := json.Unmarshal([]byte(state.SessionDataJSON), &sessionData); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.challenge_expired", "invalid passkey session data")
		return
	}

	wa, err := h.webAuthnForRequest(ctx)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.origin_invalid", err.Error())
		return
	}

	parsedResponse, err := protocol.ParseCredentialCreationResponseBytes(input.Credential)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.invalid_credential", "invalid passkey credential response")
		return
	}

	var existing []model.UserPasskey
	if err := h.host.DBFor(ctx).Where("user_id = ?", user.ID).Find(&existing).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.load_failed", "failed to load passkeys")
		return
	}
	if len(existing) >= passkeyMaxPerUser {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.limit_reached", "maximum passkeys per user reached")
		return
	}

	credential, err := wa.CreateCredential(webAuthnUser{user: user, passkeys: existing}, sessionData, parsedResponse)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.verify_failed", err.Error())
		return
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = strings.TrimSpace(state.Name)
	}
	if name == "" {
		name = passkeyDefaultDeviceName
	}
	if utf8.RuneCountInString(name) > passkeyMaxNameRunes {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.name_too_long", "passkey name is too long")
		return
	}

	transports := make([]string, 0, len(credential.Transport))
	for _, tr := range credential.Transport {
		if value := strings.TrimSpace(string(tr)); value != "" {
			transports = append(transports, value)
		}
	}
	transportsBytes, _ := json.Marshal(transports)

	record := model.UserPasskey{
		ID:              id.New("pk"),
		UserID:          user.ID,
		Name:            name,
		CredentialID:    credential.ID,
		PublicKey:       credential.PublicKey,
		AttestationType: fallback(credential.AttestationType, "none"),
		AAGUID:          credential.Authenticator.AAGUID,
		SignCount:       credential.Authenticator.SignCount,
		TransportsJSON:  string(transportsBytes),
		BackupEligible:  credential.Flags.BackupEligible,
		BackupState:     credential.Flags.BackupState,
	}
	if err := h.host.DBFor(ctx).Create(&record).Error; err != nil {
		if isPasskeyUniqueViolation(err) {
			writeErrorCode(ctx, http.StatusConflict, "auth.passkey.already_registered", "passkey is already registered")
			return
		}
		telemetry.LogError(ctx.Request.Context(), "Failed to persist passkey credential",
			"auth.passkey.register_failed", "auth.passkey.register",
			"dependency.postgres.write_failed", err,
			slog.String("request_id", requestID(ctx)))
		telemetry.MarkHTTPErrorLogged(ctx)
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.register_failed", "failed to save passkey")
		return
	}

	h.auditWithContext(user.ID, "auth.passkey.register", record.ID, true, record.Name, ctx.Request.Context())
	ctx.JSON(http.StatusCreated, toPasskeyResponse(record))
}

func (h *Handlers) RenameMyPasskey(ctx *gin.Context) {
	user, ok := h.requirePasskeyCookieUser(ctx)
	if !ok {
		return
	}
	var input passkeyRenameInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.invalid_payload", "invalid passkey payload")
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.name_required", "passkey name is required")
		return
	}
	if utf8.RuneCountInString(name) > passkeyMaxNameRunes {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.name_too_long", "passkey name is too long")
		return
	}

	passkeyID := strings.TrimSpace(ctx.Param("passkeyId"))
	var record model.UserPasskey
	if err := h.host.DBFor(ctx).First(&record, "id = ? AND user_id = ?", passkeyID, user.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeErrorCode(ctx, http.StatusNotFound, "auth.passkey.not_found", "passkey not found")
			return
		}
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.update_failed", "failed to load passkey")
		return
	}
	record.Name = name
	if err := h.host.DBFor(ctx).Model(&record).Update("name", name).Error; err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.update_failed", "failed to rename passkey")
		return
	}
	h.auditWithContext(user.ID, "auth.passkey.rename", record.ID, true, name, ctx.Request.Context())
	ctx.JSON(http.StatusOK, toPasskeyResponse(record))
}

func (h *Handlers) DeleteMyPasskey(ctx *gin.Context) {
	user, ok := h.requirePasskeyCookieUser(ctx)
	if !ok {
		return
	}
	passkeyID := strings.TrimSpace(ctx.Param("passkeyId"))
	result := h.host.DBFor(ctx).Delete(&model.UserPasskey{}, "id = ? AND user_id = ?", passkeyID, user.ID)
	if result.Error != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.delete_failed", "failed to delete passkey")
		return
	}
	if result.RowsAffected == 0 {
		writeErrorCode(ctx, http.StatusNotFound, "auth.passkey.not_found", "passkey not found")
		return
	}
	h.auditWithContext(user.ID, "auth.passkey.delete", passkeyID, true, "", ctx.Request.Context())
	ctx.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

func (h *Handlers) BeginPasskeyLogin(ctx *gin.Context) {
	if !h.allowSensitiveAuthAttempt(ctx, "passkey_login_ip", 20, time.Minute) {
		return
	}
	policy, err := h.ensureAdmissionPolicy(ctx.Request.Context())
	if err != nil {
		writeAdmissionPolicyUnavailable(ctx, err)
		return
	}
	if !policy.AllowLocalLogin {
		writeErrorCode(ctx, http.StatusForbidden, "auth.passkey.disabled", "local passkey login is disabled")
		return
	}
	wa, err := h.webAuthnForRequest(ctx)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.origin_invalid", err.Error())
		return
	}
	assertion, sessionData, err := wa.BeginDiscoverableLogin(
		webauthn.WithUserVerification(protocol.VerificationPreferred),
	)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.begin_failed", err.Error())
		return
	}
	sessionBytes, err := json.Marshal(sessionData)
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.begin_failed", "failed to serialize session")
		return
	}
	challengeID := id.New("pklog")
	if err := h.passkeyStore().SavePasskey(ctx.Request.Context(), challengeID, PasskeyStateValue{
		SessionDataJSON: string(sessionBytes),
	}, passkeyChallengeTTL); err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.begin_failed", "failed to store challenge")
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"challengeId": challengeID,
		"options":     assertion.Response,
	})
}

func (h *Handlers) FinishPasskeyLogin(ctx *gin.Context) {
	if !h.allowSensitiveAuthAttempt(ctx, "passkey_login_ip", 20, time.Minute) {
		return
	}
	policy, err := h.ensureAdmissionPolicy(ctx.Request.Context())
	if err != nil {
		writeAdmissionPolicyUnavailable(ctx, err)
		return
	}
	if !policy.AllowLocalLogin {
		writeErrorCode(ctx, http.StatusForbidden, "auth.passkey.disabled", "local passkey login is disabled")
		return
	}
	var input passkeyLoginFinishInput
	if err := ctx.ShouldBindJSON(&input); err != nil || strings.TrimSpace(input.ChallengeID) == "" || len(input.Credential) == 0 {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.invalid_payload", "invalid passkey login payload")
		return
	}

	state, found, err := h.passkeyStore().ConsumePasskey(ctx.Request.Context(), strings.TrimSpace(input.ChallengeID))
	if err != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.verify_failed", "failed to read challenge")
		return
	}
	if !found || state.UserID != "" {
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.passkey.challenge_expired", "passkey challenge expired or invalid")
		return
	}

	var sessionData webauthn.SessionData
	if err := json.Unmarshal([]byte(state.SessionDataJSON), &sessionData); err != nil {
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.passkey.challenge_expired", "invalid passkey session data")
		return
	}

	wa, err := h.webAuthnForRequest(ctx)
	if err != nil {
		writeErrorCode(ctx, http.StatusBadRequest, "auth.passkey.origin_invalid", err.Error())
		return
	}

	parsedResponse, err := protocol.ParseCredentialRequestResponseBytes(input.Credential)
	if err != nil {
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.passkey.invalid_credential", "invalid passkey assertion")
		return
	}

	db := h.host.DBFor(ctx)
	var matchedUser model.User
	var matchedPasskey model.UserPasskey
	_, credential, err := wa.ValidatePasskeyLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		var pk model.UserPasskey
		if qErr := db.First(&pk, "credential_id = ?", rawID).Error; qErr != nil {
			return nil, qErr
		}
		if len(userHandle) > 0 && string(userHandle) != pk.UserID {
			return nil, errors.New("passkey user handle mismatch")
		}
		var user model.User
		if qErr := db.First(&user, "id = ?", pk.UserID).Error; qErr != nil {
			return nil, qErr
		}
		if user.Disabled {
			return nil, errors.New("user is disabled")
		}
		matchedUser = user
		matchedPasskey = pk
		return webAuthnUser{user: user, passkeys: []model.UserPasskey{pk}}, nil
	}, sessionData, parsedResponse)
	if err != nil {
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.passkey.login_failed", "passkey authentication failed")
		return
	}
	if credential.Authenticator.CloneWarning {
		h.auditWithContext(matchedUser.ID, "auth.passkey.clone_warning", matchedPasskey.ID, false, "clone warning detected", ctx.Request.Context())
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.passkey.clone_warning", "passkey sign count mismatch")
		return
	}

	now := time.Now().UTC()
	updateQuery := db.Model(&model.UserPasskey{}).Where("id = ?", matchedPasskey.ID)
	if credential.Authenticator.SignCount > 0 || matchedPasskey.SignCount > 0 {
		updateQuery = updateQuery.Where("sign_count = ?", matchedPasskey.SignCount)
	}
	updateRes := updateQuery.Updates(map[string]any{
		"sign_count":   credential.Authenticator.SignCount,
		"backup_state": credential.Flags.BackupState,
		"last_used_at": &now,
	})
	if updateRes.Error != nil {
		writeErrorCode(ctx, http.StatusInternalServerError, "auth.passkey.verify_failed", "failed to update passkey state")
		return
	}
	if (credential.Authenticator.SignCount > 0 || matchedPasskey.SignCount > 0) && updateRes.RowsAffected == 0 {
		h.auditWithContext(matchedUser.ID, "auth.passkey.clone_warning", matchedPasskey.ID, false, "concurrent sign count conflict", ctx.Request.Context())
		writeErrorCode(ctx, http.StatusUnauthorized, "auth.passkey.clone_warning", "passkey sign count mismatch")
		return
	}

	if !h.createSession(ctx, matchedUser.ID) {
		return
	}
	h.auditWithContext(matchedUser.ID, "auth.passkey.login", matchedPasskey.ID, true, matchedPasskey.Name, ctx.Request.Context())
	ctx.JSON(http.StatusOK, gin.H{"user": currentUserResponse(matchedUser)})
}
