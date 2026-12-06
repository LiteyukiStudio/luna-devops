package model

import (
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
)

type RuntimeCluster struct {
	CreatedAt                         time.Time      `json:"createdAt"`
	UpdatedAt                         time.Time      `json:"updatedAt"`
	NetworkPolicyProbedAt             *time.Time     `json:"networkPolicyProbedAt,omitempty"`
	DeleteStartedAt                   *time.Time     `json:"deleteStartedAt,omitempty"`
	DeleteFinishedAt                  *time.Time     `json:"deleteFinishedAt,omitempty"`
	LastCheckedAt                     *time.Time     `gorm:"-" json:"lastCheckedAt,omitempty"`
	DeletedAt                         gorm.DeletedAt `gorm:"index" json:"-"`
	ID                                string         `gorm:"primaryKey" json:"id"`
	Name                              string         `gorm:"not null" json:"name"`
	Endpoint                          string         `json:"endpoint"`
	Scope                             string         `gorm:"index;not null;default:global" json:"scope"`
	OwnerRef                          string         `gorm:"index" json:"ownerRef"`
	KubeconfigRef                     string         `json:"-"`
	Kubeconfig                        string         `gorm:"-" json:"kubeconfig,omitempty"`
	GatewayDomainSuffixesRaw          string         `gorm:"column:gateway_domain_suffixes;type:text;not null;default:''" json:"-"`
	GatewayPublicScheme               string         `gorm:"not null;default:http" json:"gatewayPublicScheme"`
	GatewayControllerType             string         `gorm:"not null;default:traefik" json:"gatewayControllerType"`
	GatewayClassName                  string         `gorm:"not null;default:traefik" json:"gatewayClassName"`
	GatewayName                       string         `gorm:"not null;default:luna-gateway" json:"gatewayName"`
	GatewayNamespace                  string         `gorm:"not null;default:kube-system" json:"gatewayNamespace"`
	GatewayHTTPListenerName           string         `gorm:"not null;default:web" json:"gatewayHttpListenerName"`
	GatewayHTTPSListenerName          string         `gorm:"column:gateway_https_listener_name;not null;default:websecure" json:"gatewayHttpsListenerName"`
	GatewayTLSSecretName              string         `gorm:"not null;default:''" json:"gatewayTlsSecretName"`
	GatewayTLSSecretNamespace         string         `gorm:"not null;default:''" json:"gatewayTlsSecretNamespace"`
	GatewayCertIssuerKind             string         `gorm:"not null;default:ClusterIssuer" json:"gatewayCertIssuerKind"`
	GatewayCertIssuerName             string         `gorm:"not null;default:''" json:"gatewayCertIssuerName"`
	GatewayCertificateNamespace       string         `gorm:"not null;default:''" json:"gatewayCertificateNamespace"`
	GatewayWildcardCertDomain         string         `gorm:"not null;default:''" json:"gatewayWildcardCertDomain"`
	GatewayWildcardCertSecretName     string         `gorm:"not null;default:''" json:"gatewayWildcardCertSecretName"`
	GatewayExternalTLSMode            string         `gorm:"not null;default:none" json:"gatewayExternalTLSMode"`
	GatewayExternalCertScope          string         `gorm:"not null;default:platform" json:"gatewayExternalCertScope"`
	GatewayExternalCertBaseURL        string         `gorm:"not null;default:''" json:"gatewayExternalCertBaseUrl"`
	GatewayExternalCertSecretRef      string         `gorm:"not null;default:''" json:"-"`
	GatewayForwardAuthBaseURL         string         `gorm:"column:gateway_forward_auth_base_url;not null;default:''" json:"gatewayForwardAuthBaseUrl"`
	GatewayForwardedHeadersMode       string         `gorm:"not null;default:preserve" json:"gatewayForwardedHeadersMode"`
	GatewayTrustedProxyCIDRs          string         `gorm:"column:gateway_trusted_proxy_cidrs;type:text;not null;default:''" json:"gatewayTrustedProxyCIDRs"`
	GatewayDefaultRequestHeaders      string         `gorm:"type:text;not null;default:''" json:"gatewayDefaultRequestHeaders"`
	GatewayDefaultResponseHeaders     string         `gorm:"type:text;not null;default:''" json:"gatewayDefaultResponseHeaders"`
	NetworkBlockedCIDRs               string         `gorm:"column:network_blocked_cidrs;type:text;not null;default:''" json:"networkBlockedCIDRs"`
	NetworkGatewayNamespace           string         `gorm:"not null;default:''" json:"networkGatewayNamespace"`
	BuildEgressMode                   string         `gorm:"not null;default:restricted" json:"buildEgressMode"`
	BuildPrivateEgressCIDRs           string         `gorm:"column:build_private_egress_cidrs;type:text;not null;default:''" json:"buildPrivateEgressCIDRs"`
	BuildPrivateEgressPorts           string         `gorm:"type:text;not null;default:'443'" json:"buildPrivateEgressPorts"`
	NetworkPolicyEnforcement          string         `gorm:"not null;default:unknown" json:"networkPolicyEnforcement"`
	NetworkPolicyProbeCode            string         `gorm:"not null;default:''" json:"networkPolicyProbeCode,omitempty"`
	DeleteStatus                      string         `gorm:"index;not null;default:active" json:"deleteStatus"`
	DeleteMessage                     string         `gorm:"type:text;not null;default:''" json:"-"`
	DeleteObservationCode             string         `gorm:"-" json:"deleteObservationCode,omitempty"`
	Status                            string         `gorm:"-" json:"status"`
	ObservationCode                   string         `gorm:"-" json:"observationCode,omitempty"`
	CreatedBy                         string         `gorm:"index" json:"createdBy"`
	ProjectIDs                        []string       `gorm:"-" json:"projectIds"`
	GatewayDomainSuffixes             []string       `gorm:"-" json:"gatewayDomainSuffixes"`
	GatewayExternalCertTimeoutSeconds int            `gorm:"not null;default:0" json:"gatewayExternalCertTimeoutSeconds"`
	MaxConcurrentBuilds               int            `gorm:"not null;default:4" json:"maxConcurrentBuilds"`
	CPURequestPercent                 int            `gorm:"not null" json:"cpuRequestPercent"`
	MemoryRequestPercent              int            `gorm:"not null" json:"memoryRequestPercent"`
	CPULimitPercent                   int            `gorm:"not null" json:"cpuLimitPercent"`
	MemoryLimitPercent                int            `gorm:"not null" json:"memoryLimitPercent"`
	GatewayPublicPort                 int            `gorm:"not null;default:80" json:"gatewayPublicPort"`
	GatewayHTTPListenerPort           int            `gorm:"not null;default:8080" json:"gatewayHttpListenerPort"`
	GatewayHTTPSListenerPort          int            `gorm:"column:gateway_https_listener_port;not null;default:8443" json:"gatewayHttpsListenerPort"`
	GatewayExternalCertSecretSet      bool           `gorm:"-" json:"gatewayExternalCertSecretSet"`
	KubeconfigSet                     bool           `gorm:"-" json:"kubeconfigSet"`
	IsDefault                         bool           `gorm:"not null;default:false" json:"isDefault"`
	GatewayWildcardCertEnabled        bool           `gorm:"not null;default:false" json:"gatewayWildcardCertEnabled"`
}

