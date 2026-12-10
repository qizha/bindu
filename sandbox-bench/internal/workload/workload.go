package workload

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
)

type Version string

const (
	VersionV1 Version = "v1"
	VersionV2 Version = "v2"
)

// Calibrated on 2026-12-08, 11th Gen Intel Core i7-1165G7, GOMAXPROCS=1.
// The 150M/8+8/100 iteration draft measured 44.062 s total; the 200M/12+12/400
// revision measured 63.894 s total. Re-measured same night under evening thermal
// state: 150M ran 67.731 s host-side; 120M ran 63.2 s host but 89.5-102.2 s
// in-guest (guest slowdown ~1.49x), over the 90 s band ceiling. Smoke #3 with
// 80M/10+10/320 showed metadata_io at 67 s in-guest (host page cache is ~25x
// faster than the guest disk path): each cycle rebuilds a fresh 512-file tree,
// so cycles multiply file creations. Final pin: 80M CPU / 10+10 mem / 48
// metadata cycles (~24k file ops, ~10 s in-guest) / 128 MiB data / 32 MiB
// persistence. Smoke #5 with a fresh controller (constants flow via task
// payload!) measured 37.7 s median: cpu 18.1s @80M, mem 14.2s @10+10,
// meta 2.7s @48, data 1.5s, persistence 1.6s — below the 45 s floor.
// Scaled up proportionally to ~65 s mid-band: 160M CPU / 14+14 mem / 96 meta.
const (
	v2CPUIterations          = 160000000
	v2MemorySequentialPasses = 14
	v2MemoryRandomPasses     = 14
	v2MetadataCycles         = 96
)

type ResourceLimits struct {
	MaxDuration time.Duration `json:"max_duration"`
	MaxBytes    int64         `json:"max_bytes"`
	MaxFiles    int           `json:"max_files"`
}

type Spec struct {
	ID                     string         `json:"id"`
	Version                Version        `json:"version"`
	InputHash              string         `json:"input_hash"`
	WorkingSetBytes        int64          `json:"working_set_bytes"`
	FileCount              int            `json:"file_count"`
	DirectoryDepth         int            `json:"directory_depth"`
	CacheState             string         `json:"cache_state"`
	Workers                int            `json:"workers"`
	Phases                 []string       `json:"phases"`
	Deliverables           []string       `json:"deliverables"`
	QualityValidator       string         `json:"quality_validator"`
	Limits                 ResourceLimits `json:"limits"`
	Seed                   int64          `json:"seed"`
	CPUIterations          int            `json:"cpu_iterations,omitempty"`
	MemorySequentialPasses int            `json:"memory_sequential_passes,omitempty"`
	MemoryRandomPasses     int            `json:"memory_random_passes,omitempty"`
	MetadataCycles         int            `json:"metadata_cycles,omitempty"`
	DataBytes              int64          `json:"data_bytes,omitempty"`
	DataRandomReadBytes    int64          `json:"data_random_read_bytes,omitempty"`
	PersistenceBytes       int64          `json:"persistence_bytes,omitempty"`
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
		ID, CacheState, QualityValidator string
		Version                          Version
		WorkingSetBytes                  int64
		FileCount, DirectoryDepth        int
		Workers                          int
		Phases                           []string
		Seed                             int64
		CPUIterations                    int
		MemorySequentialPasses           int
		MemoryRandomPasses               int
		MetadataCycles                   int
		DataBytes                        int64
		DataRandomReadBytes              int64
		PersistenceBytes                 int64
	}{spec.ID, spec.CacheState, spec.QualityValidator, spec.Version, spec.WorkingSetBytes, spec.FileCount, spec.DirectoryDepth, spec.Workers, spec.Phases, spec.Seed, spec.CPUIterations, spec.MemorySequentialPasses, spec.MemoryRandomPasses, spec.MetadataCycles, spec.DataBytes, spec.DataRandomReadBytes, spec.PersistenceBytes})
	digest := sha256.Sum256(input)
	return hex.EncodeToString(digest[:])
}

