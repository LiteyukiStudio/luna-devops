package deploymentapi

import (
	"context"
	"github.com/LiteyukiStudio/devops/internal/api/apihost"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/LiteyukiStudio/devops/internal/aiagent"
	"github.com/LiteyukiStudio/devops/internal/api/applicationapi"
	"github.com/LiteyukiStudio/devops/internal/api/buildapi"
	"github.com/LiteyukiStudio/devops/internal/api/projectapi"
	runtimeapi "github.com/LiteyukiStudio/devops/internal/api/runtimeapi"
	transportapi "github.com/LiteyukiStudio/devops/internal/api/transport"
	"github.com/LiteyukiStudio/devops/internal/api/volumeapi"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	gitprovider "github.com/LiteyukiStudio/devops/internal/provider/git"
	kubeprovider "github.com/LiteyukiStudio/devops/internal/provider/kubernetes"
	registryprovider "github.com/LiteyukiStudio/devops/internal/provider/registry"
	"github.com/LiteyukiStudio/devops/internal/resourceidentifier"
	"github.com/LiteyukiStudio/devops/internal/secret"
	"github.com/LiteyukiStudio/devops/internal/security"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Host exposes the cross-domain capabilities needed by deployment and release
// HTTP handlers without introducing a dependency on the root api package.
type Host interface {
	apihost.ProjectAuth
	apihost.ResourceDelete
	DBFor(ctx *gin.Context) *gorm.DB
	DBWithContext(ctx context.Context) *gorm.DB
	SecretStore() secret.Store
	AllowedOrigin(origin string) bool
	EnqueueDeployRun(ctx context.Context, release model.Release) bool
	ApplyScopedResourceVisibilityForProject(query *gorm.DB, resourceType string, user model.User, projectID string, ctx context.Context) *gorm.DB
	RegistryPushCredentialForProject(user model.User, registry model.ArtifactRegistry, projectID string, ctx context.Context) (model.RegistryCredential, bool)
	CanUseScopedResourceByID(user model.User, scope, ownerRef, resourceType, resourceID string, ctx context.Context) bool
	MutateDeploymentTargetRuntimeSecrets(ctx *gin.Context, user model.User, project model.Project, application model.Application, target model.DeploymentTarget)
	ApplyDeploymentTargetRuntimeSecretsTx(ctx context.Context, tx *gorm.DB, user model.User, projectID, applicationID, targetID string, input runtimeapi.RuntimeSecretMutationInput) (string, error)
	FindApplication(ctx *gin.Context) (model.Application, bool)
	AuditWithContext(userID, action, resource string, success bool, message string, ctx context.Context)
	FindBuildEnvironmentConfig(db *gorm.DB, scope, scopeRef string) (model.BuildEnvironmentConfig, error)
	EnsureProjectCanMutate(ctx *gin.Context, project model.Project) bool
	EnsureBillingAllowsDeployChange(ctx *gin.Context, projectID string) bool
	CanManageBuildEnvironmentProject(ctx *gin.Context, user model.User, projectID string) bool
	DeploymentBuildEnvironmentFromInput(ctx *gin.Context, user model.User, projectID, targetID string, input DeploymentTargetInput, existing *model.BuildEnvironmentConfig) (*model.BuildEnvironmentConfig, bool)
	EnsureDeploymentTargetCanMutate(ctx *gin.Context, target model.DeploymentTarget) bool
	MarkDeploymentTargetGatewayRoutesDeleting(tx *gorm.DB, target model.DeploymentTarget) error
	MarkDeploymentTargetGatewayRoutesDeleteFailed(db *gorm.DB, target model.DeploymentTarget, message string) error
	IsResourceDeleteAlreadyStarted(err error) bool
	EnqueueNetworkPolicyProjectReconcile(ctx context.Context, projectID string) bool
	RuntimeClusterForProjectUse(ctx *gin.Context, user model.User, projectID, clusterID string) (model.RuntimeCluster, bool)
	RuntimeSecretFilesFromInput(ctx *gin.Context, user model.User, ownerID, value string, existing map[string]string) (map[string]string, bool)
	RuntimeClusterForDeploymentTarget(ctx *gin.Context, target model.DeploymentTarget) (model.RuntimeCluster, bool)
	RuntimeClusterForDeploymentTargetValue(target model.DeploymentTarget, ctx context.Context) (model.RuntimeCluster, error)
	RequireContinuousAuthorizationBinding(ctx *gin.Context, user model.User) (projectapi.ContinuousAuthorizationBinding, bool)
	MonitorContinuousAuthorization(ctx context.Context, binding projectapi.ContinuousAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool, revoke func()) (<-chan struct{}, bool)
	ProjectContinuousAuthorizationAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) bool
	ResourceCanMutateDuringDelete(status string) bool
	RegistryCredentialInput(ctx context.Context, user model.User, registry model.ArtifactRegistry) registryprovider.Credential
	RegistryCredentialInputForProject(ctx context.Context, user model.User, registry model.ArtifactRegistry, projectID string) registryprovider.Credential
	EgressPolicyForUser(user model.User, ctx context.Context) security.EgressPolicy
	RequireRuntimeTerminalAuthorization(ctx *gin.Context, user model.User) (runtimeapi.RuntimeTerminalAuthorizationBinding, bool)
	ConsumeRuntimeTerminalTicket(ctx context.Context, ticket string) (runtimeapi.RuntimeTerminalTicketValue, bool, error)
	IssueRuntimeTerminalTicket(ctx context.Context, authorization runtimeapi.RuntimeTerminalAuthorizationBinding, resourceKind string, resource any) (string, time.Time, error)
	ContinuousAuthorizationActive(ctx context.Context, binding runtimeapi.RuntimeTerminalAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool) bool
	ReleaseRuntimeTerminalAuthorizationAllowed(ctx context.Context, user model.User, reference runtimeapi.ReleaseRuntimeTerminalAuthorizationReference) bool
	DeploymentTargetRuntimeTerminalAuthorizationAllowed(ctx context.Context, user model.User, reference runtimeapi.DeploymentTargetRuntimeTerminalAuthorizationReference) bool
	FindProject(ctx *gin.Context) (model.Project, bool)
	ProjectRoleActionAllowed(ctx context.Context, user model.User, projectID string, action authz.Action) (bool, error)
	ObserveGatewayRouteDiagnostics(ctx context.Context, routes []model.GatewayRoute) []model.GatewayRoute
	GitClientForUserBinding(ctx *gin.Context, user model.User, binding model.RepositoryBinding) (gitprovider.Client, bool)
	WriteGitUpstreamError(ctx *gin.Context, err error)
	RunHeadlessInferenceForUser(ctx *gin.Context, user model.User, input aiagent.HeadlessInferenceRequest) (*aiagent.HeadlessInferenceResponse, bool)
}

