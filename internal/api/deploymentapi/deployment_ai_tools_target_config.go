package deploymentapi

import (
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/api/runtimeapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/runtimeconfig"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"gorm.io/gorm"
)

// --- Tool 6: delivery_configure_target_config ---

type aiEnvKeyValueInput struct {
	Key   string `json:"key" required:"true" desc:"变量名称（匹配 ^[A-Za-z_][A-Za-z0-9_]*$）"`
	Value string `json:"value" required:"true" desc:"变量明文值"`
}

type aiRuntimeSecretActionInput struct {
	Length    *int   `json:"length,omitempty" min:"8" max:"256" default:"32" desc:"随机生成长度（8..256，默认 32，仅 operation=generate）"`
	Key       string `json:"key" required:"true" desc:"加密环境变量名称（匹配 ^[A-Za-z_][A-Za-z0-9_]*$）"`
	Operation string `json:"operation,omitempty" enum:"set|generate|clear" default:"set" desc:"密钥操作：set（默认，必填非空 value）、generate（服务端随机生成）、clear（清除）"`
	Value     string `json:"value,omitempty" sensitive:"true" desc:"密钥明文值（operation=set 时必填非空）"`
	Encoding  string `json:"encoding,omitempty" enum:"base64|hex|alphanumeric|numeric" default:"base64" desc:"随机生成编码格式（仅 operation=generate）"`
}

type aiConfigFileInput struct {
	Path    string `json:"path" required:"true" desc:"容器内非根绝对挂载路径（如 /etc/app/config.yaml）"`
	Content string `json:"content" required:"true" desc:"明文文件内容"`
}

type aiSecretFileActionInput struct {
	Path      string `json:"path" required:"true" desc:"容器内非根绝对挂载路径（如 /etc/app/tls.key）"`
	Operation string `json:"operation,omitempty" enum:"set|clear" default:"set" desc:"加密文件操作：set（默认，必填非空 content）或 clear（清除）"`
	Content   string `json:"content,omitempty" sensitive:"true" desc:"加密文件内容（operation=set 时必填非空）"`
}

type aiConfigSetBindingInput struct {
	RefreshSnapshot *bool  `json:"refreshSnapshot,omitempty" desc:"snapshot 模式下是否立即从配置集重新抓取最新快照"`
	ConfigSet       string `json:"configSet" required:"true" desc:"项目运行配置集 ID（prcs_xxx）或唯一名称"`
	Mode            string `json:"mode,omitempty" enum:"live|snapshot" default:"live" desc:"引用模式：live（实时跟随）或 snapshot（固化快照）"`
}

type deliveryConfigureTargetConfigInput struct {
	Project               string                       `json:"project" required:"true" desc:"项目 ID（prj_xxx）或唯一标识（identifier）"`
	Application           string                       `json:"application" required:"true" desc:"应用 ID（app_xxx）、唯一标识或唯一名称"`
	Target                string                       `json:"target" required:"true" desc:"部署目标 ID（dplt_xxx）、stage 或同应用唯一名称"`
	SetPublicEnv          []aiEnvKeyValueInput         `json:"setPublicEnv,omitempty" desc:"新增或更新普通环境变量"`
	RemovePublicEnvKeys   []string                     `json:"removePublicEnvKeys,omitempty" desc:"删除指定普通环境变量"`
	SecretActions         []aiRuntimeSecretActionInput `json:"secretActions,omitempty" desc:"单键写入/随机生成/清除加密环境变量"`
	UpsertConfigFiles     []aiConfigFileInput          `json:"upsertConfigFiles,omitempty" desc:"按非根绝对路径新增或更新明文挂载文件"`
	RemoveConfigFilePaths []string                     `json:"removeConfigFilePaths,omitempty" desc:"按绝对路径删除明文挂载文件"`
	SecretFileActions     []aiSecretFileActionInput    `json:"secretFileActions,omitempty" desc:"按非根绝对路径写入或清除加密挂载文件"`
	UpsertConfigSets      []aiConfigSetBindingInput    `json:"upsertConfigSets,omitempty" desc:"绑定或更新项目共享运行配置集"`
	DetachConfigSets      []string                     `json:"detachConfigSets,omitempty" desc:"解绑指定项目运行配置集（ID 或名称）"`
}

