package guest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
)

// CT-GUEST-001
func TestCTGUEST001ProtocolMismatch(t *testing.T) {
	a := NewFake("v1", "token")
	_, err := a.Handle(context.Background(), Request{ProtocolVersion: "v2", Operation: OperationHealth})
	if !errors.Is(err, ErrProtocolMismatch) {
		t.Fatalf("%v", err)
	}
}

// CT-GUEST-002
func TestCTGUEST002IdempotentNeighborStartStop(t *testing.T) {
	a := NewFake("v1", "token")
	req := Request{ProtocolVersion: "v1", Token: "token", Operation: OperationStartNeighbor, IdempotencyKey: "same"}
	first, err := a.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.NeighborID == "" || first.NeighborID != second.NeighborID || a.NeighborCount() != 1 {
		t.Fatalf("%+v %+v", first, second)
	}
	stop := Request{ProtocolVersion: "v1", Token: "token", Operation: OperationStopNeighbor, NeighborID: first.NeighborID, IdempotencyKey: "stop"}
	for i := 0; i < 2; i++ {
		if _, err := a.Handle(context.Background(), stop); err != nil {
			t.Fatal(err)
		}
	}
	if a.NeighborCount() != 0 {
		t.Fatal("neighbor left")
	}
}

// CT-GUEST-003
func TestCTGUEST003TimeoutCancelAndFailurePreserved(t *testing.T) {
	a := NewFake("v1", "token")
	a.SetRunDelay(100 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	_, err := a.Handle(ctx, Request{ProtocolVersion: "v1", Token: "token", Operation: OperationRunWorkload, IdempotencyKey: "task"})
	if err == nil {
		t.Fatal("timeout lost")
	}
	if _, err := a.Handle(context.Background(), Request{ProtocolVersion: "v1", Token: "token", Operation: OperationCancel, IdempotencyKey: "task"}); err != nil {
		t.Fatal(err)
	}
	a.SetTaskResult(domain.TaskResult{TaskID: "fixed", Success: false, Timeout: true, AE2ELMS: 12, TELMS: 3})
	got, err := a.Handle(context.Background(), Request{ProtocolVersion: "v1", Token: "token", Operation: OperationRunWorkload, IdempotencyKey: "fixed"})
	if err != nil {
		t.Fatal(err)
	}
	if !got.TaskResult.Timeout || got.TaskResult.AE2ELMS != 12 || got.TaskResult.TELMS != 3 {
		t.Fatalf("%+v", got.TaskResult)
	}
}

// CT-GUEST-004
func TestCTGUEST004UnauthenticatedMutationRejected(t *testing.T) {
	a := NewFake("v1", "token")
	if _, err := a.Handle(context.Background(), Request{ProtocolVersion: "v1", Operation: OperationStartNeighbor}); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("%v", err)
	}
	if _, err := a.Handle(context.Background(), Request{ProtocolVersion: "v1", Operation: OperationHealth}); err != nil {
		t.Fatalf("health should be readable: %v", err)
	}
}

func TestGuestHTTPBareBearerMeansEmptyToken(t *testing.T) {
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{name: "empty token accepts bare Bearer", token: "", want: http.StatusOK},
		{name: "non-empty token rejects bare Bearer", token: "secret", want: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(DirectHTTPHandler(NewFake("v1", tc.token)))
			defer server.Close()
			req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/neighbors/start", strings.NewReader(`{"protocol_version":"v1","idempotency_key":"bare"}`))
			req.Header.Set("Authorization", "Bearer")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}

func TestGuestProtocolMappingsAndPartialMetrics(t *testing.T) {
	a := NewFake("v1", "token")
	cmd := PlatformExecCommand(Request{Operation: OperationProbe, IdempotencyKey: "p"})
	if len(cmd) < 4 || cmd[0] != "sandbox-bench-agent" || cmd[1] != "agent" || cmd[2] != "probe" {
		t.Fatalf("%v", cmd)
	}
	server := httptest.NewServer(DirectHTTPHandler(a))
	defer server.Close()
	resp, err := http.Get(server.URL + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var health Response
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health.ProtocolVersion != "v1" {
		t.Fatalf("%+v", health)
	}
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/v1/neighbors/start", strings.NewReader(`{"protocol_version":"v1","idempotency_key":"http"}`))
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp2.StatusCode)
	}
	a.SetMetric("guest.memory", nil, domain.QualityUnavailable, "not exposed")
	metrics, err := a.Handle(context.Background(), Request{ProtocolVersion: "v1", Operation: OperationMetricsSnapshot})
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics.Metrics) != 1 || metrics.Metrics[0].Value != nil || metrics.Metrics[0].Quality != domain.QualityUnavailable {
		t.Fatalf("%+v", metrics.Metrics)
	}
}