type Release struct {
	CreatedAt              time.Time                `json:"createdAt"`
	UpdatedAt              time.Time                `json:"updatedAt"`
	StartedAt              *time.Time               `json:"startedAt"`
	FinishedAt             *time.Time               `json:"finishedAt"`
	AIDiagnosis            *AIDeliveryDiagnosisView `gorm:"-" json:"aiDiagnosis,omitempty"`
	DeletedAt              gorm.DeletedAt           `gorm:"index" json:"-"`
	ID                     string                   `gorm:"primaryKey" json:"id"`
	ProjectID              string                   `gorm:"index;not null" json:"projectId"`
	ApplicationID          string                   `gorm:"index;not null" json:"applicationId"`
	DeploymentTargetID     string                   `gorm:"index;not null;default:''" json:"deploymentTargetId"`
	BuildRunID             string                   `gorm:"index" json:"buildRunId"`
	ImageRef               string                   `gorm:"not null" json:"imageRef"`
	Type                   string                   `gorm:"not null;default:deploy" json:"type"`
	Status                 string                   `gorm:"index;not null;default:pending" json:"status"`
	FailureCode            string                   `gorm:"not null;default:''" json:"failureCode"`
	RollbackFromID         string                   `gorm:"index" json:"rollbackFromId"`
	Message                string                   `json:"message"`
	CreatedBy              string                   `gorm:"index" json:"createdBy"`
	IdempotencyKey         string                   `gorm:"not null;default:''" json:"-"`
	IdempotencyRequestHash string                   `gorm:"not null;default:''" json:"-"`
	Revision               int                      `gorm:"not null;default:1" json:"revision"`
	ForceImagePull         bool                     `gorm:"not null;default:false" json:"forceImagePull"`
}