type deliveryConfigureTargetConfigOutput struct {
	ID                 string                     `json:"id"`
	DeploymentTargetID string                     `json:"deploymentTargetId"`
	ProjectID          string                     `json:"projectId"`
	ApplicationID      string                     `json:"applicationId"`
	Stage              string                     `json:"stage"`
	PublicEnv          map[string]string          `json:"publicEnv"`
	SecretKeys         []string                   `json:"secretKeys"`
	ConfigFiles        []runtimeConfigFileInput   `json:"configFiles"`
	SecretFilePaths    []string                   `json:"secretFilePaths"`
	ConfigSets         []aiTargetConfigSetRefView `json:"configSets"`
	RequiresRelease    bool                       `json:"requiresRelease"`
}

// ============================================================================
// Tool 6 Implementation: delivery_configure_target_config
// ============================================================================

type preparedTargetConfigPlan struct {
	nextPublicEnv        map[string]string
	secretFilesSetMap    map[string]string // path -> plaintext content to encrypt in tx
	app                  model.Application
	encodedEnvVars       string
	encodedConfigFiles   string
	encodedConfigRefs    string
	user                 model.User
	secretMutation       runtimeapi.RuntimeSecretMutationInput
	nextConfigFiles      []runtimeConfigFileInput
	secretFilesClearList []string // normalized paths to remove & delete refs in tx
	nextConfigRefs       []model.DeploymentRuntimeConfigRef
	changes              []aitool.PreviewChange
	sensitiveKeys        []string
	project              model.Project
	existing             model.DeploymentTarget
}

