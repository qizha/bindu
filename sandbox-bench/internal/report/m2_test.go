package report

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
)

func densityResult(cellID, taskID string, d, worker int, latency float64, success bool, start time.Time) domain.TaskResult {
	result := result(taskID, "density", domain.RoleMeasuredWorker, d)
	result.CellID = cellID
	result.SandboxID = cellID + "-sandbox"
	result.WorkloadID = "WL-DENSITY"
	result.NUMAModeActual = "platform_default"
	result.NUMAVerification = "unverified"
	result.AE2ELMS = latency
	result.SLOMS = 100
	result.SuccessRateMin = .75
	result.Success = success
	result.QualityPass = success
	result.Valid = success
	result.SLOPass = success && latency <= 100
	result.SubmitTime = start
	result.AvailableTime = result.SubmitTime.Add(2 * time.Second)
	result.OCR = float64(d) / 4
	result.OCRAvailable = true
	return result
}

func TestM2GenerateNUMAPNGAndCSV(t *testing.T) {
	local := result("local", "numa", domain.RoleVictim, 1)
	remote := result("remote", "numa", domain.RoleVictim, 1)
	remote.NUMAModeActual = "remote"
	remote.AE2ELMS = 125
	dir := t.TempDir()
	summary, err := Generate([]domain.TaskResult{local, remote}, dir, GenerateOptions{BootstrapSamples: 50, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if !summary.Charts["numa_layout_degradation"].Generated || len(summary.NUMA) != 2 {
		t.Fatalf("NUMA summary: %+v", summary)
	}
	if _, err := os.Stat(filepath.Join(dir, "numa_layout_degradation.png")); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(filepath.Join(dir, "chart_data.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[1:] {
		if row[0] == "numa" && row[1] == "remote" {
			if row[7] != "125.000000" || row[17] != "100.000000" || row[18] != "0.250000" {
				t.Fatalf("NUMA CSV row: %v", row)
			}
			return
		}
	}
	t.Fatal("NUMA row missing from chart CSV")
}

func TestM2NeighborDegradationUsesRunBlockPairedIdle(t *testing.T) {
	var results []domain.TaskResult
	for run, baseline := range []float64{10, 8} {
		for profile, latency := range map[string]float64{"idle": baseline, "cpu": 12} {
			r := result(profile+"-task", "neighbor", domain.RoleVictim, 1)
			r.IndependentRun = run
			r.CellID = "neighbor-r" + string(rune('0'+run))
			r.NeighborProfile = profile
			if profile == "cpu" {
				r.PressureLevel = "L1"
			}
			r.AE2ELMS = latency
			results = append(results, r)
		}
	}
	points := NeighborChartData(results)
	if len(points) != 2 {
		t.Fatalf("neighbor points: %+v", points)
	}
	cpuPoint := points[1]
	if cpuPoint.Profile != "cpu" || cpuPoint.PairedRuns != 2 || cpuPoint.BaselineMethod != "run_block_p95_mean" {
		t.Fatalf("pairing metadata: %+v", cpuPoint)
	}
	if cpuPoint.BaselineP95 == nil || math.Abs(*cpuPoint.BaselineP95-9) > 1e-9 || cpuPoint.Degradation == nil || math.Abs(*cpuPoint.Degradation-.35) > 1e-9 {
		t.Fatalf("paired degradation: %+v", cpuPoint)
	}
	pooled := 12/9.9 - 1
	if math.Abs(*cpuPoint.Degradation-pooled) < 1e-9 {
		t.Fatalf("paired result equals globally pooled result %.6f", pooled)
	}
	if cpuPoint.DegradationCI == nil || math.Abs(cpuPoint.DegradationCI.Estimate-.35) > 1e-9 || cpuPoint.DegradationCI.Lower > .35 || cpuPoint.DegradationCI.Upper < .35 || cpuPoint.DegradationCI.Samples != 200 {
		t.Fatalf("paired mean CI: %+v", cpuPoint.DegradationCI)
	}
	firstJSON, err := OfflineSummaryJSON(results)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		nextJSON, err := OfflineSummaryJSON(results)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(firstJSON, nextJSON) {
			t.Fatal("run-block map order changed bootstrap output")
		}
	}

	dir := t.TempDir()
	summary, err := Generate(results, dir, GenerateOptions{BootstrapSamples: 200, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Neighbor[1].Degradation == nil || *summary.Neighbor[1].Degradation != .35 {
		t.Fatalf("summary lost paired value: %+v", summary.Neighbor)
	}
	file, err := os.Open(filepath.Join(dir, "chart_data.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := map[string]int{}
	for i, name := range rows[0] {
		header[name] = i
	}
	for _, row := range rows[1:] {
		if row[header["workload_or_profile"]] != "cpu" {
			continue
		}
		if row[header["baseline_p95_ms"]] != "9.000000" || row[header["degradation"]] != "0.350000" || row[header["paired_runs"]] != "2" || row[header["baseline_method"]] != "run_block_p95_mean" || row[header["degradation_ci_lower"]] == "" || row[header["degradation_ci_upper"]] == "" {
			t.Fatalf("CSV does not use paired summary: %v", row)
		}
		return
	}
	t.Fatal("CPU row missing from chart CSV")
}

func TestM2NeighborUnpairedRunDoesNotInventDegradation(t *testing.T) {
	idle := result("idle", "neighbor", domain.RoleVictim, 1)
	idle.IndependentRun = 0
	idle.CellID = "idle-r00"
	cpu := result("cpu", "neighbor", domain.RoleVictim, 1)
	cpu.IndependentRun = 1
	cpu.CellID = "cpu-r01"
	cpu.NeighborProfile = "cpu"
	cpu.PressureLevel = "L1"
	points := NeighborChartData([]domain.TaskResult{idle, cpu})
	if len(points) != 2 || points[1].PairedRuns != 0 || points[1].BaselineP95 != nil || points[1].Degradation != nil || points[1].DegradationCI != nil {
		t.Fatalf("unpaired block fabricated degradation: %+v", points)
	}
}

func TestM2DensityStatisticsAndDSLO(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	var results []domain.TaskResult
	for _, d := range []int{1, 2, 4} {
		cellID := "density-" + string(rune('0'+d)) + "-r00"
		for worker := 0; worker < d; worker++ {
			for task := 0; task < 2; task++ {
				latency := 80.0
				success := true
				if d == 2 && worker == 1 && task == 1 {
					success = false
					latency = 0
				}
				if d == 4 {
					latency = 120
				}
				results = append(results, densityResult(cellID, cellID+"-task", d, worker, latency, success, start))
			}
		}
	}
	points := DensityChartData(results)
	if len(points) != 3 {
		t.Fatalf("density points: %+v", points)
	}
	one, two, four := points[0], points[1], points[2]
	if one.Submitted != 2 || one.SuccessRate != 1 || one.P95 == nil || *one.P95 != 80 || one.Goodput == nil || math.Abs(*one.Goodput-1) > 1e-9 {
		t.Fatalf("D=1 statistics: %+v", one)
	}
	if two.Submitted != 4 || two.N != 3 || two.SuccessRate != .75 || two.P95 == nil || *two.P95 != 80 || two.Goodput == nil || math.Abs(*two.Goodput-1.5) > 1e-9 {
		t.Fatalf("D=2 must retain failed submission: %+v", two)
	}
	if four.SuccessRate != 1 || four.P95 == nil || *four.P95 != 120 {
		t.Fatalf("D=4 statistics: %+v", four)
	}
	summary := BuildSummary(results)
	if !summary.Charts["density_p95_goodput"].Generated {
		t.Fatalf("density chart withheld: %+v", summary.Charts)
	}
	if len(summary.DSLO) != 1 || !summary.DSLO[0].Available || summary.DSLO[0].D == nil || *summary.DSLO[0].D != 2 {
		t.Fatalf("D_SLO: %+v", summary.DSLO)
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["d_slo"]; !ok {
		t.Fatalf("summary JSON misses d_slo: %s", encoded)
	}
}

func TestM2DensityUnavailableStatisticsAreNotZeroFilled(t *testing.T) {
	worker := result("worker", "density", domain.RoleMeasuredWorker, 2)
	worker.CellID = "density-001-r00"
	points := DensityChartData([]domain.TaskResult{worker})
	if len(points) != 1 || points[0].Goodput != nil || points[0].MeasurementSeconds != 0 {
		t.Fatalf("missing timing became numeric goodput: %+v", points)
	}
	summary := BuildSummary([]domain.TaskResult{worker})
	if len(summary.DSLO) != 1 || summary.DSLO[0].Available || summary.DSLO[0].D != nil || summary.DSLO[0].Reason == "" {
		t.Fatalf("missing SLO metadata became a quantitative D_SLO: %+v", summary.DSLO)
	}
}

func TestM2GenerateDensityPNGAndCSV(t *testing.T) {
	start := time.Unix(1000, 0).UTC()
	results := []domain.TaskResult{
		densityResult("density-001-r00", "d1-task", 1, 0, 80, true, start),
		densityResult("density-002-r00", "d2-task", 2, 0, 90, true, start),
	}
	dir := t.TempDir()
	summary, err := Generate(results, dir, GenerateOptions{BootstrapSamples: 50, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Density) != 2 || !summary.Charts["density_p95_goodput"].Generated {
		t.Fatalf("density summary: %+v", summary)
	}
	if _, err := os.Stat(filepath.Join(dir, "density_p95_goodput.png")); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(filepath.Join(dir, "chart_data.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	header := map[string]int{}
	for i, name := range rows[0] {
		header[name] = i
	}
	for _, name := range []string{"success_rate", "goodput_tasks_per_second", "measurement_seconds", "d_slo", "d_slo_available", "ocr_available"} {
		if _, ok := header[name]; !ok {
			t.Fatalf("CSV misses %s: %v", name, rows[0])
		}
	}
	if len(rows) != 3 || rows[1][header["chart"]] != "density" || rows[1][header["success_rate"]] != "1.000000" || rows[1][header["d_slo_available"]] != "true" {
		t.Fatalf("density CSV row: %v", rows)
	}
}