// 同一部署配置有多个构建同时待执行时的处理方式。
const (
	// BuildConcurrencyQueue 按创建顺序逐个执行，前一个结束后才开始下一个。
	BuildConcurrencyQueue = "queue"
	// BuildConcurrencyCancelInProgress 新构建开始前取消同一部署配置更早的排队中和运行中构建。
	BuildConcurrencyCancelInProgress = "cancel_in_progress"
	// BuildConcurrencyParallel 不限制同一部署配置的构建，只受项目空间和集群并发上限约束。
	BuildConcurrencyParallel = "parallel"
)

type DeploymentTarget struct {
	CreatedAt                    time.Time      `json:"createdAt"`
	UpdatedAt                    time.Time      `json:"updatedAt"`
	DeleteStartedAt              *time.Time     `json:"deleteStartedAt"`
	DeleteFinishedAt             *time.Time     `json:"deleteFinishedAt"`
	WebConsoleEnabled            *bool          `json:"webConsoleEnabled"`
	LastCheckedAt                *time.Time     `gorm:"-" json:"lastCheckedAt,omitempty"`
	DeletedAt                    gorm.DeletedAt `gorm:"index" json:"-"`
	ID                           string         `gorm:"primaryKey" json:"id"`
	ProjectID                    string         `gorm:"index;not null" json:"projectId"`
	ApplicationID                string         `gorm:"index;uniqueIndex:idx_deployment_targets_application_stage_active,where:deleted_at IS NULL;not null" json:"applicationId"`
	Name                         string         `gorm:"not null" json:"name"`
	Stage                        string         `gorm:"uniqueIndex:idx_deployment_targets_application_stage_active,where:deleted_at IS NULL;not null" json:"stage"`
	KubernetesName               string         `gorm:"not null;default:''" json:"kubernetesName"`
	ClusterID                    string         `gorm:"index;not null;default:''" json:"clusterId"`
	WorkloadType                 string         `gorm:"not null;default:Deployment" json:"workloadType"`
	CPURequest                   string         `gorm:"not null;default:'1'" json:"cpuRequest"`
	MemoryRequest                string         `gorm:"not null;default:'1Gi'" json:"memoryRequest"`
	CPULimit                     string         `gorm:"not null;default:''" json:"cpuLimit"`
	MemoryLimit                  string         `gorm:"not null;default:''" json:"memoryLimit"`
	ImagePullPolicy              string         `gorm:"not null;default:''" json:"imagePullPolicy"`
	ContainerCommand             string         `gorm:"type:text;not null;default:''" json:"containerCommand"`
	ContainerArgs                string         `gorm:"type:text;not null;default:''" json:"containerArgs"`
	Lifecycle                    string         `gorm:"type:text;not null;default:''" json:"lifecycle"`
	InitContainers               string         `gorm:"type:text;not null;default:''" json:"initContainers"`
	SidecarContainers            string         `gorm:"type:text;not null;default:''" json:"sidecarContainers"`
	ReadinessProbe               string         `gorm:"type:text;not null;default:''" json:"readinessProbe"`
	LivenessProbe                string         `gorm:"type:text;not null;default:''" json:"livenessProbe"`
	StartupProbe                 string         `gorm:"type:text;not null;default:''" json:"startupProbe"`
	RunAsUser                    string         `gorm:"not null;default:''" json:"runAsUser"`
	RunAsGroup                   string         `gorm:"not null;default:''" json:"runAsGroup"`
	FSGroup                      string         `gorm:"not null;default:''" json:"fsGroup"`
	FSGroupChangePolicy          string         `gorm:"not null;default:''" json:"fsGroupChangePolicy"`
	AllowPrivilegeEscalation     string         `gorm:"not null;default:''" json:"allowPrivilegeEscalation"`
	CapabilityAdd                string         `gorm:"type:text;not null;default:''" json:"capabilityAdd"`
	CapabilityDrop               string         `gorm:"type:text;not null;default:''" json:"capabilityDrop"`
	NodeSelector                 string         `gorm:"type:text;not null;default:''" json:"nodeSelector"`
	Tolerations                  string         `gorm:"type:text;not null;default:''" json:"tolerations"`
	Affinity                     string         `gorm:"type:text;not null;default:''" json:"affinity"`
	TopologySpreadConstraints    string         `gorm:"type:text;not null;default:''" json:"topologySpreadConstraints"`
	PriorityClassName            string         `gorm:"not null;default:''" json:"priorityClassName"`
	ServiceAccountName           string         `gorm:"not null;default:''" json:"serviceAccountName,omitempty"`
	AutomountServiceAccountToken string         `gorm:"not null;default:''" json:"automountServiceAccountToken,omitempty"`
	ServiceType                  string         `gorm:"not null;default:''" json:"serviceType"`
	ServiceAnnotations           string         `gorm:"type:text;not null;default:''" json:"serviceAnnotations"`
	ServiceExternalTrafficPolicy string         `gorm:"not null;default:''" json:"serviceExternalTrafficPolicy"`
	ServiceSessionAffinity       string         `gorm:"not null;default:''" json:"serviceSessionAffinity"`
	AutoScalingBehavior          string         `gorm:"type:text;not null;default:''" json:"autoScalingBehavior"`
	ServicePorts                 string         `gorm:"type:text;not null;default:''" json:"servicePorts"`
	DeleteStatus                 string         `gorm:"index;not null;default:active" json:"deleteStatus"`
	DeleteMessage                string         `gorm:"type:text;not null;default:''" json:"deleteMessage"`
	DeleteCode                   string         `gorm:"type:text;not null;default:''" json:"deleteCode"`
	SourceType                   string         `gorm:"not null;default:repository" json:"sourceType"`
	RepositoryBindingID          string         `gorm:"index" json:"repositoryBindingId"`
	BuildDefinitionMode          string         `gorm:"not null;default:repository_dockerfile" json:"buildDefinitionMode"`
	BuildTemplateID              string         `gorm:"index;not null;default:''" json:"buildTemplateId"`
	BuildTemplateVersion         string         `gorm:"not null;default:''" json:"buildTemplateVersion"`
	BuildTemplateValues          string         `gorm:"type:text;not null;default:'{}'" json:"buildTemplateValues"`
	DockerfilePath               string         `gorm:"not null;default:Dockerfile" json:"dockerfilePath"`
	BuildContext                 string         `gorm:"not null;default:." json:"buildContext"`
	BuildDirectory               string         `json:"buildDirectory"`
	BuildArgs                    string         `gorm:"type:text;not null;default:''" json:"buildArgs"`
	BuildEnvironmentID           string         `gorm:"index;not null;default:''" json:"buildEnvironmentId"`
	BuildCPURequest              string         `gorm:"not null;default:'2'" json:"buildCpuRequest"`
	BuildMemoryRequest           string         `gorm:"not null;default:'4Gi'" json:"buildMemoryRequest"`
	TargetRegistryID             string         `gorm:"index" json:"targetRegistryId"`
	TargetRepository             string         `json:"targetRepository"`
	TargetTag                    string         `json:"targetTag"`
	ImageRef                     string         `json:"imageRef"`
	BuildVariableSetIDs          string         `gorm:"type:text" json:"buildVariableSetIds"`
	BuildConcurrencyPolicy       string         `gorm:"not null;default:queue" json:"buildConcurrencyPolicy"`
	BranchPattern                string         `json:"branchPattern"`
	TagPattern                   string         `json:"tagPattern"`
	RuntimeConfigRefs            string         `gorm:"type:text;not null;default:''" json:"runtimeConfigRefs"`
	EnvVars                      string         `gorm:"type:text;not null;default:''" json:"envVars"`
	SecretRefs                   string         `gorm:"type:text;not null;default:''" json:"-"`
	ConfigFiles                  string         `gorm:"type:text;not null;default:''" json:"configFiles"`
	SecretFiles                  string         `gorm:"type:text;not null;default:''" json:"-"`
	DataCapacity                 string         `gorm:"not null;default:''" json:"-"`
	DataMountPath                string         `gorm:"not null;default:'/data'" json:"-"`
	DataVolumes                  string         `gorm:"type:text;not null;default:''" json:"-"`
	DataStorageClassName         string         `gorm:"not null;default:''" json:"-"`
	DataAccessMode               string         `gorm:"not null;default:''" json:"-"`
	DataVolumeMode               string         `gorm:"not null;default:''" json:"-"`
	// EffectiveClusterID is the cluster runtimecluster.ResolveForTarget resolved
	// for this request; empty when no active cluster applies.
	EffectiveClusterID       string                        `gorm:"-" json:"effectiveClusterId"`
	Status                   string                        `gorm:"-" json:"status"`
	ObservationCode          string                        `gorm:"-" json:"observationCode,omitempty"`
	CreatedBy                string                        `gorm:"index" json:"createdBy"`
	BuildHookBindings        []DeploymentTargetHookBinding `gorm:"-" json:"buildHookBindings"`
	Replicas                 int                           `gorm:"not null;default:1" json:"replicas"`
	PreviousReplicas         int                           `gorm:"not null;default:0" json:"previousReplicas"`
	AutoScalingMinReplicas   int                           `gorm:"not null;default:1" json:"autoScalingMinReplicas"`
	AutoScalingMaxReplicas   int                           `gorm:"not null;default:1" json:"autoScalingMaxReplicas"`
	AutoScalingCPUPercent    int                           `gorm:"not null;default:0" json:"autoScalingCpuPercent"`
	AutoScalingMemoryPercent int                           `gorm:"not null;default:0" json:"autoScalingMemoryPercent"`
	BuildTimeoutSeconds      int                           `gorm:"not null;default:1800" json:"buildTimeoutSeconds"`
	DesiredReplicas          int32                         `gorm:"-" json:"desiredReplicas"`
	UpdatedReplicas          int32                         `gorm:"-" json:"updatedReplicas"`
	ReadyReplicas            int32                         `gorm:"-" json:"readyReplicas"`
	AvailableReplicas        int32                         `gorm:"-" json:"availableReplicas"`
	InternalOnly             bool                          `gorm:"not null;default:false" json:"internalOnly"`
	ReadOnlyRootFilesystem   bool                          `gorm:"not null;default:false" json:"readOnlyRootFilesystem"`
	AutoScalingEnabled       bool                          `gorm:"not null;default:false" json:"autoScalingEnabled"`
	BuildHooksEnabled        bool                          `gorm:"not null;default:true" json:"buildHooksEnabled"`
	AutoDeploy               bool                          `gorm:"not null;default:false" json:"autoDeploy"`
	// Legacy deployment storage columns are retained only for the explicit
	// backfill command. Request and worker paths use DeploymentVolumeMount.
	DataRetentionEnabled bool `gorm:"not null;default:false" json:"-"`
	RequireApproval      bool `gorm:"not null;default:false" json:"requireApproval"`
	Enabled              bool `gorm:"not null;default:true" json:"enabled"`
}

