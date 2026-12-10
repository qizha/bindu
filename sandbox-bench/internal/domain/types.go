package domain

import "time"

type TaskRole string

const (
	RoleVictim         TaskRole = "victim"
	RoleNeighbor       TaskRole = "neighbor"
	RoleMeasuredWorker TaskRole = "measured_worker"
)

type TaskResult struct {
	RunID             string    `json:"run_id"`
	IndependentRun    int       `json:"independent_run"`
	CellID            string    `json:"cell_id"`
	TaskID            string    `json:"task_id"`
	SandboxID         string    `json:"sandbox_id"`
	Role              TaskRole  `json:"role"`
	Provider          string    `json:"provider"`
	PlatformSandboxID string    `json:"platform_sandbox_id"`
	TemplateID        string    `json:"template_id"`
	NodeID            string    `json:"node_id"`
	PlacementDomainID string    `json:"placement_domain_id"`
	NUMAModeRequested string    `json:"numa_mode_requested"`
	NUMAModeActual    string    `json:"numa_mode_actual"`
	NUMAControlScope  string    `json:"numa_control_scope"`
	NUMAVerification  string    `json:"numa_verification"`
	WorkloadID        string    `json:"workload_id"`
	WorkloadVersion   string    `json:"workload_version"`
	SLOMS             float64   `json:"slo_ms,omitempty"`
	SuccessRateMin    float64   `json:"success_rate_min,omitempty"`
	InputHash         string    `json:"input_hash"`
	SubmitTime        time.Time `json:"submit_time"`
	AvailableTime     time.Time `json:"available_time"`
	AE2ELMS           float64   `json:"ae2el_ms"`
	TTIMS             float64   `json:"tti_ms"`
	TELMS             float64   `json:"tel_ms"`
	HarnessMS         float64   `json:"harness_ms"`
	ModelReplayMS     float64   `json:"model_replay_ms"`
	Success           bool      `json:"success"`
	QualityPass       bool      `json:"quality_pass"`
	SLOPass           bool      `json:"slo_pass"`
	ErrorClass        string    `json:"error_class"`
	ErrorMessage      string    `json:"error_message,omitempty"`
	Timeout           bool      `json:"timeout"`
	RetryCount        int       `json:"retry_count"`
	ArtifactHash      string    `json:"artifact_hash"`
	TraceID           string    `json:"trace_id"`
	ExperimentType    string    `json:"experiment_type"`
	ActiveDensity     int       `json:"active_density"`
	NeighborCount     int       `json:"neighbor_count"`
	VCPUCount         int       `json:"vcpu_count"`
	GuestVCPUCount    int       `json:"guest_vcpu_count,omitempty"`
	NeighborProfile   string    `json:"neighbor_profile"`
	PressureLevel     string    `json:"pressure_level"`
	StorageMode       string    `json:"storage_mode"`
	OCR               float64   `json:"ocr"`
	OCRAvailable      bool      `json:"ocr_available"`
	Valid             bool      `json:"valid"`
	Degraded          bool      `json:"degraded"`
	WarmupRun         bool      `json:"warmup_run,omitempty"`
}

type Quality string

const (
	QualityMeasured               Quality = "measured"
	QualityDerived                Quality = "derived"
	QualityAggregateOnly          Quality = "aggregate_only"
	QualityEstimatedNotForRanking Quality = "estimated_not_for_ranking"
	QualityUnavailable            Quality = "unavailable"
	QualityUnsupported            Quality = "unsupported"
)

type MetricSample struct {
	Timestamp  time.Time         `json:"timestamp"`
	RunID      string            `json:"run_id"`
	CellID     string            `json:"cell_id"`
	Provider   string            `json:"provider"`
	HostID     string            `json:"host_id"`
	SandboxID  string            `json:"sandbox_id"`
	Source     string            `json:"source"`
	EntityType string            `json:"entity_type"`
	EntityID   string            `json:"entity_id"`
	MetricName string            `json:"metric_name"`
	Value      *float64          `json:"value"`
	Unit       string            `json:"unit"`
	Labels     map[string]string `json:"labels"`
	Quality    Quality           `json:"quality"`
	Error      string            `json:"error"`
}

