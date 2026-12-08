//go:build e2e

package e2e

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/controller"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
	"sandbox-bench/internal/report"
)

type densitySmokeGuest struct{}

func (densitySmokeGuest) RunWorkload(ctx context.Context, _ platform.SandboxHandle, _ controller.Cell, taskID string) (domain.TaskResult, []domain.MetricSample, error) {
	started := time.Now().UTC()
	timer := time.NewTimer(2 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return domain.TaskResult{TaskID: taskID, SubmitTime: started, AvailableTime: time.Now().UTC()}, nil, ctx.Err()
	case <-timer.C:
	}
	available := time.Now().UTC()
	latency := float64(available.Sub(started).Microseconds()) / 1000
	return domain.TaskResult{TaskID: taskID, SubmitTime: started, AvailableTime: available, AE2ELMS: latency, TELMS: latency / 2, Success: true, QualityPass: true, Valid: true}, nil, nil
}

func (densitySmokeGuest) StartNeighbor(context.Context, platform.SandboxHandle, controller.Cell) (string, []domain.MetricSample, error) {
	return "", nil, errors.New("density smoke does not support neighbors")
}

func (densitySmokeGuest) StopNeighbor(context.Context, platform.SandboxHandle, string) error {
	return nil
}

func densitySmokeConfig() *config.Experiment {
	return &config.Experiment{
		ExperimentID: "e2e-m2-density-fake",
		Seed:         42,
		Guest:        config.GuestConfig{AgentVersion: "v1", MemoryMiB: 512},
		Matrix: config.MatrixConfig{
			VCPUCounts:       []int{1},
			ActiveDensities:  []int{1, 2},
			NUMAModes:        []string{"platform_default"},
			NeighborProfiles: []string{"idle"},
			PressureLevels:   []string{"L0"},
		},
		Workload:        config.WorkloadConfig{ID: "WL-CPU-S", Version: "v1", SLOMS: 1000, SuccessRateMin: 1},
		Execution:       config.ExecutionConfig{IndependentRuns: 1, TasksPerCell: 2, Arrival: "open_loop", TimeoutSeconds: 5, Mode: "smoke"},
		Storage:         config.StorageConfig{Mode: "platform_default"},
		HostObservation: config.HostObservationConfig{AvailablePhysicalCPUs: 2},
	}
}

func verifyDensitySmoke(t *testing.T, result controller.RunResult) report.Summary {
	t.Helper()
	if len(result.Results) != 6 || len(result.Manifest.Sandboxes) != 3 {
		t.Fatalf("density inventory/results = %d/%d, want 6/3", len(result.Results), len(result.Manifest.Sandboxes))
	}
	perCell := map[string]int{}
	for _, task := range result.Results {
		perCell[task.CellID]++
		if task.Role != domain.RoleMeasuredWorker || !task.OCRAvailable || task.OCR <= 0 || !task.Success || !task.Valid {
			t.Fatalf("invalid measured worker: %+v", task)
		}
	}
	for cellID, want := range map[string]int{"density-001-r00": 2, "density-002-r00": 4} {
		if perCell[cellID] != want {
			t.Fatalf("cell %s has %d tasks, want %d", cellID, perCell[cellID], want)
		}
	}
	summary, err := report.Generate(result.Results, filepath.Join(result.RunDir, "report"), report.GenerateOptions{BootstrapSamples: 200, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if !summary.Charts["density_p95_goodput"].Generated || len(summary.Density) != 2 {
		t.Fatalf("density chart/data missing: %+v", summary.Charts)
	}
	for _, point := range summary.Density {
		if point.P95 == nil || point.Goodput == nil || *point.Goodput <= 0 || point.SuccessRate != 1 {
			t.Fatalf("density statistics unavailable: %+v", point)
		}
	}
	if len(summary.DSLO) != 1 || !summary.DSLO[0].Available || summary.DSLO[0].D == nil || *summary.DSLO[0].D != 2 {
		t.Fatalf("D_SLO missing: %+v", summary.DSLO)
	}
	return summary
}

// E2E-M2-DENSITY default CI smoke; fake provider never contacts a real platform.
func TestE2EM2DensityFakeSmoke(t *testing.T) {
	cfg := densitySmokeConfig()
	provider := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	runner := controller.NewRunner(provider, densitySmokeGuest{})
	runner.RunID = fmt.Sprintf("e2e-m2-fake-%d", time.Now().UnixNano())
	result, err := runner.Run(context.Background(), cfg, []string{"EXP-DENSITY"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	verifyDensitySmoke(t, result)
	if provider.ResourceCount() != 0 {
		t.Fatal("fake sandboxes leaked")
	}
}

// Real-platform smoke uses the same SPI adapter as M1 and requires explicit deployment configuration.
func TestE2EM2Density(t *testing.T) {
	cfg, _ := loadRealConfig(t)
	cfg.Matrix.VCPUCounts = cfg.Matrix.VCPUCounts[:1]
	cfg.Matrix.ActiveDensities = []int{1, 2}
	cfg.Matrix.NUMAModes = []string{"platform_default"}
	cfg.Matrix.NeighborProfiles = []string{"idle"}
	cfg.Matrix.PressureLevels = []string{"L0"}
	cfg.Workloads = nil
	if value := os.Getenv("SANDBOX_BENCH_E2E_PHYSICAL_CPUS"); value != "" {
		physical, err := strconv.Atoi(value)
		if err != nil || physical <= 0 {
			t.Fatalf("invalid SANDBOX_BENCH_E2E_PHYSICAL_CPUS %q", value)
		}
		cfg.HostObservation.AvailablePhysicalCPUs = physical
	}
	if cfg.HostObservation.AvailablePhysicalCPUs <= 0 {
		t.Skip("set host_observation.available_physical_cpus or SANDBOX_BENCH_E2E_PHYSICAL_CPUS to the reserved-core-adjusted physical CPU count")
	}
	result, _ := runRealConfig(t, cfg, "EXP-DENSITY")
	verifyDensitySmoke(t, result)
}