func Builtin(id string) (Spec, error) {
	return BuiltinVersion(id, VersionV1)
}

func BuiltinVersion(id string, version Version) (Spec, error) {
	if version == "" {
		version = VersionV1
	}
	if version != VersionV1 && version != VersionV2 {
		return Spec{}, fmt.Errorf("unsupported workload version %q", version)
	}
	if version == VersionV2 && id != "WL-MIX" {
		return Spec{}, fmt.Errorf("workload %q does not provide version %q", id, version)
	}
	spec := Spec{ID: id, Version: version, CacheState: "hot", Workers: 1, QualityValidator: "checksum_sha256_v1", Limits: ResourceLimits{MaxDuration: 30 * time.Second, MaxBytes: 64 << 20, MaxFiles: 256}, Seed: 42}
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
		if version == VersionV2 {
			spec.WorkingSetBytes = 256 << 20
			spec.FileCount, spec.DirectoryDepth = 512, 3
			spec.CPUIterations = v2CPUIterations
			spec.MemorySequentialPasses = v2MemorySequentialPasses
			spec.MemoryRandomPasses = v2MemoryRandomPasses
			spec.MetadataCycles = v2MetadataCycles
			spec.DataBytes = 128 << 20
			spec.DataRandomReadBytes = 128 << 20
			spec.PersistenceBytes = 32 << 20
			spec.Limits = ResourceLimits{MaxDuration: 300 * time.Second, MaxBytes: 512 << 20, MaxFiles: 1024}
		}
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
	builtin, err := BuiltinVersion(spec.ID, spec.Version)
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
		ID, InputHash, Checksum string
		Version                 Version
		Phases                  []string
		QualityPass             bool
	}{spec.ID, spec.InputHash, exec.checksum, spec.Version, spec.Phases, exec.checksum != ""}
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
	return Result{WorkloadID: spec.ID, WorkloadVersion: string(spec.Version), InputHash: spec.InputHash, TELMS: float64(time.Since(started).Microseconds()) / 1000, QualityPass: artifact.QualityPass, ArtifactHash: hex.EncodeToString(digest[:]), ArtifactDir: artifactDir, Metrics: exec.metrics, Phases: spec.Phases, Checksum: exec.checksum}, nil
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
	return executeCPUSIterations(ctx, spec, 20000)
}