func (m MetricSample) NumericValue() (float64, bool) {
	if m.Value == nil || m.Quality == QualityUnsupported || m.Quality == QualityUnavailable {
		return 0, false
	}
	return *m.Value, true
}

type RunManifest struct {
	SchemaVersion       string                 `json:"schema_version"`
	ToolVersion         string                 `json:"tool_version"`
	ProfileVersion      string                 `json:"profile_version"`
	WorkloadVersion     string                 `json:"workload_version"`
	RunID               string                 `json:"run_id"`
	CellID              string                 `json:"cell_id"`
	ExperimentType      string                 `json:"experiment_type"`
	Seed                int64                  `json:"seed"`
	ResolvedConfigHash  string                 `json:"resolved_config_hash"`
	Provider            string                 `json:"provider"`
	ProviderVersion     string                 `json:"provider_version"`
	PlatformRelease     string                 `json:"platform_release"`
	ComponentVersions   map[string]string      `json:"component_versions"`
	SDKVersion          string                 `json:"sdk_version"`
	TemplateID          string                 `json:"template_id"`
	TemplateContentHash string                 `json:"template_content_hash"`
	VMMVersion          string                 `json:"vmm_version"`
	VMMHash             string                 `json:"vmm_hash"`
	HostTopology        map[string]any         `json:"host_topology"`
	Sandboxes           []SandboxManifestEntry `json:"sandboxes"`
	Placement           PlacementManifest      `json:"placement"`
	Collectors          map[string]any         `json:"collectors"`
	DegradedItems       []string               `json:"degraded_items"`
	StartTime           time.Time              `json:"start_time"`
	EndTime             time.Time              `json:"end_time"`
	MeasurementStart    time.Time              `json:"measurement_start"`
	MeasurementEnd      time.Time              `json:"measurement_end"`
	ClockSync           map[string]any         `json:"clock_sync"`
	WarmupRun           bool                   `json:"warmup_run"`
}

type SandboxManifestEntry struct {
	SandboxID         string   `json:"sandbox_id"`
	ExecutionID       string   `json:"execution_id"`
	VCPUCount         int      `json:"vcpu_count"`
	ActualVCPUCount   int      `json:"actual_vcpu_count,omitempty"`
	MemoryMiB         int      `json:"memory_mib"`
	ActualMemoryMiB   int      `json:"actual_memory_mib,omitempty"`
	ResourceEvidence  string   `json:"resource_evidence,omitempty"`
	StorageMode       string   `json:"storage_mode"`
	Role              TaskRole `json:"role"`
	PlacementDomainID string   `json:"placement_domain_id"`
}

type PlacementManifest struct {
	RequestedMode       string         `json:"requested_mode"`
	ActualMode          string         `json:"actual_mode"`
	DomainID            string         `json:"domain_id"`
	ControlScope        string         `json:"control_scope"`
	EndpointAlias       string         `json:"endpoint_alias"`
	RouteGeneration     uint64         `json:"route_generation"`
	DropinHash          string         `json:"dropin_hash"`
	CPUNodes            []int          `json:"cpu_nodes"`
	MemoryNodes         []int          `json:"memory_nodes"`
	MemoryPolicy        string         `json:"memory_policy"`
	ActualCPUMask       string         `json:"actual_cpu_mask"`
	ActualMemoryMask    string         `json:"actual_memory_mask"`
	GuestRAMPages       map[int]uint64 `json:"guest_ram_pages"`
	NUMADistance        [][]int        `json:"numa_distance"`
	Verification        string         `json:"verification"`
	EvidenceSource      string         `json:"evidence_source"`
	VerificationFailure string         `json:"verification_failure"`
}

type CapabilityReport struct {
	Provider         string          `json:"provider"`
	ProviderVersion  string          `json:"provider_version"`
	PlatformRelease  string          `json:"platform_release"`
	Capabilities     map[string]bool `json:"capabilities"`
	NUMAControlScope string          `json:"numa_control_scope"`
	NUMAVerification string          `json:"numa_verification"`
	Gaps             []CapabilityGap `json:"gaps"`
}

type CapabilityGap struct{ Capability, Reason string }
