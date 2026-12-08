package controller

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

func experimentConfig() *config.Experiment {
	return &config.Experiment{ExperimentID: "test", Seed: 42, Guest: config.GuestConfig{AgentVersion: "v1", MemoryMiB: 1024}, Matrix: config.MatrixConfig{VCPUCounts: []int{1, 2, 4}, ActiveDensities: []int{1}, NUMAModes: []string{"platform_default"}, NeighborProfiles: []string{"idle", "cpu", "memory_capacity", "memory_bandwidth", "metadata_io", "data_io", "fsync"}, PressureLevels: []string{"L0", "L1"}}, Workload: config.WorkloadConfig{ID: "WL-CPU-P", Version: "v1", SLOMS: 1000, SuccessRateMin: 1}, Execution: config.ExecutionConfig{IndependentRuns: 1, TasksPerCell: 3, TimeoutSeconds: 2, RandomizeCellOrder: false, Arrival: "open_loop"}, Storage: config.StorageConfig{Mode: "platform_default"}}
}

// IT-CTL-001
func TestITCTL001CoreMatrix(t *testing.T) {
	cfg := experimentConfig()
	cells, err := ExpandCells(cfg, []string{"EXP-CORE"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 3 {
		t.Fatalf("%+v", cells)
	}
	for i, cell := range cells {
		if cell.VCPUCount != []int{1, 2, 4}[i] || cell.ActiveDensity != 1 || cell.NeighborProfile != "idle" || cell.Workload.ID != "WL-CPU-P" {
			t.Fatalf("bad core cell: %+v", cell)
		}
	}
}

// IT-CTL-003
func TestITCTL003NeighborMatrixSingleVictim(t *testing.T) {
	cfg := experimentConfig()
	cells, err := ExpandCells(cfg, []string{"EXP-NEIGHBOR"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 7 {
		t.Fatalf("unexpected neighbor matrix: %+v", cells)
	}
	for _, cell := range cells {
		if cell.Role != domain.RoleVictim || cell.ActiveDensity != 1 || cell.NeighborProfile == "idle" && cell.PressureLevel != "L0" || cell.NeighborProfile != "idle" && cell.PressureLevel != "L1" {
			t.Fatalf("bad neighbor cell: %+v", cell)
		}
	}
}

// IT-CTL-006
func TestITCTL006SeededCellOrder(t *testing.T) {
	cfg := experimentConfig()
	cfg.Execution.RandomizeCellOrder = true
	a, _ := ExpandCells(cfg, []string{"EXP-CORE", "EXP-NEIGHBOR"})
	b, _ := ExpandCells(cfg, []string{"EXP-CORE", "EXP-NEIGHBOR"})
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed changed cell order")
	}
	cfg.Seed++
	c, _ := ExpandCells(cfg, []string{"EXP-CORE", "EXP-NEIGHBOR"})
	if reflect.DeepEqual(a, c) {
		t.Fatal("seed did not affect order")
	}
}

// IT-CTL-005
func TestITCTL005OpenLoopDoesNotBackpressureArrival(t *testing.T) {
	var mu sync.Mutex
	var starts []time.Time
	guest := &scriptedGuest{run: func(ctx context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		mu.Lock()
		starts = append(starts, time.Now())
		mu.Unlock()
		time.Sleep(30 * time.Millisecond)
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 30, TELMS: 20}
	}}
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Execution.ArrivalIntervalMS = 2
	runner := NewRunner(fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), guest)
	_, err := runner.Run(context.Background(), cfg, []string{"EXP-CORE"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(starts) != 3 || starts[2].Sub(starts[0]) >= 30*time.Millisecond {
		t.Fatalf("arrival became closed loop: %v", starts)
	}
}

// IT-CTL-007, IT-CTL-008
func TestITCTL007008FailurePreservedAndCleanup(t *testing.T) {
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: false, QualityPass: false, Valid: false, ErrorClass: "injected"}
	}}
	cfg := experimentConfig()
	provider := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	runner := NewRunner(provider, guest)
	result, err := runner.Run(context.Background(), cfg, []string{"EXP-CORE", "EXP-NEIGHBOR"}, t.TempDir())
	if err == nil {
		t.Fatal("failed tasks hidden")
	}
	if len(result.Results) != 30 || provider.ResourceCount() != 0 {
		t.Fatalf("results/resources: %d %d", len(result.Results), provider.ResourceCount())
	}
	for _, task := range result.Results {
		if task.Success || task.ErrorClass == "" {
			t.Fatalf("failure dropped: %+v", task)
		}
	}
	if len(result.CleanupErrors) != 0 {
		t.Fatalf("cleanup errors: %v", result.CleanupErrors)
	}
}

type scriptedGuest struct {
	run func(context.Context, platform.SandboxHandle, Cell, string) domain.TaskResult
}

func (g *scriptedGuest) RunWorkload(ctx context.Context, handle platform.SandboxHandle, cell Cell, taskID string) (domain.TaskResult, []domain.MetricSample, error) {
	if g.run == nil {
		return domain.TaskResult{}, nil, errors.New("no script")
	}
	result := g.run(ctx, handle, cell, taskID)
	return result, nil, nil
}
func (g *scriptedGuest) StartNeighbor(context.Context, platform.SandboxHandle, Cell) (string, []domain.MetricSample, error) {
	return "neighbor-1", nil, nil
}
func (g *scriptedGuest) StopNeighbor(context.Context, platform.SandboxHandle, string) error {
	return nil
}