func executeCPUSIterations(ctx context.Context, spec Spec, iterations int) (execution, error) {
	var checksum uint64 = 1
	for i := 0; i < iterations; i++ {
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
	return execution{metrics: []domain.MetricSample{measured("workload.cpu_operations", float64(iterations), "count")}, checksum: value}, nil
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

func executeMemoryV2(ctx context.Context, spec Spec) (execution, error) {
	words := make([]uint64, spec.WorkingSetBytes/8)
	for index := range words {
		words[index] = uint64(index) + uint64(spec.Seed)
	}
	checksum := uint64(spec.Seed)
	var bytesAccessed uint64
	started := time.Now()
	access := func(index int, iteration int) {
		value := words[index]
		checksum = checksum*1099511628211 ^ value
		words[index] = value + uint64(iteration) + checksum
		bytesAccessed += 8
	}
	iteration := 0
	for pass := 0; pass < spec.MemorySequentialPasses; pass++ {
		for index := range words {
			if iteration%4096 == 0 {
				if err := ctx.Err(); err != nil {
					return execution{}, err
				}
			}
			access(index, iteration)
			iteration++
		}
	}
	rng := rand.New(rand.NewSource(spec.Seed))
	for pass := 0; pass < spec.MemoryRandomPasses; pass++ {
		for range words {
			if iteration%4096 == 0 {
				if err := ctx.Err(); err != nil {
					return execution{}, err
				}
			}
			access(rng.Intn(len(words)), iteration)
			iteration++
		}
	}
	elapsed := time.Since(started)
	bandwidth := 0.0
	if elapsed > 0 {
		bandwidth = float64(bytesAccessed) / elapsed.Seconds()
	}
	return execution{metrics: []domain.MetricSample{measured("workload.memory_bytes_accessed", float64(bytesAccessed), "bytes"), measured("workload.memory_bandwidth_bytes_per_second", bandwidth, "bytes/s")}, checksum: fmt.Sprintf("%x", checksum)}, nil
}

func executeMetadata(ctx context.Context, spec Spec, root string) (execution, error) {
	stats, err := neighbor.RunMetadata(ctx, neighbor.MetadataConfig{Root: root, Files: spec.FileCount, Depth: spec.DirectoryDepth, Operations: neighbor.MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}, CacheState: spec.CacheState, Content: "victim-metadata-v1", Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d/%d/%d/%d", stats.Created, stats.Statted, stats.Read, stats.Deleted)))
	return execution{metrics: []domain.MetricSample{measured("workload.metadata_operations", float64(stats.Operations), "count"), measured("workload.metadata_ops_per_second", stats.ActualOpsPerSecond, "operations/s")}, checksum: hex.EncodeToString(digest[:])}, nil
}

func executeMetadataV2(ctx context.Context, spec Spec, root string) (execution, error) {
	var operations uint64
	var bytesRead uint64
	hash := sha256.New()
	started := time.Now()
	for cycle := 0; cycle < spec.MetadataCycles; cycle++ {
		stats, err := neighbor.RunMetadata(ctx, neighbor.MetadataConfig{Root: filepath.Join(root, fmt.Sprintf("cycle-%04d", cycle)), Files: spec.FileCount, Depth: spec.DirectoryDepth, Operations: neighbor.MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}, CacheState: spec.CacheState, Content: "victim-metadata-v2", Seed: spec.Seed + int64(cycle)})
		if err != nil {
			return execution{}, err
		}
		operations += stats.Operations
		bytesRead += stats.BytesRead
		hash.Write([]byte(fmt.Sprintf("%d/%d/%d/%d/%d", stats.Created, stats.Statted, stats.Read, stats.Renamed, stats.Deleted)))
	}
	opsPerSecond := 0.0
	if elapsed := time.Since(started); elapsed > 0 {
		opsPerSecond = float64(operations) / elapsed.Seconds()
	}
	return execution{metrics: []domain.MetricSample{measured("workload.metadata_operations", float64(operations), "count"), measured("workload.metadata_bytes_read", float64(bytesRead), "bytes"), measured("workload.metadata_ops_per_second", opsPerSecond, "operations/s")}, checksum: hex.EncodeToString(hash.Sum(nil))}, nil
}

func executeData(ctx context.Context, spec Spec, root string) (execution, error) {
	totalBytes := spec.WorkingSetBytes
	if spec.DataBytes > 0 {
		totalBytes = spec.DataBytes
	}
	stats, err := neighbor.RunDataIO(ctx, neighbor.DataIOConfig{Root: root, Operation: "read_write", Pattern: "sequential", BlockSize: 4096, TotalBytes: int(totalBytes), QueueDepth: 1, CacheMode: "buffered", CacheState: spec.CacheState, Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	return execution{metrics: []domain.MetricSample{measured("workload.data_bytes_read", float64(stats.BytesRead), "bytes"), measured("workload.data_bytes_written", float64(stats.BytesWritten), "bytes"), measured("workload.data_bandwidth_bytes_per_second", stats.ActualBytesPerSecond, "bytes/s")}, checksum: stats.Digest}, nil
}

func executeDataV2(ctx context.Context, spec Spec, root string) (execution, error) {
	started := time.Now()
	sequential, err := executeData(ctx, spec, root)
	if err != nil {
		return execution{}, err
	}
	randomStats, err := neighbor.RunDataIO(ctx, neighbor.DataIOConfig{Root: root, Operation: "read", Pattern: "random", BlockSize: 4096, TotalBytes: int(spec.DataRandomReadBytes), QueueDepth: 1, CacheMode: "buffered", CacheState: spec.CacheState, Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	var bytesWritten, bytesRead float64
	for _, metric := range sequential.metrics {
		if metric.Value == nil {
			continue
		}
		switch metric.MetricName {
		case "workload.data_bytes_written":
			bytesWritten = *metric.Value
		case "workload.data_bytes_read":
			bytesRead = *metric.Value
		}
	}
	bytesRead += float64(randomStats.BytesRead)
	totalBytes := bytesWritten + bytesRead
	bandwidth := 0.0
	if elapsed := time.Since(started); elapsed > 0 {
		bandwidth = totalBytes / elapsed.Seconds()
	}
	hash := sha256.New()
	hash.Write([]byte(sequential.checksum))
	hash.Write([]byte(randomStats.Digest))
	metrics := []domain.MetricSample{measured("workload.data_bytes_read", bytesRead, "bytes"), measured("workload.data_bytes_written", bytesWritten, "bytes"), measured("workload.data_random_bytes_read", float64(randomStats.BytesRead), "bytes"), measured("workload.data_bandwidth_bytes_per_second", bandwidth, "bytes/s"), measured("workload.data_total_bytes", totalBytes, "bytes")}
	return execution{metrics: metrics, checksum: hex.EncodeToString(hash.Sum(nil))}, nil
}

func executePersistence(ctx context.Context, spec Spec, root string) (execution, error) {
	totalBytes := spec.WorkingSetBytes
	if spec.PersistenceBytes > 0 {
		totalBytes = spec.PersistenceBytes
	}
	stats, err := neighbor.RunPersistence(ctx, neighbor.PersistenceConfig{Root: root, TotalBytes: int(totalBytes), BlockSize: 4096, SyncEveryBytes: 4096, SyncMode: "fdatasync", Seed: spec.Seed})
	if err != nil {
		return execution{}, err
	}
	return execution{metrics: []domain.MetricSample{measured("workload.fsync_calls", float64(stats.SyncCalls), "count"), measured("workload.fsync_failures", float64(stats.SyncFailed), "count"), measured("workload.fsync_latency_ms", float64(stats.SyncLatency.Microseconds())/1000, "ms")}, checksum: stats.Digest}, nil
}

func executeMix(ctx context.Context, spec Spec, root string) (execution, error) {
	cpuSpec, _ := Builtin("WL-CPU-S")
	cpuSpec.Seed = spec.Seed
	if spec.Version == VersionV2 {
		cpuSpec = spec
	}
	parts := []struct {
		id    string
		phase string
		spec  Spec
	}{{"cpu", "cpu_serial", cpuSpec}, {"memory", "memory", spec}, {"metadata", "metadata_io", spec}, {"data", "data_io", spec}, {"persistence", "persistence", spec}}
	var metrics []domain.MetricSample
	hash := sha256.New()
	for _, part := range parts {
		part.spec.ID = map[string]string{"cpu": "WL-CPU-S", "memory": "WL-MEM", "metadata": "WL-FIO-META", "data": "WL-FIO-DATA", "persistence": "WL-FSYNC"}[part.id]
		if spec.Version == VersionV1 && (part.id == "data" || part.id == "persistence") {
			part.spec.WorkingSetBytes = 16 << 10
		}
		started := time.Now()
		var out execution
		var err error
		if spec.Version == VersionV2 {
			switch part.id {
			case "cpu":
				out, err = executeCPUSIterations(ctx, part.spec, spec.CPUIterations)
			case "memory":
				out, err = executeMemoryV2(ctx, part.spec)
			case "metadata":
				out, err = executeMetadataV2(ctx, part.spec, filepath.Join(root, part.id))
			case "data":
				out, err = executeDataV2(ctx, part.spec, filepath.Join(root, part.id))
			case "persistence":
				out, err = executePersistence(ctx, part.spec, filepath.Join(root, part.id))
			}
		} else {
			out, err = execute(ctx, part.spec, filepath.Join(root, part.id))
		}
		if err != nil {
			return execution{}, err
		}
		duration := measured("workload.phase_duration_ms", float64(time.Since(started).Microseconds())/1000, "ms")
		duration.Labels = map[string]string{"phase": part.phase, "workload_version": string(spec.Version)}
		metrics = append(metrics, out.metrics...)
		metrics = append(metrics, duration)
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
