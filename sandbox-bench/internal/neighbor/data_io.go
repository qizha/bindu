package neighbor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

type DataIOConfig struct {
	Root       string `json:"root"`
	Operation  string `json:"operation"`
	Pattern    string `json:"pattern"`
	BlockSize  int    `json:"block_size"`
	TotalBytes int    `json:"total_bytes"`
	QueueDepth int    `json:"queue_depth"`
	CacheMode  string `json:"cache_mode"`
	CacheState string `json:"cache_state"`
	Seed       int64  `json:"seed"`
	// TargetBytesPerSecond, when positive, paces the IO loop so pressure
	// levels are reproducible instead of page-cache speed.
	TargetBytesPerSecond   int64 `json:"target_bytes_per_second"`
	ForceDirectUnsupported bool  `json:"-"`
}

type DataPlan struct {
	Offsets []int64 `json:"offsets"`
	Path    string  `json:"path"`
	Direct  bool    `json:"direct"`
}

type DataIOStats struct {
	BytesRead            uint64  `json:"bytes_read"`
	BytesWritten         uint64  `json:"bytes_written"`
	ActualBytesPerSecond float64 `json:"actual_bytes_per_second"`
	Digest               string  `json:"digest"`
	QueueDepth           int     `json:"queue_depth"`
	CacheMode            string  `json:"cache_mode"`
	Operations           uint64  `json:"operations"`
}

func NewDataPlan(cfg DataIOConfig) (DataPlan, error) {
	if cfg.Root == "" || cfg.BlockSize <= 0 || cfg.TotalBytes <= 0 || cfg.TotalBytes%cfg.BlockSize != 0 {
		return DataPlan{}, fmt.Errorf("%w: data sizes", ErrInvalidConfig)
	}
	if cfg.QueueDepth < 0 {
		return DataPlan{}, fmt.Errorf("%w: queue depth", ErrInvalidConfig)
	}
	direct := cfg.CacheMode == "direct"
	if cfg.CacheMode != "buffered" && !direct {
		return DataPlan{}, fmt.Errorf("%w: cache mode %q", ErrInvalidConfig, cfg.CacheMode)
	}
	if direct && (cfg.BlockSize%512 != 0 || cfg.TotalBytes%512 != 0) {
		return DataPlan{}, fmt.Errorf("%w: direct I/O requires 512-byte alignment", ErrInvalidConfig)
	}
	count := cfg.TotalBytes / cfg.BlockSize
	plan := DataPlan{Offsets: make([]int64, count), Path: filepath.Join(cfg.Root, "data.bin"), Direct: direct}
	for i := range plan.Offsets {
		plan.Offsets[i] = int64(i * cfg.BlockSize)
	}
	switch cfg.Pattern {
	case "", "sequential":
	case "random":
		rand.New(rand.NewSource(cfg.Seed)).Shuffle(len(plan.Offsets), func(i, j int) { plan.Offsets[i], plan.Offsets[j] = plan.Offsets[j], plan.Offsets[i] })
	default:
		return DataPlan{}, fmt.Errorf("%w: pattern %q", ErrInvalidConfig, cfg.Pattern)
	}
	switch cfg.Operation {
	case "read", "write", "read_write":
	default:
		return DataPlan{}, fmt.Errorf("%w: operation %q", ErrInvalidConfig, cfg.Operation)
	}
	return plan, nil
}

func directBuffer(size int) []byte {
	buffer := make([]byte, size+4096)
	address := uintptr(unsafe.Pointer(&buffer[0]))
	offset := int((4096-address%4096)%4096) + 512
	return buffer[offset : offset+size]
}

func openDataFile(path string, cfg DataIOConfig, write bool) (*os.File, error) {
	flags := os.O_CREATE | os.O_RDWR
	if cfg.CacheMode == "direct" {
		if cfg.ForceDirectUnsupported {
			return nil, fmt.Errorf("%w: direct I/O capability probe failed", ErrUnsupported)
		}
		flags |= syscall.O_DIRECT
	}
	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil && cfg.CacheMode == "direct" {
		return nil, fmt.Errorf("%w: direct I/O open: %v", ErrUnsupported, err)
	}
	return file, err
}

