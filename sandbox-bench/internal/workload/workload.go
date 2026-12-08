package workload

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
)

type ResourceLimits struct {
	MaxDuration time.Duration `json:"max_duration"`
	MaxBytes    int64         `json:"max_bytes"`
	MaxFiles    int           `json:"max_files"`
}

type Spec struct {
	ID               string         `json:"id"`
	Version          string         `json:"version"`
	InputHash        string         `json:"input_hash"`
	WorkingSetBytes  int64          `json:"working_set_bytes"`
	FileCount        int            `json:"file_count"`
	DirectoryDepth   int            `json:"directory_depth"`
	CacheState       string         `json:"cache_state"`
	Workers          int            `json:"workers"`
	Phases           []string       `json:"phases"`
	Deliverables     []string       `json:"deliverables"`
	QualityValidator string         `json:"quality_validator"`
	Limits           ResourceLimits `json:"limits"`
	Seed             int64          `json:"seed"`
}

type Result struct {
	WorkloadID      string                `json:"workload_id"`
	WorkloadVersion string                `json:"workload_version"`
	InputHash       string                `json:"input_hash"`
	TELMS           float64               `json:"tel_ms"`
	QualityPass     bool                  `json:"quality_pass"`
	ArtifactHash    string                `json:"artifact_hash"`
	ArtifactDir     string                `json:"artifact_dir,omitempty"`
	Metrics         []domain.MetricSample `json:"metrics"`
	Phases          []string              `json:"phases"`
	Checksum        string                `json:"checksum"`
}

func calculateInputHash(spec Spec) string {
	input, _ := json.Marshal(struct {
		ID, Version, CacheState, QualityValidator string
		WorkingSetBytes                           int64
		FileCount, DirectoryDepth, Workers        int
		Phases                                    []string
		Seed                                      int64
	}{spec.ID, spec.Version, spec.CacheState, spec.QualityValidator, spec.WorkingSetBytes, spec.FileCount, spec.DirectoryDepth, spec.Workers, spec.Phases, spec.Seed})
	digest := sha256.Sum256(input)
	return hex.EncodeToString(digest[:])
}

func Builtin(id string) (Spec, error) {
	spec := Spec{ID: id, Version: "v1", CacheState: "hot", Workers: 1, QualityValidator: "checksum_sha256_v1", Limits: ResourceLimits{MaxDuration: 30 * time.Second, MaxBytes: 64 << 20, MaxFiles: 256}, Seed: 42}
	switch id {
	case "WL-CPU-S":
		spec.Phases = []string{"serial_compute", "serialization", "scripted_serial"}
	case "WL-CPU-P":
		spec.Workers = runtime.GOMAXPROCS(0)
		spec.Phases = []string{"parallel_compute", "reduce"}
	case "WL-MEM":
		spec.WorkingSetBytes = 1 << 20
		spec.Phases = []string{"allocate_touch", "sequential_access", "random_access"}
	case "WL-FIO-META":
		spec.FileCount, spec.DirectoryDepth = 16, 2
		spec.Phases = []string{"tree_create", "traverse_stat", "open_read_write", "delete"}
	case "WL-FIO-DATA":
		spec.WorkingSetBytes = 64 << 10
		spec.Phases = []string{"sequential_write", "sequential_read", "random_read"}
	case "WL-FSYNC":
		spec.WorkingSetBytes = 16 << 10
		spec.Phases = []string{"write", "fdatasync", "verify"}
	case "WL-MIX":
		spec.WorkingSetBytes = 1 << 20
		spec.FileCount, spec.DirectoryDepth = 8, 1
		spec.Phases = []string{"cpu_serial", "memory", "metadata_io", "data_io", "persistence"}
	default:
		return Spec{}, fmt.Errorf("unknown workload %q", id)
	}
	spec.Deliverables = []string{"result.json"}
	spec.InputHash = calculateInputHash(spec)
	return spec, nil
}

func measured(name string, value float64, unit string) domain.MetricSample {
	return domain.MetricSample{Timestamp: time.Now().UTC(), Source: "guest.workload", EntityType: "workload", MetricName: name, Value: &value, Unit: unit, Quality: domain.QualityMeasured}
}

type execution struct {
	metrics  []domain.MetricSample
	checksum string
}

