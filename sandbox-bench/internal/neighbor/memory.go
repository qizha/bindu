package neighbor

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/rand"
	"runtime"
	"time"
)

type MemoryConfig struct {
	ResidentBytes        int64         `json:"resident_bytes"`
	WorkingSetBytes      int64         `json:"working_set_bytes"`
	Pattern              string        `json:"pattern"`
	ReadRatio            float64       `json:"read_ratio"`
	PageTouchInterval    time.Duration `json:"page_touch_interval"`
	TargetBytesPerSecond int64         `json:"target_bytes_per_second"`
	Iterations           int           `json:"iterations"`
	Seed                 int64         `json:"seed"`
	NUMAMode             string        `json:"numa_mode"`
	// OnAllocated, when set, is invoked once the resident pages have been
	// allocated and touched, before the paced access loop starts. Callers
	// use it to publish capacity pressure without waiting for the full run.
	OnAllocated func(MemoryStats) `json:"-"`
	// OnProgress, when set, is invoked periodically during the paced access
	// loop with a live stats snapshot (including the running bandwidth
	// estimate) so callers can publish measured pressure while running.
	OnProgress func(MemoryStats) `json:"-"`
}

type MemoryStats struct {
	ResidentBytes        int64     `json:"resident_bytes"`
	WorkingSetBytes      int64     `json:"working_set_bytes"`
	AllocatedBytes       int64     `json:"allocated_bytes"`
	BytesAccessed        uint64    `json:"bytes_accessed"`
	ActualBytesPerSecond float64   `json:"actual_bytes_per_second"`
	Checksum             uint64    `json:"checksum"`
	PageTouches          uint64    `json:"page_touches"`
	OOMEvent             string    `json:"oom_event,omitempty"`
	NUMAMode             string    `json:"numa_mode"`
	LastObservation      time.Time `json:"last_observation"`
}

type MemoryWorker struct {
	cfg   MemoryConfig
	stats MemoryStats
}

func NewMemoryWorker(cfg MemoryConfig) *MemoryWorker { return &MemoryWorker{cfg: cfg} }

func AccessPlan(cfg MemoryConfig) ([]int, error) {
	if cfg.WorkingSetBytes < 8 || cfg.WorkingSetBytes%8 != 0 {
		return nil, fmt.Errorf("%w: working set must be a positive multiple of 8", ErrInvalidConfig)
	}
	if cfg.Iterations < 0 {
		return nil, fmt.Errorf("%w: negative iterations", ErrInvalidConfig)
	}
	count := cfg.Iterations
	if count == 0 {
		count = int(cfg.WorkingSetBytes / 8)
	}
	plan := make([]int, count)
	switch cfg.Pattern {
	case "", "sequential":
		for i := range plan {
			plan[i] = (i * 8) % int(cfg.WorkingSetBytes)
		}
	case "random":
		rng := rand.New(rand.NewSource(cfg.Seed))
		for i := range plan {
			plan[i] = rng.Intn(int(cfg.WorkingSetBytes/8)) * 8
		}
	default:
		return nil, fmt.Errorf("%w: memory pattern %q", ErrInvalidConfig, cfg.Pattern)
	}
	return plan, nil
}

func (w *MemoryWorker) Run(ctx context.Context) (err error) {
	if w.cfg.ResidentBytes < 0 || w.cfg.WorkingSetBytes > w.cfg.ResidentBytes && w.cfg.ResidentBytes != 0 {
		return fmt.Errorf("%w: invalid resident/working set", ErrInvalidConfig)
	}
	if w.cfg.ReadRatio < 0 || w.cfg.ReadRatio > 1 {
		return fmt.Errorf("%w: read ratio outside [0,1]", ErrInvalidConfig)
	}
	if w.cfg.ResidentBytes == 0 {
		w.cfg.ResidentBytes = w.cfg.WorkingSetBytes
	}
	plan, err := AccessPlan(w.cfg)
	if err != nil {
		return err
	}
	w.stats = MemoryStats{ResidentBytes: w.cfg.ResidentBytes, WorkingSetBytes: w.cfg.WorkingSetBytes, NUMAMode: w.cfg.NUMAMode}
	defer func() {
		if recovered := recover(); recovered != nil {
			w.stats.OOMEvent = fmt.Sprint(recovered)
			w.stats.AllocatedBytes = 0
			err = fmt.Errorf("memory allocation failed: %v", recovered)
		}
	}()
	memory := make([]byte, w.cfg.ResidentBytes)
	w.stats.AllocatedBytes = w.cfg.ResidentBytes
	for offset := 0; offset < len(memory); offset += 4096 {
		memory[offset] = byte(offset/4096 + 1)
		w.stats.PageTouches++
	}
	if w.cfg.OnAllocated != nil {
		w.cfg.OnAllocated(w.stats)
	}
	rng := rand.New(rand.NewSource(w.cfg.Seed))
	started := time.Now()
	var bytesAccessed uint64
	for iteration, offset := range plan {
		if err := ctx.Err(); err != nil {
			w.stats.AllocatedBytes = 0
			runtime.KeepAlive(memory)
			return err
		}
		read := w.cfg.ReadRatio == 0 || rng.Float64() < w.cfg.ReadRatio
		if read {
			w.stats.Checksum += binary.LittleEndian.Uint64(memory[offset : offset+8])
		} else {
			binary.LittleEndian.PutUint64(memory[offset:offset+8], uint64(iteration)+w.stats.Checksum)
			w.stats.Checksum ^= uint64(iteration) + 1
		}
		bytesAccessed += 8
		if w.cfg.OnProgress != nil && iteration%4096 == 4095 {
			snapshot := w.stats
			snapshot.BytesAccessed = bytesAccessed
			if elapsed := time.Since(started); elapsed > 0 {
				snapshot.ActualBytesPerSecond = float64(bytesAccessed) / elapsed.Seconds()
			}
			w.cfg.OnProgress(snapshot)
		}
		if w.cfg.PageTouchInterval > 0 && iteration%4096 == 4095 {
			time.Sleep(w.cfg.PageTouchInterval)
		}
		if w.cfg.TargetBytesPerSecond > 0 {
			expected := time.Duration(float64(bytesAccessed) / float64(w.cfg.TargetBytesPerSecond) * float64(time.Second))
			if wait := expected - time.Since(started); wait > 0 {
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					w.stats.AllocatedBytes = 0
					runtime.KeepAlive(memory)
					return ctx.Err()
				case <-timer.C:
				}
			}
		}
	}
	elapsed := time.Since(started)
	w.stats.BytesAccessed = bytesAccessed
	if elapsed > 0 {
		w.stats.ActualBytesPerSecond = float64(bytesAccessed) / elapsed.Seconds()
	}
	w.stats.LastObservation = time.Now()
	w.stats.AllocatedBytes = 0
	runtime.KeepAlive(memory)
	return nil
}

func (w *MemoryWorker) Stats() MemoryStats { return w.stats }
