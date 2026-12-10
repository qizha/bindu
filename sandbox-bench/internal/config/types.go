package config

import "sandbox-bench/internal/workload"

type Experiment struct {
	SchemaVersion    string                `yaml:"schema_version" json:"schema_version"`
	ExperimentID     string                `yaml:"experiment_id" json:"experiment_id"`
	ExperimentTypes  []string              `yaml:"experiment_types,omitempty" json:"experiment_types,omitempty"`
	Seed             int64                 `yaml:"seed" json:"seed"`
	SandboxPlatform  SandboxPlatformConfig `yaml:"sandbox_platform" json:"sandbox_platform"`
	HostObservation  HostObservationConfig `yaml:"host_observation" json:"host_observation"`
	Guest            GuestConfig           `yaml:"guest" json:"guest"`
	Matrix           MatrixConfig          `yaml:"matrix" json:"matrix"`
	Workload         WorkloadConfig        `yaml:"workload" json:"workload"`
	Workloads        []WorkloadConfig      `yaml:"workloads,omitempty" json:"workloads,omitempty"`
	Execution        ExecutionConfig       `yaml:"execution" json:"execution"`
	Statistics       StatisticsConfig      `yaml:"statistics" json:"statistics"`
	Collectors       CollectorConfig       `yaml:"collectors" json:"collectors"`
	Storage          StorageConfig         `yaml:"storage" json:"storage"`
	Cleanup          CleanupConfig         `yaml:"cleanup" json:"cleanup"`
	CalibrationFiles map[string]string     `yaml:"calibration_files,omitempty" json:"calibration_files,omitempty"`
	ResolvedProvider string                `yaml:"-" json:"resolved_provider"`
}

type SandboxPlatformConfig struct {
	DefaultProvider string                    `yaml:"default_provider" json:"default_provider"`
	Providers       map[string]ProviderConfig `yaml:"providers" json:"providers"`
}

type ProviderConfig struct {
	Type             string              `yaml:"type" json:"type"`
	Enabled          bool                `yaml:"enabled" json:"enabled"`
	AggregateRelease string              `yaml:"aggregate_release,omitempty" json:"aggregate_release,omitempty"`
	E2B              E2BConfig           `yaml:"e2b" json:"e2b"`
	NUMAPlacement    NUMAPlacementConfig `yaml:"numa_placement" json:"numa_placement"`
	GuestControl     GuestControlConfig  `yaml:"guest_control" json:"guest_control"`
	TemplateBindings []TemplateBinding   `yaml:"template_bindings,omitempty" json:"template_bindings,omitempty"`
	NodeObserver     NodeObserverConfig  `yaml:"node_observer" json:"node_observer"`
}

type E2BConfig struct {
	Mode           string `yaml:"mode" json:"mode"`
	BridgeUDS      string `yaml:"bridge_uds" json:"bridge_uds"`
	APIEndpoint    string `yaml:"api_endpoint" json:"api_endpoint"`
	APIKeyFile     string `yaml:"api_key_file" json:"api_key_file"`
	SDKPackage     string `yaml:"sdk_package" json:"sdk_package"`
	SDKVersion     string `yaml:"sdk_version" json:"sdk_version"`
	TimeoutSeconds int    `yaml:"timeout_seconds" json:"timeout_seconds"`
}

type GuestControlConfig struct {
	Mode        string `yaml:"mode" json:"mode"`
	AgentBinary string `yaml:"agent_binary" json:"agent_binary"`
}

type NodeObserverConfig struct {
	Enabled   bool   `yaml:"enabled" json:"enabled"`
	Trusted   bool   `yaml:"trusted" json:"trusted"`
	Endpoint  string `yaml:"endpoint" json:"endpoint"`
	TokenFile string `yaml:"token_file" json:"token_file"`
}

type NUMAPlacementConfig struct {
	Mode                       string            `yaml:"mode" json:"mode"`
	DefaultDomain              string            `yaml:"default_domain" json:"default_domain"`
	RequireRuntimeVerification bool              `yaml:"require_runtime_verification" json:"require_runtime_verification"`
	DeterministicRoute         bool              `yaml:"deterministic_route" json:"deterministic_route"`
	RouteVerified              bool              `yaml:"route_verified" json:"route_verified"`
	Domains                    []PlacementDomain `yaml:"domains" json:"domains"`
}

type PlacementDomain struct {
	ID                     string              `yaml:"id" json:"id"`
	NUMAMode               string              `yaml:"numa_mode" json:"numa_mode"`
	Scope                  string              `yaml:"scope" json:"scope"`
	EndpointAlias          string              `yaml:"endpoint_alias" json:"endpoint_alias"`
	APIEndpoint            string              `yaml:"api_endpoint" json:"api_endpoint"`
	APIKeyFile             string              `yaml:"api_key_file" json:"api_key_file"`
	CPUNodes               []int               `yaml:"cpu_nodes" json:"cpu_nodes"`
	MemoryNodes            []int               `yaml:"memory_nodes" json:"memory_nodes"`
	MemoryPolicy           string              `yaml:"memory_policy" json:"memory_policy"`
	SpreadTolerancePercent float64             `yaml:"spread_tolerance_percent" json:"spread_tolerance_percent"`
	UnitDropin             string              `yaml:"unit_dropin" json:"unit_dropin"`
	UnitDropinHash         string              `yaml:"unit_dropin_hash" json:"unit_dropin_hash"`
	Verification           string              `yaml:"verification" json:"verification"`
	TemplateBindings       []TemplateBinding   `yaml:"template_bindings,omitempty" json:"template_bindings,omitempty"`
	NodeObserver           *NodeObserverConfig `yaml:"node_observer,omitempty" json:"node_observer,omitempty"`
}