func Run(ctx context.Context, spec Spec, root string) (Result, error) {
	builtin, err := Builtin(spec.ID)
	if err != nil {
		return Result{}, err
	}
	if spec.Version == "" {
		spec = builtin
	}
	spec.InputHash = calculateInputHash(spec)
	if spec.Limits.MaxDuration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, spec.Limits.MaxDuration)
		defer cancel()
	}
	if spec.Workers <= 0 || spec.Limits.MaxBytes <= 0 {
		return Result{}, fmt.Errorf("invalid workload resources")
	}
	if spec.WorkingSetBytes > spec.Limits.MaxBytes || spec.FileCount > spec.Limits.MaxFiles {
		return Result{}, fmt.Errorf("workload exceeds declared limits")
	}
	started := time.Now()
	exec, err := execute(ctx, spec, root)
	if err != nil {
		return Result{}, err
	}
	artifact := struct {
		ID, Version, InputHash, Checksum string
		Phases                           []string
		QualityPass                      bool
	}{spec.ID, spec.Version, spec.InputHash, exec.checksum, spec.Phases, exec.checksum != ""}
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		return Result{}, err
	}
	artifactDir := filepath.Join(root, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		return Result{}, err
	}
	artifactPath := filepath.Join(artifactDir, "result.json")
	if err := os.WriteFile(artifactPath, data, 0o644); err != nil {
		return Result{}, err
	}
	digest := sha256.Sum256(data)
	return Result{WorkloadID: spec.ID, WorkloadVersion: spec.Version, InputHash: spec.InputHash, TELMS: float64(time.Since(started).Microseconds()) / 1000, QualityPass: artifact.QualityPass, ArtifactHash: hex.EncodeToString(digest[:]), ArtifactDir: artifactDir, Metrics: exec.metrics, Phases: spec.Phases, Checksum: exec.checksum}, nil
}

func execute(ctx context.Context, spec Spec, root string) (execution, error) {
	switch spec.ID {
	case "WL-CPU-S":
		return executeCPUS(ctx, spec)
	case "WL-CPU-P":
		return executeCPUP(ctx, spec)
	case "WL-MEM":
		return executeMemory(ctx, spec)
	case "WL-FIO-META":
		return executeMetadata(ctx, spec, root)
	case "WL-FIO-DATA":
		return executeData(ctx, spec, root)
	case "WL-FSYNC":
		return executePersistence(ctx, spec, root)
	case "WL-MIX":
		return executeMix(ctx, spec, root)
	default:
		return execution{}, errors.New("unsupported workload")
	}
}

func executeCPUS(ctx context.Context, spec Spec) (execution, error) {
	var checksum uint64 = 1
	for i := 0; i < 20000; i++ {
		if i%128 == 0 {
			if err := ctx.Err(); err != nil {
				return execution{}, err
			}
		}
		serialized, _ := json.Marshal(struct{ Index, Value int }{i, i*i + 17})
		for _, b := range serialized {
			checksum = checksum*1099511628211 ^ uint64(b)
		}
	}
	value := fmt.Sprintf("%x", checksum)
	return execution{metrics: []domain.MetricSample{measured("workload.cpu_operations", 20000, "count")}, checksum: value}, nil
}

func executeCPUP(ctx context.Context, spec Spec) (execution, error) {
	type output struct {
		checksum uint64
		err      error
	}
	outputs := make(chan output, spec.Workers)
	for worker := 0; worker < spec.Workers; worker++ {
		go func(worker int) {
			var checksum uint64 = uint64(worker + 1)
			for i := 0; i < 12000; i++ {
				if i%128 == 0 && ctx.Err() != nil {
					outputs <- output{err: ctx.Err()}
					return
				}
				var block [8]byte
				binary.LittleEndian.PutUint64(block[:], uint64(i*worker)+uint64(spec.Seed))
				checksum ^= binary.LittleEndian.Uint64(block[:]) + uint64(i)
				checksum *= 0x9e3779b1
			}
			outputs <- output{checksum: checksum}
		}(worker)
	}
	var checksum uint64
	for i := 0; i < spec.Workers; i++ {
		out := <-outputs
		if out.err != nil {
			return execution{}, out.err
		}
		checksum ^= out.checksum
	}
	return execution{metrics: []domain.MetricSample{measured("workload.actual_workers", float64(spec.Workers), "count"), measured("workload.cpu_operations", float64(spec.Workers*12000), "count")}, checksum: fmt.Sprintf("%x", checksum)}, nil
}