type Handler struct {
	host    Host
	secrets secret.Store
}

type Handlers = Handler
type continuousAuthorizationBinding = projectapi.ContinuousAuthorizationBinding
type runtimeTerminalAuthorizationBinding = runtimeapi.RuntimeTerminalAuthorizationBinding
type runtimeTerminalTicketValue = runtimeapi.RuntimeTerminalTicketValue
type runtimeTerminalTicketResponse = runtimeapi.RuntimeTerminalTicketResponse
type releaseRuntimeTerminalAuthorizationReference = runtimeapi.ReleaseRuntimeTerminalAuthorizationReference
type deploymentTargetRuntimeTerminalAuthorizationReference = runtimeapi.DeploymentTargetRuntimeTerminalAuthorizationReference

func New(host Host) *Handler {
	return &Handler{host: host, secrets: host.SecretStore()}
}

type paginationParams = transportapi.PaginationParams

const (
	defaultPageSize                = transportapi.DefaultPageSize
	maxPageSize                    = transportapi.MaxPageSize
	scopedResourceRuntimeCluster   = "runtime_cluster"
	scopedResourceArtifactRegistry = "artifact_registry"
	scopedResourceBuildVariableSet = "build_variable_set"
	stageIdentifierMinLength       = resourceidentifier.StageMinLength
	stageIdentifierMaxLength       = resourceidentifier.StageMaxLength
	sessionCookieName              = "lyd_session"
)

func paginatedResponse[T any](items []T, total int64, pagination paginationParams) transportapi.PaginatedResponseBody[T] {
	return transportapi.PaginatedResponse(items, total, pagination)
}
func paginateSlice[T any](items []T, pagination paginationParams) []T {
	return transportapi.PaginateSlice(items, pagination)
}
func writeSSE(writer http.ResponseWriter, event, idValue string, data any) {
	buildapi.WriteSSE(writer, event, idValue, data)
}
func flushSSE(writer http.ResponseWriter) { buildapi.FlushSSE(writer) }

