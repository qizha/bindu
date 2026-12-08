package kuasar_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
	"sandbox-bench/internal/platform/kuasar"
)

func TestDiskRouteStoreRestoresIntentAndHandleRouting(t *testing.T) {
	root := t.TempDir()
	store, err := kuasar.NewDiskRouteStore(root)
	if err != nil {
		t.Fatal(err)
	}
	bridge := fake.NewBridge([]string{"platform_default", "local"})
	a, err := kuasar.New(provider(), bridge, store)
	if err != nil {
		t.Fatal(err)
	}
	h, err := a.Create(context.Background(), request("local"))
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := kuasar.NewDiskRouteStore(root)
	if err != nil {
		t.Fatal(err)
	}
	intent, ok := reopened.Intent("request")
	if !ok || intent.SandboxID != h.SandboxID || intent.DomainID != "local" || intent.TemplateID != "tpl-1" || intent.IdempotencyKey != "idempotency" {
		t.Fatalf("intent not persisted: %+v", intent)
	}
	restarted, _ := kuasar.New(provider(), bridge, reopened)
	if _, err := restarted.Info(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	resumed, err := restarted.ConnectResume(context.Background(), h.SandboxID)
	if err != nil || resumed.ProviderRouteToken != h.ProviderRouteToken {
		t.Fatalf("route not restored: %+v %v", resumed, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "routes.json"))
	if err != nil || !json.Valid(data) {
		t.Fatalf("route store invalid: %v", err)
	}
}

func TestBridgeGoldenMessageShape(t *testing.T) {
	data, err := os.ReadFile("../../../bridge/kuasar_e2b/testdata/golden_create_request.json")
	if err != nil {
		t.Fatal(err)
	}
	var message map[string]any
	if err := json.Unmarshal(data, &message); err != nil {
		t.Fatal(err)
	}
	params := message["params"].(map[string]any)
	for _, field := range []string{"protocol_version", "request_id", "placement_domain_id", "deadline", "idempotency_key", "template_id"} {
		if _, ok := params[field]; !ok {
			t.Fatalf("golden request misses %s", field)
		}
	}
	request := kuasar.BridgeRequest{ProtocolVersion: kuasar.BridgeProtocolVersion, RequestID: "req-1", PlacementDomainID: "platform_default", IdempotencyKey: "key-1", TemplateID: "tpl-1", Deadline: time.Unix(100, 0).UTC()}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var actual map[string]any
	_ = json.Unmarshal(encoded, &actual)
	for field := range params {
		if _, ok := actual[field]; !ok {
			t.Fatalf("Go BridgeRequest misses %s: %s", field, encoded)
		}
	}
}

func TestBridgeRemoteErrorClassification(t *testing.T) {
	err := &kuasar.BridgeError{Class: "timeout", Message: "deadline exceeded"}
	wrapped := kuasar.WrapBridgeError("create", err)
	if platform.ErrorClassOf(wrapped) != platform.ErrTimeout {
		t.Fatalf("error class lost: %v", wrapped)
	}
}

// Regression: Delete must drop the idempotency mapping; a Create reusing the
// key afterwards must provision a fresh sandbox through the bridge instead of
// returning the deleted sandbox ID.
func TestDeletePurgesIdempotencyMapping(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	ctx := context.Background()
	first, err := a.Create(ctx, request("platform_default"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(ctx, first); err != nil {
		t.Fatal(err)
	}
	second, err := a.Create(ctx, request("platform_default"))
	if err != nil {
		t.Fatal(err)
	}
	if second.SandboxID == first.SandboxID {
		t.Fatalf("create resurrected deleted sandbox %s", first.SandboxID)
	}
	if got := bridge.OperationCount("create", "platform_default"); got != 2 {
		t.Fatalf("bridge create count = %d, want 2", got)
	}
	if err := a.Delete(ctx, second); err != nil {
		t.Fatal(err)
	}
}
