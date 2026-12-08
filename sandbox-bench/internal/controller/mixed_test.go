package controller

import (
	"context"
	"path/filepath"
	"testing"

	"sandbox-bench/internal/calibrate"
	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

type recordingNeighborGuest struct {
	scriptedGuest
	cell   Cell
	starts int
}

func (g *recordingNeighborGuest) StartNeighbor(_ context.Context, _ platform.SandboxHandle, cell Cell) (string, []domain.MetricSample, error) {
	g.cell = cell
	g.starts++
	return "mixed-neighbor", nil, nil
}

func mixedExperimentConfig() *config.Experiment {
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Matrix.NeighborProfiles = []string{"mixed"}
	cfg.Matrix.PressureLevels = []string{"L1"}
	cfg.Execution.TasksPerCell = 1
	cfg.Execution.Mode = "smoke"
	return cfg
}

func TestM2MixedUsesCalibratedComponents(t *testing.T) {
	cfg := mixedExperimentConfig()
	components := []neighbor.WorkerConfig{
		{Kind: "cpu", Parameters: map[string]float64{"workers": 2, "target": 200}},
		{Kind: "memory_bandwidth", Parameters: map[string]float64{"workers": 3, "target": 300}},
	}
	calibration := calibrate.CalibrationFile{SchemaVersion: calibrate.SchemaVersion, Levels: map[string]map[string]calibrate.PressurePoint{"L1": {"mixed": {Kind: "mixed", Components: components}}}}
	path := filepath.Join(t.TempDir(), "calibration.json")
	if err := calibrate.Save(path, calibration); err != nil {
		t.Fatal(err)
	}
	cfg.CalibrationFiles = map[string]string{"L1": path}
	guest := &recordingNeighborGuest{scriptedGuest: scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10}
	}}}
	result, err := NewRunner(fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), guest).Run(context.Background(), cfg, []string{"EXP-NEIGHBOR"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 1 || guest.starts != 1 || len(guest.cell.NeighborComponents) != 2 {
		t.Fatalf("mixed components not started: results=%d starts=%d cell=%+v", len(result.Results), guest.starts, guest.cell)
	}
	for i, component := range guest.cell.NeighborComponents {
		if component.Kind != components[i].Kind || component.Parameters["workers"] != components[i].Parameters["workers"] || component.Parameters["target"] != components[i].Parameters["target"] {
			t.Fatalf("calibrated component changed: %+v", component)
		}
	}
}

func TestM2MixedWithoutCalibrationUnsupportedBeforeCreate(t *testing.T) {
	cfg := mixedExperimentConfig()
	base := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	guest := &recordingNeighborGuest{scriptedGuest: scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true}
	}}}
	result, err := NewRunner(base, guest).Run(context.Background(), cfg, []string{"EXP-NEIGHBOR"}, t.TempDir())
	if err == nil {
		t.Fatal("unconfigured mixed pressure was accepted")
	}
	for _, operation := range base.Operations() {
		if operation.Name == "create" {
			t.Fatal("unconfigured mixed reached sandbox Create")
		}
	}
	if guest.starts != 0 || len(result.Results) != 1 || result.Results[0].ErrorClass != string(platform.ErrCapabilityUnsupported) {
		t.Fatalf("mixed gap not explicit: starts=%d results=%+v", guest.starts, result.Results)
	}
}
