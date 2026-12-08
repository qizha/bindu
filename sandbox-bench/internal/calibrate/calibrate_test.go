package calibrate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakeProber struct{ calls []ProbeRequest }

func (p *fakeProber) Probe(_ context.Context, request ProbeRequest) (Observation, error) {
	p.calls = append(p.calls, request)
	value := request.Parameters["workers"] + request.Parameters["target"]
	return Observation{Vector: ResourceVector{CPUWorkers: value, MemoryBytes: value * 1024, MetadataOpsPerSecond: value, FileBytesPerSecond: value, FsyncPerSecond: value}, Stable: true}, nil
}

func testKey() CalibrationKey {
	return CalibrationKey{HostFingerprint: "cpu-model|4|1", Kernel: "kernel", PlatformRelease: "release-v0.2.2", GuestAgentVersion: "v1", GuestImage: "image", Filesystem: "ext4", Storage: "device|mount", ProfileVersion: "v1", WorkloadVersion: "v1", Cgroup: "v2", SMT: true, FrequencyPolicy: "performance"}
}

func TestCalibrationFlowAndFileRoundTrip(t *testing.T) {
	prober := &fakeProber{}
	calibrator := New(prober)
	file, err := calibrator.Run(context.Background(), Request{Key: testKey(), Levels: []string{"L1", "L2"}, Kinds: []string{"cpu", "memory_bandwidth", "metadata_io", "data_io", "fsync"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(prober.calls) < 6 || prober.calls[0].Kind != "idle" {
		t.Fatalf("idle/single-worker scan not followed: %+v", prober.calls)
	}
	for _, level := range []string{"L1", "L2"} {
		point := file.Levels[level]["cpu"]
		if !point.OpenLoop || point.MeasuredMean.CPUWorkers <= 0 || point.Stability != "stable" {
			t.Fatalf("bad calibration point: %+v", point)
		}
	}
	path := filepath.Join(t.TempDir(), "calibration.json")
	if err := Save(path, file); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil || loaded.Key != file.Key {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	data, _ := os.ReadFile(path)
	if !json.Valid(data) {
		t.Fatal("invalid calibration JSON")
	}
}

func TestCalibrationKeyIsolationAndPressureMismatch(t *testing.T) {
	file := CalibrationFile{SchemaVersion: SchemaVersion, Key: testKey()}
	if err := file.ValidateKey(testKey()); err != nil {
		t.Fatal(err)
	}
	other := testKey()
	other.HostFingerprint = "different"
	if err := file.ValidateKey(other); !errors.Is(err, ErrRecalibrationRequired) {
		t.Fatalf("host key reuse accepted: %v", err)
	}
	point := PressurePoint{MeasuredMean: ResourceVector{CPUWorkers: 2}, Tolerance: ResourceVector{CPUWorkers: .1}}
	observation := ResourceVector{CPUWorkers: 2.05}
	if status := ValidatePressure(point, observation); status != PressureValid {
		t.Fatalf("valid pressure rejected: %s", status)
	}
	observation.CPUWorkers = 3
	if status := ValidatePressure(point, observation); status != PressureMismatch {
		t.Fatalf("mismatch hidden: %s", status)
	}
}

func TestUnstableProbeDoesNotBecomeQuantitative(t *testing.T) {
	prober := &unstableProber{}
	_, err := New(prober).Run(context.Background(), Request{Key: testKey(), Levels: []string{"L1"}, Kinds: []string{"cpu"}})
	if !errors.Is(err, ErrPressureMismatch) {
		t.Fatalf("unstable calibration accepted: %v", err)
	}
}

type unstableProber struct{}

func (*unstableProber) Probe(context.Context, ProbeRequest) (Observation, error) {
	return Observation{Stable: false}, nil
}
