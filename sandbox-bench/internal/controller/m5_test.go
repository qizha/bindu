package controller

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"sandbox-bench/internal/calibrate"
	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

type m5Events struct {
	mu     sync.Mutex
	events []string
	specs  []platform.SandboxSpec
}

func (e *m5Events) add(event string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, event)
}

func (e *m5Events) snapshot() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.events...)
}

type m5Provider struct {
	*fake.Platform
	events *m5Events
}

func (p *m5Provider) Create(ctx context.Context, spec platform.SandboxSpec) (platform.SandboxHandle, error) {
	p.events.mu.Lock()
	p.events.specs = append(p.events.specs, spec)
	p.events.mu.Unlock()
	handle, err := p.Platform.Create(ctx, spec)
	if err == nil {
		p.events.add("create:" + spec.Labels["sandbox_index"] + ":" + string(spec.Role))
	}
	return handle, err
}

func (p *m5Provider) Delete(ctx context.Context, handle platform.SandboxHandle) error {
	p.events.add("delete:" + handle.SandboxID)
	return p.Platform.Delete(ctx, handle)
}

type m5Guest struct {
	events *m5Events
	runErr error
}

func (g *m5Guest) RunWorkload(_ context.Context, handle platform.SandboxHandle, _ Cell, taskID string) (domain.TaskResult, []domain.MetricSample, error) {
	g.events.add("run:" + handle.SandboxID + ":" + taskID)
	if g.runErr != nil {
		return domain.TaskResult{}, nil, g.runErr
	}
	return domain.TaskResult{Success: true, QualityPass: true, Valid: true, AE2ELMS: 100, TELMS: 90}, nil, nil
}

func (g *m5Guest) StartNeighbor(_ context.Context, handle platform.SandboxHandle, cell Cell) (string, []domain.MetricSample, error) {
	g.events.add("start:" + handle.SandboxID + ":" + cell.ID)
	value := 1.0
	return "pressure-" + handle.SandboxID, []domain.MetricSample{{MetricName: "neighbor.runnable_workers", Value: &value, Quality: domain.QualityMeasured}}, nil
}

func (g *m5Guest) StopNeighbor(_ context.Context, handle platform.SandboxHandle, id string) error {
	g.events.add("stop:" + handle.SandboxID + ":" + id)
	return nil
}

func m5Config(t *testing.T, count int) *config.Experiment {
	t.Helper()
	cfg := experimentConfig()
	cfg.ExperimentID = "m5"
	cfg.Matrix.VCPUCounts = []int{2}
	cfg.Matrix.NeighborCounts = []int{count}
	cfg.Matrix.NeighborProfiles = []string{"cpu"}
	cfg.Matrix.PressureLevels = []string{"L2"}
	cfg.Execution.TasksPerCell = 2
	cfg.Execution.WarmupTasks = 1
	cfg.Execution.WarmupRuns = 0
	calibrationPath := filepath.Join(t.TempDir(), "calibration.json")
	file := calibrate.CalibrationFile{SchemaVersion: calibrate.SchemaVersion, Levels: map[string]map[string]calibrate.PressurePoint{"L2": {"cpu": {Kind: "cpu", Parameters: map[string]float64{"workers": 1}, MeasuredMean: calibrate.ResourceVector{CPUWorkers: 1}, Tolerance: calibrate.ResourceVector{CPUWorkers: 1}}}}}
	if err := calibrate.Save(calibrationPath, file); err != nil {
		t.Fatal(err)
	}
	cfg.CalibrationFiles = map[string]string{"L2": calibrationPath}
	return cfg
}

