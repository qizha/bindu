package guest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
	"sandbox-bench/internal/workload"
)

const (
	OperationHealth          = "health"
	OperationCapabilities    = "capabilities"
	OperationProbe           = "probe"
	OperationRunWorkload     = "run_workload"
	OperationStartNeighbor   = "start_neighbor"
	OperationStopNeighbor    = "stop_neighbor"
	OperationNeighborStatus  = "neighbor_status"
	OperationMetricsSnapshot = "metrics_snapshot"
	OperationCancel          = "cancel"
)

var (
	ErrProtocolMismatch = errors.New("guest protocol version mismatch")
	ErrUnauthenticated  = errors.New("guest mutation unauthenticated")
)

type Handler interface {
	Handle(context.Context, Request) (Response, error)
}

type Request struct {
	ProtocolVersion string                  `json:"protocol_version"`
	Token           string                  `json:"-"`
	Operation       string                  `json:"operation"`
	IdempotencyKey  string                  `json:"idempotency_key"`
	NeighborID      string                  `json:"neighbor_id"`
	NeighborKind    string                  `json:"neighbor_kind,omitempty"`
	Workload        workload.Spec           `json:"workload,omitempty"`
	Profile         neighbor.Profile        `json:"profile,omitempty"`
	TimeoutMS       int64                   `json:"timeout_ms,omitempty"`
	Parameters      map[string]float64      `json:"parameters,omitempty"`
	Components      []neighbor.WorkerConfig `json:"components,omitempty"`
}
type Response struct {
	ProtocolVersion string                `json:"protocol_version"`
	Healthy         bool                  `json:"healthy"`
	Ready           *bool                 `json:"ready,omitempty"`
	DurationMS      float64               `json:"duration_ms,omitempty"`
	Message         string                `json:"message,omitempty"`
	Capabilities    map[string]bool       `json:"capabilities,omitempty"`
	TaskResult      domain.TaskResult     `json:"task_result,omitempty"`
	NeighborID      string                `json:"neighbor_id,omitempty"`
	NeighborState   string                `json:"neighbor_state,omitempty"`
	Metrics         []domain.MetricSample `json:"metrics,omitempty"`
	Cancelled       bool                  `json:"cancelled,omitempty"`
}
type Fake struct {
	mu              sync.Mutex
	protocol, token string
	task            domain.TaskResult
	runDelay        time.Duration
	neighbors       map[string]string
	neighborStates  map[string]string
	metrics         map[string]domain.MetricSample
	cancelled       map[string]bool
}