const (
	RuntimeConfigRefModeLive     = "live"
	RuntimeConfigRefModeSnapshot = "snapshot"
)

type DeploymentRuntimeConfigRef struct {
	Snapshot *DeploymentRuntimeConfigSnapshot `json:"snapshot,omitempty"`
	SetID    string                           `json:"setId"`
	Mode     string                           `json:"mode"`
}

type DeploymentRuntimeConfigSnapshot struct {
	CapturedAt  time.Time `json:"capturedAt"`
	Name        string    `json:"name"`
	EnvVars     string    `json:"envVars"`
	ConfigFiles string    `json:"configFiles"`
	SecretRefs  string    `json:"secretRefs"`
	SecretFiles string    `json:"secretFiles"`
	Enabled     bool      `json:"enabled"`
}

func RuntimeConfigRefMode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case RuntimeConfigRefModeSnapshot:
		return RuntimeConfigRefModeSnapshot
	default:
		return RuntimeConfigRefModeLive
	}
}

func EncodeDeploymentRuntimeConfigRefs(refs []DeploymentRuntimeConfigRef) string {
	normalized := NormalizeDeploymentRuntimeConfigRefs(refs)
	if len(normalized) == 0 {
		return ""
	}
	content, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	return string(content)
}

func DecodeDeploymentRuntimeConfigRefs(raw string) []DeploymentRuntimeConfigRef {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var refs []DeploymentRuntimeConfigRef
	if err := json.Unmarshal([]byte(raw), &refs); err != nil {
		return nil
	}
	return NormalizeDeploymentRuntimeConfigRefs(refs)
}

