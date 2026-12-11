package guest

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"sandbox-bench/internal/collect"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/workload"
)

type managedNeighbor struct {
	id     string
	kind   string
	state  string
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	mu     sync.RWMutex
	vector map[string]float64

	firstVector     chan struct{}
	firstVectorOnce sync.Once
}

func (n *managedNeighbor) setVector(vector map[string]float64) {
	n.mu.Lock()
	n.vector = vector
	n.mu.Unlock()
	if n.firstVector != nil {
		n.firstVectorOnce.Do(func() { close(n.firstVector) })
	}
}

func (n *managedNeighbor) metrics() []domain.MetricSample {
	n.mu.RLock()
	defer n.mu.RUnlock()
	metrics := make([]domain.MetricSample, 0, len(n.vector))
	for name, value := range n.vector {
		value := value
		metrics = append(metrics, domain.MetricSample{Timestamp: time.Now().UTC(), Source: "guest.neighbor", EntityType: "neighbor", EntityID: n.id, MetricName: name, Value: &value, Quality: domain.QualityMeasured})
	}
	return metrics
}

type Agent struct {
	protocol     string
	token        string
	root         string
	mu           sync.Mutex
	tasks        map[string]Response
	neighbors    map[string]*managedNeighbor
	byID         map[string]*managedNeighbor
	cancelled    map[string]bool
	guestStats   collect.Collector
	guestStatsMu sync.Mutex
}

func NewAgent(protocol, token string) *Agent {
	return &Agent{protocol: protocol, token: token, root: filepath.Join(os.TempDir(), "sandbox-bench-agent"), tasks: map[string]Response{}, neighbors: map[string]*managedNeighbor{}, byID: map[string]*managedNeighbor{}, cancelled: map[string]bool{}, guestStats: collect.NewGuestCollector(collect.OSReader{Root: "/"})}
}

func (a *Agent) Handle(ctx context.Context, req Request) (Response, error) {
	if req.ProtocolVersion != a.protocol {
		return Response{}, ErrProtocolMismatch
	}
	if mutation(req.Operation) && req.Token != a.token {
		return Response{}, ErrUnauthenticated
	}
	if req.TimeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(req.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	response := Response{ProtocolVersion: a.protocol}
	switch req.Operation {
	case OperationHealth:
		response.Healthy = true
		return response, nil
	case OperationProbe:
		started := time.Now()
		ready := true
		response.Healthy = true
		response.Ready = &ready
		response.DurationMS = float64(time.Since(started).Microseconds()) / 1000
		response.Message = "guest agent ready"
		return response, nil
	case OperationCapabilities:
		response.Capabilities = map[string]bool{"workload": true, "neighbors": true, "guest_proc": true, "direct_io": true, "perf": false, "ebpf": false, "architecture_" + runtime.GOARCH: true}
		return response, nil
	case OperationRunWorkload:
		a.mu.Lock()
		cached, ok := a.tasks[req.IdempotencyKey]
		cancelled := a.cancelled[req.IdempotencyKey]
		a.mu.Unlock()
		if ok {
			return cached, nil
		}
		if cancelled {
			return response, context.Canceled
		}
		if req.IdempotencyKey == "" {
			return response, errors.New("idempotency_key required")
		}
		root := filepath.Join(a.root, safeName(req.IdempotencyKey))
		started := time.Now()
		result, err := workload.Run(ctx, req.Workload, root)
		if err != nil {
			response.TaskResult = domain.TaskResult{TaskID: req.IdempotencyKey, WorkloadID: req.Workload.ID, WorkloadVersion: string(req.Workload.Version), SubmitTime: started, AvailableTime: time.Now(), Success: false, QualityPass: false, Timeout: errors.Is(err, context.DeadlineExceeded), ErrorClass: errorClass(err), Valid: false}
			return response, err
		}
		response.TaskResult = domain.TaskResult{TaskID: req.IdempotencyKey, WorkloadID: result.WorkloadID, WorkloadVersion: result.WorkloadVersion, InputHash: result.InputHash, SubmitTime: started, AvailableTime: time.Now(), AE2ELMS: result.TELMS, TELMS: result.TELMS, Success: true, QualityPass: result.QualityPass, SLOPass: true, ArtifactHash: result.ArtifactHash, GuestVCPUCount: runtime.NumCPU(), Valid: result.QualityPass}
		response.Metrics = result.Metrics
		a.mu.Lock()
		a.tasks[req.IdempotencyKey] = response
		a.mu.Unlock()
		return response, nil
	case OperationStartNeighbor:
		return a.startNeighbor(ctx, req)
	case OperationStopNeighbor:
		return a.stopNeighbor(ctx, req.NeighborID)
	case OperationNeighborStatus:
		a.mu.Lock()
		managed := a.byID[req.NeighborID]
		response.NeighborID = req.NeighborID
		response.NeighborState = "stopped"
		if managed != nil {
			response.NeighborState = managed.state
		}
		a.mu.Unlock()
		return response, nil
	case OperationMetricsSnapshot:
		a.guestStatsMu.Lock()
		if err := a.guestStats.Start(ctx, platform.SandboxInventory{SandboxID: "guest"}); err != nil {
			a.guestStatsMu.Unlock()
			return response, err
		}
		metrics, err := a.guestStats.Snapshot(ctx)
		a.guestStatsMu.Unlock()
		response.Metrics = metrics
		return response, err
	case OperationCancel:
		a.mu.Lock()
		a.cancelled[req.IdempotencyKey] = true
		managed := a.byID[req.IdempotencyKey]
		a.mu.Unlock()
		if managed != nil {
			return a.stopNeighbor(ctx, req.IdempotencyKey)
		}
		response.Cancelled = true
		return response, nil
	default:
		return response, errors.New("unknown guest operation")
	}
}

func errorClass(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(err, neighbor.ErrUnsupported) {
		return "capability_unsupported"
	}
	return "workload_failed"
}

func safeName(value string) string {
	value = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, value)
	if value == "" {
		return "default"
	}
	return value
}

