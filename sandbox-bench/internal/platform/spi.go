package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"sandbox-bench/internal/domain"
)

type ErrorClass string

const (
	ErrCapabilityUnsupported       ErrorClass = "capability_unsupported"
	ErrTemplateBindingMissing      ErrorClass = "template_binding_missing"
	ErrPlacementRouteMissing       ErrorClass = "placement_route_missing"
	ErrPlacementVerificationFailed ErrorClass = "placement_verification_failed"
	ErrAdmissionDenied             ErrorClass = "admission_denied"
	ErrTimeout                     ErrorClass = "timeout"
	ErrProbeFailed                 ErrorClass = "probe_failed"
	ErrPlatformError               ErrorClass = "platform_error"
	ErrResourceExhausted           ErrorClass = "resource_exhausted"
	ErrCleanupFailed               ErrorClass = "cleanup_failed"
)

type Error struct {
	Class                                   ErrorClass
	Operation, Provider, SandboxID, Message string
	Err                                     error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return fmt.Sprintf("%s %s: %s", e.Provider, e.Operation, e.Message)
	}
	return fmt.Sprintf("%s %s: %s: %v", e.Provider, e.Operation, e.Class, e.Err)
}
func (e *Error) Unwrap() error { return e.Err }
func ErrorClassOf(err error) ErrorClass {
	var pe *Error
	if errors.As(err, &pe) {
		return pe.Class
	}
	return ""
}
func NewError(class ErrorClass, op, provider string, err error) *Error {
	return &Error{Class: class, Operation: op, Provider: provider, Err: err}
}

type SandboxPlatform interface {
	Name() string
	Version(context.Context) (PlatformVersion, error)
	Capabilities(context.Context) (PlatformCapabilities, error)
	Validate(context.Context, SandboxSpec) error
	Create(context.Context, SandboxSpec) (SandboxHandle, error)
	Probe(context.Context, SandboxHandle) (ProbeResult, error)
	Execute(context.Context, SandboxHandle, ExecRequest) (ExecResult, error)
	Info(context.Context, SandboxHandle) (SandboxInfo, error)
	Pause(context.Context, SandboxHandle) error
	ConnectResume(context.Context, string) (SandboxHandle, error)
	Delete(context.Context, SandboxHandle) error
	ForceCleanup(context.Context, SandboxHandle) error
	Inventory(context.Context, SandboxHandle) (SandboxInventory, error)
}
type ResourceSpec struct {
	VCPUCount int `json:"vcpu_count"`
	MemoryMiB int `json:"memory_mib"`
}
type DataMount struct{ Source, Target, Mode string }
type PlacementRequest struct {
	Mode string `json:"mode"`
}
type SandboxSpec struct {
	Resources         ResourceSpec      `json:"resources"`
	TemplateRef       string            `json:"template_ref"`
	Role              domain.TaskRole   `json:"role"`
	Labels            map[string]string `json:"labels"`
	Timeout           time.Duration     `json:"timeout"`
	Mounts            []DataMount       `json:"mounts"`
	Placement         PlacementRequest  `json:"placement"`
	IdempotencyKey    string            `json:"idempotency_key"`
	RequestID         string            `json:"request_id"`
	GuestAgentVersion string            `json:"guest_agent_version"`
	ContentHash       string            `json:"content_hash"`
}
type SandboxHandle struct {
	SandboxID          string `json:"sandbox_id"`
	ProviderRouteToken string `json:"provider_route_token"`
	RequestID          string `json:"request_id"`
}
type PlatformVersion struct {
	Provider, Version, Release, SDKVersion string
	Components                             map[string]string
}
type NUMAControlScope string

const (
	ScopeNone            NUMAControlScope = "none"
	ScopePlatformDefault NUMAControlScope = "platform_default"
	ScopeInstance        NUMAControlScope = "instance"
	ScopeResourcePool    NUMAControlScope = "resource_pool"
	ScopeSandboxAPI      NUMAControlScope = "sandbox_api"
)

type NUMAVerification string

const (
	VerificationUnconfigured         NUMAVerification = "unconfigured"
	VerificationConfiguredUnverified NUMAVerification = "configured_unverified"
	VerificationProcessMaskVerified  NUMAVerification = "process_mask_verified"
	VerificationGuestMemoryVerified  NUMAVerification = "guest_memory_verified"
)

type PlatformCapabilities struct {
	Create, Execute, Probe, Delete, Pause, ConnectResume                        bool
	CreateTimeResourceOverride, CreateTimeNUMAOverride, TemplateResourceBinding bool
	NUMALocal, NUMARemote, NUMASpread                                           bool
	NUMAControlScope                                                            NUMAControlScope
	NUMAVerification                                                            NUMAVerification
	SharedStorage, IsolatedStorage                                              bool
	PlatformMetrics, VerifiedNodeInventory                                      bool
	PerSandboxCPU, PerSandboxMemory, PerSandboxIO                               bool
}
type ProbeResult struct {
	Ready           bool    `json:"ready"`
	TTICompleted    bool    `json:"tti_completed"`
	GuestDurationMS float64 `json:"guest_duration_ms"`
	Message         string  `json:"message"`
}
type ExecRequest struct {
	Command        []string      `json:"command"`
	Timeout        time.Duration `json:"timeout"`
	IdempotencyKey string        `json:"idempotency_key"`
}
type ExecResult struct {
	ExitCode   int             `json:"exit_code"`
	Stdout     string          `json:"stdout"`
	Stderr     string          `json:"stderr"`
	DurationMS float64         `json:"duration_ms"`
	Payload    json.RawMessage `json:"payload"`
}
type SandboxInfo struct {
	SandboxID, ExecutionID, TemplateID, State, RequestedNUMAMode, ActualNUMAMode string
	VCPUCount, MemoryMiB                                                         int
	Verification                                                                 NUMAVerification
}
type SandboxInventory struct {
	SandboxID, NodeID, CgroupPath, PlacementDomainID string
	PID, TIDs                                        []int
	Trusted                                          bool
	HostMetrics                                      []domain.MetricSample
}