func NormalizeDeploymentRuntimeConfigRefs(refs []DeploymentRuntimeConfigRef) []DeploymentRuntimeConfigRef {
	seen := map[string]bool{}
	normalized := make([]DeploymentRuntimeConfigRef, 0, len(refs))
	for _, ref := range refs {
		setID := strings.TrimSpace(ref.SetID)
		if setID == "" || seen[setID] {
			continue
		}
		seen[setID] = true
		mode := RuntimeConfigRefMode(ref.Mode)
		next := DeploymentRuntimeConfigRef{SetID: setID, Mode: mode}
		if mode == RuntimeConfigRefModeSnapshot && ref.Snapshot != nil {
			snapshot := *ref.Snapshot
			next.Snapshot = &snapshot
		}
		normalized = append(normalized, next)
	}
	return normalized
}

func DeploymentRuntimeConfigLiveSetIDs(refs []DeploymentRuntimeConfigRef) []string {
	ids := make([]string, 0, len(refs))
	for _, ref := range NormalizeDeploymentRuntimeConfigRefs(refs) {
		if ref.Mode == RuntimeConfigRefModeLive {
			ids = append(ids, ref.SetID)
		}
	}
	return ids
}

func ProjectRuntimeConfigSetSnapshot(set ProjectRuntimeConfigSet, capturedAt time.Time) DeploymentRuntimeConfigSnapshot {
	return DeploymentRuntimeConfigSnapshot{
		Name:        set.Name,
		EnvVars:     set.EnvVars,
		ConfigFiles: set.ConfigFiles,
		SecretRefs:  set.SecretRefs,
		SecretFiles: set.SecretFiles,
		Enabled:     set.Enabled,
		CapturedAt:  capturedAt,
	}
}

