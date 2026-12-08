package guest

import (
	"context"
	"strings"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
)

func TestM2MixedNeighborRunsCalibratedComponentsTogether(t *testing.T) {
	agent := NewAgent("v1", "secret")
	request := Request{
		ProtocolVersion: "v1",
		Token:           "secret",
		Operation:       OperationStartNeighbor,
		IdempotencyKey:  "mixed-test",
		NeighborKind:    "mixed",
		Components: []neighbor.WorkerConfig{
			{Kind: "cpu", Parameters: map[string]float64{"workers": 1, "target": 100}},
			{Kind: "memory_bandwidth", Parameters: map[string]float64{"workers": 1, "target": 100}},
			{Kind: "metadata_io", Parameters: map[string]float64{"workers": 1, "target": 100}},
		},
		Profile: neighbor.Profile{ID: "mixed-v1", Version: "v1", Seed: 42},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	response, err := agent.Handle(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	metrics := map[string]bool{}
	for _, sample := range response.Metrics {
		if sample.Value != nil && sample.Quality == domain.QualityMeasured {
			metrics[sample.MetricName] = true
		}
	}
	for _, name := range []string{"neighbor.runnable_workers", "neighbor.memory_bandwidth", "neighbor.metadata_ops_per_second"} {
		if !metrics[name] {
			t.Fatalf("mixed response misses %s: %+v", name, response.Metrics)
		}
	}
	stop := Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationStopNeighbor, NeighborID: response.NeighborID, IdempotencyKey: "stop-mixed"}
	if _, err := agent.Handle(context.Background(), stop); err != nil {
		t.Fatal(err)
	}
}

func TestM2MixedNeighborRejectsMissingComposition(t *testing.T) {
	agent := NewAgent("v1", "secret")
	_, err := agent.Handle(context.Background(), Request{ProtocolVersion: "v1", Token: "secret", Operation: OperationStartNeighbor, IdempotencyKey: "bad-mixed", NeighborKind: "mixed"})
	if err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("mixed without components not unsupported: %v", err)
	}
}
