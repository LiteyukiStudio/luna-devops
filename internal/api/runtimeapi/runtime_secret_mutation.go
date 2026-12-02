package runtimeapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LiteyukiStudio/devops/internal/id"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/runtimeconfig"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/telemetry"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type runtimeSecretGeneration struct {
	Encoding string `json:"encoding"`
	Length   int    `json:"length"`
}

type runtimeSecretMutationRequestItem struct {
	Generation *runtimeSecretGeneration `json:"generation"`
	Key        string                   `json:"key"`
	ValueMode  string                   `json:"valueMode"`
	Operation  string                   `json:"operation"`
	Value      string                   `json:"value"`
}

type runtimeSecretMutationRequest struct {
	Items []runtimeSecretMutationRequestItem `json:"items"`
}

type runtimeSecretMutationInput struct {
	Values   map[string]string                  `json:"values"`
	Generate map[string]runtimeSecretGeneration `json:"generate"`
	Clear    []string                           `json:"clear"`
}

type runtimeSecretMutationResponse struct {
	ConfiguredKeys       []string                             `json:"configuredKeys"`
	GeneratedKeys        []string                             `json:"generatedKeys"`
	ClearedKeys          []string                             `json:"clearedKeys"`
	EnvironmentVariables []runtimeEnvironmentVariableResponse `json:"environmentVariables"`
}

type runtimeSecretMutationOwner struct {
	LoadRefs func(tx *gorm.DB) (string, error)
	// LoadEnvVars 读取同一所有者当前（含本事务已写入）的普通配置，用于名称唯一性校验。
	LoadEnvVars    func(tx *gorm.DB) (string, error)
	SaveRefs       func(tx *gorm.DB, encoded string) error
	EncodeRefs     func(refs map[string]string) string
	ResourceID     string
	ResourcePrefix string
	AuditAction    string
}

type preparedRuntimeSecretMutation struct {
	values        map[string]string
	configuredKey []string
	generatedKey  []string
	clearKey      []string
}

var (
	errRuntimeSecretMutationUnavailable = errors.New("runtime secret mutation unavailable")
	errRuntimeEnvironmentKeyConflict    = errors.New("runtime environment key conflict")
)

func prepareRuntimeSecretMutation(input runtimeSecretMutationInput) (preparedRuntimeSecretMutation, error) {
	prepared := preparedRuntimeSecretMutation{values: map[string]string{}}
	for key, value := range input.Values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		prepared.values[key] = value
		prepared.configuredKey = append(prepared.configuredKey, key)
	}
	for key, generation := range input.Generate {
		value, err := secret.Generate(generation.Length, generation.Encoding)
		if err != nil {
			return preparedRuntimeSecretMutation{}, err
		}
		prepared.values[key] = value
		prepared.generatedKey = append(prepared.generatedKey, key)
	}
	seenClear := map[string]struct{}{}
	for _, rawKey := range input.Clear {
		key := strings.TrimSpace(rawKey)
		if _, duplicate := seenClear[key]; duplicate {
			continue
		}
		seenClear[key] = struct{}{}
		prepared.clearKey = append(prepared.clearKey, key)
	}
	sort.Strings(prepared.configuredKey)
	sort.Strings(prepared.generatedKey)
	sort.Strings(prepared.clearKey)
	return prepared, nil
}

func (h *Handlers) mutateRuntimeSecrets(ctx context.Context, user model.User, prepared preparedRuntimeSecretMutation, owner runtimeSecretMutationOwner) (runtimeSecretMutationResponse, error) {
	var response runtimeSecretMutationResponse
	err := h.host.DBWithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		response, _, err = h.mutateRuntimeSecretsTx(ctx, tx, user, prepared, owner)
		return err
	})
	if err != nil {
		return runtimeSecretMutationResponse{}, err
	}
	return response, nil
}

