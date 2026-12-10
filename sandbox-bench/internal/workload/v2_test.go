package workload

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestM4WLMixVersionSelectionAndDeclarations(t *testing.T) {
	v1Default, err := BuiltinVersion("WL-MIX", "")
	if err != nil {
		t.Fatal(err)
	}
	v1, err := Builtin("WL-MIX")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(v1Default, v1) || v1.Version != VersionV1 {
		t.Fatalf("empty version did not preserve v1: %+v", v1Default)
	}
	if v1.WorkingSetBytes != 1<<20 || v1.FileCount != 8 || v1.DirectoryDepth != 1 || v1.Limits.MaxDuration != 30*time.Second || v1.Limits.MaxBytes != 64<<20 || v1.Limits.MaxFiles != 256 {
		t.Fatalf("v1 parameters changed: %+v", v1)
	}

	v2, err := BuiltinVersion("WL-MIX", VersionV2)
	if err != nil {
		t.Fatal(err)
	}
	if v2.Version != VersionV2 || v2.WorkingSetBytes != 256<<20 || v2.FileCount != 512 || v2.DirectoryDepth != 3 {
		t.Fatalf("wrong v2 memory/metadata declaration: %+v", v2)
	}
	if v2.DataBytes != 128<<20 || v2.DataRandomReadBytes != 128<<20 || v2.PersistenceBytes != 32<<20 {
		t.Fatalf("wrong v2 IO declaration: %+v", v2)
	}
	if v2.CPUIterations <= 0 || v2.MemorySequentialPasses <= 0 || v2.MemoryRandomPasses <= 0 || v2.MetadataCycles <= 0 {
		t.Fatalf("v2 fixed-work iterations missing: %+v", v2)
	}
	if v2.Limits.MaxDuration != 300*time.Second || v2.Limits.MaxBytes != 512<<20 || v2.Limits.MaxFiles != 1024 {
		t.Fatalf("wrong v2 limits: %+v", v2.Limits)
	}
	if v2.InputHash == v1.InputHash {
		t.Fatal("v1 and v2 input hashes must differ")
	}
	changed := v2
	changed.CPUIterations++
	changed.InputHash = calculateInputHash(changed)
	if changed.InputHash == v2.InputHash {
		t.Fatal("calibrated CPU iterations are absent from input hash")
	}
	if _, err := BuiltinVersion("WL-MIX", Version("v3")); err == nil {
		t.Fatal("unsupported workload version accepted")
	}
}

func TestM4MixPhaseDurationMetrics(t *testing.T) {
	spec, err := Builtin("WL-MIX")
	if err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, metric := range result.Metrics {
		if metric.MetricName != "workload.phase_duration_ms" {
			continue
		}
		if metric.Value == nil || *metric.Value <= 0 || metric.Labels["phase"] == "" {
			t.Fatalf("invalid phase duration: %+v", metric)
		}
		seen[metric.Labels["phase"]] = true
	}
	for _, phase := range []string{"cpu_serial", "memory", "metadata_io", "data_io", "persistence"} {
		if !seen[phase] {
			t.Errorf("missing duration for phase %s: %+v", phase, result.Metrics)
		}
	}
}

func TestM4WLMixV2IndependentDuration(t *testing.T) {
	if os.Getenv("SANDBOX_BENCH_V2_CALIBRATE") == "" {
		t.Skip("set SANDBOX_BENCH_V2_CALIBRATE=1 to run the one-CPU calibration workload")
	}
	spec, err := BuiltinVersion("WL-MIX", VersionV2)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, metric := range result.Metrics {
		if metric.MetricName == "workload.phase_duration_ms" {
			t.Logf("phase=%s duration_ms=%.3f", metric.Labels["phase"], *metric.Value)
		}
	}
	seconds := result.TELMS / 1000
	t.Logf("WL-MIX v2 independent TEL: %.3f s", seconds)
	if seconds < 45 || seconds > 90 {
		t.Fatalf("independent duration %.3fs outside [45,90]s", seconds)
	}
}
