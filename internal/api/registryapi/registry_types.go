package registryapi

import (
	"context"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/model"
	"github.com/LiteyukiStudio/devops/internal/secret"
)

func registryResponses(registries []model.ArtifactRegistry) []artifactRegistryOutput {
	result := make([]artifactRegistryOutput, 0, len(registries))
	for _, registry := range registries {
		result = append(result, registryResponse(registry))
	}
	return result
}

func (h *Handler) registryResponsesForUser(user model.User, registries []model.ArtifactRegistry, ctx context.Context) ([]artifactRegistryOutput, error) {
	result := make([]artifactRegistryOutput, 0, len(registries))
	for _, registry := range registries {
		if normalizeRegistryScope(registry.Scope) == "project" {
			registry.ProjectIDs = h.host.ScopedResourceProjectIDs(scopedResourceArtifactRegistry, registry.ID, ctx)
		}
		registry.DefaultProjectIDs = h.host.ScopedResourceDefaultProjectIDMap(scopedResourceArtifactRegistry, []string{registry.ID}, ctx)[registry.ID]
		response := registryResponse(registry)
		canInspect, err := h.host.CanInspectScopedResourceConfigByID(user, registry.Scope, registry.OwnerRef, scopedResourceArtifactRegistry, registry.ID, ctx)
		if err != nil {
			return nil, err
		}
		if !canInspect {
			response.Endpoint = ""
			response.Namespace = ""
			response.Capabilities = []string{}
		}
		canManage, err := h.canManageScopedResourceWithProjects(ctx, user, registry.Scope, registry.OwnerRef, jsonList(registry.ProjectIDs))
		if err != nil {
			return nil, err
		}
		response.CanManage = canManage
		result = append(result, response)
	}
	return result, nil
}

func registryResponseWithManage(registry model.ArtifactRegistry, canManage bool) artifactRegistryOutput {
	out := registryResponse(registry)
	out.CanManage = canManage
	return out
}

func registryResponse(registry model.ArtifactRegistry) artifactRegistryOutput {
	return artifactRegistryOutput{
		ID:                registry.ID,
		Name:              registry.Name,
		Provider:          registry.Provider,
		Endpoint:          registry.Endpoint,
		Namespace:         registry.Namespace,
		Scope:             registry.Scope,
		OwnerRef:          registry.OwnerRef,
		ProjectIDs:        jsonList(registry.ProjectIDs),
		DefaultProjectIDs: jsonList(registry.DefaultProjectIDs),
		CredentialSet:     registry.CredentialRef != "",
		IsDefault:         registry.IsDefault || len(registry.DefaultProjectIDs) > 0,
		Capabilities:      jsonList(splitCSV(registry.Capabilities)),
		Status:            registry.Status,
		ObservationCode:   registry.ObservationCode,
		LastCheckedAt:     registry.LastCheckedAt,
		CreatedBy:         registry.CreatedBy,
		CreatedAt:         registry.CreatedAt,
	}
}

func (h *Handler) credentialResponsesForUser(user model.User, credentials []model.RegistryCredential, ctx context.Context) ([]registryCredentialOutput, error) {
	result := make([]registryCredentialOutput, 0, len(credentials))
	for _, credential := range credentials {
		canManage, err := h.canManageScopedResourceWithProjects(ctx, user, credential.Scope, credential.OwnerRef, jsonList(credential.ProjectIDs))
		if err != nil {
			return nil, err
		}
		out := credentialResponse(credential)
		out.CanManage = canManage
		result = append(result, out)
	}
	return result, nil
}

func credentialResponseWithManage(credential model.RegistryCredential, canManage bool) registryCredentialOutput {
	out := credentialResponse(credential)
	out.CanManage = canManage
	return out
}

func credentialResponse(credential model.RegistryCredential) registryCredentialOutput {
	return registryCredentialOutput{
		ID:                 credential.ID,
		RegistryID:         credential.RegistryID,
		Name:               credential.Name,
		Username:           credential.Username,
		Usage:              credential.Usage,
		Scope:              credential.Scope,
		OwnerRef:           credential.OwnerRef,
		ProjectIDs:         jsonList(credential.ProjectIDs),
		RepositoryTemplate: normalizeImageRepositoryTemplate(credential.RepositoryTemplate),
		TagTemplate:        normalizeImageTagTemplate(credential.TagTemplate),
		PasswordSet:        secret.HasValue(credential.PasswordRef),
		TokenSet:           secret.HasValue(credential.TokenRef),
		CreatedAt:          credential.CreatedAt,
	}
}