func (a *Agent) startNeighbor(ctx context.Context, req Request) (Response, error) {
	response := Response{ProtocolVersion: a.protocol}
	if req.IdempotencyKey == "" {
		return response, errors.New("idempotency_key required")
	}
	a.mu.Lock()
	if existing := a.neighbors[req.IdempotencyKey]; existing != nil {
		a.mu.Unlock()
		response.NeighborID, response.NeighborState = existing.id, existing.state
		return response, nil
	}
	id := "neighbor-" + safeName(req.IdempotencyKey)
	neighborCtx, cancel := context.WithCancel(context.Background())
	managed := &managedNeighbor{id: id, kind: req.NeighborKind, state: "running", cancel: cancel, done: make(chan struct{}), firstVector: make(chan struct{})}
	a.neighbors[req.IdempotencyKey], a.byID[id] = managed, managed
	a.mu.Unlock()
	go func() {
		defer close(managed.done)
		managed.err = runNeighbor(neighborCtx, req, filepath.Join(a.root, safeName(id)), managed)
		a.mu.Lock()
		managed.state = "stopped"
		a.mu.Unlock()
	}()
	// Wait until the worker has produced its first measured vector so the
	// response carries real pressure samples. Run-to-completion kinds only
	// publish stats after their first round; a bare fixed sleep races them.
	select {
	case <-managed.firstVector:
	case <-managed.done:
	case <-time.After(3 * time.Second):
	case <-ctx.Done():
		cancel()
		return response, ctx.Err()
	}
	select {
	case <-managed.done:
		if managed.err != nil {
			return response, managed.err
		}
	default:
	}
	response.NeighborID, response.NeighborState = id, "running"
	response.Metrics = managed.metrics()
	return response, nil
}

