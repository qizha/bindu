package domain

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func fullTask() TaskResult {
	return TaskResult{RunID: "run", CellID: "cell", TaskID: "task", SandboxID: "sb", Role: RoleMeasuredWorker, Provider: "fake", PlatformSandboxID: "public", TemplateID: "tpl", NodeID: "node", PlacementDomainID: "domain", NUMAModeRequested: "local", NUMAModeActual: "local", NUMAControlScope: "instance", NUMAVerification: "guest_memory_verified", WorkloadID: "WL", WorkloadVersion: "v1", InputHash: "in", SubmitTime: time.Unix(1, 2).UTC(), AvailableTime: time.Unix(3, 4).UTC(), AE2ELMS: 12.5, TTIMS: 2.5, TELMS: 3.5, HarnessMS: 1, ModelReplayMS: 2, Success: true, QualityPass: true, SLOPass: true, ErrorClass: "", Timeout: false, RetryCount: 1, ArtifactHash: "out", TraceID: "trace", ExperimentType: "density", ActiveDensity: 2, VCPUCount: 2, NeighborProfile: "idle", PressureLevel: "L0", StorageMode: "platform_default", Valid: true}
}

// UT-DATA-001
func TestUTDATA001TaskResultJSONLRoundTrip(t *testing.T) {
	want := fullTask()
	var buf bytes.Buffer
	if err := WriteJSONL(&buf, []TaskResult{want}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadJSONL[TaskResult](&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !reflect.DeepEqual(want, got[0]) {
		t.Fatalf("round trip lost fields\nwant %#v\ngot %#v", want, got)
	}
	raw, _ := json.Marshal(want)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	for _, key := range []string{"ae2el_ms", "tel_ms", "tti_ms", "placement_domain_id", "quality_pass", "timeout", "artifact_hash"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("missing JSON field %s", key)
		}
	}
}

// UT-DATA-002
func TestUTDATA002FailureTimeoutInSubmissionDenominator(t *testing.T) {
	results := []TaskResult{{TaskID: "ok", Success: true, QualityPass: true}, {TaskID: "failed", Success: false}, {TaskID: "timeout", Timeout: true}}
	summary := SummarizeSubmissions(results)
	if summary.Submitted != 3 || summary.SuccessAndQuality != 1 {
		t.Fatalf("%+v", summary)
	}
	if len(results) != 3 || !results[2].Timeout {
		t.Fatal("failure/timeout records dropped")
	}
}

// UT-DATA-003
func TestUTDATA003UnsupportedIsNotZero(t *testing.T) {
	sample := MetricSample{MetricName: "pmu.remote", Quality: QualityUnsupported, Error: "PMU not exposed"}
	if _, ok := sample.NumericValue(); ok {
		t.Fatal("unsupported converted to a number")
	}
	raw, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(`"value":0`)) {
		t.Fatalf("unsupported serialized as zero: %s", raw)
	}
	var got MetricSample
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Value != nil || got.Quality != QualityUnsupported {
		t.Fatalf("%+v", got)
	}
}

// UT-DATA-004
func TestUTDATA004ArtifactDigest(t *testing.T) {
	a := ArtifactDigest([]byte("same"))
	b := ArtifactDigest([]byte("same"))
	c := ArtifactDigest([]byte("changed"))
	if a != b || a == c {
		t.Fatalf("digest does not track content: %s %s %s", a, b, c)
	}
}
