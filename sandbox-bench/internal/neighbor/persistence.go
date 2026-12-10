package neighbor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

type FileSystem interface {
	WriteFile(string, []byte, os.FileMode) error
	ReadFile(string) ([]byte, error)
	Sync(path string, dataOnly bool) error
}

type OSFileSystem struct{}

type blockFileSystem interface {
	WriteBlock(path string, data []byte, offset int) error
}

func (OSFileSystem) WriteBlock(path string, data []byte, offset int) error {
	flags := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.WriteAt(data, int64(offset))
	return err
}

func (OSFileSystem) WriteFile(path string, data []byte, mode os.FileMode) error {
	return os.WriteFile(path, data, mode)
}
func (OSFileSystem) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (OSFileSystem) Sync(path string, dataOnly bool) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	if dataOnly {
		return syscall.Fdatasync(int(file.Fd()))
	}
	return file.Sync()
}

type PersistenceConfig struct {
	Root           string        `json:"root"`
	TotalBytes     int           `json:"total_bytes"`
	BlockSize      int           `json:"block_size"`
	SyncEveryBytes int           `json:"sync_every_bytes"`
	SyncInterval   time.Duration `json:"sync_interval"`
	SyncMode       string        `json:"sync_mode"`
	Seed           int64         `json:"seed"`
	// TargetSyncsPerSecond, when positive, paces sync calls so pressure
	// levels are reproducible instead of depending on writeback timing.
	TargetSyncsPerSecond float64 `json:"target_syncs_per_second"`
}

type PersistenceStats struct {
	BytesWritten             uint64        `json:"bytes_written"`
	SyncCalls                int           `json:"sync_calls"`
	SyncSucceeded            int           `json:"sync_succeeded"`
	SyncFailed               int           `json:"sync_failed"`
	SyncLatency              time.Duration `json:"sync_latency"`
	Digest                   string        `json:"digest"`
	BackgroundWritebackBytes *uint64       `json:"background_writeback_bytes"`
}

func RunPersistence(ctx context.Context, cfg PersistenceConfig) (PersistenceStats, error) {
	return runPersistenceWithFS(ctx, cfg, OSFileSystem{})
}

func runPersistenceWithFS(ctx context.Context, cfg PersistenceConfig, filesystem FileSystem) (stats PersistenceStats, err error) {
	if cfg.Root == "" || cfg.TotalBytes <= 0 || cfg.BlockSize <= 0 || cfg.TotalBytes%cfg.BlockSize != 0 {
		return stats, fmt.Errorf("%w: persistence sizes", ErrInvalidConfig)
	}
	if cfg.SyncEveryBytes < 0 || cfg.SyncEveryBytes%cfg.BlockSize != 0 {
		return stats, fmt.Errorf("%w: sync quantum", ErrInvalidConfig)
	}
	if cfg.SyncEveryBytes == 0 && cfg.SyncInterval == 0 {
		return stats, fmt.Errorf("%w: sync policy required", ErrInvalidConfig)
	}
	if cfg.SyncMode == "" {
		cfg.SyncMode = "fsync"
	}
	if cfg.SyncMode != "fsync" && cfg.SyncMode != "fdatasync" {
		return stats, fmt.Errorf("%w: sync mode", ErrInvalidConfig)
	}
	if err := os.MkdirAll(cfg.Root, 0o755); err != nil {
		return stats, err
	}
	path := filepath.Join(cfg.Root, "persistence.bin")
	content := make([]byte, cfg.TotalBytes)
	for i := range content {
		content[i] = dataByte(int64(i/cfg.BlockSize*cfg.BlockSize), i%cfg.BlockSize, cfg.Seed)
	}
	lastSync := time.Now()
	started := time.Now()
	for offset := 0; offset < len(content); offset += cfg.BlockSize {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		end := offset + cfg.BlockSize
		if blockFS, ok := filesystem.(blockFileSystem); ok {
			err = blockFS.WriteBlock(path, content[offset:end], offset)
		} else {
			err = filesystem.WriteFile(path, content[:end], 0o644)
		}
		if err != nil {
			return stats, err
		}
		stats.BytesWritten += uint64(cfg.BlockSize)
		dueByBytes := cfg.SyncEveryBytes > 0 && end%cfg.SyncEveryBytes == 0
		dueByTime := cfg.SyncInterval > 0 && time.Since(lastSync) >= cfg.SyncInterval
		if dueByBytes || dueByTime || end == len(content) {
			if cfg.TargetSyncsPerSecond > 0 && stats.SyncCalls > 0 {
				expected := time.Duration(float64(stats.SyncCalls) / cfg.TargetSyncsPerSecond * float64(time.Second))
				if wait := expected - time.Since(started); wait > 0 {
					timer := time.NewTimer(wait)
					select {
					case <-ctx.Done():
						timer.Stop()
						return stats, ctx.Err()
					case <-timer.C:
					}
				}
			}
			stats.SyncCalls++
			began := time.Now()
			syncErr := filesystem.Sync(path, cfg.SyncMode == "fdatasync")
			stats.SyncLatency += time.Since(began)
			if syncErr != nil {
				stats.SyncFailed++
				return stats, fmt.Errorf("persistence sync failed after %d calls: %w", stats.SyncCalls, syncErr)
			}
			stats.SyncSucceeded++
			lastSync = time.Now()
		}
	}
	actual, err := filesystem.ReadFile(path)
	if err != nil {
		return stats, err
	}
	if len(actual) != len(content) {
		return stats, fmt.Errorf("persistence data length mismatch")
	}
	for i := range content {
		if actual[i] != content[i] {
			return stats, fmt.Errorf("persistence data mismatch at byte %d", i)
		}
	}
	digest := sha256.Sum256(actual)
	stats.Digest = hex.EncodeToString(digest[:])
	return stats, nil
}
