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
	"sandbox-bench/internal/report"
)

// IT-CTL-002
func TestITCTL002DensityMatrix(t *testing.T) {
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{2}
	cfg.Matrix.ActiveDensities = []int{1, 2, 4}
	cells, err := ExpandCells(cfg, []string{"EXP-DENSITY"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i, cell := range cells {
		ids = append(ids, cell.ID)
		if cell.ActiveDensity != []int{1, 2, 4}[i] || cell.Role != domain.RoleMeasuredWorker || cell.ExperimentType != "density" || cell.NeighborProfile != "idle" {
			t.Fatalf("bad density cell: %+v", cell)
		}
	}
	want := []string{"density-001-r00", "density-002-r00", "density-003-r00"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("cell IDs = %v, want %v", ids, want)
	}

	cfg.Execution.RandomizeCellOrder = true
	a, err := ExpandCells(cfg, []string{"EXP-DENSITY"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := ExpandCells(cfg, []string{"EXP-DENSITY"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("fixed seed did not reproduce density order")
	}
}

type concurrentCreateProvider struct {
	platform.SandboxPlatform
	mu         sync.Mutex
	active     int
	maxActive  int
	failWorker string
}

func (p *concurrentCreateProvider) Create(ctx context.Context, spec platform.SandboxSpec) (platform.SandboxHandle, error) {
	if p.failWorker != "" && spec.Labels["worker_index"] == p.failWorker {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrResourceExhausted, "create", "fake", errors.New("injected worker failure"))
	}
	p.mu.Lock()
	p.active++
	if p.active > p.maxActive {
		p.maxActive = p.active
	}
	p.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	handle, err := p.SandboxPlatform.Create(ctx, spec)
	p.mu.Lock()
	p.active--
	p.mu.Unlock()
	return handle, err
}

func (p *concurrentCreateProvider) maxCreates() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.maxActive
}

func densityConfig() *config.Experiment {
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Matrix.ActiveDensities = []int{2}
	cfg.Execution.TasksPerCell = 2
	cfg.Execution.WarmupTasks = 0
	return cfg
}

func TestM2DensityRunsEveryWorkerConcurrently(t *testing.T) {
	cfg := densityConfig()
	provider := &concurrentCreateProvider{SandboxPlatform: fake.New(fake.Config{Capabilities: fake.FullCapabilities()})}
	var mu sync.Mutex
	tasksBySandbox := map[string]int{}
	guest := &scriptedGuest{run: func(_ context.Context, handle platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		mu.Lock()
		tasksBySandbox[handle.SandboxID]++
		mu.Unlock()
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10, TELMS: 8}
	}}
	result, err := NewRunner(provider, guest).Run(context.Background(), cfg, []string{"EXP-DENSITY"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 4 || len(result.Manifest.Sandboxes) != 2 || len(tasksBySandbox) != 2 {
		t.Fatalf("density workers dropped: results=%d inventory=%d sandboxes=%v", len(result.Results), len(result.Manifest.Sandboxes), tasksBySandbox)
	}
	if provider.maxCreates() < 2 {
		t.Fatalf("creates were serialized: max=%d", provider.maxCreates())
	}
	for _, task := range result.Results {
		if task.Role != domain.RoleMeasuredWorker || task.ActiveDensity != 2 || !task.Success {
			t.Fatalf("invalid measured worker result: %+v", task)
		}
	}
	for _, sandbox := range result.Manifest.Sandboxes {
		if sandbox.Role != domain.RoleMeasuredWorker {
			t.Fatalf("inventory role: %+v", sandbox)
		}
	}
	if provider.SandboxPlatform.(*fake.Platform).ResourceCount() != 0 {
		t.Fatal("density sandboxes not cleaned")
	}
}

func TestM2DensityWorkerFailureIsPreserved(t *testing.T) {
	cfg := densityConfig()
	base := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	provider := &concurrentCreateProvider{SandboxPlatform: base, failWorker: "01"}
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10, TELMS: 8}
	}}
	result, err := NewRunner(provider, guest).Run(context.Background(), cfg, []string{"EXP-DENSITY"}, t.TempDir())
	if err == nil {
		t.Fatal("worker infrastructure failure hidden")
	}
	if len(result.Results) != 3 || len(result.Manifest.Sandboxes) != 2 {
		t.Fatalf("failed worker silently removed: results=%d inventory=%d", len(result.Results), len(result.Manifest.Sandboxes))
	}
	var failed, succeeded int
	for _, task := range result.Results {
		if task.ActiveDensity != 2 || task.Role != domain.RoleMeasuredWorker {
			t.Fatalf("density metadata lost: %+v", task)
		}
		if task.Success {
			succeeded++
		} else {
			failed++
			if task.ErrorClass != string(platform.ErrResourceExhausted) {
				t.Fatalf("wrong failure class: %+v", task)
			}
		}
	}
	if failed != 1 || succeeded != 2 || base.ResourceCount() != 0 {
		t.Fatalf("failed=%d succeeded=%d resources=%d", failed, succeeded, base.ResourceCount())
	}
	points := report.DensityChartData(result.Results)
	if len(points) != 1 || points[0].Submitted != 3 || points[0].SuccessRate != 2.0/3.0 {
		t.Fatalf("infrastructure failure separated from its density cell: %+v", points)
	}
}

func TestM2UnverifiedNUMACellFailsBeforeCreate(t *testing.T) {
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Matrix.NUMAModes = []string{"platform_default", "local", "remote", "spread"}
	caps := fake.FullCapabilities()
	caps.NUMALocal = false
	caps.NUMARemote = false
	caps.NUMASpread = false
	caps.NUMAVerification = platform.VerificationConfiguredUnverified
	base := fake.New(fake.Config{Capabilities: caps})
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10, TELMS: 8}
	}}
	result, err := NewRunner(base, guest).Run(context.Background(), cfg, []string{"EXP-CORE"}, t.TempDir())
	if err == nil {
		t.Fatal("unverified NUMA cell was accepted")
	}
	var unsupported int
	for _, task := range result.Results {
		if task.NUMAModeRequested != "platform_default" {
			unsupported++
			if task.Valid || task.ErrorClass != string(platform.ErrCapabilityUnsupported) || task.NUMAVerification != string(platform.VerificationConfiguredUnverified) {
				t.Fatalf("NUMA gap not structured: %+v", task)
			}
		}
	}
	if unsupported != 3 {
		t.Fatalf("unsupported cell results = %d", unsupported)
	}
	creates := 0
	for _, operation := range base.Operations() {
		if operation.Name == "create" {
			creates++
		}
	}
	if creates != 1 {
		t.Fatalf("unsupported NUMA cell reached Create %d times", creates)
	}
	if len(result.Manifest.DegradedItems) == 0 {
		t.Fatal("NUMA capability gap missing from manifest")
	}
}