func (h *Handler) prepareTargetConfigPlan(tc *aitool.ToolContext, in deliveryConfigureTargetConfigInput) (preparedTargetConfigPlan, error) {
	user, project, app, existing, db, err := h.resolveAIMutableTarget(tc, in.Project, in.Application, in.Target, authz.ActionDeploymentUpdate, "", "")
	if err != nil {
		return preparedTargetConfigPlan{}, err
	}

	var (
		changes       []aitool.PreviewChange
		sensitiveKeys []string
	)

	// 1. Public Env patch
	nextPublicEnv := runtimeConfigMap(existing.EnvVars)
	if nextPublicEnv == nil {
		nextPublicEnv = map[string]string{}
	}
	removeEnvSet := map[string]bool{}
	for _, rawKey := range in.RemovePublicEnvKeys {
		k := strings.TrimSpace(rawKey)
		if k == "" {
			continue
		}
		removeEnvSet[k] = true
		if oldVal, existed := nextPublicEnv[k]; existed {
			delete(nextPublicEnv, k)
			changes = append(changes, aitool.PreviewChange{Field: "publicEnv." + k, Before: oldVal, Action: "remove"})
		}
	}
	seenSetEnv := map[string]bool{}
	for _, item := range in.SetPublicEnv {
		k := strings.TrimSpace(item.Key)
		if !isBuildEnvKey(k) {
			return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.runtime_environment_key_invalid", fmt.Sprintf("invalid environment variable key %q (must match ^[A-Za-z_][A-Za-z0-9_]*$)", k))
		}
		if removeEnvSet[k] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("public env key %q cannot be both set and removed", k))
		}
		if seenSetEnv[k] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("duplicate key %q in setPublicEnv", k))
		}
		if utf8.RuneCountInString(item.Value) > runtimeapi.MaxRuntimeEnvironmentValueLength {
			return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.runtime_environment_value_too_long", fmt.Sprintf("public env %q value exceeds maximum length", k))
		}
		seenSetEnv[k] = true
		oldVal, hadOld := nextPublicEnv[k]
		nextPublicEnv[k] = item.Value
		action := "set"
		var before any
		if hadOld {
			before = oldVal
			action = "update"
		}
		changes = append(changes, aitool.PreviewChange{Field: "publicEnv." + k, Before: before, After: item.Value, Action: action})
	}
	if len(nextPublicEnv) > runtimeapi.MaxRuntimeEnvironmentVariables {
		return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.runtime_environment_limit_exceeded", "too many runtime environment variables")
	}
	encodedEnvVars, err := runtimeconfig.EncodeKeyValue(nextPublicEnv)
	if err != nil {
		return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.runtime_config_invalid", err.Error())
	}

	// 2. Secret Actions patch
	secretMut := runtimeapi.RuntimeSecretMutationInput{
		Values:   map[string]string{},
		Generate: map[string]runtimeapi.RuntimeSecretGeneration{},
	}
	existingSecretRefs := decodeSecretRefs(existing.SecretRefs)
	nextSecretKeySet := make(map[string]struct{}, len(existingSecretRefs)+len(in.SecretActions))
	for k, ref := range existingSecretRefs {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(ref) != "" {
			nextSecretKeySet[strings.TrimSpace(k)] = struct{}{}
		}
	}

	inboundSecretUsages, err := inboundServiceBindingSecretUsages(db, project.ID, existing.ID)
	if err != nil {
		return preparedTargetConfigPlan{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}

	seenSecretAction := map[string]bool{}
	for _, sa := range in.SecretActions {
		k := strings.TrimSpace(sa.Key)
		if !isBuildEnvKey(k) {
			return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_key_invalid", fmt.Sprintf("invalid secret key %q", k))
		}
		if seenSecretAction[k] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_update_conflict", fmt.Sprintf("duplicate secret key %q in secretActions", k))
		}
		seenSecretAction[k] = true
		op := strings.ToLower(strings.TrimSpace(sa.Operation))
		if op == "" {
			op = "set"
		}
		switch op {
		case "set":
			if strings.TrimSpace(sa.Value) == "" {
				return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("secretActions[%s]: value must be non-empty when operation=set", k))
			}
			if utf8.RuneCountInString(sa.Value) > runtimeapi.MaxRuntimeEnvironmentValueLength {
				return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_value_too_long", fmt.Sprintf("secret %q value is too long", k))
			}
			secretMut.Values[k] = sa.Value
			nextSecretKeySet[k] = struct{}{}
			sensitiveKeys = append(sensitiveKeys, k)
			changes = append(changes, aitool.PreviewChange{Field: "secret." + k, Action: "set"})
		case "generate":
			if strings.TrimSpace(sa.Value) != "" {
				return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_update_conflict", fmt.Sprintf("secretActions[%s]: cannot specify value when operation=generate", k))
			}
			gen := runtimeapi.RuntimeSecretGeneration{
				Length:   intVal(sa.Length, 32),
				Encoding: fallback(strings.TrimSpace(sa.Encoding), "base64"),
			}
			if vErr := secret.ValidateGeneration(gen.Length, gen.Encoding); vErr != nil {
				return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_generation_invalid", vErr.Error())
			}
			secretMut.Generate[k] = gen
			nextSecretKeySet[k] = struct{}{}
			sensitiveKeys = append(sensitiveKeys, k)
			changes = append(changes, aitool.PreviewChange{Field: "secret." + k, After: fmt.Sprintf("generated(%s,%d)", gen.Encoding, gen.Length), Action: "generate"})
		case "clear":
			if strings.TrimSpace(sa.Value) != "" || sa.Length != nil || strings.TrimSpace(sa.Encoding) != "" {
				return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_update_conflict", fmt.Sprintf("secretActions[%s]: clear cannot include value, length, or encoding", k))
			}
			if bindingIDs := inboundSecretUsages[k]; len(bindingIDs) > 0 {
				tErr := aitool.Conflict("service_binding.secret_in_use", fmt.Sprintf("secret %q is referenced by active inbound service binding(s): %s", k, strings.Join(bindingIDs, ", ")))
				tErr.Details = map[string]any{"secretKey": k, "dependentServiceBindingIds": bindingIDs}
				return preparedTargetConfigPlan{}, tErr
			}
			secretMut.Clear = append(secretMut.Clear, k)
			delete(nextSecretKeySet, k)
			sensitiveKeys = append(sensitiveKeys, k)
			changes = append(changes, aitool.PreviewChange{Field: "secret." + k, Action: "clear"})
		default:
			return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.secret_operation_invalid", fmt.Sprintf("unsupported secret operation %q", sa.Operation))
		}
	}

	// Bidirectional conflict check between public env and secret keys
	if conflicts := runtimeapi.RuntimeEnvironmentKeyConflicts(encodedEnvVars, nextSecretKeySet); len(conflicts) > 0 {
		return preparedTargetConfigPlan{}, aitool.NewErrorWithHint(
			http.StatusConflict,
			"deployment.runtime_environment_key_conflict",
			fmt.Sprintf("environment variable key(s) %v conflict between publicEnv and encrypted secrets", conflicts),
			"To convert a secret to plaintext, also pass `secretActions: [{key, operation: \"clear\"}]`; to convert plaintext to secret, also pass `removePublicEnvKeys`.",
		)
	}

	// 3. ConfigFiles patch
	configFileMap := map[string]string{}
	for _, f := range decodeConfigFilesList(existing.ConfigFiles) {
		configFileMap[f.Path] = f.Content
	}
	removedCfgPaths := map[string]bool{}
	for _, rawPath := range in.RemoveConfigFilePaths {
		scratchCtx, rec := newScratchGin(tc)
		cleaned, ok := normalizeRuntimeConfigFilePathInput(scratchCtx, rawPath)
		if !ok {
			return preparedTargetConfigPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "deployment.runtime_config_path_invalid", "invalid config file path")
		}
		removedCfgPaths[cleaned] = true
		if _, existed := configFileMap[cleaned]; existed {
			delete(configFileMap, cleaned)
			changes = append(changes, aitool.PreviewChange{Field: "configFile:" + cleaned, Action: "remove"})
		}
	}
	seenUpsertCfg := map[string]bool{}
	for _, item := range in.UpsertConfigFiles {
		scratchCtx, rec := newScratchGin(tc)
		cleaned, ok := normalizeRuntimeConfigFilePathInput(scratchCtx, item.Path)
		if !ok {
			return preparedTargetConfigPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "deployment.runtime_config_path_invalid", "invalid config file path")
		}
		if removedCfgPaths[cleaned] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("configFile %q cannot be both upserted and removed", cleaned))
		}
		if seenUpsertCfg[cleaned] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.runtime_config_files_invalid", fmt.Sprintf("duplicate path %q in upsertConfigFiles", cleaned))
		}
		seenUpsertCfg[cleaned] = true
		_, hadOld := configFileMap[cleaned]
		configFileMap[cleaned] = item.Content
		action := "create"
		if hadOld {
			action = "update"
		}
		changes = append(changes, aitool.PreviewChange{Field: "configFile:" + cleaned, After: fmt.Sprintf("%d bytes", len(item.Content)), Action: action})
	}
	nextConfigFiles := make([]runtimeConfigFileInput, 0, len(configFileMap))
	nextConfigFilePaths := make([]string, 0, len(configFileMap))
	for p, c := range configFileMap {
		nextConfigFiles = append(nextConfigFiles, runtimeConfigFileInput{Path: p, Content: c})
		nextConfigFilePaths = append(nextConfigFilePaths, p)
	}
	encodedConfigFiles, err := encodeConfigFilesList(nextConfigFiles)
	if err != nil {
		return preparedTargetConfigPlan{}, aitool.BadRequest("deployment.runtime_config_files_invalid", err.Error())
	}

	// 4. SecretFiles patch
	existingSecretFiles := decodeSecretRefs(existing.SecretFiles)
	nextSecretFilePathSet := map[string]bool{}
	for p, ref := range existingSecretFiles {
		if strings.TrimSpace(p) != "" && strings.TrimSpace(ref) != "" {
			nextSecretFilePathSet[path.Clean(strings.TrimSpace(p))] = true
		}
	}
	secretFilesSetMap := map[string]string{}
	var secretFilesClearList []string
	seenSecretFile := map[string]bool{}
	for _, sf := range in.SecretFileActions {
		scratchCtx, rec := newScratchGin(tc)
		cleaned, ok := normalizeRuntimeConfigFilePathInput(scratchCtx, sf.Path)
		if !ok {
			return preparedTargetConfigPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "deployment.runtime_config_path_invalid", "invalid secret file path")
		}
		if seenSecretFile[cleaned] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("duplicate path %q in secretFileActions", cleaned))
		}
		seenSecretFile[cleaned] = true
		op := strings.ToLower(strings.TrimSpace(sf.Operation))
		if op == "" {
			op = "set"
		}
		switch op {
		case "set":
			if strings.TrimSpace(sf.Content) == "" {
				return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("secretFileActions[%s]: content must be non-empty when operation=set", cleaned))
			}
			secretFilesSetMap[cleaned] = sf.Content
			nextSecretFilePathSet[cleaned] = true
			sensitiveKeys = append(sensitiveKeys, cleaned)
			changes = append(changes, aitool.PreviewChange{Field: "secretFile:" + cleaned, Action: "set"})
		case "clear":
			if strings.TrimSpace(sf.Content) != "" {
				return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("secretFileActions[%s]: clear cannot include content", cleaned))
			}
			secretFilesClearList = append(secretFilesClearList, cleaned)
			delete(nextSecretFilePathSet, cleaned)
			sensitiveKeys = append(sensitiveKeys, cleaned)
			changes = append(changes, aitool.PreviewChange{Field: "secretFile:" + cleaned, Action: "clear"})
		default:
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("unsupported secretFileActions operation %q", sf.Operation))
		}
	}
	nextSecretFilePaths := make([]string, 0, len(nextSecretFilePathSet))
	for p := range nextSecretFilePathSet {
		nextSecretFilePaths = append(nextSecretFilePaths, p)
	}
	sort.Strings(nextSecretFilePaths)

	// 5. ConfigSets patch
	currentConfigRefs := model.DecodeDeploymentRuntimeConfigRefs(existing.RuntimeConfigRefs)
	detachSetIDs := map[string]bool{}
	for _, rawDetach := range in.DetachConfigSets {
		cs, csErr := resolveProjectConfigSet(db, project.ID, rawDetach)
		if csErr != nil {
			// Also allow detaching by exact raw SetID if the config set was deleted
			foundRaw := false
			for _, cr := range currentConfigRefs {
				if cr.SetID == strings.TrimSpace(rawDetach) {
					detachSetIDs[cr.SetID] = true
					foundRaw = true
					break
				}
			}
			if !foundRaw {
				return preparedTargetConfigPlan{}, csErr
			}
			continue
		}
		detachSetIDs[cs.ID] = true
	}

	now := time.Now()
	upsertedRefsByID := map[string]model.DeploymentRuntimeConfigRef{}
	var upsertOrder []string
	existingRefMap := map[string]model.DeploymentRuntimeConfigRef{}
	for _, cr := range currentConfigRefs {
		existingRefMap[cr.SetID] = cr
	}

	for _, ucs := range in.UpsertConfigSets {
		cs, csErr := resolveProjectConfigSet(db, project.ID, ucs.ConfigSet)
		if csErr != nil {
			return preparedTargetConfigPlan{}, csErr
		}
		if detachSetIDs[cs.ID] {
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("configSet %q cannot be both upserted and detached", cs.Name))
		}
		if _, dup := upsertedRefsByID[cs.ID]; dup {
			return preparedTargetConfigPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("duplicate configSet %q in upsertConfigSets", cs.Name))
		}
		prev, hadPrev := existingRefMap[cs.ID]
		modeStr := strings.TrimSpace(ucs.Mode)
		if modeStr == "" {
			if hadPrev {
				modeStr = prev.Mode
			} else {
				modeStr = model.RuntimeConfigRefModeLive
			}
		}
		mode := model.RuntimeConfigRefMode(modeStr)
		ref := model.DeploymentRuntimeConfigRef{SetID: cs.ID, Mode: mode}
		if mode == model.RuntimeConfigRefModeSnapshot {
			if hadPrev && prev.Snapshot != nil && !boolVal(ucs.RefreshSnapshot, false) {
				snap := *prev.Snapshot
				ref.Snapshot = &snap
			} else {
				snap := model.ProjectRuntimeConfigSetSnapshot(cs, now)
				ref.Snapshot = &snap
			}
		}
		upsertedRefsByID[cs.ID] = ref
		upsertOrder = append(upsertOrder, cs.ID)
		changes = append(changes, aitool.PreviewChange{Field: "configSet:" + cs.Name, After: mode, Action: "bind"})
	}

	var nextConfigRefs []model.DeploymentRuntimeConfigRef
	consumedRef := map[string]bool{}
	for _, cr := range currentConfigRefs {
		if detachSetIDs[cr.SetID] {
			changes = append(changes, aitool.PreviewChange{Field: "configSet:" + cr.SetID, Before: cr.Mode, Action: "detach"})
			continue
		}
		if up, ok := upsertedRefsByID[cr.SetID]; ok {
			nextConfigRefs = append(nextConfigRefs, up)
			consumedRef[cr.SetID] = true
		} else {
			nextConfigRefs = append(nextConfigRefs, cr)
		}
	}
	for _, idVal := range upsertOrder {
		if !consumedRef[idVal] {
			nextConfigRefs = append(nextConfigRefs, upsertedRefsByID[idVal])
		}
	}
	nextConfigRefs = model.NormalizeDeploymentRuntimeConfigRefs(nextConfigRefs)
	encodedConfigRefs := model.EncodeDeploymentRuntimeConfigRefs(nextConfigRefs)

	// 6. Validate effective files, ConfigSets, dataVolume mountPaths, and outbound ServiceBindings!
	mountsMap, mErr := h.deploymentTargetVolumeMountsByTarget(tc.Context(), []model.DeploymentTarget{existing})
	if mErr != nil {
		return preparedTargetConfigPlan{}, aitool.NewError(http.StatusInternalServerError, "database.query_failed", mErr.Error())
	}
	volMountPaths := activeVolumeMountPathsFromMounts(mountsMap[existing.ID])
	if err := validateTargetEffectiveFilesAndEnv(
		db,
		project.ID,
		existing.ID,
		nextPublicEnv,
		nextSecretKeySet,
		nextConfigFilePaths,
		nextSecretFilePaths,
		nextConfigRefs,
		volMountPaths,
	); err != nil {
		return preparedTargetConfigPlan{}, err
	}

	sort.Strings(sensitiveKeys)
	sensitiveKeys = slices.Compact(sensitiveKeys)

	return preparedTargetConfigPlan{
		user:                 user,
		project:              project,
		app:                  app,
		existing:             existing,
		nextPublicEnv:        nextPublicEnv,
		encodedEnvVars:       encodedEnvVars,
		secretMutation:       secretMut,
		nextConfigFiles:      nextConfigFiles,
		encodedConfigFiles:   encodedConfigFiles,
		secretFilesSetMap:    secretFilesSetMap,
		secretFilesClearList: secretFilesClearList,
		nextConfigRefs:       nextConfigRefs,
		encodedConfigRefs:    encodedConfigRefs,
		changes:              changes,
		sensitiveKeys:        sensitiveKeys,
	}, nil
}

