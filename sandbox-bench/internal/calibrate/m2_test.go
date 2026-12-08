package calibrate

import (
	"context"
	"strings"
	"testing"
)

func TestM2MixedCalibrationComposesMeasuredComponentPoints(t *testing.T) {
	prober := &fakeProber{}
	file, err := New(prober).Run(context.Background(), Request{Key: testKey(), Levels: []string{"L1"}, Kinds: []string{"cpu", "memory_bandwidth", "metadata_io", "mixed"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range prober.calls {
		if call.Kind == "mixed" {
			t.Fatal("mixed was calibrated as a synthetic standalone worker")
		}
	}
	point, ok := file.Levels["L1"]["mixed"]
	if !ok || point.Kind != "mixed" || len(point.Components) != 3 || point.Stability != "stable" || point.Composition != "sum_of_calibrated_component_pressure_vectors" {
		t.Fatalf("mixed calibration point: %+v", point)
	}
	cpu := file.Levels["L1"]["cpu"]
	memory := file.Levels["L1"]["memory_bandwidth"]
	metadata := file.Levels["L1"]["metadata_io"]
	if point.MeasuredMean.CPUWorkers != cpu.MeasuredMean.CPUWorkers+memory.MeasuredMean.CPUWorkers+metadata.MeasuredMean.CPUWorkers || point.MeasuredMean.MemoryBytes != cpu.MeasuredMean.MemoryBytes+memory.MeasuredMean.MemoryBytes+metadata.MeasuredMean.MemoryBytes {
		t.Fatalf("mixed measured vector is not composed from components: %+v", point.MeasuredMean)
	}
	for i, kind := range []string{"cpu", "memory_bandwidth", "metadata_io"} {
		component := point.Components[i]
		want := file.Levels["L1"][kind]
		if component.Kind != kind || component.Parameters["workers"] != want.Parameters["workers"] || component.Parameters["target"] != want.Parameters["target"] {
			t.Fatalf("component %d lost calibrated parameters: %+v", i, component)
		}
	}
}

func TestM2MixedCalibrationRequiresMultipleComponents(t *testing.T) {
	prober := &fakeProber{}
	_, err := New(prober).Run(context.Background(), Request{Key: testKey(), Levels: []string{"L1"}, Kinds: []string{"mixed"}})
	if err == nil || !strings.Contains(err.Error(), "capability_unsupported") {
		t.Fatalf("under-specified mixed was not marked unsupported: %v", err)
	}
	if len(prober.calls) != 0 {
		t.Fatalf("under-specified mixed started calibration probes: %+v", prober.calls)
	}
}