type TemplateBinding struct {
	TemplateID        string `yaml:"template_id" json:"template_id"`
	VCPUCount         int    `yaml:"vcpu_count" json:"vcpu_count"`
	MemoryMiB         int    `yaml:"memory_mib" json:"memory_mib"`
	GuestAgentVersion string `yaml:"guest_agent_version" json:"guest_agent_version"`
	ContentHash       string `yaml:"content_hash" json:"content_hash"`
	Ready             bool   `yaml:"ready" json:"ready"`
}

type TemplateRequest struct {
	VCPUCount         int
	MemoryMiB         int
	GuestAgentVersion string
	ContentHash       string
}

type HostObservationConfig struct {
	ReservedCPUs                  []int  `yaml:"reserved_cpus" json:"reserved_cpus"`
	AvailablePhysicalCPUs         int    `yaml:"available_physical_cpus" json:"available_physical_cpus"`
	StorageRoot                   string `yaml:"storage_root" json:"storage_root"`
	RequireVerifiedSandboxMapping bool   `yaml:"require_verified_sandbox_mapping" json:"require_verified_sandbox_mapping"`
}

type GuestConfig struct {
	AgentVersion  string `yaml:"agent_version" json:"agent_version"`
	AuthTokenFile string `yaml:"auth_token_file" json:"auth_token_file"`
	MemoryMiB     int    `yaml:"memory_mib" json:"memory_mib"`
}

type MatrixConfig struct {
	VCPUCounts       []int    `yaml:"vcpu_counts" json:"vcpu_counts"`
	ActiveDensities  []int    `yaml:"active_densities" json:"active_densities"`
	NeighborCounts   []int    `yaml:"neighbor_counts,omitempty" json:"neighbor_counts,omitempty"`
	NUMAModes        []string `yaml:"numa_modes" json:"numa_modes"`
	NeighborProfiles []string `yaml:"neighbor_profiles" json:"neighbor_profiles"`
	PressureLevels   []string `yaml:"pressure_levels" json:"pressure_levels"`
}

type WorkloadConfig struct {
	ID             string           `yaml:"id" json:"id"`
	Version        workload.Version `yaml:"version" json:"version"`
	CacheState     string           `yaml:"cache_state" json:"cache_state"`
	ContentHash    string           `yaml:"content_hash,omitempty" json:"content_hash,omitempty"`
	SLOMS          float64          `yaml:"slo_ms" json:"slo_ms"`
	SuccessRateMin float64          `yaml:"success_rate_min" json:"success_rate_min"`
}

type ExecutionConfig struct {
	IndependentRuns    int    `yaml:"independent_runs" json:"independent_runs"`
	TasksPerCell       int    `yaml:"tasks_per_cell" json:"tasks_per_cell"`
	WarmupTasks        int    `yaml:"warmup_tasks" json:"warmup_tasks"`
	WarmupRuns         int    `yaml:"warmup_runs" json:"warmup_runs"`
	Arrival            string `yaml:"arrival" json:"arrival"`
	ArrivalIntervalMS  int    `yaml:"arrival_interval_ms,omitempty" json:"arrival_interval_ms,omitempty"`
	RandomizeCellOrder bool   `yaml:"randomize_cell_order" json:"randomize_cell_order"`
	TimeoutSeconds     int    `yaml:"timeout_seconds" json:"timeout_seconds"`
	Mode               string `yaml:"mode" json:"mode"`
}

type StatisticsConfig struct {
	ConfidenceLevel  float64 `yaml:"confidence_level" json:"confidence_level"`
	BootstrapSamples int     `yaml:"bootstrap_samples" json:"bootstrap_samples"`
	ReportP99        bool    `yaml:"report_p99" json:"report_p99"`
	MinP99Samples    int     `yaml:"min_p99_samples" json:"min_p99_samples"`
}

type CollectorConfig struct {
	Proc   bool   `yaml:"proc" json:"proc"`
	Cgroup bool   `yaml:"cgroup" json:"cgroup"`
	Guest  bool   `yaml:"guest" json:"guest"`
	Perf   string `yaml:"perf" json:"perf"`
	EBPF   string `yaml:"ebpf" json:"ebpf"`
}

type StorageConfig struct {
	Mode string `yaml:"mode" json:"mode"`
}
type CleanupConfig struct {
	Always        bool `yaml:"always" json:"always"`
	KeepOnFailure bool `yaml:"keep_on_failure" json:"keep_on_failure"`
}

type PlatformRelease struct{ AggregateRelease, SDKVersion string }
type CapabilityView struct {
	NUMALocal, NUMARemote, NUMASpread bool
	NUMAVerification                  string
	SharedStorage, IsolatedStorage    bool
}

type DensityCell struct {
	VCPUCount int
	Density   int
	OCR       float64
	Group     string
}
