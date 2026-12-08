package calibrate

import (
	"context"
	"time"

	"sandbox-bench/internal/neighbor"
)

type LocalProber struct {
	Root string
}

func (p LocalProber) Probe(ctx context.Context, request ProbeRequest) (Observation, error) {
	if request.Kind == "idle" {
		return Observation{Stable: true}, nil
	}
	workers := int(request.Parameters["workers"])
	if workers <= 0 {
		workers = 1
	}
	observation := Observation{Stable: true}
	switch request.Kind {
	case "cpu":
		worker := neighbor.NewCPUWorker(neighbor.CPUConfig{Mode: "constant", Workers: workers, Duration: 10 * time.Millisecond})
		if err := worker.Run(ctx); err != nil {
			return observation, err
		}
		stats := worker.Stats()
		observation.Vector.CPUWorkers = float64(workers)
		observation.Vector.CPUDutyCycle = stats.BusyTime.Seconds() / stats.ActualRuntime.Seconds() / float64(workers)
		observation.Stable = stats.CPUTime > 0
	case "memory_capacity", "memory_bandwidth":
		worker := neighbor.NewMemoryWorker(neighbor.MemoryConfig{ResidentBytes: int64(workers) << 20, WorkingSetBytes: int64(workers) << 20, Iterations: 4096, ReadRatio: .8, TargetBytesPerSecond: int64(request.Parameters["target"]) * 1024, Seed: 42})
		if err := worker.Run(ctx); err != nil {
			return observation, err
		}
		stats := worker.Stats()
		observation.Vector.ResidentMemoryBytes = float64(stats.ResidentBytes)
		observation.Vector.WorkingSetBytes = float64(stats.WorkingSetBytes)
		observation.Vector.MemoryBytes = stats.ActualBytesPerSecond
		observation.Stable = stats.BytesAccessed > 0
	case "metadata_io":
		stats, err := neighbor.RunMetadata(ctx, neighbor.MetadataConfig{Root: p.Root, Files: 8 * workers, TargetOpsPerSecond: request.Parameters["target"], Depth: 2, Operations: neighbor.MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}})
		if err != nil {
			return observation, err
		}
		observation.Vector.MetadataOpsPerSecond = stats.ActualOpsPerSecond
		observation.Stable = stats.Operations > 0
	case "data_io":
		stats, err := neighbor.RunDataIO(ctx, neighbor.DataIOConfig{Root: p.Root, Operation: "read_write", Pattern: "sequential", BlockSize: 4096, TotalBytes: workers * 65536, CacheMode: "buffered", Seed: 42})
		if err != nil {
			return observation, err
		}
		observation.Vector.FileBytesPerSecond = stats.ActualBytesPerSecond
		observation.Vector.IOQueueDepth = float64(stats.QueueDepth)
		observation.Stable = stats.BytesRead+stats.BytesWritten > 0
	case "fsync":
		stats, err := neighbor.RunPersistence(ctx, neighbor.PersistenceConfig{Root: p.Root, TotalBytes: workers * 16384, BlockSize: 4096, SyncEveryBytes: 8192, SyncMode: "fdatasync", Seed: 42})
		if err != nil {
			return observation, err
		}
		observation.Vector.FsyncPerSecond = float64(stats.SyncSucceeded)
		observation.Stable = stats.SyncFailed == 0 && stats.SyncSucceeded > 0
	default:
		observation.Stable = false
	}
	observation.P95 = observation.Vector
	return observation, nil
}
