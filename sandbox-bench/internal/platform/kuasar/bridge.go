package kuasar

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"sandbox-bench/internal/platform"
)

const BridgeProtocolVersion = "v1alpha1"

type BridgeRequest struct {
	ProtocolVersion   string    `json:"protocol_version"`
	RequestID         string    `json:"request_id"`
	SandboxID         string    `json:"sandbox_id"`
	PlacementDomainID string    `json:"placement_domain_id"`
	IdempotencyKey    string    `json:"idempotency_key"`
	TemplateID        string    `json:"template_id,omitempty"`
	Command           []string  `json:"command"`
	Deadline          time.Time `json:"deadline"`
}
type BridgeResponse struct {
	SandboxID       string          `json:"sandbox_id"`
	ExecutionID     string          `json:"execution_id,omitempty"`
	TemplateID      string          `json:"template_id,omitempty"`
	State           string          `json:"state,omitempty"`
	ActualNUMAMode  string          `json:"actual_numa_mode,omitempty"`
	NodeID          string          `json:"node_id,omitempty"`
	ExitCode        int             `json:"exit_code"`
	Stdout          string          `json:"stdout,omitempty"`
	Stderr          string          `json:"stderr,omitempty"`
	DurationMS      float64         `json:"duration_ms"`
	Payload         json.RawMessage `json:"payload,omitempty"`
	ObserverTrusted bool            `json:"observer_trusted"`
	VCPUCount       int             `json:"vcpu_count,omitempty"`
	MemoryMiB       int             `json:"memory_mib,omitempty"`
	PID             []int           `json:"pid,omitempty"`
	TIDs            []int           `json:"tids,omitempty"`
	CgroupPath      string          `json:"cgroup_path,omitempty"`
	Deleted         bool            `json:"deleted,omitempty"`
}
type BridgeHealth struct {
	ProtocolVersion string `json:"protocol_version"`
	ActualNUMAMode  string `json:"actual_numa_mode,omitempty"`
}
type Bridge interface {
	Health(context.Context, string) (BridgeHealth, error)
	Version(context.Context) (platform.PlatformVersion, error)
	Create(context.Context, BridgeRequest) (BridgeResponse, error)
	Exec(context.Context, BridgeRequest) (BridgeResponse, error)
	Info(context.Context, BridgeRequest) (BridgeResponse, error)
	Pause(context.Context, BridgeRequest) error
	ConnectResume(context.Context, BridgeRequest) (BridgeResponse, error)
	Kill(context.Context, BridgeRequest) error
}
type CreateIntent struct {
	RequestID      string `json:"request_id"`
	DomainID       string `json:"domain_id"`
	TemplateID     string `json:"template_id"`
	IdempotencyKey string `json:"idempotency_key"`
	SandboxID      string `json:"sandbox_id"`
}

type BridgeError struct {
	Class   string `json:"class"`
	Message string `json:"message"`
}

func (e *BridgeError) Error() string { return fmt.Sprintf("%s: %s", e.Class, e.Message) }