func dataByte(offset int64, index int, seed int64) byte {
	return byte((uint64(offset) + uint64(index)*131 + uint64(seed)) % 251)
}

func RunDataIO(ctx context.Context, cfg DataIOConfig) (stats DataIOStats, err error) {
	plan, err := NewDataPlan(cfg)
	if err != nil {
		return stats, err
	}
	if err := os.MkdirAll(cfg.Root, 0o755); err != nil {
		return stats, err
	}
	file, err := openDataFile(plan.Path, cfg, true)
	if err != nil {
		return stats, err
	}
	defer file.Close()
	stats.CacheMode = cfg.CacheMode
	stats.QueueDepth = cfg.QueueDepth
	if stats.QueueDepth == 0 {
		stats.QueueDepth = 1
	}
	started := time.Now()
	digest := sha256.New()
	write := func(offset int64) error {
		buffer := make([]byte, cfg.BlockSize)
		if plan.Direct {
			buffer = directBuffer(cfg.BlockSize)
		}
		for i := range buffer {
			buffer[i] = dataByte(offset, i, cfg.Seed)
		}
		n, err := file.WriteAt(buffer, offset)
		stats.BytesWritten += uint64(n)
		stats.Operations++
		if err != nil {
			if plan.Direct && (errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EOPNOTSUPP)) {
				return fmt.Errorf("%w: %v", ErrUnsupported, err)
			}
			return err
		}
		if n != len(buffer) {
			return io.ErrShortWrite
		}
		digest.Write(buffer)
		return nil
	}
	read := func(offset int64) error {
		buffer := make([]byte, cfg.BlockSize)
		if plan.Direct {
			buffer = directBuffer(cfg.BlockSize)
		}
		n, err := file.ReadAt(buffer, offset)
		stats.BytesRead += uint64(n)
		stats.Operations++
		if err != nil && !errors.Is(err, io.EOF) {
			if plan.Direct && (errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EOPNOTSUPP)) {
				return fmt.Errorf("%w: %v", ErrUnsupported, err)
			}
			return err
		}
		if n != len(buffer) {
			return io.ErrUnexpectedEOF
		}
		for i, value := range buffer {
			if value != dataByte(offset, i, cfg.Seed) {
				return fmt.Errorf("data digest input mismatch at offset %d", offset)
			}
		}
		digest.Write(buffer)
		return nil
	}
	if cfg.Operation == "write" || cfg.Operation == "read_write" {
		for _, offset := range plan.Offsets {
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			if err := write(offset); err != nil {
				return stats, err
			}
			if err := paceDataIO(ctx, cfg, started, stats.BytesRead+stats.BytesWritten); err != nil {
				return stats, err
			}
		}
	}
	if cfg.Operation == "read" || cfg.Operation == "read_write" {
		for _, offset := range plan.Offsets {
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			if err := read(offset); err != nil {
				return stats, err
			}
			if err := paceDataIO(ctx, cfg, started, stats.BytesRead+stats.BytesWritten); err != nil {
				return stats, err
			}
		}
	}
	elapsed := time.Since(started)
	total := stats.BytesRead + stats.BytesWritten
	if elapsed > 0 {
		stats.ActualBytesPerSecond = float64(total) / elapsed.Seconds()
	}
	stats.Digest = hex.EncodeToString(digest.Sum(nil))
	return stats, nil
}

// paceDataIO throttles the IO loop to TargetBytesPerSecond so calibrated
// pressure levels are reproducible run over run.
func paceDataIO(ctx context.Context, cfg DataIOConfig, started time.Time, bytes uint64) error {
	if cfg.TargetBytesPerSecond <= 0 {
		return nil
	}
	expected := time.Duration(float64(bytes) / float64(cfg.TargetBytesPerSecond) * float64(time.Second))
	if wait := expected - time.Since(started); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}
