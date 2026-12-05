package registryapi

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/observation"
	registryprovider "github.com/LiteyukiStudio/devops/internal/provider/registry"
	"github.com/LiteyukiStudio/devops/internal/security"
)

const registryObservationTimeout = 4 * time.Second

func (h *Handler) observeArtifactRegistries(parent context.Context, user model.User, registries []model.ArtifactRegistry) {
	if len(registries) == 0 {
		return
	}

	// 单次请求内预先批量加载可见凭据与出口策略，消除并发探活时的重复 DB 查询。
	credentialsByRegistry := h.preloadRegistryCredentialsForUser(parent, user, registries)
	var (
		userPolicyLoaded  bool
		userPolicy        security.EgressPolicy
		adminPolicyLoaded bool
		adminPolicy       security.EgressPolicy
	)
	for _, registry := range registries {
		if strings.TrimSpace(registry.Endpoint) == "" {
			continue
		}
		if normalizeRegistryScope(registry.Scope) == "global" {
			if !adminPolicyLoaded {
				adminPolicy = h.host.EgressPolicyForUser(model.User{ID: user.ID, Role: authz.PlatformRoleAdmin}, parent)
				adminPolicyLoaded = true
			}
		} else if !userPolicyLoaded {
			userPolicy = h.host.EgressPolicyForUser(user, parent)
			userPolicyLoaded = true
		}
	}

	var wg sync.WaitGroup
	limit := make(chan struct{}, 6)
	for index := range registries {
		wg.Add(1)
		go func(registry *model.ArtifactRegistry) {
			defer wg.Done()
			select {
			case limit <- struct{}{}:
				defer func() { <-limit }()
			case <-parent.Done():
				observedAt := time.Now().UTC()
				registry.LastCheckedAt = &observedAt
				registry.Status = observation.StatusUnavailable
				registry.ObservationCode = "registry.upstream_unavailable"
				return
			}
			policy := userPolicy
			if normalizeRegistryScope(registry.Scope) == "global" {
				policy = adminPolicy
			}
			h.observeArtifactRegistryWith(parent, registry, policy, credentialsByRegistry[registry.ID])
		}(&registries[index])
	}
	wg.Wait()
}

func (h *Handler) preloadRegistryCredentialsForUser(ctx context.Context, user model.User, registries []model.ArtifactRegistry) map[string]registryprovider.Credential {
	result := make(map[string]registryprovider.Credential, len(registries))
	registryIDs := make([]string, 0, len(registries))
	seen := make(map[string]struct{}, len(registries))
	for _, registry := range registries {
		if strings.TrimSpace(registry.Endpoint) == "" || registry.ID == "" {
			continue
		}
		if _, ok := seen[registry.ID]; ok {
			continue
		}
		seen[registry.ID] = struct{}{}
		registryIDs = append(registryIDs, registry.ID)
	}
	if len(registryIDs) == 0 {
		return result
	}

	var credentials []model.RegistryCredential
	query := h.host.ApplyScopedResourceVisibilityForUser(h.host.DBWithContext(ctx).Model(&model.RegistryCredential{}), scopedResourceRegistryCredential, user, ctx)
	if err := query.Where("registry_id in ?", registryIDs).
		Order("case scope when 'user' then 0 when 'project' then 1 else 2 end, created_at desc").
		Find(&credentials).Error; err != nil {
		return result
	}

	byRegistry := make(map[string][]model.RegistryCredential, len(registryIDs))
	for _, credential := range credentials {
		byRegistry[credential.RegistryID] = append(byRegistry[credential.RegistryID], credential)
	}

	resolvedSecrets := make(map[string]string)
	resolveSecret := func(ref string) string {
		if strings.TrimSpace(ref) == "" {
			return ""
		}
		if value, ok := resolvedSecrets[ref]; ok {
			return value
		}
		value := h.host.ResolveSecret(ctx, ref)
		resolvedSecrets[ref] = value
		return value
	}

	for _, registry := range registries {
		if _, already := result[registry.ID]; already {
			continue
		}
		candidates := byRegistry[registry.ID]
		if len(candidates) == 0 {
			continue
		}
		selected := candidates[0]
		if registry.CredentialRef != "" {
			for _, candidate := range candidates {
				if candidate.ID == registry.CredentialRef {
					selected = candidate
					break
				}
			}
		}
		secretValue := resolveSecret(selected.TokenRef)
		if secretValue == "" {
			secretValue = resolveSecret(selected.PasswordRef)
		}
		result[registry.ID] = registryprovider.Credential{
			Username: selected.Username,
			Secret:   secretValue,
		}
	}
	return result
}

func (h *Handler) observeArtifactRegistry(parent context.Context, user model.User, registry *model.ArtifactRegistry) {
	if registry == nil {
		return
	}
	if strings.TrimSpace(registry.Endpoint) == "" {
		observedAt := time.Now().UTC()
		registry.LastCheckedAt = &observedAt
		registry.Status = observation.StatusNotConfigured
		registry.ObservationCode = "registry.endpoint_missing"
		return
	}
	credentialInput := h.registryCredentialInput(parent, user, *registry)
	policy := h.egressPolicyForRegistry(user, *registry, parent)
	h.observeArtifactRegistryWith(parent, registry, policy, credentialInput)
}

func (h *Handler) observeArtifactRegistryWith(parent context.Context, registry *model.ArtifactRegistry, policy security.EgressPolicy, credentialInput registryprovider.Credential) {
	observedAt := time.Now().UTC()
	registry.LastCheckedAt = &observedAt
	if strings.TrimSpace(registry.Endpoint) == "" {
		registry.Status = observation.StatusNotConfigured
		registry.ObservationCode = "registry.endpoint_missing"
		return
	}

	ctx, cancel := context.WithTimeout(parent, registryObservationTimeout)
	defer cancel()
	result := registryprovider.Ping(ctx, registry.Endpoint, policy, credentialInput)
	if result.Success {
		registry.Status = observation.StatusReady
		registry.ObservationCode = ""
		return
	}
	if ctx.Err() != nil || result.StatusCode == 0 {
		registry.Status = observation.StatusUnavailable
		registry.ObservationCode = "registry.upstream_unavailable"
		return
	}
	registry.Status = observation.StatusDegraded
	registry.ObservationCode = "registry.health_check_failed"
}