func runNeighbor(ctx context.Context, req Request, root string, managed *managedNeighbor) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	workers := int(req.Parameters["workers"])
	if workers <= 0 {
		workers = 1
	}
	defer os.RemoveAll(root)
	kind := req.NeighborKind
	if kind == "" {
		kind = "idle"
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		var err error
		switch kind {
		case "idle":
			<-ctx.Done()
			return nil
		case "cpu":
			worker := neighbor.NewCPUWorker(neighbor.CPUConfig{Mode: "constant", Workers: workers})
			if err = worker.Start(ctx); err == nil {
				started := time.Now()
				for ctx.Err() == nil {
					stats := worker.Stats()
					elapsed := time.Since(started)
					if stats.PeakWorkers <= 0 || stats.BusyTime <= 0 || elapsed < 100*time.Millisecond {
						// CPUTime only accrues on worker exit, so
						// PeakWorkers+BusyTime are the live signals. Publish only
						// after a ~100ms window: a first vector averaged over a
						// handful of busy periods is too noisy to calibrate
						// against under oversubscription.
						time.Sleep(10 * time.Millisecond)
						continue
					}
					vector := map[string]float64{
						"neighbor.runnable_workers": float64(stats.PeakWorkers),
						"neighbor.cpu_duty_cycle":   stats.BusyTime.Seconds() / elapsed.Seconds() / float64(workers),
					}
					managed.setVector(vector)
					time.Sleep(10 * time.Millisecond)
				}
				err = worker.Stop(context.Background())
			}
		case "mixed":
			err = runMixedNeighbor(ctx, req, root, managed)
		case "memory_capacity", "memory_bandwidth":
			config := neighbor.MemoryConfig{ResidentBytes: int64(workers) << 20, WorkingSetBytes: int64(workers) << 20, Iterations: 1000000, ReadRatio: .8, TargetBytesPerSecond: int64(req.Parameters["target"]) * 1024, Seed: req.Profile.Seed}
			if kind == "memory_capacity" {
				// Capacity pressure is the resident footprint: publish it as
				// soon as pages are allocated.
				config.OnAllocated = func(s neighbor.MemoryStats) {
					managed.setVector(map[string]float64{"neighbor.resident_memory": float64(s.ResidentBytes), "neighbor.memory_working_set": float64(s.WorkingSetBytes)})
				}
			}
			// Bandwidth pressure is only measurable while accessing: publish
			// live estimates so the first vector carries a real bandwidth.
			config.OnProgress = func(s neighbor.MemoryStats) {
				managed.setVector(map[string]float64{"neighbor.resident_memory": float64(s.ResidentBytes), "neighbor.memory_working_set": float64(s.WorkingSetBytes), "neighbor.memory_bandwidth": s.ActualBytesPerSecond})
			}
			worker := neighbor.NewMemoryWorker(config)
			err = worker.Run(ctx)
			stats := worker.Stats()
			managed.setVector(map[string]float64{"neighbor.resident_memory": float64(stats.ResidentBytes), "neighbor.memory_working_set": float64(stats.WorkingSetBytes), "neighbor.memory_bandwidth": stats.ActualBytesPerSecond})
		case "metadata_io":
			var stats neighbor.MetadataStats
			stats, err = neighbor.RunMetadata(ctx, neighbor.MetadataConfig{Root: root, Files: 8 * workers, TargetOpsPerSecond: req.Parameters["target"], Depth: 2, Operations: neighbor.MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}})
			managed.setVector(map[string]float64{"neighbor.metadata_ops_per_second": stats.ActualOpsPerSecond})
		case "data_io":
			// Publish a cumulative bandwidth averaged over >=200ms: a single
			// tiny round finishes in ~1ms and its instantaneous rate is pure
			// noise, which formal pressure validation rightly rejects.
			ioStarted := time.Now()
			var ioBytes uint64
			for ctx.Err() == nil {
				var stats neighbor.DataIOStats
				stats, err = neighbor.RunDataIO(ctx, neighbor.DataIOConfig{Root: root, Operation: "read_write", Pattern: "sequential", BlockSize: 4096, TotalBytes: workers * 65536, CacheMode: "buffered", Seed: req.Profile.Seed, TargetBytesPerSecond: int64(req.Parameters["target"]) * 512 * 1024})
				ioBytes += stats.BytesRead + stats.BytesWritten
				if elapsed := time.Since(ioStarted).Seconds(); elapsed >= 0.2 {
					managed.setVector(map[string]float64{"neighbor.file_bandwidth": float64(ioBytes) / elapsed, "neighbor.io_queue_depth": float64(stats.QueueDepth)})
				}
				if err != nil {
					break
				}
			}
		case "fsync":
			// Same cumulative treatment: per-round sync rates swing with
			// writeback timing; the calibrated quantity is the sustained rate.
			fsStarted := time.Now()
			var fsSyncs int
			for ctx.Err() == nil {
				var stats neighbor.PersistenceStats
				stats, err = neighbor.RunPersistence(ctx, neighbor.PersistenceConfig{Root: root, TotalBytes: workers * 16384, BlockSize: 4096, SyncEveryBytes: 8192, SyncMode: "fdatasync", Seed: req.Profile.Seed, TargetSyncsPerSecond: req.Parameters["target"]})
				fsSyncs += stats.SyncSucceeded
				if elapsed := time.Since(fsStarted).Seconds(); elapsed >= 0.2 {
					managed.setVector(map[string]float64{"neighbor.fsync_frequency": float64(fsSyncs) / elapsed})
				}
				if err != nil {
					break
				}
			}
		default:
			return fmt.Errorf("%w: unknown neighbor kind %q", neighbor.ErrUnsupported, kind)
		}
		if err != nil && ctx.Err() == nil {
			return err
		}
	}
}