func executeMemory(ctx context.Context, spec Spec) (execution, error) {
	worker := neighbor.NewMemoryWorker(neighbor.MemoryConfig{ResidentBytes: spec.WorkingSetBytes, WorkingSetBytes: spec.WorkingSetBytes, Pattern: "sequential", Iterations: 4096, ReadRatio: .8, Seed: spec.Seed})
	if err := worker.Run(ctx); err != nil {
		return execution{}, err
	}
	stats := worker.Stats()
	return execution{metrics: []domain.MetricSample{measured("workload.memory_bytes_accessed", float64(stats.BytesAccessed), "bytes"), measured("workload.memory_bandwidth_bytes_per_second", stats.ActualBytesPerSecond, "bytes/s")}, checksum: fmt.Sprintf("%x", stats.Checksum)}, nil
}

func executeMetadata(ctx context.Context, spec Spec, root string) (execution, error) {
	stats, err := neighbor.RunMetadata(ctx, neighbor.MetadataConfig{Root: root, Files: spec.FileCount, Depth: spec.DirectoryDepth, Operations: neighbor.MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}, CacheState: spec.CacheState, Content: "victim-metadata-v1", Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%d/%d", stats.Created, stats.Statted, stats.Read, stats.Deleted)))
	return execution{metrics: []domain.MetricSample{measured("workload.metadata_operations", float64(stats.Operations), "count"), measured("workload.metadata_ops_per_second", stats.ActualOpsPerSecond, "operations/s")}, checksum: hex.EncodeToString(digest[:])}, nil
}

func executeData(ctx context.Context, spec Spec, root string) (execution, error) {
	stats, err := neighbor.RunDataIO(ctx, neighbor.DataIOConfig{Root: root, Operation: "read_write", Pattern: "sequential", BlockSize: 4096, TotalBytes: int(spec.WorkingSetBytes), QueueDepth: 1, CacheMode: "buffered", CacheState: spec.CacheState, Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	return execution{metrics: []domain.MetricSample{measured("workload.data_bytes_read", float64(stats.BytesRead), "bytes"), measured("workload.data_bytes_written", float64(stats.BytesWritten), "bytes"), measured("workload.data_bandwidth_bytes_per_second", stats.ActualBytesPerSecond, "bytes/s")}, checksum: stats.Digest}, nil
}

func executePersistence(ctx context.Context, spec Spec, root string) (execution, error) {
	stats, err := neighbor.RunPersistence(ctx, neighbor.PersistenceConfig{Root: root, TotalBytes: int(spec.WorkingSetBytes), BlockSize: 4096, SyncEveryBytes: 4096, SyncMode: "fdatasync", Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	return execution{metrics: []domain.MetricSample{measured("workload.fsync_calls", float64(stats.SyncCalls), "count"), measured("workload.fsync_failures", float64(stats.SyncFailed), "count"), measured("workload.fsync_latency_ms", float64(stats.SyncLatency.Microseconds())/1000, "ms")}, checksum: stats.Digest}, nil
}

func executeMix(ctx context.Context, spec Spec, root string) (execution, error) {
	cpuSpec, _ := Builtin("WL-CPU-S")
	cpuSpec.Seed = spec.Seed
	parts := []struct {
		id   string
		spec Spec
	}{{"cpu", cpuSpec}, {"memory", spec}, {"metadata", spec}, {"data", spec}, {"persistence", spec}}
	var metrics []domain.MetricSample
	hash := sha256.New()
	for _, part := range parts {
		part.spec.ID = map[string]string{"cpu": "WL-CPU-S", "memory": "WL-MEM", "metadata": "WL-FIO-META", "data": "WL-FIO-DATA", "persistence": "WL-FSYNC"}[part.id]
		if part.id == "data" || part.id == "persistence" {
			part.spec.WorkingSetBytes = 16 << 10
		}
		out, err := execute(ctx, part.spec, filepath.Join(root, part.id))
		if err != nil {
			return execution{}, err
		}
		metrics = append(metrics, out.metrics...)
		hash.Write([]byte(part.id + ":" + out.checksum))
	}
	return execution{metrics: metrics, checksum: hex.EncodeToString(hash.Sum(nil))}, nil
}

func VerifyArtifact(path, expected string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != expected {
		return errors.New("artifact digest mismatch")
	}
	return nil
}