func normalizeStringList(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func deploymentTargetNamespace(project model.Project, target model.DeploymentTarget) string {
	return runtimeapi.DeploymentTargetNamespace(project, target)
}

func (h *Handler) monitorContinuousAuthorization(ctx context.Context, binding continuousAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool, revoke func()) (<-chan struct{}, bool) {
	return h.host.MonitorContinuousAuthorization(ctx, binding, authorizationAllowed, revoke)
}

func (h *Handler) continuousAuthorizationActive(ctx context.Context, binding runtimeTerminalAuthorizationBinding, authorizationAllowed func(context.Context, model.User) bool) bool {
	return h.host.ContinuousAuthorizationActive(ctx, binding, authorizationAllowed)
}

func writeProjectAuthorizationError(ctx *gin.Context, err error) {
	projectapi.WriteProjectAuthorizationError(ctx, err)
}

func replaceRequestContext(ctx *gin.Context, requestCtx context.Context) func() {
	return projectapi.ReplaceRequestContext(ctx, requestCtx)
}

func writeContinuousAuthorizationRevoked(ctx *gin.Context) {
	projectapi.WriteContinuousAuthorizationRevoked(ctx)
}

func secretEnvironmentVariables(keys []string) []runtimeEnvironmentVariableResponse {
	return runtimeapi.SecretEnvironmentVariables(keys)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func applicationCanMutate(application model.Application) bool {
	return applicationapi.ApplicationCanMutate(application)
}

func buildVariableSetIDs(raw string) []string       { return buildapi.BuildVariableSetIDs(raw) }
func decodeSecretRefs(raw string) map[string]string { return buildapi.DecodeSecretRefs(raw) }
func isBuildEnvKey(value string) bool               { return buildapi.IsBuildEnvKey(value) }
func normalizeBuildVariables(ctx *gin.Context, input map[string]string) (map[string]string, bool) {
	return buildapi.NormalizeBuildVariables(ctx, input)
}
func splitTargetImageRef(value string) (string, string) { return buildapi.SplitTargetImageRef(value) }
func normalizeBuildArgsInput(ctx *gin.Context, raw string) (string, bool) {
	return buildapi.NormalizeBuildArgsInput(ctx, raw)
}
func normalizeHookPhase(value string) string        { return projectapi.NormalizeHookPhase(value) }
func writeVolumeError(ctx *gin.Context, err error)  { volumeapi.WriteVolumeError(ctx, err) }
func encodeBuildVariableSetIDs(ids []string) string { return buildapi.EncodeBuildVariableSetIDs(ids) }
func buildTargetImageRepositoryForCredential(registry model.ArtifactRegistry, credential model.RegistryCredential, project model.Project, application model.Application, target model.DeploymentTarget) string {
	return buildapi.BuildTargetImageRepositoryForCredential(registry, credential, project, application, target)
}
func repositoryWithoutRegistryHost(registry model.ArtifactRegistry, repository string) string {
	return buildapi.RepositoryWithoutRegistryHost(registry, repository)
}
func buildStaticTargetImageTagForCredential(registry model.ArtifactRegistry, credential model.RegistryCredential, project model.Project, application model.Application, target model.DeploymentTarget) string {
	return buildapi.BuildStaticTargetImageTagForCredential(registry, credential, project, application, target)
}
func buildImageRef(registry model.ArtifactRegistry, run model.BuildRun) string {
	return buildapi.BuildImageRef(registry, run)
}
func buildImageNamePrefix(registry model.ArtifactRegistry, repository string) string {
	return buildapi.BuildImageNamePrefix(registry, repository)
}
func volumeAuditErrorCode(err error) string { return volumeapi.VolumeAuditErrorCode(err) }
func runtimeExecAuditMessage(command string, result kubeprovider.RuntimeExecResult) string {
	return runtimeapi.RuntimeExecAuditMessage(command, result)
}
func requireRuntimeTerminalTicketForBearer(ctx *gin.Context, ticket string) bool {
	return runtimeapi.RequireRuntimeTerminalTicketForBearer(ctx, ticket)
}
func isDefaultImageRepository(registry model.ArtifactRegistry, project model.Project, application model.Application, repository string) bool {
	return buildapi.IsDefaultImageRepository(registry, project, application, repository)
}

var (
	bindJSON                    = transportapi.BindJSON
	writeError                  = transportapi.WriteError
	writeErrorCode              = transportapi.WriteErrorCode
	writeErrorKey               = transportapi.WriteErrorKey
	writeArgumentErrorCode      = transportapi.WriteArgumentErrorCode
	requestLanguage             = transportapi.RequestLanguage
	paginationFromQuery         = transportapi.PaginationFromQuery
	paginationFromQueryWithSort = transportapi.PaginationFromQueryWithSort
	orderByClause               = transportapi.OrderByClause
	applySearch                 = transportapi.ApplySearch
	markLiveObservationResponse = transportapi.MarkLiveObservationResponse
	terminalDisconnectedMessage = transportapi.TerminalDisconnectedMessage
	fallback                    = transportapi.Fallback
	fallbackInt                 = transportapi.FallbackInt
)