func (h *Handler) previewDeliveryConfigureTargetConfig(tc *aitool.ToolContext, in deliveryConfigureTargetConfigInput) (*aitool.PreviewResult, error) {
	plan, err := h.prepareTargetConfigPlan(tc, in)
	if err != nil {
		return nil, err
	}
	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("增量更新部署目标 %s/%s 的运行配置与密钥", plan.app.Identifier, plan.existing.Stage),
			TargetResource: fmt.Sprintf("%s/%s", plan.app.Identifier, plan.existing.Stage),
			TargetID:       plan.existing.ID,
			ProjectID:      plan.project.ID,
			Changes:        plan.changes,
			SensitiveKeys:  plan.sensitiveKeys,
			Warnings:       []string{"Configuration and secret changes take effect on Kubernetes Pods after calling `delivery_deploy_target`."},
		},
	}, nil
}

func (h *Handler) executeDeliveryConfigureTargetConfig(tc *aitool.ToolContext, in deliveryConfigureTargetConfigInput) (deliveryConfigureTargetConfigOutput, error) {
	plan, err := h.prepareTargetConfigPlan(tc, in)
	if err != nil {
		return deliveryConfigureTargetConfigOutput{}, err
	}
	ctx := tc.Context()
	db := h.aiDB(tc)
	var updated model.DeploymentTarget

	txErr := db.Transaction(func(tx *gorm.DB) error {
		locked, err := h.lockMutableTargetTx(tx, plan.project.ID, plan.existing.ID)
		if err != nil {
			return err
		}

		// Handle secret files atomically with StoreContextWithDB + DeleteRefContextWithDB
		prevSecretFiles := decodeSecretRefs(locked.SecretFiles)
		nextSecretFiles := make(map[string]string, len(prevSecretFiles)+len(plan.secretFilesSetMap))
		for p, ref := range prevSecretFiles {
			if strings.TrimSpace(p) != "" && strings.TrimSpace(ref) != "" {
				nextSecretFiles[path.Clean(strings.TrimSpace(p))] = strings.TrimSpace(ref)
			}
		}
		for _, clearPath := range plan.secretFilesClearList {
			delete(nextSecretFiles, clearPath)
		}
		for filePath, content := range plan.secretFilesSetMap {
			ref, sErr := h.secrets.StoreContextWithDB(ctx, tx, content, plan.user.ID, "runtime_config:"+locked.ID+":file:"+filePath)
			if sErr != nil {
				return sErr
			}
			nextSecretFiles[filePath] = ref
		}

		// Delete superseded or cleared secret file refs
		retainedRefs := make(map[string]struct{}, len(nextSecretFiles))
		for _, ref := range nextSecretFiles {
			retainedRefs[ref] = struct{}{}
		}
		for p, oldRef := range prevSecretFiles {
			oldRef = strings.TrimSpace(oldRef)
			if oldRef == "" {
				continue
			}
			if _, keep := retainedRefs[oldRef]; !keep {
				if dErr := h.secrets.DeleteRefContextWithDB(ctx, tx, oldRef, "runtime_config:"+locked.ID+":file:"+path.Clean(strings.TrimSpace(p))); dErr != nil {
					return dErr
				}
			}
		}

		encodedSecretFiles := encodeStringMap(nextSecretFiles)

		// Re-validate under lock
		var mounts []model.DeploymentVolumeMount
		if err := tx.Where("project_id = ? AND deployment_target_id = ? AND activation_state <> ?",
			plan.project.ID, locked.ID, model.DeploymentVolumeActivationReleasePending).Find(&mounts).Error; err != nil {
			return err
		}
		var volPaths []string
		for _, m := range mounts {
			if mp := optionalStringValue(m.MountPath); mp != "" {
				volPaths = append(volPaths, mp)
			}
		}

		locked.EnvVars = plan.encodedEnvVars
		locked.ConfigFiles = plan.encodedConfigFiles
		locked.SecretFiles = encodedSecretFiles
		locked.RuntimeConfigRefs = plan.encodedConfigRefs
		if err := tx.Save(&locked).Error; err != nil {
			return err
		}

		// Apply runtime env secret mutations & enforce public/secret key non-intersection
		if err := h.applyRuntimeSecretsInTx(ctx, tx, plan.user, &locked, plan.secretMutation); err != nil {
			return err
		}

		if err := validateTargetEffectiveFilesAndEnvForTarget(tx, plan.project.ID, locked, volPaths); err != nil {
			return err
		}

		updated = locked
		return nil
	})
	if txErr != nil {
		if te, ok := aitool.AsToolError(txErr); ok {
			return deliveryConfigureTargetConfigOutput{}, te
		}
		var secretErr *deploymentTargetSecretError
		if errors.As(txErr, &secretErr) && runtimeapi.IsRuntimeEnvironmentKeyConflict(secretErr.err) {
			return deliveryConfigureTargetConfigOutput{}, aitool.Conflict("deployment.runtime_environment_key_conflict", "public environment variable conflicts with an encrypted secret key")
		}
		return deliveryConfigureTargetConfigOutput{}, aitool.NewError(http.StatusBadRequest, "deployment.runtime_config_update_failed", txErr.Error())
	}

	if len(plan.secretFilesSetMap) > 0 || len(plan.secretFilesClearList) > 0 {
		h.host.AuditWithContext(plan.user.ID, "deployment_target.secret_files_update", updated.ID, true, updated.Stage, ctx)
	}
	h.host.AuditWithContext(plan.user.ID, "deployment_target.config_update", updated.ID, true, updated.Stage, ctx)

	outConfigSets := make([]aiTargetConfigSetRefView, 0, len(plan.nextConfigRefs))
	for _, r := range plan.nextConfigRefs {
		item := aiTargetConfigSetRefView{SetID: r.SetID, Mode: model.RuntimeConfigRefMode(r.Mode)}
		if r.Snapshot != nil {
			item.Name = r.Snapshot.Name
			captured := r.Snapshot.CapturedAt
			item.SnapshotCapturedAt = &captured
		}
		outConfigSets = append(outConfigSets, item)
	}

	secretKeys := runtimeSecretKeys(updated.SecretRefs)
	if secretKeys == nil {
		secretKeys = []string{}
	}
	secretFilePaths := sortedSecretFilePaths(updated.SecretFiles)
	if secretFilePaths == nil {
		secretFilePaths = []string{}
	}

	return deliveryConfigureTargetConfigOutput{
		ID:                 updated.ID,
		DeploymentTargetID: updated.ID,
		ProjectID:          plan.project.ID,
		ApplicationID:      plan.app.ID,
		Stage:              updated.Stage,
		PublicEnv:          plan.nextPublicEnv,
		SecretKeys:         secretKeys,
		ConfigFiles:        plan.nextConfigFiles,
		SecretFilePaths:    secretFilePaths,
		ConfigSets:         outConfigSets,
		RequiresRelease:    true,
	}, nil
}
