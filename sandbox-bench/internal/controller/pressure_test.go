package controller

import (
	"context"
	"path/filepath"
	"testing"

	"sandbox-bench/internal/calibrate"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

// IT-CTL-009
func TestITCTL009PressureMismatchExcludedButPreserved(t *testing.T) {
	cfg := experimentConfig()
	cfg.Execution.Mode = "formal"
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Matrix.NeighborProfiles = []string{"idle", "cpu"}
	cfg.Matrix.PressureLevels = []string{"L0", "L1"}
	key := calibrate.CalibrationKey{HostFingerprint: "test"}
	calibration := calibrate.CalibrationFile{SchemaVersion: calibrate.SchemaVersion, Key: key, Levels: map[string]map[string]calibrate.PressurePoint{"L1": {"cpu": {Kind: "cpu", MeasuredMean: calibrate.ResourceVector{CPUWorkers: 2}, Tolerance: calibrate.ResourceVector{CPUWorkers: .1}}}}}
	path := filepath.Join(t.TempDir(), "calibration.json")
	if err := calibrate.Save(path, calibration); err != nil {
		t.Fatal(err)
	}
	cfg.CalibrationFiles = map[string]string{"L1": path}
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10, TELMS: 8}
	}}
	runner := NewRunner(fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), guest)
	runner.CalibrationKey = &key
	result, err := runner.Run(context.Background(), cfg, []string{"EXP-NEIGHBOR"}, t.TempDir())
	if err == nil {
		t.Fatal("pressure mismatch not reported")
	}
	var idle, cpu int
	for _, task := range result.Results {
		switch task.NeighborProfile {
		case "idle":
			idle++
			if !task.Valid {
				t.Fatalf("idle invalidated: %+v", task)
			}
		case "cpu":
			cpu++
			if task.Valid || task.ErrorClass != string(calibrate.PressureMismatch) {
				t.Fatalf("mismatch not preserved and excluded: %+v", task)
			}
		}
	}
	if idle != 3 || cpu != 3 {
		t.Fatalf("results dropped: idle=%d cpu=%d", idle, cpu)
	}
}
