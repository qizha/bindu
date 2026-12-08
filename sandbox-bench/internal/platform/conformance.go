package platform

import (
	"context"
	"testing"
)

func RunConformance(t *testing.T, factory func() SandboxPlatform) {
	t.Helper()
	t.Run("capabilities_and_validate", func(t *testing.T) {
		ctx := context.Background()
		p := factory()
		if _, err := p.Capabilities(ctx); err != nil {
			t.Fatal(err)
		}
		s := SandboxSpec{Resources: ResourceSpec{VCPUCount: 1, MemoryMiB: 512}, Placement: PlacementRequest{Mode: "platform_default"}, IdempotencyKey: "conformance"}
		if err := p.Validate(ctx, s); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("create_probe_execute_info_cleanup", func(t *testing.T) {
		ctx := context.Background()
		p := factory()
		s := SandboxSpec{Resources: ResourceSpec{VCPUCount: 1, MemoryMiB: 512}, Placement: PlacementRequest{Mode: "platform_default"}, IdempotencyKey: "conformance"}
		h, err := p.Create(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		probe, err := p.Probe(ctx, h)
		if err != nil || !probe.TTICompleted {
			t.Fatalf("probe: %+v %v", probe, err)
		}
		if _, err := p.Execute(ctx, h, ExecRequest{Command: []string{"true"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Info(ctx, h); err != nil {
			t.Fatal(err)
		}
		caps, _ := p.Capabilities(ctx)
		if caps.Pause {
			if err := p.Pause(ctx, h); err != nil {
				t.Fatal(err)
			}
			resumed, err := p.ConnectResume(ctx, h.SandboxID)
			if err != nil {
				t.Fatal(err)
			}
			h = resumed
		}
		for i := 0; i < 2; i++ {
			if err := p.Delete(ctx, h); err != nil {
				t.Fatal(err)
			}
			if err := p.ForceCleanup(ctx, h); err != nil {
				t.Fatal(err)
			}
		}
	})
}