func TestM2RuntimeUnverifiedNUMAStopsMeasurement(t *testing.T) {
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Matrix.NUMAModes = []string{"local"}
	base := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	provider := &runtimeNUMAProvider{SandboxPlatform: base}
	calls := 0
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		calls++
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10}
	}}
	result, err := NewRunner(provider, guest).Run(context.Background(), cfg, []string{"EXP-CORE"}, t.TempDir())
	if err == nil {
		t.Fatal("runtime configured_unverified placement was measured")
	}
	if calls != 0 || base.ResourceCount() != 0 {
		t.Fatalf("measurement continued or cleanup leaked: calls=%d resources=%d", calls, base.ResourceCount())
	}
	if len(result.Results) != 1 {
		t.Fatalf("results: %+v", result.Results)
	}
	task := result.Results[0]
	if task.Valid || task.ErrorClass != string(platform.ErrPlacementVerificationFailed) || task.NUMAVerification != string(platform.VerificationConfiguredUnverified) || task.SandboxID == "" {
		t.Fatalf("runtime placement gap not preserved: %+v", task)
	}
}

type runtimeNUMAProvider struct {
	platform.SandboxPlatform
}

func (p *runtimeNUMAProvider) Info(ctx context.Context, handle platform.SandboxHandle) (platform.SandboxInfo, error) {
	info, err := p.SandboxPlatform.Info(ctx, handle)
	info.Verification = platform.VerificationConfiguredUnverified
	return info, err
}

func TestM2DensityCellIDsRemainUniqueAcrossRuns(t *testing.T) {
	cfg := densityConfig()
	cfg.Execution.IndependentRuns = 2
	cells, err := ExpandCells(cfg, []string{"EXP-DENSITY"})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, cell := range cells {
		if seen[cell.ID] {
			t.Fatalf("duplicate cell ID %s", cell.ID)
		}
		seen[cell.ID] = true
	}
}
