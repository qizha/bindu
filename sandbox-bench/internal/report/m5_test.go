package report

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"testing"

	"sandbox-bench/internal/domain"
)

func xneighborResult(id string, count int, profile string, latency float64) domain.TaskResult {
	r := result(id, "xneighbor", domain.RoleVictim, count+1)
	r.NeighborCount = count
	r.NeighborProfile = profile
	r.NUMAModeActual = "platform_default"
	r.NUMAVerification = "unverified"
	r.AE2ELMS = latency
	if count > 0 {
		r.PressureLevel = "L2"
	}
	return r
}

func TestM5XNeighborSummaryComputesBaselineRelativeHarm(t *testing.T) {
	results := []domain.TaskResult{
		xneighborResult("baseline-1", 0, "idle", 100),
		xneighborResult("baseline-2", 0, "idle", 100),
		xneighborResult("cpu-1", 2, "cpu", 200),
		xneighborResult("cpu-2", 2, "cpu", 300),
	}
	failed := xneighborResult("cpu-failed", 2, "cpu", 0)
	failed.Success, failed.QualityPass, failed.Valid = false, false, false
	results = append(results, failed)
	points := XNeighborChartData(results)
	if len(points) != 2 {
		t.Fatalf("points = %+v", points)
	}
	baseline, cpu := points[0], points[1]
	if baseline.NeighborCount != 0 || baseline.Profile != "idle" || baseline.N != 2 || baseline.SuccessRate != 1 {
		t.Fatalf("baseline = %+v", baseline)
	}
	if cpu.NeighborCount != 2 || cpu.Profile != "cpu" || cpu.N != 2 || cpu.Submitted != 3 || math.Abs(cpu.SuccessRate-2.0/3.0) > 1e-9 || cpu.P50 != 250 || cpu.P95 != 295 {
		t.Fatalf("cpu summary = %+v", cpu)
	}
	if cpu.DegradationRatio == nil || *cpu.DegradationRatio != 2.5 || cpu.HarmPct.P50 == nil || *cpu.HarmPct.P50 != 150 || cpu.HarmPct.P95 == nil || *cpu.HarmPct.P95 != 195 {
		t.Fatalf("harm = %+v", cpu)
	}
	summary := BuildSummary(results)
	if len(summary.XNeighbor) != 2 {
		t.Fatalf("summary lost xneighbor: %+v", summary)
	}
	dir := t.TempDir()
	if _, err := Generate(results, dir, GenerateOptions{}); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(filepath.Join(dir, "xneighbor_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("CSV rows = %v", rows)
	}
	header := map[string]int{}
	for i, name := range rows[0] {
		header[name] = i
	}
	for _, name := range []string{"neighbor_count", "profile", "n", "success_rate", "p50_ms", "p95_ms", "degradation_ratio", "harm_p50_pct", "harm_p95_pct"} {
		if _, ok := header[name]; !ok {
			t.Fatalf("CSV misses %s: %v", name, rows[0])
		}
	}
	if rows[2][header["degradation_ratio"]] != "2.500000" || rows[2][header["harm_p50_pct"]] != "150.000000" || rows[2][header["harm_p95_pct"]] != "195.000000" {
		t.Fatalf("CSV harm row = %v", rows[2])
	}
}

func TestM5XNeighborMissingBaselineDoesNotPanicOrInventHarm(t *testing.T) {
	points := XNeighborChartData([]domain.TaskResult{xneighborResult("cpu", 1, "cpu", 200)})
	if len(points) != 1 || points[0].DegradationRatio != nil || points[0].HarmPct.P50 != nil || points[0].HarmPct.P95 != nil {
		t.Fatalf("missing baseline fabricated harm: %+v", points)
	}
}