type DeploymentServicePort struct {
	Name        string `json:"name"`
	AppProtocol string `json:"appProtocol,omitempty"`
	Port        int    `json:"port"`
}

func DeploymentTargetServicePorts(target DeploymentTarget) []DeploymentServicePort {
	return DeploymentServicePortsFromJSON(target.ServicePorts, 0)
}

func DeploymentServicePortsFromJSON(raw string, fallbackPort int) []DeploymentServicePort {
	var ports []DeploymentServicePort
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), &ports)
	}
	return NormalizeDeploymentServicePorts(ports, fallbackPort)
}

func EncodeDeploymentServicePorts(ports []DeploymentServicePort, fallbackPort int) string {
	normalized := NormalizeDeploymentServicePorts(ports, fallbackPort)
	data, err := json.Marshal(normalized)
	if err != nil {
		return ""
	}
	return string(data)
}

func NormalizeDeploymentServicePorts(ports []DeploymentServicePort, fallbackPort int) []DeploymentServicePort {
	seen := map[int]bool{}
	normalized := make([]DeploymentServicePort, 0, len(ports))
	for _, item := range ports {
		port := item.Port
		if port <= 0 || port > 65535 || seen[port] {
			continue
		}
		seen[port] = true
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = "port"
		}
		normalized = append(normalized, DeploymentServicePort{Name: name, Port: port, AppProtocol: strings.TrimSpace(item.AppProtocol)})
	}
	if len(normalized) == 0 && fallbackPort > 0 && fallbackPort <= 65535 {
		return []DeploymentServicePort{{Name: "http", Port: fallbackPort}}
	}
	return normalized
}

type ProjectRuntimeConfigSet struct {
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	DeleteStartedAt  *time.Time     `json:"deleteStartedAt"`
	DeleteFinishedAt *time.Time     `json:"deleteFinishedAt"`
	DeletedAt        gorm.DeletedAt `gorm:"index" json:"-"`
	ID               string         `gorm:"primaryKey" json:"id"`
	ProjectID        string         `gorm:"index;not null" json:"projectId"`
	Name             string         `gorm:"not null" json:"name"`
	EnvVars          string         `gorm:"type:text;not null;default:''" json:"envVars"`
	ConfigFiles      string         `gorm:"type:text;not null;default:''" json:"configFiles"`
	SecretRefs       string         `gorm:"type:text;not null;default:''" json:"-"`
	SecretFiles      string         `gorm:"type:text;not null;default:''" json:"-"`
	DeleteStatus     string         `gorm:"index;not null;default:active" json:"deleteStatus"`
	DeleteMessage    string         `gorm:"type:text;not null;default:''" json:"deleteMessage"`
	CreatedBy        string         `gorm:"index" json:"createdBy"`
	Enabled          bool           `gorm:"not null;default:true" json:"enabled"`
}

type ReleaseLog struct {
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ID        string    `gorm:"primaryKey" json:"id"`
	ReleaseID string    `gorm:"uniqueIndex;not null" json:"releaseId"`
	ProjectID string    `gorm:"index;not null" json:"projectId"`
	Content   string    `gorm:"type:text" json:"content"`
}
