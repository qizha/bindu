package report

import (
	"bytes"
	"testing"

	"sandbox-bench/internal/domain"
)

func result(id, kind string, role domain.TaskRole, d int) domain.TaskResult {
	return domain.TaskResult{TaskID: id, ExperimentType: kind, Role: role, ActiveDensity: d, VCPUCount: 2, WorkloadID: "WL", WorkloadVersion: "v1", Success: true, QualityPass: true, SLOPass: true, AE2ELMS: 100, Valid: true, NeighborProfile: "idle", PressureLevel: "L0", StorageMode: "platform_default", NUMAModeActual: "local", NUMAVerification: "guest_memory_verified"}
}

// UT-RPT-001
func TestUTRPT001CoreInput(t *testing.T) {
	valid := result("core", "core", domain.RoleVictim, 1)
	neighbor := result("neighbor", "core", domain.RoleVictim, 1)
	neighbor.NeighborProfile = "cpu"
	density := result("density", "core", domain.RoleVictim, 2)
	points := CoreChartData([]domain.TaskResult{valid, neighbor, density})
	if len(points) != 1 || points[0].N != 1 || points[0].VCPUCount != 2 {
		t.Fatalf("%+v", points)
	}
}

// UT-RPT-002
func TestUTRPT002DensityInput(t *testing.T) {
	worker := result("worker", "density", domain.RoleMeasuredWorker, 2)
	neighbor := result("neighbor", "density", domain.RoleNeighbor, 2)
	victim := result("victim", "density", domain.RoleVictim, 2)
	points := DensityChartData([]domain.TaskResult{worker, neighbor, victim})
	if len(points) != 1 || points[0].N != 1 || points[0].D != 2 {
		t.Fatalf("%+v", points)
	}
}

// UT-RPT-003
func TestUTRPT003NUMAInputComparable(t *testing.T) {
	local := result("local", "numa", domain.RoleVictim, 1)
	remote := local
	remote.TaskID = "remote"
	remote.NUMAModeActual = "remote"
	remote.AE2ELMS = 120
	other := remote
	other.TaskID = "other"
	other.VCPUCount = 4
	if _, err := NUMAChartData([]domain.TaskResult{local, remote, other}); err == nil {
		t.Fatal("different vCPU mixed")
	}
	points, err := NUMAChartData([]domain.TaskResult{local, remote})
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || points[0].BaselineP95 != 100 {
		t.Fatalf("%+v", points)
	}
}

// UT-RPT-004
func TestUTRPT004NeighborGrouping(t *testing.T) {
	idle := result("idle", "neighbor", domain.RoleVictim, 1)
	idleSlow := idle
	idleSlow.TaskID = "idle-slow"
	idleSlow.AE2ELMS = 200
	cpu := idle
	cpu.TaskID = "cpu"
	cpu.NeighborProfile = "cpu"
	cpu.PressureLevel = "L1"
	cpu.StorageMode = "shared"
	points := NeighborChartData([]domain.TaskResult{idle, idleSlow, cpu})
	if len(points) != 2 || points[1].PressureLevel != "L1" || points[1].StorageMode != "shared" {
		t.Fatalf("%+v", points)
	}
	if points[0].BaselineP95 == nil || *points[0].BaselineP95 != 195 {
		t.Fatalf("neighbor baseline is not P95: %+v", points[0])
	}
}

// UT-RPT-005
func TestUTRPT005MissingDataSummary(t *testing.T) {
	summary := BuildSummary(nil)
	for _, chart := range []string{"core_count_latency", "density_p95_goodput", "numa_layout_degradation", "neighbor_type_victim_latency"} {
		if summary.Charts[chart].Generated || summary.Charts[chart].Reason == "" {
			t.Fatalf("misleading chart %s: %+v", chart, summary.Charts[chart])
		}
	}
}

// UT-RPT-006
func TestUTRPT006OfflineRepeat(t *testing.T) {
	data := []domain.TaskResult{result("core", "core", domain.RoleVictim, 1)}
	a, err := OfflineSummaryJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	b, err := OfflineSummaryJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("offline summary differs\n%s\n%s", a, b)
	}
}
