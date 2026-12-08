package report

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"sandbox-bench/internal/domain"
)

func TestM1CoreChartIncludesCIAndSpeedups(t *testing.T) {
	var results []domain.TaskResult
	for _, vcpu := range []int{1, 2} {
		for i := 0; i < 8; i++ {
			r := result("core", "core", domain.RoleVictim, 1)
			r.VCPUCount = vcpu
			r.AE2ELMS = float64(100+i) / float64(vcpu)
			r.TELMS = float64(80+i) / float64(vcpu)
			results = append(results, r)
		}
	}
	points := CoreChartData(results)
	if len(points) != 2 || points[1].P50CI.Lower == 0 || points[1].P95CI.Upper == 0 || points[1].TELP50 == 0 || points[1].Speedup != 2 || points[1].Efficiency != 1 || points[1].ToolSpeedup != 2 {
		t.Fatalf("core statistics missing: %+v", points)
	}
}

func TestM1GeneratePNGCSVJSONAndMissingReason(t *testing.T) {
	dir := t.TempDir()
	var results []domain.TaskResult
	for _, profile := range []string{"idle", "cpu"} {
		r := result(profile, "neighbor", domain.RoleVictim, 1)
		r.NeighborProfile = profile
		r.PressureLevel = "L1"
		results = append(results, r)
	}
	summary, err := Generate(results, dir, GenerateOptions{BootstrapSamples: 50, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"neighbor_type_victim_latency.png", "chart_data.csv", "summary.json", "report.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "core_count_latency.png")); !os.IsNotExist(err) {
		t.Fatal("chart generated without core data")
	}
	if summary.Charts["core_count_latency"].Generated || summary.Charts["core_count_latency"].Reason == "" {
		t.Fatalf("missing reason: %+v", summary.Charts)
	}
	file, err := os.Open(filepath.Join(dir, "chart_data.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("csv: %v %v", rows, err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "summary.json"))
	var decoded Summary
	if err := json.Unmarshal(data, &decoded); err != nil || len(decoded.Neighbor) == 0 {
		t.Fatalf("summary: %v", err)
	}
}