func (a *Agent) stopNeighbor(ctx context.Context, id string) (Response, error) {
	response := Response{ProtocolVersion: a.protocol, NeighborID: id, NeighborState: "stopped"}
	a.mu.Lock()
	managed := a.byID[id]
	a.mu.Unlock()
	if managed == nil {
		return response, nil
	}
	managed.cancel()
	select {
	case <-managed.done:
	case <-ctx.Done():
		return response, ctx.Err()
	}
	a.mu.Lock()
	managed.state = "stopped"
	for key, candidate := range a.neighbors {
		if candidate == managed {
			delete(a.neighbors, key)
		}
	}
	a.mu.Unlock()
	return response, managed.err
}

func ParseCLIRequest(protocol, token string, args []string, input io.Reader) (Request, error) {
	var req Request
	if input != nil {
		decoder := json.NewDecoder(input)
		if err := decoder.Decode(&req); err != nil && err != io.EOF {
			return req, err
		}
	}
	for index := 0; index+1 < len(args); index++ {
		if args[index] == "--request" {
			decoded, err := base64.RawURLEncoding.DecodeString(args[index+1])
			if err != nil {
				return req, err
			}
			if err := json.Unmarshal(decoded, &req); err != nil {
				return req, err
			}
			args = append(args[:index], args[index+2:]...)
			break
		}
	}
	if req.ProtocolVersion == "" {
		req.ProtocolVersion = protocol
	}
	if req.Token == "" {
		req.Token = token
	}
	if len(args) > 0 && args[len(args)-1] == "--json" {
		args = args[:len(args)-1]
	}
	switch strings.Join(args, " ") {
	case "health":
		req.Operation = OperationHealth
	case "capabilities":
		req.Operation = OperationCapabilities
	case "probe":
		req.Operation = OperationProbe
	case "workloads run":
		req.Operation = OperationRunWorkload
	case "neighbors start":
		req.Operation = OperationStartNeighbor
	case "neighbors stop":
		req.Operation = OperationStopNeighbor
	case "neighbors status":
		req.Operation = OperationNeighborStatus
	case "metrics snapshot":
		req.Operation = OperationMetricsSnapshot
	case "cancel":
		req.Operation = OperationCancel
	default:
		if len(args) == 3 && args[0] == "neighbors" && (args[1] == "stop" || args[1] == "status") {
			req.NeighborID = args[2]
			if args[1] == "stop" {
				req.Operation = OperationStopNeighbor
			} else {
				req.Operation = OperationNeighborStatus
			}
		} else {
			return req, fmt.Errorf("unknown agent CLI operation: %s", strings.Join(args, " "))
		}
	}
	return req, nil
}

func (a *Agent) CLI(ctx context.Context, args []string, input io.Reader, output io.Writer) error {
	req, err := ParseCLIRequest(a.protocol, a.token, args, input)
	if err != nil {
		return err
	}
	response, err := a.Handle(ctx, req)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(response)
}
