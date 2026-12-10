package config_test

import (
	"strings"
	"testing"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/controller"
)

const m5YAML = `
schema_version: v1alpha1
experiment_id: exp-xneighbor-test
experiment_types: [EXP-XNEIGHBOR]
sandbox_platform:
  default_provider: fake
  providers:
    fake: {type: fake, enabled: true}
matrix:
  vcpu_counts: [2]
  active_densities: [1]
  neighbor_counts: [0, 1, 2, 3]
  numa_modes: [platform_default]
  neighbor_profiles: [cpu, memory_bandwidth, fsync]
  pressure_levels: [L2]
calibration_files:
  L2: /tmp/calibration.json
workload: {id: WL-MIX, version: v2, cache_state: hot, slo_ms: 90000, success_rate_min: 0.99}
guest: {agent_version: v1, memory_mib: 2048}
execution:
  mode: formal
  independent_runs: 5
  tasks_per_cell: 3
  warmup_tasks: 2
  warmup_runs: 0
  randomize_cell_order: false
  timeout_seconds: 3600
`

func TestM5ParseAndExpandFormalMatrix(t *testing.T) {
	cfg, err := config.Parse([]byte(m5YAML))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Matrix.NeighborCounts; len(got) != 4 || got[0] != 0 || got[3] != 3 {
		t.Fatalf("neighbor counts = %v", got)
	}
	cells, err := controller.ExpandCells(cfg, []string{"EXP-XNEIGHBOR"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 50 {
		t.Fatalf("cells = %d, want 50", len(cells))
	}
	baselines := 0
	byCount := map[int]int{}
	for _, cell := range cells {
		byCount[cell.NeighborCount]++
		if cell.ExperimentType != "xneighbor" || cell.ActiveDensity != cell.NeighborCount+1 {
			t.Fatalf("bad xneighbor cell: %+v", cell)
		}
		if cell.NeighborCount == 0 {
			baselines++
			if cell.NeighborProfile != "idle" || cell.PressureLevel != "L0" {
				t.Fatalf("baseline multiplied by pressure dimensions: %+v", cell)
			}
		} else if cell.NeighborProfile == "idle" || cell.PressureLevel != "L2" {
			t.Fatalf("bad pressured cell: %+v", cell)
		}
	}
	if baselines != 5 || byCount[0] != 5 || byCount[1] != 15 || byCount[2] != 15 || byCount[3] != 15 {
		t.Fatalf("matrix split = %v", byCount)
	}
	if tasks := len(cells) * cfg.Execution.TasksPerCell; tasks != 150 {
		t.Fatalf("tasks = %d, want 150", tasks)
	}
}

func TestM5RejectsInvalidNeighborCounts(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"missing", strings.Replace(m5YAML, "  neighbor_counts: [0, 1, 2, 3]\n", "", 1), "neighbor_counts"},
		{"negative", strings.Replace(m5YAML, "neighbor_counts: [0, 1, 2, 3]", "neighbor_counts: [0, -1]", 1), "non-negative"},
		{"duplicate", strings.Replace(m5YAML, "neighbor_counts: [0, 1, 2, 3]", "neighbor_counts: [0, 2, 2]", 1), "duplicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := config.Parse([]byte(tc.raw))
			if err == nil {
				err = cfg.Validate()
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
