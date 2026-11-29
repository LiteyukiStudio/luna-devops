package model

import "time"

// RuntimeObservation is an immutable minute observation used as billing input.
// It is not a cache for current runtime state; live APIs continue to read Kubernetes.
type RuntimeObservation struct {
	PeriodStart       time.Time `gorm:"uniqueIndex:idx_runtime_observations_target_period;not null" json:"periodStart"`
	PeriodEnd         time.Time `gorm:"not null" json:"periodEnd"`
	WorkloadCreatedAt time.Time `gorm:"not null" json:"workloadCreatedAt"`
	ObservedAt        time.Time `gorm:"not null" json:"observedAt"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
	// The four policy percentages are the render-time policy annotated on the
	// workload Pod template; all are nil when the workload predates it.
	CPURequestPercent    *int   `json:"cpuRequestPercent"`
	MemoryRequestPercent *int   `json:"memoryRequestPercent"`
	CPULimitPercent      *int   `json:"cpuLimitPercent"`
	MemoryLimitPercent   *int   `json:"memoryLimitPercent"`
	ID                   string `gorm:"primaryKey" json:"id"`
	DeploymentTargetID   string `gorm:"uniqueIndex:idx_runtime_observations_target_period;index;not null" json:"deploymentTargetId"`
	RuntimeClusterID     string `gorm:"index;not null" json:"runtimeClusterId"`
	ProjectID            string `gorm:"index;not null" json:"projectId"`
	// EffectiveCPURequest and EffectiveMemoryRequest are the per-replica sums of
	// container requests read from the workload Pod template at observation time.
	EffectiveCPURequest    string `gorm:"not null" json:"effectiveCpuRequest"`
	EffectiveMemoryRequest string `gorm:"not null" json:"effectiveMemoryRequest"`
	Status                 string `gorm:"not null" json:"status"`
	ObservationCode        string `gorm:"not null" json:"observationCode"`
	CPUUsageMilli          int64  `gorm:"not null" json:"cpuUsageMilli"`
	MemoryUsageBytes       int64  `gorm:"not null" json:"memoryUsageBytes"`
	PodCount               int    `gorm:"not null" json:"podCount"`
	ContainerCount         int    `gorm:"not null" json:"containerCount"`
	DesiredReplicas        int32  `gorm:"not null" json:"desiredReplicas"`
	UpdatedReplicas        int32  `gorm:"not null" json:"updatedReplicas"`
	ReadyReplicas          int32  `gorm:"not null" json:"readyReplicas"`
	AvailableReplicas      int32  `gorm:"not null" json:"availableReplicas"`
	MetricsAvailable       bool   `gorm:"not null" json:"metricsAvailable"`
}

// RuntimeCPUCursor stores the last committed Kubelet cgroup cumulative CPU
// counter watermark per workload container for minute delta calculation.
type RuntimeCPUCursor struct {
	PeriodStart          time.Time `gorm:"not null"`
	SampleAt             time.Time `gorm:"not null"`
	UpdatedAt            time.Time `gorm:"index:idx_runtime_cpu_cursors_updated_at;not null"`
	ContainerStartAt     *time.Time
	RuntimeClusterID     string `gorm:"primaryKey;not null"`
	PodUID               string `gorm:"primaryKey;not null"`
	ContainerName        string `gorm:"primaryKey;not null"`
	DeploymentTargetID   string `gorm:"index:idx_runtime_cpu_cursors_target;not null"`
	UsageCoreNanoSeconds int64  `gorm:"not null"`
}