// mutateRuntimeSecretsTx 在调用方事务内应用密钥变更，并校验普通配置与加密配置名称不相交。
// 没有任何变更时只做校验，不写密钥、不写审计。返回值包含编码后的最新引用，供响应回读。
func (h *Handlers) mutateRuntimeSecretsTx(ctx context.Context, tx *gorm.DB, user model.User, prepared preparedRuntimeSecretMutation, owner runtimeSecretMutationOwner) (runtimeSecretMutationResponse, string, error) {
	rawRefs, err := owner.LoadRefs(tx.WithContext(ctx))
	if err != nil {
		return runtimeSecretMutationResponse{}, "", err
	}
	previousRefs, err := decodeRuntimeSecretRefs(rawRefs)
	if err != nil {
		return runtimeSecretMutationResponse{}, "", errRuntimeSecretMutationUnavailable
	}
	nextKeys := make(map[string]struct{}, len(previousRefs)+len(prepared.values))
	for key := range previousRefs {
		nextKeys[key] = struct{}{}
	}
	for key := range prepared.values {
		nextKeys[key] = struct{}{}
	}
	for _, key := range prepared.clearKey {
		delete(nextKeys, key)
	}
	publicRaw, err := owner.LoadEnvVars(tx.WithContext(ctx))
	if err != nil {
		return runtimeSecretMutationResponse{}, "", err
	}
	if len(runtimeEnvironmentKeyConflicts(publicRaw, nextKeys)) > 0 {
		return runtimeSecretMutationResponse{}, "", errRuntimeEnvironmentKeyConflict
	}

	nextRefs := copyStringMap(previousRefs)
	for key, value := range prepared.values {
		ref, err := h.secrets.StoreContextWithDB(ctx, tx, value, user.ID, owner.ResourcePrefix+":"+key)
		if err != nil {
			return runtimeSecretMutationResponse{}, "", errRuntimeSecretMutationUnavailable
		}
		nextRefs[key] = ref
	}
	clearedKeys := make([]string, 0, len(prepared.clearKey))
	for _, key := range prepared.clearKey {
		if _, exists := nextRefs[key]; !exists {
			continue
		}
		delete(nextRefs, key)
		clearedKeys = append(clearedKeys, key)
	}
	encoded := owner.EncodeRefs(nextRefs)
	if len(prepared.values) > 0 || len(clearedKeys) > 0 {
		if err := owner.SaveRefs(tx.WithContext(ctx), encoded); err != nil {
			return runtimeSecretMutationResponse{}, "", err
		}
		if err := h.deleteSupersededRuntimeSecrets(ctx, tx, owner.ResourcePrefix, previousRefs, nextRefs); err != nil {
			return runtimeSecretMutationResponse{}, "", err
		}
		// 审计只记录密钥名称与操作类型，永不记录值。
		metadata, err := json.Marshal(map[string][]string{
			"configured": append([]string{}, prepared.configuredKey...),
			"generated":  append([]string{}, prepared.generatedKey...),
			"cleared":    clearedKeys,
		})
		if err != nil {
			return runtimeSecretMutationResponse{}, "", err
		}
		metadataText := string(metadata)
		if err := tx.WithContext(ctx).Create(&model.AuditLog{
			ID:        id.New("aud"),
			UserID:    strings.TrimSpace(user.ID),
			Action:    owner.AuditAction,
			Resource:  owner.ResourceID,
			Success:   true,
			Message:   "runtime secret state updated",
			Metadata:  &metadataText,
			CreatedAt: time.Now(),
		}).Error; err != nil {
			return runtimeSecretMutationResponse{}, "", err
		}
	}

	keys := make([]string, 0, len(nextRefs))
	for key, ref := range nextRefs {
		if isBuildEnvKey(key) && strings.TrimSpace(ref) != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return runtimeSecretMutationResponse{
		ConfiguredKeys:       prepared.configuredKey,
		GeneratedKeys:        prepared.generatedKey,
		ClearedKeys:          clearedKeys,
		EnvironmentVariables: secretEnvironmentVariables(keys),
	}, encoded, nil
}

// runtimeEnvironmentKeyConflicts 返回同时存在于普通配置与加密配置中的名称。
func runtimeEnvironmentKeyConflicts(publicRaw string, secretKeys map[string]struct{}) []string {
	publicValues, err := runtimeconfig.DecodeKeyValue(publicRaw)
	if err != nil {
		return nil
	}
	conflicts := make([]string, 0)
	for key := range publicValues {
		if _, exists := secretKeys[key]; exists {
			conflicts = append(conflicts, key)
		}
	}
	sort.Strings(conflicts)
	return conflicts
}

func runtimeSecretMutationInputFromRequest(ctx *gin.Context, request runtimeSecretMutationRequest) (runtimeSecretMutationInput, bool) {
	if len(request.Items) == 0 || len(request.Items) > maxRuntimeEnvironmentVariables {
		writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_items_invalid", "运行时密钥操作数量无效")
		return runtimeSecretMutationInput{}, false
	}
	input := runtimeSecretMutationInput{
		Values:   map[string]string{},
		Generate: map[string]runtimeSecretGeneration{},
	}
	seen := make(map[string]struct{}, len(request.Items))
	for _, item := range request.Items {
		key := strings.TrimSpace(item.Key)
		if strings.TrimSpace(item.ValueMode) != runtimeEnvironmentValueModeSecret {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.runtime_environment_value_mode_invalid", "运行时密钥必须使用 secret 类型")
			return runtimeSecretMutationInput{}, false
		}
		if _, duplicate := seen[key]; duplicate {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "同一密钥不能重复提交")
			return runtimeSecretMutationInput{}, false
		}
		seen[key] = struct{}{}
		switch strings.TrimSpace(item.Operation) {
		case "set":
			if utf8.RuneCountInString(item.Value) > maxRuntimeEnvironmentValueLength {
				writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_value_too_long", "运行时密钥值过长")
				return runtimeSecretMutationInput{}, false
			}
			if item.Generation != nil {
				writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "设置密钥时不能包含生成参数")
				return runtimeSecretMutationInput{}, false
			}
			input.Values[key] = item.Value
		case "generate":
			if strings.TrimSpace(item.Value) != "" {
				writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "生成密钥时不能同时提交明文值")
				return runtimeSecretMutationInput{}, false
			}
			generation := runtimeSecretGeneration{}
			if item.Generation != nil {
				generation = *item.Generation
			}
			input.Generate[key] = generation
		case "clear":
			if strings.TrimSpace(item.Value) != "" || item.Generation != nil {
				writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "清除密钥时不能包含明文值或生成参数")
				return runtimeSecretMutationInput{}, false
			}
			input.Clear = append(input.Clear, key)
		default:
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_operation_invalid", "运行时密钥操作无效")
			return runtimeSecretMutationInput{}, false
		}
	}
	return input, true
}

