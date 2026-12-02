package deploymentapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/LiteyukiStudio/devops/internal/aitool"
	"github.com/LiteyukiStudio/devops/internal/authz"
	"github.com/LiteyukiStudio/devops/internal/model"
	"gorm.io/gorm"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// --- Tool 5: delivery_update_target_runtime ---

type aiAutoScalingPatchInput struct {
	Enabled       *bool `json:"enabled,omitempty" desc:"是否开启 HPA 自动扩缩容"`
	MinReplicas   *int  `json:"minReplicas,omitempty" min:"1" desc:"最小副本数（>= 1）"`
	MaxReplicas   *int  `json:"maxReplicas,omitempty" min:"1" desc:"最大副本数（>= minReplicas）"`
	CPUPercent    *int  `json:"cpuPercent,omitempty" min:"0" max:"1000" desc:"CPU 目标利用率百分比（0 表示禁用该维度）"`
	MemoryPercent *int  `json:"memoryPercent,omitempty" min:"0" max:"1000" desc:"内存目标利用率百分比（0 表示禁用该维度）"`
}

type aiHTTPHeader struct {
	Name  string `json:"name" required:"true" desc:"HTTP 请求头名称"`
	Value string `json:"value" required:"true" desc:"HTTP 请求头值"`
}

type aiHTTPGetAction struct {
	Path        string         `json:"path,omitempty" default:"/" desc:"HTTP 检查路径，如 /healthz"`
	Scheme      string         `json:"scheme,omitempty" enum:"HTTP|HTTPS" default:"HTTP" desc:"HTTP 或 HTTPS"`
	Host        string         `json:"host,omitempty" desc:"可选 Host 头"`
	HTTPHeaders []aiHTTPHeader `json:"httpHeaders,omitempty" desc:"自定义 HTTP 请求头列表"`
	Port        int            `json:"port" required:"true" min:"1" max:"65535" desc:"容器探测端口号"`
}

type aiTCPSocketAction struct {
	Host string `json:"host,omitempty" desc:"可选探测主机地址"`
	Port int    `json:"port" required:"true" min:"1" max:"65535" desc:"TCP 探测端口号"`
}

type aiExecAction struct {
	Command []string `json:"command" required:"true" min:"1" desc:"探测命令与参数数组"`
}

type aiGRPCAction struct {
	Service string `json:"service,omitempty" desc:"可选 gRPC 服务名"`
	Port    int    `json:"port" required:"true" min:"1" max:"65535" desc:"gRPC 探测端口号"`
}

type aiProbeSpec struct {
	HTTPGet             *aiHTTPGetAction   `json:"httpGet,omitempty" desc:"HTTP GET 健康检查（与 tcpSocket/exec/grpc 四选一）"`
	TCPSocket           *aiTCPSocketAction `json:"tcpSocket,omitempty" desc:"TCP 端口连通性检查"`
	Exec                *aiExecAction      `json:"exec,omitempty" desc:"容器内命令检查"`
	GRPC                *aiGRPCAction      `json:"grpc,omitempty" desc:"gRPC 健康检查"`
	InitialDelaySeconds *int32             `json:"initialDelaySeconds,omitempty" min:"0" desc:"首次探测延迟秒数"`
	PeriodSeconds       *int32             `json:"periodSeconds,omitempty" min:"1" desc:"探测周期秒数"`
	TimeoutSeconds      *int32             `json:"timeoutSeconds,omitempty" min:"1" desc:"单次探测超时秒数"`
	SuccessThreshold    *int32             `json:"successThreshold,omitempty" min:"1" desc:"成功连续次数阈值"`
	FailureThreshold    *int32             `json:"failureThreshold,omitempty" min:"1" desc:"失败连续次数阈值"`
}

type aiProbesPatchInput struct {
	Readiness *aiProbeSpec `json:"readiness,omitempty" desc:"新增或更新就绪探针"`
	Liveness  *aiProbeSpec `json:"liveness,omitempty" desc:"新增或更新存活探针"`
	Startup   *aiProbeSpec `json:"startup,omitempty" desc:"新增或更新启动探针"`
}

type aiSecurityAndSchedulingPatchInput struct {
	RunAsUser              *int64            `json:"runAsUser,omitempty" min:"0" desc:"运行用户 UID（>= 0）"`
	RunAsGroup             *int64            `json:"runAsGroup,omitempty" min:"0" desc:"运行用户组 GID（>= 0）"`
	FSGroup                *int64            `json:"fsGroup,omitempty" min:"0" desc:"卷文件系统组 GID（>= 0）"`
	ReadOnlyRootFilesystem *bool             `json:"readOnlyRootFilesystem,omitempty" desc:"是否设置根文件系统只读"`
	ClearRunAsUser         *bool             `json:"clearRunAsUser,omitempty" desc:"显式清除 runAsUser"`
	ClearRunAsGroup        *bool             `json:"clearRunAsGroup,omitempty" desc:"显式清除 runAsGroup"`
	ClearFSGroup           *bool             `json:"clearFsGroup,omitempty" desc:"显式清除 fsGroup"`
	ClearSecurityContext   *bool             `json:"clearSecurityContext,omitempty" desc:"清空自定义用户/组安全上下文并重置 readOnlyRootFilesystem=false"`
	SetNodeSelector        map[string]string `json:"setNodeSelector,omitempty" desc:"新增或更新节点选择标签"`
	ClearNodeSelector      *bool             `json:"clearNodeSelector,omitempty" desc:"清空全部节点选择标签"`
	RemoveNodeSelectorKeys []string          `json:"removeNodeSelectorKeys,omitempty" desc:"移除指定节点选择标签键"`
}