func normalizeRegistryProvider(value string) string {
	provider := strings.ToLower(strings.TrimSpace(value))
	switch provider {
	case "":
		return "harbor"
	case "harbor", "dockerhub", "gitea-registry", "generic-oci":
		return provider
	case "generic", "oci", "docker-registry", "registry":
		return "generic-oci"
	default:
		return "generic-oci"
	}
}

func normalizeRegistryScope(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "project", "user":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "global"
	}
}

func normalizeCredentialUsage(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "push", "pull":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "push-pull"
	}
}

func normalizeImageSourceType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "build":
		return "build"
	default:
		return "manual-image"
	}
}

func normalizeScanStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "pending", "scanning", "passed", "failed":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "unknown"
	}
}

func imageReference(registry model.ArtifactRegistry, repository, tag, digest string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(strings.TrimRight(registry.Endpoint, "/"), "https://"), "http://")
	base := strings.Join([]string{host, strings.Trim(repository, "/")}, "/")
	if digest != "" {
		return base + "@" + digest
	}
	return base + ":" + fallback(tag, "latest")
}

type artifactRegistryInput struct {
	Name         string   `json:"name" binding:"required"`
	Provider     string   `json:"provider"`
	Endpoint     string   `json:"endpoint" binding:"required"`
	Namespace    string   `json:"namespace"`
	Scope        string   `json:"scope"`
	OwnerRef     string   `json:"ownerRef"`
	ProjectIDs   []string `json:"projectIds"`
	Capabilities []string `json:"capabilities"`
	IsDefault    bool     `json:"isDefault"`
}

type artifactRegistryOutput struct {
	CreatedAt         time.Time  `json:"createdAt"`
	LastCheckedAt     *time.Time `json:"lastCheckedAt"`
	ID                string     `json:"id"`
	Name              string     `json:"name"`
	Provider          string     `json:"provider"`
	Endpoint          string     `json:"endpoint"`
	Namespace         string     `json:"namespace"`
	Scope             string     `json:"scope"`
	OwnerRef          string     `json:"ownerRef"`
	Status            string     `json:"status"`
	ObservationCode   string     `json:"observationCode"`
	CreatedBy         string     `json:"createdBy"`
	ProjectIDs        []string   `json:"projectIds"`
	DefaultProjectIDs []string   `json:"defaultProjectIds"`
	Capabilities      []string   `json:"capabilities"`
	CredentialSet     bool       `json:"credentialSet"`
	IsDefault         bool       `json:"isDefault"`
	CanManage         bool       `json:"canManage"`
}

type registryCredentialInput struct {
	Name               string   `json:"name"`
	Username           string   `json:"username"`
	Password           string   `json:"password"`
	Token              string   `json:"token"`
	Usage              string   `json:"usage"`
	Scope              string   `json:"scope"`
	RepositoryTemplate string   `json:"repositoryTemplate"`
	TagTemplate        string   `json:"tagTemplate"`
	ProjectIDs         []string `json:"projectIds"`
}

type registryCredentialOutput struct {
	CreatedAt          time.Time `json:"createdAt"`
	ID                 string    `json:"id"`
	RegistryID         string    `json:"registryId"`
	Name               string    `json:"name"`
	Username           string    `json:"username"`
	Usage              string    `json:"usage"`
	Scope              string    `json:"scope"`
	OwnerRef           string    `json:"ownerRef"`
	RepositoryTemplate string    `json:"repositoryTemplate"`
	TagTemplate        string    `json:"tagTemplate"`
	ProjectIDs         []string  `json:"projectIds"`
	PasswordSet        bool      `json:"passwordSet"`
	TokenSet           bool      `json:"tokenSet"`
	CanManage          bool      `json:"canManage"`
}

type registryImageTemplateDefaultOutput struct {
	TargetImageRef   string `json:"targetImageRef"`
	TargetRepository string `json:"targetRepository"`
	TargetTag        string `json:"targetTag"`
}

type containerImageInput struct {
	ProjectID     string `json:"projectId"`
	ApplicationID string `json:"applicationId"`
	RegistryID    string `json:"registryId" binding:"required"`
	Repository    string `json:"repository" binding:"required"`
	Tag           string `json:"tag"`
	Digest        string `json:"digest"`
	SourceCommit  string `json:"sourceCommit"`
	BuildRunID    string `json:"buildRunId"`
	SourceType    string `json:"sourceType"`
	ScanStatus    string `json:"scanStatus"`
}

type registryTestResult struct {
	Message    string `json:"message"`
	Endpoint   string `json:"endpoint"`
	StatusCode int    `json:"statusCode"`
	Success    bool   `json:"success"`
}
