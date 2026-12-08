package guest

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
	"sandbox-bench/internal/workload"
)

func TestRealAgentWorkloadUsesGuestTEL(t *testing.T) {
	agent := NewAgent("v1", "secret")
	spec, _ := workload.Builtin("WL-CPU-S")
	response, err := agent.Handle(context.Background(), Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationRunWorkload, IdempotencyKey: "task-1", Workload: spec})
	if err != nil {
		t.Fatal(err)
	}
	if !response.TaskResult.Success || response.TaskResult.TELMS <= 0 || response.TaskResult.AE2ELMS != response.TaskResult.TELMS || response.TaskResult.ArtifactHash == "" {
		t.Fatalf("guest timing or artifact invalid: %+v", response.TaskResult)
	}
}

func TestRealAgentNeighborIdempotencyAndCancellation(t *testing.T) {
	agent := NewAgent("v1", "secret")
	request := Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationStartNeighbor, IdempotencyKey: "n1", NeighborKind: "cpu", Profile: neighbor.Profile{ID: "cpu-v1", Version: "v1", Phases: []neighbor.Phase{{ID: "pressure", Duration: time.Hour}}}}
	first, err := agent.Handle(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := agent.Handle(context.Background(), request)
	if err != nil || first.NeighborID != second.NeighborID {
		t.Fatalf("duplicate neighbor: %+v %+v %v", first, second, err)
	}
	stop := Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationStopNeighbor, NeighborID: first.NeighborID, IdempotencyKey: "stop"}
	for i := 0; i < 2; i++ {
		response, err := agent.Handle(context.Background(), stop)
		if err != nil || response.NeighborState != "stopped" {
			t.Fatalf("repeat stop: %+v %v", response, err)
		}
	}
}

func TestPlatformExecCLIAllOperations(t *testing.T) {
	agent := NewAgent("v1", "secret")
	spec, _ := workload.Builtin("WL-CPU-S")
	for _, operation := range []string{"health", "capabilities", "probe", "workloads", "neighbors", "metrics", "cancel"} {
		var args []string
		var input any = Request{ProtocolVersion: "v1", Token: "secret", IdempotencyKey: "cli", Workload: spec}
		switch operation {
		case "workloads":
			args = []string{"workloads", "run", "--json"}
		case "neighbors":
			args = []string{"neighbors", "status", "missing", "--json"}
		case "metrics":
			args = []string{"metrics", "snapshot", "--json"}
		default:
			args = []string{operation, "--json"}
		}
		data, _ := json.Marshal(input)
		var output bytes.Buffer
		if err := agent.CLI(context.Background(), args, strings.NewReader(string(data)), &output); err != nil {
			t.Fatalf("%s: %v", operation, err)
		}
		var response Response
		if err := json.Unmarshal(output.Bytes(), &response); err != nil || response.ProtocolVersion != "v1" {
			t.Fatalf("%s: %s %v", operation, output.String(), err)
		}
	}
}

// Regression: run-to-completion neighbor kinds must publish measured pressure
// samples in the start response; a fixed sleep raced them and returned empty
// metrics, which calibration correctly rejected as unstable.
func TestRealAgentNeighborStartReturnsMeasuredPressure(t *testing.T) {
	kinds := []struct {
		kind      string
		metric    string
		parameter map[string]float64
	}{
		{"cpu", "neighbor.runnable_workers", map[string]float64{"workers": 1, "target": 100}},
		{"memory_capacity", "neighbor.resident_memory", map[string]float64{"workers": 1, "target": 100}},
		{"memory_bandwidth", "neighbor.memory_bandwidth", map[string]float64{"workers": 1, "target": 100}},
		{"metadata_io", "neighbor.metadata_ops_per_second", map[string]float64{"workers": 1, "target": 100}},
		{"data_io", "neighbor.file_bandwidth", map[string]float64{"workers": 1, "target": 100}},
		{"fsync", "neighbor.fsync_frequency", map[string]float64{"workers": 1, "target": 100}},
	}
	for _, tc := range kinds {
		t.Run(tc.kind, func(t *testing.T) {
			agent := NewAgent("v1", "secret")
			start := Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationStartNeighbor, IdempotencyKey: "p-" + tc.kind, NeighborKind: tc.kind, Parameters: tc.parameter, Profile: neighbor.Profile{ID: tc.kind + "-v1", Version: "v1", Phases: []neighbor.Phase{{ID: "pressure", Duration: time.Hour}}}}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			response, err := agent.Handle(ctx, start)
			if err != nil {
				t.Fatal(err)
			}
			if response.NeighborState != "running" {
				t.Fatalf("state %q", response.NeighborState)
			}
			found := false
			for _, sample := range response.Metrics {
				if sample.MetricName == tc.metric && sample.Value != nil && sample.Quality == domain.QualityMeasured {
					if tc.kind == "cpu" && *sample.Value <= 0 {
						t.Fatalf("cpu pressure vector must be positive: %+v", sample)
					}
					found = true
				}
			}
			if !found {
				t.Fatalf("start response missing measured %s: %+v", tc.metric, response.Metrics)
			}
			stop := Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationStopNeighbor, NeighborID: response.NeighborID, IdempotencyKey: "stop-" + tc.kind}
			if _, err := agent.Handle(context.Background(), stop); err != nil {
				t.Fatal(err)
			}
		})
	}
}