func secretEnvironmentVariables(keys []string) []runtimeEnvironmentVariableResponse {
	items := make([]runtimeEnvironmentVariableResponse, 0, len(keys))
	for _, key := range keys {
		items = append(items, runtimeEnvironmentVariableResponse{Key: key, ValueMode: runtimeEnvironmentValueModeSecret, Configured: true})
	}
	return items
}

func decodeRuntimeSecretRefs(raw string) (map[string]string, error) {
	refs := map[string]string{}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return refs, nil
	}
	if err := json.Unmarshal([]byte(trimmed), &refs); err != nil {
		return nil, err
	}
	return refs, nil
}

func (h *Handlers) deleteSupersededRuntimeSecrets(ctx context.Context, tx *gorm.DB, resourcePrefix string, previousRefs, nextRefs map[string]string) error {
	retained := make(map[string]struct{}, len(nextRefs))
	for _, ref := range nextRefs {
		retained[strings.TrimSpace(ref)] = struct{}{}
	}
	for key, ref := range previousRefs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		if _, stillRetained := retained[ref]; stillRetained {
			continue
		}
		if err := h.secrets.DeleteRefContextWithDB(ctx, tx, ref, resourcePrefix+":"+key); err != nil {
			return err
		}
	}
	return nil
}

func writeRuntimeSecretMutationError(ctx *gin.Context, ownerType string, err error) {
	if errors.Is(err, errRuntimeEnvironmentKeyConflict) {
		writeRuntimeEnvironmentKeyConflict(ctx)
		return
	}
	telemetry.LogError(ctx.Request.Context(), "Runtime secret mutation failed",
		"runtime_secret.mutation.failed", "runtime_secret.mutate",
		"database.secret_write.failed", err,
		slog.String("resource.type", ownerType))
	telemetry.MarkHTTPErrorLogged(ctx)
	writeErrorCode(ctx, http.StatusInternalServerError, "deployment.secret_store_unavailable", "密钥保存失败")
}

func validateRuntimeSecretMutation(ctx *gin.Context, input *runtimeSecretMutationInput) bool {
	for key := range input.Values {
		if !isBuildEnvKey(key) {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_key_invalid", "密钥字段名无效")
			return false
		}
		if _, exists := input.Generate[key]; exists {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "同一密钥不能同时填写和生成")
			return false
		}
	}
	for key, generation := range input.Generate {
		if !isBuildEnvKey(key) {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_key_invalid", "密钥字段名无效")
			return false
		}
		if generation.Length == 0 {
			generation.Length = 32
			input.Generate[key] = generation
		}
		if strings.TrimSpace(generation.Encoding) == "" {
			generation.Encoding = "base64"
			input.Generate[key] = generation
		}
		if err := secret.ValidateGeneration(generation.Length, generation.Encoding); err != nil {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_generation_invalid", "密钥生成参数无效")
			return false
		}
	}
	for _, rawKey := range input.Clear {
		key := strings.TrimSpace(rawKey)
		if !isBuildEnvKey(key) {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_key_invalid", "密钥字段名无效")
			return false
		}
		if _, exists := input.Values[key]; exists {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "同一密钥不能同时设置和清除")
			return false
		}
		if _, exists := input.Generate[key]; exists {
			writeErrorCode(ctx, http.StatusBadRequest, "deployment.secret_update_conflict", "同一密钥不能同时生成和清除")
			return false
		}
	}
	return true
}