type aiTargetGovernancePatchInput struct {
	Enabled          *bool  `json:"enabled,omitempty" desc:"是否允许新建发布与自动发版（false 不停止已有 Pod，停机请用 delivery_scale_target）"`
	RequireApproval  *bool  `json:"requireApproval,omitempty" desc:"自动构建完成后是否要求人工确认才发版"`
	WebConsolePolicy string `json:"webConsolePolicy,omitempty" enum:"inherit|disabled" desc:"Web 控制台/Exec 策略：inherit 继承项目上限，disabled 强制禁用"`
}

type deliveryUpdateTargetRuntimeInput struct {
	ResetImagePullPolicy  *bool                              `json:"resetImagePullPolicy,omitempty" desc:"清空自定义镜像拉取策略"`
	AutoScaling           *aiAutoScalingPatchInput           `json:"autoScaling,omitempty" desc:"增量修改 HPA 自动扩缩容策略"`
	ResetCommand          *bool                              `json:"resetCommand,omitempty" desc:"清空自定义 command 恢复镜像默认"`
	ResetArgs             *bool                              `json:"resetArgs,omitempty" desc:"清空自定义 args 恢复镜像默认"`
	Probes                *aiProbesPatchInput                `json:"probes,omitempty" desc:"新增或更新健康探针"`
	SecurityAndScheduling *aiSecurityAndSchedulingPatchInput `json:"securityAndScheduling,omitempty" desc:"增量修改安全上下文与节点调度选择器"`
	InternalOnly          *bool                              `json:"internalOnly,omitempty" desc:"切换是否仅集群内网可访问"`
	Governance            *aiTargetGovernancePatchInput      `json:"governance,omitempty" desc:"增量修改启停、审批门禁与 Web 控制台策略"`
	Project               string                             `json:"project" required:"true" desc:"项目 ID（prj_xxx）或唯一标识（identifier）"`
	Application           string                             `json:"application" required:"true" desc:"应用 ID（app_xxx）、唯一标识或唯一名称"`
	Target                string                             `json:"target" required:"true" desc:"部署目标 ID（dplt_xxx）、stage 或同应用唯一名称"`
	Name                  string                             `json:"name,omitempty" desc:"修改环境显示名称"`
	Cluster               string                             `json:"cluster,omitempty" desc:"切换运行集群 ID 或名称（仅首次发布前 COUNT(releases)==0 允许）"`
	WorkloadType          string                             `json:"workloadType,omitempty" enum:"Deployment|StatefulSet" desc:"切换工作负载控制器类型"`
	ImageRef              string                             `json:"imageRef,omitempty" desc:"更新期望基准镜像地址"`
	ImagePullPolicy       string                             `json:"imagePullPolicy,omitempty" enum:"IfNotPresent|Always|Never" desc:"镜像拉取策略"`
	CPURequest            string                             `json:"cpuRequest,omitempty" desc:"容器 CPU 请求量（正数 Quantity）"`
	MemoryRequest         string                             `json:"memoryRequest,omitempty" desc:"容器内存请求量（正数 Quantity）"`
	Command               []string                           `json:"command,omitempty" desc:"容器 ENTRYPOINT 命令数组"`
	Args                  []string                           `json:"args,omitempty" desc:"容器 CMD 参数数组"`
	UpsertPorts           []aiServicePortUpsertInput         `json:"upsertPorts,omitempty" desc:"按端口 name 新增或更新服务端口"`
	RemovePortNames       []string                           `json:"removePortNames,omitempty" desc:"按端口 name 删除服务端口（不可删空最后一个端口）"`
	ClearProbes           []string                           `json:"clearProbes,omitempty" enum:"readiness|liveness|startup" desc:"显式清除指定健康探针"`
}

type deliveryUpdateTargetRuntimeOutput struct {
	ID                 string                        `json:"id"`
	DeploymentTargetID string                        `json:"deploymentTargetId"`
	ProjectID          string                        `json:"projectId"`
	ApplicationID      string                        `json:"applicationId"`
	Name               string                        `json:"name"`
	Stage              string                        `json:"stage"`
	ClusterID          string                        `json:"clusterId"`
	WorkloadType       string                        `json:"workloadType"`
	ImageRef           string                        `json:"imageRef,omitempty"`
	CPURequest         string                        `json:"cpuRequest"`
	MemoryRequest      string                        `json:"memoryRequest"`
	ServicePorts       []model.DeploymentServicePort `json:"servicePorts"`
	PendingFields      []string                      `json:"pendingFields,omitempty"`
	InternalOnly       bool                          `json:"internalOnly"`
	Enabled            bool                          `json:"enabled"`
	RequireApproval    bool                          `json:"requireApproval"`
	RequiresRelease    bool                          `json:"requiresRelease"`
}

// ============================================================================
// Tool 5 Implementation: delivery_update_target_runtime
// ============================================================================

type preparedRuntimePatchPlan struct {
	app             model.Application
	user            model.User
	pendingFields   []string
	changes         []aitool.PreviewChange
	project         model.Project
	existing        model.DeploymentTarget
	next            model.DeploymentTarget
	clusterChanged  bool
	internalChanged bool
	requiresRelease bool
}

