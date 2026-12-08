package neighbor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type MetadataOperations struct {
	Create, Stat, Read, Rename, Delete int
}

type MetadataConfig struct {
	Root               string             `json:"root"`
	Files              int                `json:"files"`
	Depth              int                `json:"depth"`
	Operations         MetadataOperations `json:"operations"`
	TargetOpsPerSecond float64            `json:"target_ops_per_second"`
	CacheState         string             `json:"cache_state"`
	Content            string             `json:"content"`
	Seed               int64              `json:"seed"`
}

type MetadataPlan struct {
	Files      []string `json:"files"`
	Depth      int      `json:"depth"`
	Operations []string `json:"operations"`
}

type MetadataStats struct {
	Created, Statted, Read, Renamed, Deleted int                `json:",inline"`
	BytesRead                                uint64             `json:"bytes_read"`
	Operations                               uint64             `json:"operations"`
	ActualOpsPerSecond                       float64            `json:"actual_ops_per_second"`
	OperationLatency                         map[string]float64 `json:"operation_latency_ms"`
}

func NewMetadataPlan(cfg MetadataConfig) (MetadataPlan, error) {
	if cfg.Operations == (MetadataOperations{}) {
		cfg.Operations = MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}
	}
	if cfg.Files <= 0 || cfg.Depth < 0 {
		return MetadataPlan{}, fmt.Errorf("%w: files and depth", ErrInvalidConfig)
	}
	plan := MetadataPlan{Depth: cfg.Depth, Files: make([]string, cfg.Files)}
	for i := 0; i < cfg.Files; i++ {
		parts := make([]string, 0, cfg.Depth+1)
		for depth := 0; depth < cfg.Depth; depth++ {
			parts = append(parts, fmt.Sprintf("d%d-%d", depth, i%(depth+2)))
		}
		parts = append(parts, fmt.Sprintf("file-%06d", i))
		plan.Files[i] = filepath.Join(parts...)
	}
	for _, item := range []struct {
		name  string
		count int
	}{{"create", cfg.Operations.Create}, {"stat", cfg.Operations.Stat}, {"read", cfg.Operations.Read}, {"rename", cfg.Operations.Rename}, {"delete", cfg.Operations.Delete}} {
		operation, count := item.name, item.count
		if count < 0 {
			return MetadataPlan{}, fmt.Errorf("%w: negative operation ratio", ErrInvalidConfig)
		}
		for i := 0; i < count*cfg.Files; i++ {
			plan.Operations = append(plan.Operations, operation)
		}
	}
	return plan, nil
}

func RunMetadata(ctx context.Context, cfg MetadataConfig) (stats MetadataStats, err error) {
	if cfg.Operations == (MetadataOperations{}) {
		cfg.Operations = MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}
	}
	plan, err := NewMetadataPlan(cfg)
	if err != nil {
		return stats, err
	}
	if cfg.Root == "" {
		return stats, fmt.Errorf("%w: root required", ErrInvalidConfig)
	}
	root := filepath.Join(cfg.Root, "round")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return stats, err
	}
	defer func() {
		removeErr := os.RemoveAll(root)
		if err == nil {
			err = removeErr
		}
	}()
	stats.OperationLatency = map[string]float64{}
	started := time.Now()
	content := []byte(cfg.Content)
	if len(content) == 0 {
		content = []byte("sandbox-bench-metadata-v1")
	}
	observe := func(operation string, began time.Time) {
		stats.Operations++
		stats.OperationLatency[operation] += float64(time.Since(began).Microseconds()) / 1000
		if cfg.TargetOpsPerSecond > 0 {
			expected := time.Duration(float64(stats.Operations) / cfg.TargetOpsPerSecond * float64(time.Second))
			if wait := expected - time.Since(started); wait > 0 {
				time.Sleep(wait)
			}
		}
	}
	for _, relative := range plan.Files {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		path := filepath.Join(root, relative)
		began := time.Now()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return stats, err
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return stats, err
		}
		stats.Created++
		observe("create", began)
	}
	for _, operation := range []struct {
		name  string
		count int
	}{{"stat", cfg.Operations.Stat}, {"read", cfg.Operations.Read}, {"rename", cfg.Operations.Rename}} {
		for repetition := 0; repetition < operation.count; repetition++ {
			for _, relative := range plan.Files {
				if err := ctx.Err(); err != nil {
					return stats, err
				}
				path := filepath.Join(root, relative)
				began := time.Now()
				switch operation.name {
				case "stat":
					if _, err := os.Lstat(path); err != nil {
						return stats, err
					}
					stats.Statted++
				case "read":
					file, err := os.Open(path)
					if err != nil {
						return stats, err
					}
					data, readErr := os.ReadFile(path)
					closeErr := file.Close()
					if readErr != nil {
						return stats, readErr
					}
					if closeErr != nil {
						return stats, closeErr
					}
					if string(data) != string(content) {
						return stats, fmt.Errorf("metadata content mismatch for %s", relative)
					}
					stats.BytesRead += uint64(len(data))
					stats.Read++
				case "rename":
					renamed := path + ".renamed"
					if err := os.Rename(path, renamed); err != nil {
						return stats, err
					}
					stats.Renamed++
				}
				observe(operation.name, began)
			}
		}
	}
	deleteSuffix := ""
	if cfg.Operations.Rename > 0 {
		deleteSuffix = ".renamed"
	}
	for _, relative := range plan.Files {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		began := time.Now()
		if err := os.Remove(filepath.Join(root, relative+deleteSuffix)); err != nil {
			return stats, err
		}
		stats.Deleted++
		observe("delete", began)
	}
	elapsed := time.Since(started)
	if elapsed > 0 {
		stats.ActualOpsPerSecond = float64(stats.Operations) / elapsed.Seconds()
	}
	return stats, nil
}

func CleanMetadataPath(root string) error {
	if root == "" || strings.TrimSpace(root) == "/" {
		return fmt.Errorf("%w: unsafe cleanup root", ErrInvalidConfig)
	}
	return os.RemoveAll(filepath.Join(root, "round"))
}
