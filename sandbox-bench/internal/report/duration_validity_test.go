package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sandbox-bench/internal/domain"
)

func v2CoreTask(id string, telMS float64) domain.TaskResult {
	return domain.TaskResult{TaskID: id, ExperimentType: "core", Role: domain.RoleVictim, ActiveDensity: 1, VCPUCount: 1, WorkloadID: "WL-MIX", WorkloadVersion: "v2", NeighborProfile: "idle", Success: true, QualityPass: true, Valid: true, AE2ELMS: telMS + 10, TELMS: telMS}
}

func TestM4WorkloadDurationBandValidityAndReportWarning(t *testing.T) {
	for _, test := range []struct {
		name      string
		telMS     float64
		outOfBand bool
	}{{"in_band", 60000, false}, {"out_of_band", 120000, true}} {
		t.Run(test.name, func(t *testing.T) {
			directory := filepath.Join(t.TempDir(), "report")
			summary, err := Generate([]domain.TaskResult{v2CoreTask("a", test.telMS), v2CoreTask("b", test.telMS)}, directory, GenerateOptions{BootstrapSamples: 200, Seed: 42})
			if err != nil {
				t.Fatal(err)
			}
			if summary.WorkloadDurationOutOfBand != test.outOfBand || summary.WorkloadTELMedianMS == nil || *summary.WorkloadTELMedianMS != test.telMS {
				t.Fatalf("duration validity mismatch: %+v", summary)
			}
			if !summary.Charts["core_count_latency"].Generated {
				t.Fatal("out-of-band duration suppressed chart generation")
			}
			if _, err := os.Stat(filepath.Join(directory, "core_count_latency.png")); err != nil {
				t.Fatal(err)
			}
			markdown, err := os.ReadFile(filepath.Join(directory, "report.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(markdown), "workload_duration_out_of_band: "+map[bool]string{true: "true", false: "false"}[test.outOfBand]) || !strings.Contains(string(markdown), "workload_tel_median_ms") {
				t.Fatalf("report lacks duration validity: %s", markdown)
			}
			title := withWorkloadDurationWarning("chart title", summary)
			if test.outOfBand && (!strings.Contains(title, "workload_duration_out_of_band") || !strings.Contains(title, "120000")) {
				t.Fatalf("chart title lacks warning: %q", title)
			}
			if !test.outOfBand && strings.Contains(title, "workload_duration_out_of_band") {
				t.Fatalf("in-band chart has warning: %q", title)
			}
			data, err := os.ReadFile(filepath.Join(directory, "summary.json"))
			if err != nil {
				t.Fatal(err)
			}
			var persisted map[string]any
			if err := json.Unmarshal(data, &persisted); err != nil {
				t.Fatal(err)
			}
			if persisted["workload_duration_out_of_band"] != test.outOfBand || persisted["workload_tel_median_ms"] != test.telMS {
				t.Fatalf("summary JSON lacks duration validity: %s", data)
			}
		})
	}
}
