package kuasar_test

import (
	"context"
	"testing"
	"time"

	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
	"sandbox-bench/internal/platform/kuasar"
)

type deadlineCaptureBridge struct {
	*fake.Bridge
	deadline time.Time
}

func (b *deadlineCaptureBridge) Exec(ctx context.Context, request kuasar.BridgeRequest) (kuasar.BridgeResponse, error) {
	b.deadline = request.Deadline
	return b.Bridge.Exec(ctx, request)
}

func TestM4AdapterExecuteTimeoutBecomesBridgeDeadline(t *testing.T) {
	base := fake.NewBridge([]string{"platform_default"})
	bridge := &deadlineCaptureBridge{Bridge: base}
	adapter, err := kuasar.New(provider(), bridge, kuasar.NewMemoryRouteStore())
	if err != nil {
		t.Fatal(err)
	}
	handle, err := adapter.Create(context.Background(), request("platform_default"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Execute(context.Background(), handle, platform.ExecRequest{Command: []string{"true"}, Timeout: 600 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	remaining := time.Until(bridge.deadline)
	if remaining < 590*time.Second || remaining > 600*time.Second {
		t.Fatalf("bridge deadline remaining = %s (deadline=%v)", remaining, bridge.deadline)
	}
}
