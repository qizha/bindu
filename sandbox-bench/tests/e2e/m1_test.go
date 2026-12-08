//go:build e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/controller"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform/kuasar"
	"sandbox-bench/internal/report"
)

func loadRealConfig(t *testing.T) (*config.Experiment, string) {
	t.Helper()
	path := os.Getenv("SANDBOX_BENCH_E2E_EXPERIMENT")
	if path == "" {
		t.Skip("set SANDBOX_BENCH_E2E_EXPERIMENT to a deployment-specific experiment YAML")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	return cfg, path
}

func runReal(t *testing.T, experimentTypes ...string) (controller.RunResult, *config.Experiment) {
	t.Helper()
	cfg, _ := loadRealConfig(t)
	return runRealConfig(t, cfg, experimentTypes...)
}

func runRealConfig(t *testing.T, cfg *config.Experiment, experimentTypes ...string) (controller.RunResult, *config.Experiment) {
	t.Helper()
	providerConfig := cfg.SandboxPlatform.Providers[cfg.SandboxPlatform.DefaultProvider]
	if providerConfig.Type != "kuasar_sandbox" {
		t.Fatalf("real E2E requires kuasar_sandbox, got %s", providerConfig.Type)
	}
	state := os.Getenv("SANDBOX_BENCH_E2E_STATE")
	if state == "" {
		state = filepath.Join("runs", "e2e-state")
	}
	routes, err := kuasar.NewDiskRouteStore(state)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := kuasar.New(providerConfig, kuasar.NewUDSBridge(providerConfig.E2B.BridgeUDS), routes)
	if err != nil {
		t.Fatal(err)
	}
	version, err := provider.Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidatePlatformRelease(config.PlatformRelease{AggregateRelease: version.Release, SDKVersion: version.SDKVersion}); err != nil {
		t.Fatal(err)
	}
	cfg.Execution.IndependentRuns = 1
	cfg.Execution.TasksPerCell = 2
	cfg.Execution.WarmupTasks = 0
	guest := &controller.SPIGuest{Provider: provider, Timeout: time.Duration(cfg.Execution.TimeoutSeconds) * time.Second}
	runner := controller.NewRunner(provider, guest)
	runner.RunID = fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	runDir := filepath.Join("runs", runner.RunID)
	result, err := runner.Run(context.Background(), cfg, experimentTypes, runDir)
	if err != nil {
		t.Fatalf("real experiment failed; preserved data in %s: %v", runDir, err)
	}
	for _, task := range result.Results {
		if !task.Success || !task.QualityPass || !task.Valid {
			t.Fatalf("invalid real task: %+v", task)
		}
		if task.GuestVCPUCount > 0 && task.GuestVCPUCount != task.VCPUCount {
			t.Fatalf("guest visible vCPU differs from template: %+v", task)
		}
	}
	return result, cfg
}

// E2E-M0 and E2E-KUASAR lifecycle smoke; no performance assertion.
func TestE2EM0AndKuasar(t *testing.T) {
	result, _ := runReal(t, "EXP-CORE")
	if len(result.Results) == 0 || len(result.Manifest.Sandboxes) == 0 {
		t.Fatal("public sandbox inventory missing")
	}
	for _, task := range result.Results {
		if task.PlatformSandboxID == "" || task.TemplateID == "" {
			t.Fatalf("public ID/template not traceable: %+v", task)
		}
	}
}

// E2E-M1-CORE: deployment YAML must contain 1/2/4 vCPU and CPU-S/CPU-P.
func TestE2EM1Core(t *testing.T) {
	cfg, _ := loadRealConfig(t)
	if fmt.Sprint(cfg.Matrix.VCPUCounts) != "[1 2 4]" {
		t.Fatalf("E2E-M1-CORE requires 1/2/4 vCPU, got %v", cfg.Matrix.VCPUCounts)
	}
	if len(cfg.Workloads) < 2 {
		t.Fatal("E2E-M1-CORE requires workloads: WL-CPU-S and WL-CPU-P")
	}
	result, _ := runReal(t, "EXP-CORE")
	for _, sandbox := range result.Manifest.Sandboxes {
		// Guest MemTotal is always slightly below the VM size (kernel reserve);
		// accept >=95% of the requested memory as a match.
		memoryOK := sandbox.ActualMemoryMiB <= sandbox.MemoryMiB && sandbox.ActualMemoryMiB*100 >= sandbox.MemoryMiB*95
		if sandbox.ResourceEvidence != "measured" || sandbox.ActualVCPUCount != sandbox.VCPUCount || !memoryOK {
			t.Fatalf("platform resources differ from requested binding: %+v", sandbox)
		}
	}
	reportDir := filepath.Join(result.RunDir, "report")
	summary, err := report.Generate(result.Results, reportDir, report.GenerateOptions{BootstrapSamples: 200, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if !summary.Charts["core_count_latency"].Generated {
		t.Fatalf("core chart missing: %+v", summary.Charts)
	}
	for _, workload := range []string{"WL-CPU-S", "WL-CPU-P"} {
		found := false
		for _, task := range result.Results {
			if task.GuestVCPUCount == 0 || task.GuestVCPUCount != task.VCPUCount {
				t.Fatalf("guest vCPU evidence unavailable or mismatched: %+v", task)
			}
			found = found || task.WorkloadID == workload
		}
		if !found {
			t.Fatalf("workload %s missing", workload)
		}
	}
}

// E2E-M1-NEIGHBOR: WL-MIX and six pressure types plus idle.
func TestE2EM1Neighbor(t *testing.T) {
	cfg, _ := loadRealConfig(t)
	if cfg.Workload.ID != "WL-MIX" && (len(cfg.Workloads) != 1 || cfg.Workloads[0].ID != "WL-MIX") {
		t.Fatal("E2E-M1-NEIGHBOR requires WL-MIX")
	}
	required := []string{"idle", "cpu", "memory_bandwidth", "metadata_io", "data_io", "fsync"}
	for _, wanted := range required {
		found := false
		for _, profile := range cfg.Matrix.NeighborProfiles {
			found = found || profile == wanted
		}
		if !found {
			t.Fatalf("neighbor %s missing from matrix", wanted)
		}
	}
	result, _ := runReal(t, "EXP-NEIGHBOR")
	pressure := map[string]bool{}
	for _, sample := range result.Metrics {
		if strings.HasPrefix(sample.MetricName, "neighbor.") && sample.Value != nil {
			pressure[sample.MetricName] = true
		}
	}
	if len(pressure) == 0 {
		t.Fatal("no actual neighbor pressure observed")
	}
	summary, err := report.Generate(result.Results, filepath.Join(result.RunDir, "report"), report.GenerateOptions{BootstrapSamples: 200, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if !summary.Charts["neighbor_type_victim_latency"].Generated {
		t.Fatalf("neighbor chart missing: %+v", summary.Charts)
	}
	var roles = map[domain.TaskRole]bool{}
	for _, task := range result.Results {
		roles[task.Role] = true
	}
	if len(roles) != 1 || !roles[domain.RoleVictim] {
		t.Fatalf("unexpected task roles: %+v", roles)
	}
}