func (h *Handler) prepareRuntimePatchPlan(tc *aitool.ToolContext, in deliveryUpdateTargetRuntimeInput) (preparedRuntimePatchPlan, error) {
	user, project, app, existing, db, err := h.resolveAIMutableTarget(tc, in.Project, in.Application, in.Target, authz.ActionDeploymentUpdate, "", "")
	if err != nil {
		return preparedRuntimePatchPlan{}, err
	}

	// Start from a full copy of existing so 100% of unexposed & omitted DB columns are preserved!
	next := existing
	var (
		changes       []aitool.PreviewChange
		pendingFields []string
		reqRelease    bool
	)
	recordChange := func(field string, before, after any, needsRelease bool) {
		changes = append(changes, aitool.PreviewChange{Field: field, Before: before, After: after, Action: "update"})
		if needsRelease {
			reqRelease = true
			if !slices.Contains(pendingFields, field) {
				pendingFields = append(pendingFields, field)
			}
		}
	}

	if name := strings.TrimSpace(in.Name); name != "" && name != existing.Name {
		next.Name = name
		recordChange("name", existing.Name, next.Name, false)
	}

	clusterChanged := false
	if strings.TrimSpace(in.Cluster) != "" {
		destCluster, cErr := h.resolveRuntimeClusterForProject(tc, user, project.ID, in.Cluster)
		if cErr != nil {
			return preparedRuntimePatchPlan{}, cErr
		}
		if strings.TrimSpace(destCluster.ID) != strings.TrimSpace(existing.ClusterID) {
			if err := validateTargetClusterSwitchTx(db, project.ID, app.ID, existing.ID, destCluster.ID); err != nil {
				return preparedRuntimePatchPlan{}, err
			}
			clusterChanged = true
			next.ClusterID = destCluster.ID
			recordChange("clusterId", existing.ClusterID, next.ClusterID, true)
		}
	}

	if strings.TrimSpace(in.WorkloadType) != "" {
		wt := normalizeWorkloadType(in.WorkloadType)
		if strings.TrimSpace(in.WorkloadType) != "Deployment" && strings.TrimSpace(in.WorkloadType) != "StatefulSet" {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "workloadType must be Deployment or StatefulSet")
		}
		if wt != normalizeWorkloadType(existing.WorkloadType) {
			next.WorkloadType = wt
			recordChange("workloadType", normalizeWorkloadType(existing.WorkloadType), wt, true)
		}
	}

	if strings.TrimSpace(in.ImageRef) != "" {
		img := strings.TrimSpace(in.ImageRef)
		if img != strings.TrimSpace(existing.ImageRef) {
			next.ImageRef = img
			recordChange("imageRef", existing.ImageRef, img, true)
		}
	}

	if boolVal(in.ResetImagePullPolicy, false) {
		if strings.TrimSpace(in.ImagePullPolicy) != "" {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "imagePullPolicy and resetImagePullPolicy=true are mutually exclusive")
		}
		if existing.ImagePullPolicy != "" {
			next.ImagePullPolicy = ""
			recordChange("imagePullPolicy", existing.ImagePullPolicy, "", true)
		}
	} else if strings.TrimSpace(in.ImagePullPolicy) != "" {
		ipp := normalizeImagePullPolicyValue(in.ImagePullPolicy)
		if ipp == "" {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "imagePullPolicy must be IfNotPresent, Always, or Never")
		}
		if ipp != normalizeImagePullPolicyValue(existing.ImagePullPolicy) {
			next.ImagePullPolicy = ipp
			recordChange("imagePullPolicy", normalizeImagePullPolicyValue(existing.ImagePullPolicy), ipp, true)
		}
	}

	for _, rq := range []struct {
		raw   string
		field string
		cur   string
		dst   *string
	}{
		{in.CPURequest, "cpuRequest", existing.CPURequest, &next.CPURequest},
		{in.MemoryRequest, "memoryRequest", existing.MemoryRequest, &next.MemoryRequest},
	} {
		if strings.TrimSpace(rq.raw) == "" {
			continue
		}
		q, qErr := normalizeBuildResourceQuantityValue(rq.raw, "", rq.field)
		if qErr != nil {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("deployment.resource_quantity_invalid", rq.field+" must be a positive Kubernetes quantity")
		}
		if q != rq.cur {
			*rq.dst = q
			recordChange(rq.field, rq.cur, q, true)
		}
	}

	// AutoScaling pure patch: when enabled=false, preserve existing thresholds & AutoScalingBehavior!
	if in.AutoScaling != nil {
		as := in.AutoScaling
		nextEnabled := existing.AutoScalingEnabled
		if as.Enabled != nil {
			nextEnabled = *as.Enabled
		}
		nextMin := fallbackInt(existing.AutoScalingMinReplicas, 1)
		if as.MinReplicas != nil {
			nextMin = *as.MinReplicas
		}
		nextMax := fallbackInt(existing.AutoScalingMaxReplicas, max(nextMin, fallbackInt(existing.Replicas, 1)))
		if as.MaxReplicas != nil {
			nextMax = *as.MaxReplicas
		}
		nextCPU := existing.AutoScalingCPUPercent
		if as.CPUPercent != nil {
			nextCPU = *as.CPUPercent
		}
		nextMem := existing.AutoScalingMemoryPercent
		if as.MemoryPercent != nil {
			nextMem = *as.MemoryPercent
		}
		if nextMin < 1 || nextMax < 1 || nextMax < nextMin {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "autoScaling maxReplicas must be >= minReplicas (>= 1)")
		}
		if nextCPU < 0 || nextCPU > 1000 || nextMem < 0 || nextMem > 1000 {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "autoScaling cpuPercent and memoryPercent must be between 0 and 1000")
		}
		if nextEnabled && nextCPU == 0 && nextMem == 0 {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "enabling autoScaling requires at least one of cpuPercent or memoryPercent >= 1")
		}
		if nextEnabled != existing.AutoScalingEnabled ||
			nextMin != existing.AutoScalingMinReplicas ||
			nextMax != existing.AutoScalingMaxReplicas ||
			nextCPU != existing.AutoScalingCPUPercent ||
			nextMem != existing.AutoScalingMemoryPercent {
			beforeSummary := fmt.Sprintf("enabled=%t min=%d max=%d cpu=%d%% mem=%d%%", existing.AutoScalingEnabled, existing.AutoScalingMinReplicas, existing.AutoScalingMaxReplicas, existing.AutoScalingCPUPercent, existing.AutoScalingMemoryPercent)
			next.AutoScalingEnabled = nextEnabled
			next.AutoScalingMinReplicas = nextMin
			next.AutoScalingMaxReplicas = nextMax
			next.AutoScalingCPUPercent = nextCPU
			next.AutoScalingMemoryPercent = nextMem
			// Existing AutoScalingBehavior is preserved intact on `next`!
			afterSummary := fmt.Sprintf("enabled=%t min=%d max=%d cpu=%d%% mem=%d%%", nextEnabled, nextMin, nextMax, nextCPU, nextMem)
			recordChange("autoScaling", beforeSummary, afterSummary, true)
		}
	}

	// Command & Args
	for _, sc := range []struct {
		field     string
		resetFlag string
		reset     *bool
		items     []string
		cur       string
		dst       *string
	}{
		{"command", "resetCommand", in.ResetCommand, in.Command, existing.ContainerCommand, &next.ContainerCommand},
		{"args", "resetArgs", in.ResetArgs, in.Args, existing.ContainerArgs, &next.ContainerArgs},
	} {
		if boolVal(sc.reset, false) {
			if len(sc.items) > 0 {
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", sc.field+" and "+sc.resetFlag+"=true are mutually exclusive")
			}
			if strings.TrimSpace(sc.cur) != "" {
				*sc.dst = ""
				recordChange(sc.field, decodeStringListField(sc.cur), []string{}, true)
			}
		} else if len(sc.items) > 0 {
			encoded, encErr := encodeNonEmptyStringSliceJSON(sc.items, sc.field)
			if encErr != nil {
				return preparedRuntimePatchPlan{}, encErr
			}
			if encoded != sc.cur {
				*sc.dst = encoded
				recordChange(sc.field, decodeStringListField(sc.cur), decodeStringListField(encoded), true)
			}
		}
	}

	// Ports upsert & remove + inbound ServiceBinding / GatewayRoute conflict checks
	if len(in.UpsertPorts) > 0 || len(in.RemovePortNames) > 0 {
		currentPorts := model.DeploymentTargetServicePorts(existing)
		removeSet := map[string]bool{}
		for _, rawName := range in.RemovePortNames {
			n := strings.ToLower(strings.TrimSpace(rawName))
			if n != "" {
				removeSet[n] = true
			}
		}
		merged := make([]model.DeploymentServicePort, 0, len(currentPorts)+len(in.UpsertPorts))
		upsertedByName := map[string]model.DeploymentServicePort{}
		upsertOrder := make([]string, 0, len(in.UpsertPorts))
		for idx, up := range in.UpsertPorts {
			if strings.TrimSpace(up.Name) == "" {
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "upsertPorts[].name is required")
			}
			normName := normalizeDeploymentServicePortName(up.Name, up.Port, idx)
			if removeSet[normName] {
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("port %q cannot be both upserted and removed", normName))
			}
			if _, dup := upsertedByName[normName]; dup {
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", fmt.Sprintf("duplicate port name %q in upsertPorts", normName))
			}
			upsertedByName[normName] = model.DeploymentServicePort{Name: normName, Port: up.Port, AppProtocol: normalizeAppProtocol(up.AppProtocol)}
			upsertOrder = append(upsertOrder, normName)
		}

		consumedUpsert := map[string]bool{}
		for _, cp := range currentPorts {
			if removeSet[cp.Name] {
				continue
			}
			if replacement, exists := upsertedByName[cp.Name]; exists {
				merged = append(merged, replacement)
				consumedUpsert[cp.Name] = true
			} else {
				merged = append(merged, cp)
			}
		}
		for _, normName := range upsertOrder {
			if !consumedUpsert[normName] {
				merged = append(merged, upsertedByName[normName])
			}
		}
		if len(merged) == 0 {
			return preparedRuntimePatchPlan{}, aitool.BadRequest("deployment_target.ports_empty", "cannot remove all service ports; at least one port must remain")
		}
		scratchCtx, rec := newScratchGin(tc)
		validatedPorts, ok := normalizeDeploymentServicePorts(scratchCtx, merged, 0)
		if !ok {
			return preparedRuntimePatchPlan{}, toolErrorFromRecorder(rec, http.StatusBadRequest, "deployment_target.ports_invalid", "service ports are invalid")
		}
		if err := validateTargetPortsDependenciesTx(db, project.ID, existing.ID, validatedPorts); err != nil {
			return preparedRuntimePatchPlan{}, err
		}
		encodedPorts := model.EncodeDeploymentServicePorts(validatedPorts, validatedPorts[0].Port)
		if encodedPorts != existing.ServicePorts {
			next.ServicePorts = encodedPorts
			recordChange("servicePorts", currentPorts, validatedPorts, true)
		}
	}

	// Probes patch & clear
	clearProbeSet := map[string]bool{}
	for _, pName := range in.ClearProbes {
		pName = strings.TrimSpace(pName)
		switch pName {
		case "readiness", "liveness", "startup":
			clearProbeSet[pName] = true
		default:
			return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "clearProbes items must be readiness, liveness, or startup")
		}
	}
	var readinessSpec, livenessSpec, startupSpec *aiProbeSpec
	if in.Probes != nil {
		readinessSpec, livenessSpec, startupSpec = in.Probes.Readiness, in.Probes.Liveness, in.Probes.Startup
	}
	for _, pr := range []struct {
		name string
		spec *aiProbeSpec
		cur  string
		dst  *string
	}{
		{"readiness", readinessSpec, existing.ReadinessProbe, &next.ReadinessProbe},
		{"liveness", livenessSpec, existing.LivenessProbe, &next.LivenessProbe},
		{"startup", startupSpec, existing.StartupProbe, &next.StartupProbe},
	} {
		if clearProbeSet[pr.name] {
			if pr.spec != nil {
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", pr.name+" probe cannot be both set and cleared")
			}
			if pr.cur != "" {
				*pr.dst = ""
				recordChange("probes."+pr.name, "configured", "cleared", true)
			}
		} else if pr.spec != nil {
			rawProbe, pErr := marshalAndValidateProbeSpec(tc, *pr.spec, "probes."+pr.name)
			if pErr != nil {
				return preparedRuntimePatchPlan{}, pErr
			}
			if rawProbe != pr.cur {
				*pr.dst = rawProbe
				recordChange("probes."+pr.name, pr.cur != "", rawProbe, true)
			}
		}
	}

	// Security & Scheduling patch
	if in.SecurityAndScheduling != nil {
		sec := in.SecurityAndScheduling
		if boolVal(sec.ClearSecurityContext, false) {
			if existing.RunAsUser != "" || existing.RunAsGroup != "" || existing.FSGroup != "" || existing.ReadOnlyRootFilesystem {
				next.RunAsUser = ""
				next.RunAsGroup = ""
				next.FSGroup = ""
				next.ReadOnlyRootFilesystem = false
				recordChange("securityContext", "custom", "cleared", true)
			}
		} else {
			for _, sf := range []struct {
				name      string
				clearFlag string
				clear     *bool
				val       *int64
				cur       string
				dst       *string
			}{
				{"runAsUser", "clearRunAsUser", sec.ClearRunAsUser, sec.RunAsUser, existing.RunAsUser, &next.RunAsUser},
				{"runAsGroup", "clearRunAsGroup", sec.ClearRunAsGroup, sec.RunAsGroup, existing.RunAsGroup, &next.RunAsGroup},
				{"fsGroup", "clearFsGroup", sec.ClearFSGroup, sec.FSGroup, existing.FSGroup, &next.FSGroup},
			} {
				if boolVal(sf.clear, false) {
					if sf.val != nil {
						return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", sf.name+" and "+sf.clearFlag+"=true are mutually exclusive")
					}
					if sf.cur != "" {
						*sf.dst = ""
						recordChange("securityAndScheduling."+sf.name, sf.cur, "", true)
					}
				} else if sf.val != nil {
					if *sf.val < 0 {
						return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", sf.name+" must be >= 0")
					}
					val := strconv.FormatInt(*sf.val, 10)
					if val != strings.TrimSpace(sf.cur) {
						*sf.dst = val
						recordChange("securityAndScheduling."+sf.name, sf.cur, val, true)
					}
				}
			}
			if sec.ReadOnlyRootFilesystem != nil && *sec.ReadOnlyRootFilesystem != existing.ReadOnlyRootFilesystem {
				next.ReadOnlyRootFilesystem = *sec.ReadOnlyRootFilesystem
				recordChange("securityAndScheduling.readOnlyRootFilesystem", existing.ReadOnlyRootFilesystem, next.ReadOnlyRootFilesystem, true)
			}
		}

		if boolVal(sec.ClearNodeSelector, false) {
			if len(sec.SetNodeSelector) > 0 || len(sec.RemoveNodeSelectorKeys) > 0 {
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "clearNodeSelector=true cannot be combined with setNodeSelector or removeNodeSelectorKeys")
			}
			if strings.TrimSpace(existing.NodeSelector) != "" {
				next.NodeSelector = ""
				recordChange("securityAndScheduling.nodeSelector", decodeStringMapField(existing.NodeSelector), map[string]string{}, true)
			}
		} else if len(sec.SetNodeSelector) > 0 || len(sec.RemoveNodeSelectorKeys) > 0 {
			nsMap := decodeStringMapField(existing.NodeSelector)
			for _, rk := range sec.RemoveNodeSelectorKeys {
				delete(nsMap, strings.TrimSpace(rk))
			}
			for k, v := range sec.SetNodeSelector {
				k = strings.TrimSpace(k)
				if k == "" {
					return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "nodeSelector key cannot be empty")
				}
				nsMap[k] = strings.TrimSpace(v)
			}
			encodedNS := ""
			if len(nsMap) > 0 {
				rawNS, _ := json.Marshal(nsMap)
				encodedNS = string(rawNS)
			}
			if encodedNS != strings.TrimSpace(existing.NodeSelector) {
				next.NodeSelector = encodedNS
				recordChange("securityAndScheduling.nodeSelector", decodeStringMapField(existing.NodeSelector), nsMap, true)
			}
		}
	}

	// InternalOnly
	internalChanged := false
	if in.InternalOnly != nil && *in.InternalOnly != existing.InternalOnly {
		if *in.InternalOnly {
			if err := ensureNoActiveGatewayRoutesTx(db, existing.ID, "deployment_target.internal_has_routes", "remove active gateway routes of this deployment target before making it internalOnly"); err != nil {
				return preparedRuntimePatchPlan{}, err
			}
		}
		internalChanged = true
		next.InternalOnly = *in.InternalOnly
		recordChange("internalOnly", existing.InternalOnly, next.InternalOnly, false)
	}

	// Governance
	if in.Governance != nil {
		gov := in.Governance
		if gov.Enabled != nil && *gov.Enabled != existing.Enabled {
			next.Enabled = *gov.Enabled
			recordChange("governance.enabled", existing.Enabled, next.Enabled, false)
		}
		if gov.RequireApproval != nil && *gov.RequireApproval != existing.RequireApproval {
			next.RequireApproval = *gov.RequireApproval
			recordChange("governance.requireApproval", existing.RequireApproval, next.RequireApproval, false)
		}
		if policy := strings.TrimSpace(gov.WebConsolePolicy); policy != "" {
			var desiredOverride *bool
			switch policy {
			case "inherit":
				desiredOverride = nil
			case "disabled":
				f := false
				desiredOverride = &f
			default:
				return preparedRuntimePatchPlan{}, aitool.BadRequest("argument_invalid", "governance.webConsolePolicy must be inherit or disabled")
			}
			curPolicy := "inherit"
			if existing.WebConsoleEnabled != nil && !*existing.WebConsoleEnabled {
				curPolicy = "disabled"
			}
			if policy != curPolicy {
				next.WebConsoleEnabled = desiredOverride
				recordChange("governance.webConsolePolicy", curPolicy, policy, false)
			}
		}
	}

	// Preserve platform-managed service account identity when applicable
	scratchCtx, rec := newScratchGin(tc)
	preserveIdentity, ok := h.shouldPreserveSystemComponentServiceAccount(scratchCtx, project, existing, next.ClusterID)
	if !ok {
		return preparedRuntimePatchPlan{}, toolErrorFromRecorder(rec, http.StatusInternalServerError, "database.query_failed", "system component check failed")
	}
	if preserveIdentity {
		next.ServiceAccountName = existing.ServiceAccountName
		next.AutomountServiceAccountToken = existing.AutomountServiceAccountToken
	}

	return preparedRuntimePatchPlan{
		user:            user,
		project:         project,
		app:             app,
		existing:        existing,
		next:            next,
		clusterChanged:  clusterChanged,
		internalChanged: internalChanged,
		requiresRelease: reqRelease,
		pendingFields:   pendingFields,
		changes:         changes,
	}, nil
}