func TestM5NeighborsAreReadyBeforeVictimAndAllSandboxesAreCleaned(t *testing.T) {
	events := &m5Events{}
	provider := &m5Provider{Platform: fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), events: events}
	guest := &m5Guest{events: events}
	runner := NewRunner(provider, guest)
	result, err := runner.Run(context.Background(), m5Config(t, 2), []string{"EXP-XNEIGHBOR"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 2 || len(result.Manifest.Sandboxes) != 3 || provider.ResourceCount() != 0 || len(result.CleanupErrors) != 0 {
		t.Fatalf("results=%d sandboxes=%d resources=%d cleanup=%v", len(result.Results), len(result.Manifest.Sandboxes), provider.ResourceCount(), result.CleanupErrors)
	}
	ids := map[string]domain.TaskRole{}
	for _, entry := range result.Manifest.Sandboxes {
		ids[entry.SandboxID] = entry.Role
	}
	if len(ids) != 3 {
		t.Fatalf("sandbox IDs are not distinct: %+v", result.Manifest.Sandboxes)
	}
	for _, task := range result.Results {
		if task.ExperimentType != "xneighbor" || task.NeighborCount != 2 || task.ActiveDensity != 3 || task.NeighborProfile != "cpu" || task.PressureLevel != "L2" || !task.Success || !task.Valid {
			t.Fatalf("bad victim result: %+v", task)
		}
	}
	if len(result.Metrics) != 2 || result.Metrics[0].SandboxID == result.Metrics[1].SandboxID || result.Metrics[0].SandboxID == result.Results[0].SandboxID {
		t.Fatalf("neighbor pressure samples lack sandbox identity: %+v", result.Metrics)
	}
	ordered := events.snapshot()
	lastStart, firstRun, lastRun, firstDelete := -1, -1, -1, -1
	for i, event := range ordered {
		if strings.HasPrefix(event, "start:") {
			lastStart = i
		}
		if strings.HasPrefix(event, "run:") {
			if firstRun < 0 {
				firstRun = i
			}
			lastRun = i
		}
		if strings.HasPrefix(event, "delete:") && firstDelete < 0 {
			firstDelete = i
		}
	}
	if lastStart < 0 || firstRun < 0 || lastStart > firstRun || firstDelete < lastRun {
		t.Fatalf("neighbor/victim ordering violated: %v", ordered)
	}
	for _, spec := range events.specs {
		if spec.Role == domain.RoleNeighbor && !strings.Contains(spec.IdempotencyKey, "/neighbor-") {
			t.Fatalf("neighbor idempotency key %q lacks cell and index", spec.IdempotencyKey)
		}
	}
}

func TestM5VictimFailureStillStopsAndDeletesEverySandbox(t *testing.T) {
	events := &m5Events{}
	provider := &m5Provider{Platform: fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), events: events}
	runner := NewRunner(provider, &m5Guest{events: events, runErr: errors.New("injected victim failure")})
	result, err := runner.Run(context.Background(), m5Config(t, 2), []string{"EXP-XNEIGHBOR"}, t.TempDir())
	if err == nil {
		t.Fatal("victim failure was hidden")
	}
	if len(result.Results) != 1 || result.Results[0].Success || result.Results[0].NeighborCount != 2 || provider.ResourceCount() != 0 || len(result.CleanupErrors) != 0 {
		t.Fatalf("failure result=%+v resources=%d cleanup=%v", result.Results, provider.ResourceCount(), result.CleanupErrors)
	}
	stops, deletes := 0, 0
	for _, event := range events.snapshot() {
		stops += strings.Count(event, "stop:")
		deletes += strings.Count(event, "delete:")
	}
	if stops != 2 || deletes != 3 {
		t.Fatalf("stops=%d deletes=%d events=%v", stops, deletes, events.snapshot())
	}
}

func TestM5ZeroNeighborsDoesNotStartPressure(t *testing.T) {
	events := &m5Events{}
	provider := &m5Provider{Platform: fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), events: events}
	runner := NewRunner(provider, &m5Guest{events: events})
	cfg := m5Config(t, 0)
	cfg.Execution.TasksPerCell = 1
	cfg.Execution.WarmupTasks = 0
	result, err := runner.Run(context.Background(), cfg, []string{"EXP-XNEIGHBOR"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Manifest.Sandboxes) != 1 || result.Manifest.Sandboxes[0].Role != domain.RoleVictim || len(result.Results) != 1 || result.Results[0].NeighborCount != 0 || result.Results[0].ActiveDensity != 1 {
		t.Fatalf("baseline result=%+v manifest=%+v", result.Results, result.Manifest.Sandboxes)
	}
	for _, event := range events.snapshot() {
		if strings.HasPrefix(event, "start:") || strings.HasPrefix(event, "stop:") {
			t.Fatalf("baseline invoked neighbor pressure: %v", events.snapshot())
		}
	}
}
