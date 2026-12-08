package controller

import (
	"context"
	"testing"

	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

func TestControllerUsesOnlyGenericSPI(t *testing.T) {
	p := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	c := New(p)
	spec := platform.SandboxSpec{Resources: platform.ResourceSpec{VCPUCount: 1, MemoryMiB: 512}, Placement: platform.PlacementRequest{Mode: "platform_default"}, IdempotencyKey: "controller"}
	h, err := c.CreateSandbox(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	probe, err := c.ProbeSandbox(context.Background(), h)
	if err != nil || !probe.TTICompleted {
		t.Fatalf("%+v %v", probe, err)
	}
	if err := c.CleanupSandbox(context.Background(), h); err != nil {
		t.Fatal(err)
	}
}