func validateTargetClusterSwitchTx(db *gorm.DB, projectID, appID, targetID, nextClusterID string) error {
	var releaseCount int64
	if err := db.Model(&model.Release{}).
		Where("project_id = ? AND application_id = ? AND deployment_target_id = ?", projectID, appID, targetID).
		Count(&releaseCount).Error; err != nil {
		return aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	if releaseCount > 0 {
		return aitool.NewErrorWithHint(
			http.StatusConflict,
			"deployment_target.cluster_immutable_after_deploy",
			"cannot switch runtime cluster after a release has been created for this deployment target",
			"Use `delivery_create_target` with `cloneFromStage` to create a target in the new cluster instead.",
		)
	}

	var mounts []model.DeploymentVolumeMount
	if err := db.Where("project_id = ? AND deployment_target_id = ? AND source_type = ? AND activation_state <> ?",
		projectID, targetID, model.DeploymentVolumeSourceProjectVolume, model.DeploymentVolumeActivationReleasePending).
		Find(&mounts).Error; err != nil {
		return aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	for _, m := range mounts {
		if m.ProjectVolumeID == nil || strings.TrimSpace(*m.ProjectVolumeID) == "" {
			continue
		}
		var vol model.ProjectVolume
		if err := db.First(&vol, "id = ? AND project_id = ?", *m.ProjectVolumeID, projectID).Error; err == nil {
			if strings.TrimSpace(vol.ClusterID) != strings.TrimSpace(nextClusterID) {
				return aitool.Conflict("volume.incompatible_cluster", fmt.Sprintf("bound projectVolume %s belongs to cluster %s and cannot move to %s", vol.ID, vol.ClusterID, nextClusterID))
			}
		}
	}

	if err := ensureNoActiveGatewayRoutesTx(db, targetID, "deployment_target.gateway_route_in_use", "remove active gateway routes before switching runtime cluster"); err != nil {
		return err
	}

	var activeBindings int64
	if err := db.Model(&model.ServiceBinding{}).
		Where("project_id = ? AND enabled = ? AND (source_deployment_target_id = ? OR target_deployment_target_id = ?)", projectID, true, targetID, targetID).
		Count(&activeBindings).Error; err != nil {
		return aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	if activeBindings > 0 {
		return aitool.Conflict("service_binding_in_use", "remove active inbound/outbound service bindings before switching runtime cluster")
	}
	return nil
}

func validateTargetPortsDependenciesTx(db *gorm.DB, projectID, targetID string, nextPorts []model.DeploymentServicePort) error {
	byName := make(map[string]int, len(nextPorts))
	byPort := make(map[int]bool, len(nextPorts))
	for _, p := range nextPorts {
		byName[p.Name] = p.Port
		byPort[p.Port] = true
	}

	var inboundBindings []model.ServiceBinding
	if err := db.Where("project_id = ? AND target_deployment_target_id = ? AND enabled = ?", projectID, targetID, true).Find(&inboundBindings).Error; err != nil {
		return aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	var brokenBindings []string
	for _, b := range inboundBindings {
		ok := false
		for _, candidate := range nextPorts {
			if strings.TrimSpace(b.TargetPortName) != "" && candidate.Name != strings.TrimSpace(b.TargetPortName) {
				continue
			}
			if b.TargetPort > 0 && candidate.Port != b.TargetPort {
				continue
			}
			ok = true
			break
		}
		if !ok {
			brokenBindings = append(brokenBindings, b.ID)
		}
	}
	if len(brokenBindings) > 0 {
		tErr := aitool.Conflict("service_binding_in_use", fmt.Sprintf("changing/removing port breaks active inbound service binding(s): %s", strings.Join(brokenBindings, ", ")))
		tErr.Details = map[string]any{"affectedServiceBindingIds": brokenBindings}
		return tErr
	}

	var routes []model.GatewayRoute
	if err := db.Where("deployment_target_id = ? AND delete_status = ?", targetID, "active").Find(&routes).Error; err != nil {
		return aitool.NewError(http.StatusInternalServerError, "database.query_failed", err.Error())
	}
	var brokenRoutes []string
	for _, r := range routes {
		if !byPort[r.ServicePort] {
			brokenRoutes = append(brokenRoutes, fmt.Sprintf("%s (%s%s -> :%d)", r.ID, r.Host, r.Path, r.ServicePort))
		}
	}
	if len(brokenRoutes) > 0 {
		tErr := aitool.Conflict("deployment_target.gateway_route_in_use", fmt.Sprintf("changing/removing port breaks active gateway route(s): %s", strings.Join(brokenRoutes, ", ")))
		tErr.Details = map[string]any{"affectedGatewayRoutes": brokenRoutes}
		return tErr
	}
	return nil
}

func encodeNonEmptyStringSliceJSON(items []string, fieldName string) (string, error) {
	cleaned := make([]string, 0, len(items))
	for _, s := range items {
		if strings.TrimSpace(s) == "" {
			return "", aitool.BadRequest("argument_invalid", fieldName+" elements cannot be empty strings")
		}
		cleaned = append(cleaned, s)
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return "", aitool.BadRequest("argument_invalid", err.Error())
	}
	return string(raw), nil
}

func marshalAndValidateProbeSpec(tc *aitool.ToolContext, spec aiProbeSpec, label string) (string, error) {
	handlerCount := 0
	var p corev1.Probe
	if spec.HTTPGet != nil {
		handlerCount++
		scheme := corev1.URISchemeHTTP
		if strings.EqualFold(strings.TrimSpace(spec.HTTPGet.Scheme), "HTTPS") {
			scheme = corev1.URISchemeHTTPS
		}
		headers := make([]corev1.HTTPHeader, 0, len(spec.HTTPGet.HTTPHeaders))
		for _, h := range spec.HTTPGet.HTTPHeaders {
			headers = append(headers, corev1.HTTPHeader{Name: strings.TrimSpace(h.Name), Value: h.Value})
		}
		p.HTTPGet = &corev1.HTTPGetAction{
			Path:        fallback(strings.TrimSpace(spec.HTTPGet.Path), "/"),
			Port:        intstr.FromInt32(int32(spec.HTTPGet.Port)),
			Host:        strings.TrimSpace(spec.HTTPGet.Host),
			Scheme:      scheme,
			HTTPHeaders: headers,
		}
	}
	if spec.TCPSocket != nil {
		handlerCount++
		p.TCPSocket = &corev1.TCPSocketAction{
			Port: intstr.FromInt32(int32(spec.TCPSocket.Port)),
			Host: strings.TrimSpace(spec.TCPSocket.Host),
		}
	}
	if spec.Exec != nil {
		handlerCount++
		if len(spec.Exec.Command) == 0 {
			return "", aitool.BadRequest("argument_invalid", label+".exec.command cannot be empty")
		}
		p.Exec = &corev1.ExecAction{Command: append([]string(nil), spec.Exec.Command...)}
	}
	if spec.GRPC != nil {
		handlerCount++
		var svc *string
		if s := strings.TrimSpace(spec.GRPC.Service); s != "" {
			svc = &s
		}
		p.GRPC = &corev1.GRPCAction{Port: int32(spec.GRPC.Port), Service: svc}
	}
	if handlerCount != 1 {
		return "", aitool.BadRequest("argument_invalid", label+" must specify exactly one of httpGet, tcpSocket, exec, or grpc")
	}
	if spec.InitialDelaySeconds != nil {
		p.InitialDelaySeconds = *spec.InitialDelaySeconds
	}
	if spec.PeriodSeconds != nil {
		p.PeriodSeconds = *spec.PeriodSeconds
	}
	if spec.TimeoutSeconds != nil {
		p.TimeoutSeconds = *spec.TimeoutSeconds
	}
	if spec.SuccessThreshold != nil {
		p.SuccessThreshold = *spec.SuccessThreshold
	}
	if spec.FailureThreshold != nil {
		p.FailureThreshold = *spec.FailureThreshold
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return "", aitool.BadRequest("argument_invalid", err.Error())
	}
	scratchCtx, rec := newScratchGin(tc)
	normalized, ok := normalizeProbeJSON(scratchCtx, string(encoded), label)
	if !ok {
		return "", toolErrorFromRecorder(rec, http.StatusBadRequest, "argument_invalid", label+" is invalid")
	}
	return normalized, nil
}

func (h *Handler) previewDeliveryUpdateTargetRuntime(tc *aitool.ToolContext, in deliveryUpdateTargetRuntimeInput) (*aitool.PreviewResult, error) {
	plan, err := h.prepareRuntimePatchPlan(tc, in)
	if err != nil {
		return nil, err
	}
	var warnings []string
	if plan.requiresRelease {
		warnings = append(warnings, "Spec changes require calling `delivery_deploy_target` to take effect on live Kubernetes Pods.")
	}
	if in.Governance != nil && in.Governance.Enabled != nil && !*in.Governance.Enabled {
		warnings = append(warnings, "Setting governance.enabled=false blocks new releases/auto-deploys without stopping running Pods; call `delivery_scale_target(replicas: 0)` to stop Pods.")
	}
	return &aitool.PreviewResult{
		Preview: aitool.ApprovalPreview{
			Summary:        fmt.Sprintf("更新部署目标 %s/%s 运行时配置", plan.app.Identifier, plan.existing.Stage),
			TargetResource: fmt.Sprintf("%s/%s", plan.app.Identifier, plan.existing.Stage),
			TargetID:       plan.existing.ID,
			ProjectID:      plan.project.ID,
			Changes:        plan.changes,
			Warnings:       warnings,
		},
	}, nil
}

func (h *Handler) executeDeliveryUpdateTargetRuntime(tc *aitool.ToolContext, in deliveryUpdateTargetRuntimeInput) (deliveryUpdateTargetRuntimeOutput, error) {
	plan, err := h.prepareRuntimePatchPlan(tc, in)
	if err != nil {
		return deliveryUpdateTargetRuntimeOutput{}, err
	}
	ctx := tc.Context()
	db := h.aiDB(tc)
	next := plan.next

	txErr := db.Transaction(func(tx *gorm.DB) error {
		locked, err := h.lockMutableTargetTx(tx, plan.project.ID, next.ID)
		if err != nil {
			return err
		}
		if plan.clusterChanged {
			if err := validateTargetClusterSwitchTx(tx, plan.project.ID, plan.app.ID, next.ID, next.ClusterID); err != nil {
				return err
			}
		}
		if err := validateTargetPortsDependenciesTx(tx, plan.project.ID, next.ID, model.DeploymentTargetServicePorts(next)); err != nil {
			return err
		}
		if next.InternalOnly {
			if err := ensureNoActiveGatewayRoutesTx(tx, next.ID, "deployment_target.internal_has_routes", "remove active gateway routes before making target internalOnly"); err != nil {
				return err
			}
		}
		// Keep concurrently owned config/secret columns from the locked row!
		next.EnvVars = locked.EnvVars
		next.SecretRefs = locked.SecretRefs
		next.ConfigFiles = locked.ConfigFiles
		next.SecretFiles = locked.SecretFiles
		next.RuntimeConfigRefs = locked.RuntimeConfigRefs
		next.Replicas = locked.Replicas
		next.Stage = locked.Stage
		next.CreatedBy = locked.CreatedBy
		next.CreatedAt = locked.CreatedAt
		return tx.Save(&next).Error
	})
	if txErr != nil {
		if te, ok := aitool.AsToolError(txErr); ok {
			return deliveryUpdateTargetRuntimeOutput{}, te
		}
		return deliveryUpdateTargetRuntimeOutput{}, aitool.NewError(http.StatusBadRequest, "deployment_target.update_failed", txErr.Error())
	}

	h.host.AuditWithContext(plan.user.ID, "deployment_target.update", next.ID, true, next.Stage, ctx)
	h.reconcileNetworkPolicyAfterTargetUpdate(ctx, db, plan.user.ID, plan.project.ID, next, plan.internalChanged, plan.clusterChanged)

	return deliveryUpdateTargetRuntimeOutput{
		ID:                 next.ID,
		DeploymentTargetID: next.ID,
		ProjectID:          plan.project.ID,
		ApplicationID:      plan.app.ID,
		Name:               next.Name,
		Stage:              next.Stage,
		ClusterID:          next.ClusterID,
		WorkloadType:       normalizeWorkloadType(next.WorkloadType),
		ImageRef:           next.ImageRef,
		CPURequest:         next.CPURequest,
		MemoryRequest:      next.MemoryRequest,
		ServicePorts:       model.DeploymentTargetServicePorts(next),
		InternalOnly:       next.InternalOnly,
		Enabled:            next.Enabled,
		RequireApproval:    next.RequireApproval,
		RequiresRelease:    plan.requiresRelease,
		PendingFields:      plan.pendingFields,
	}, nil
}