func NewFake(protocol, token string) *Fake {
	return &Fake{protocol: protocol, token: token, neighbors: map[string]string{}, neighborStates: map[string]string{}, metrics: map[string]domain.MetricSample{}, cancelled: map[string]bool{}, task: domain.TaskResult{TaskID: "fixed", Success: true, QualityPass: true, SLOPass: true, AE2ELMS: 10, TELMS: 2}}
}
func (f *Fake) SetTaskResult(r domain.TaskResult) { f.mu.Lock(); f.task = r; f.mu.Unlock() }
func (f *Fake) SetRunDelay(d time.Duration)       { f.mu.Lock(); f.runDelay = d; f.mu.Unlock() }
func (f *Fake) SetMetric(name string, value *float64, quality domain.Quality, reason string) {
	f.mu.Lock()
	f.metrics[name] = domain.MetricSample{MetricName: name, Value: value, Quality: quality, Error: reason}
	f.mu.Unlock()
}
func (f *Fake) NeighborCount() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.neighbors) }
func mutation(op string) bool {
	return op == OperationRunWorkload || op == OperationStartNeighbor || op == OperationStopNeighbor || op == OperationCancel
}
func (f *Fake) Handle(ctx context.Context, req Request) (Response, error) {
	f.mu.Lock()
	if req.ProtocolVersion != f.protocol {
		f.mu.Unlock()
		return Response{}, ErrProtocolMismatch
	}
	if mutation(req.Operation) && req.Token != f.token {
		f.mu.Unlock()
		return Response{}, ErrUnauthenticated
	}
	delay := f.runDelay
	task := f.task
	f.mu.Unlock()
	response := Response{ProtocolVersion: f.protocol}
	if req.Operation == OperationRunWorkload && delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return response, ctx.Err()
		case <-timer.C:
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch req.Operation {
	case OperationHealth:
		response.Healthy = true
	case OperationCapabilities:
		response.Capabilities = map[string]bool{"workload": true, "neighbors": true, "partial_metrics": true}
	case OperationProbe:
		ready := true
		response.Healthy = true
		response.Ready = &ready
		response.DurationMS = 0.01
		response.Message = "fake probe ready"
	case OperationRunWorkload:
		response.TaskResult = task
	case OperationStartNeighbor:
		key := req.IdempotencyKey
		if key == "" {
			key = req.NeighborID
		}
		id := f.neighbors[key]
		if id == "" {
			id = "neighbor-" + key
			if key == "" {
				id = "neighbor-default"
			}
			f.neighbors[key] = id
			f.neighborStates[id] = "running"
		}
		response.NeighborID = id
		response.NeighborState = f.neighborStates[id]
	case OperationStopNeighbor:
		delete(f.neighborStates, req.NeighborID)
		for key, id := range f.neighbors {
			if id == req.NeighborID {
				delete(f.neighbors, key)
			}
		}
		response.NeighborID = req.NeighborID
		response.NeighborState = "stopped"
	case OperationNeighborStatus:
		response.NeighborID = req.NeighborID
		response.NeighborState = f.neighborStates[req.NeighborID]
		if response.NeighborState == "" {
			response.NeighborState = "stopped"
		}
	case OperationMetricsSnapshot:
		for _, metric := range f.metrics {
			response.Metrics = append(response.Metrics, metric)
		}
	case OperationCancel:
		f.cancelled[req.IdempotencyKey] = true
		response.Cancelled = true
	default:
		return response, errors.New("unknown guest operation")
	}
	return response, nil
}
func PlatformExecCommand(req Request) []string {
	operation := strings.ReplaceAll(req.Operation, "_", "-")
	command := []string{"sandbox-bench-agent", "agent"}
	switch req.Operation {
	case OperationRunWorkload:
		command = append(command, "workloads", "run")
	case OperationStartNeighbor:
		command = append(command, "neighbors", "start")
	case OperationStopNeighbor:
		command = append(command, "neighbors", "stop", req.NeighborID)
	case OperationNeighborStatus:
		command = append(command, "neighbors", "status", req.NeighborID)
	case OperationMetricsSnapshot:
		command = append(command, "metrics", "snapshot")
	default:
		command = append(command, operation)
	}
	encoded, _ := json.Marshal(req)
	command = append(command, "--request", base64.RawURLEncoding.EncodeToString(encoded), "--json")
	return command
}
func DirectHTTPHandler(handler Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		if auth == "Bearer" {
			req.Token = ""
		} else {
			req.Token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		}
		if req.ProtocolVersion == "" {
			req.ProtocolVersion = "v1"
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/health":
			req.Operation = OperationHealth
		case r.Method == http.MethodGet && r.URL.Path == "/v1/capabilities":
			req.Operation = OperationCapabilities
		case r.Method == http.MethodPost && r.URL.Path == "/v1/probe":
			req.Operation = OperationProbe
		case r.Method == http.MethodPost && r.URL.Path == "/v1/workloads/run":
			req.Operation = OperationRunWorkload
		case r.Method == http.MethodPost && r.URL.Path == "/v1/neighbors/start":
			req.Operation = OperationStartNeighbor
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
			req.Operation = OperationStopNeighbor
			req.NeighborID = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/neighbors/"), "/stop")
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/status"):
			req.Operation = OperationNeighborStatus
			req.NeighborID = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/neighbors/"), "/status")
		case r.Method == http.MethodGet && r.URL.Path == "/v1/metrics/snapshot":
			req.Operation = OperationMetricsSnapshot
		case r.Method == http.MethodPost && r.URL.Path == "/v1/cancel":
			req.Operation = OperationCancel
		default:
			http.NotFound(w, r)
			return
		}
		response, err := handler.Handle(r.Context(), req)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrUnauthenticated) {
				status = http.StatusUnauthorized
			}
			if errors.Is(err, ErrProtocolMismatch) {
				status = http.StatusConflict
			}
			http.Error(w, err.Error(), status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	})
}
