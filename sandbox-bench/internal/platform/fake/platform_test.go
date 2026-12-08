package fake_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

func fullFake() *fake.Platform {
	return fake.New(fake.Config{Capabilities: fake.FullCapabilities(), Version: platform.PlatformVersion{Provider: "fake", Version: "v1", Release: "r1"}, DomainRoutes: map[string]string{"local": "domain-local", "platform_default": "platform_default"}})
}
func spec() platform.SandboxSpec {
	return platform.SandboxSpec{Resources: platform.ResourceSpec{VCPUCount: 2, MemoryMiB: 1024}, Placement: platform.PlacementRequest{Mode: "platform_default"}, IdempotencyKey: "idem", RequestID: "req"}
}

// CT-SP-001
func TestCTSP001ProviderRegistry(t *testing.T) {
	registry := platform.NewRegistry()
	calls := 0
	if err := registry.Register("fake", func(config.ProviderConfig) (platform.SandboxPlatform, error) { calls++; return fullFake(), nil }); err != nil {
		t.Fatal(err)
	}
	provider, err := registry.Create("selected", config.ProviderConfig{Type: "fake", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if provider.Name() != "fake" || calls != 1 {
		t.Fatalf("%s %d", provider.Name(), calls)
	}
	if _, err := registry.Create("disabled", config.ProviderConfig{Type: "fake", Enabled: false}); err == nil || calls != 1 {
		t.Fatal("disabled provider reached factory")
	}
	if _, err := registry.Create("unknown", config.ProviderConfig{Type: "missing", Enabled: true}); err == nil || calls != 1 {
		t.Fatal("unknown provider reached factory")
	}
}

// CT-SP-002
func TestCTSP002CreateSuccessProbeTimeout(t *testing.T) {
	p := fake.New(fake.Config{Capabilities: fake.FullCapabilities(), Timeouts: map[string]bool{"probe": true}, DomainRoutes: map[string]string{"platform_default": "platform_default"}})
	h, err := p.Create(context.Background(), spec())
	if err != nil {
		t.Fatalf("create must succeed: %v", err)
	}
	probe, err := p.Probe(context.Background(), h)
	if platform.ErrorClassOf(err) != platform.ErrTimeout {
		t.Fatalf("got %v", err)
	}
	if probe.TTICompleted {
		t.Fatal("TTI completed without guest probe")
	}
}

// CT-SP-003
func TestCTSP003InfoMissingStructuredError(t *testing.T) {
	p := fullFake()
	p.SetMissingInfo(true)
	h, err := p.Create(context.Background(), spec())
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Info(context.Background(), h)
	var pe *platform.Error
	if !errors.As(err, &pe) || pe.Class != platform.ErrPlatformError {
		t.Fatalf("want structured platform_error, got %v", err)
	}
}

// CT-SP-004
func TestCTSP004OptionalUnsupportedDoesNotBlockOthers(t *testing.T) {
	caps := fake.FullCapabilities()
	caps.Pause = false
	p := fake.New(fake.Config{Capabilities: caps, DomainRoutes: map[string]string{"platform_default": "platform_default"}})
	h, err := p.Create(context.Background(), spec())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Pause(context.Background(), h); platform.ErrorClassOf(err) != platform.ErrCapabilityUnsupported {
		t.Fatalf("%v", err)
	}
	if _, err := p.Execute(context.Background(), h, platform.ExecRequest{Command: []string{"true"}}); err != nil {
		t.Fatalf("other capability blocked: %v", err)
	}
}

// CT-SP-005
func TestCTSP005RepeatedDeleteCleanup(t *testing.T) {
	p := fullFake()
	h, _ := p.Create(context.Background(), spec())
	for i := 0; i < 2; i++ {
		if err := p.Delete(context.Background(), h); err != nil {
			t.Fatal(err)
		}
		if err := p.ForceCleanup(context.Background(), h); err != nil {
			t.Fatal(err)
		}
	}
	if p.ResourceCount() != 0 {
		t.Fatal("resources left")
	}
}

// CT-SP-006
func TestCTSP006ConformanceSuite(t *testing.T) {
	platform.RunConformance(t, func() platform.SandboxPlatform { return fullFake() })
}

func TestFakeIdempotencyRouteRecoveryAndPlacement(t *testing.T) {
	p := fullFake()
	s := spec()
	s.Placement.Mode = "local"
	h1, err := p.Create(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := p.Create(context.Background(), s)
	if err != nil || h1.SandboxID != h2.SandboxID {
		t.Fatalf("idempotency failed: %+v %+v %v", h1, h2, err)
	}
	info, err := p.Info(context.Background(), h1)
	if err != nil || info.ExecutionID == "" || info.ExecutionID == info.SandboxID {
		t.Fatalf("public/internal IDs: %+v %v", info, err)
	}
	restarted := fake.New(fake.Config{Capabilities: fake.FullCapabilities(), Routes: p.RouteStore(), DomainRoutes: map[string]string{"local": "domain-local"}})
	if _, err := restarted.ConnectResume(context.Background(), h1.SandboxID); err != nil {
		t.Fatalf("route did not survive restart: %v", err)
	}
	orphan := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	if _, err := orphan.ConnectResume(context.Background(), "unknown"); platform.ErrorClassOf(err) != platform.ErrPlacementRouteMissing {
		t.Fatalf("%v", err)
	}
}

func TestFakeDelayCancellationVersionAndPlacementMismatch(t *testing.T) {
	p := fullFake()
	p.SetDelay("create", 100*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := p.Create(ctx, spec()); platform.ErrorClassOf(err) != platform.ErrTimeout {
		t.Fatalf("%v", err)
	}
	bad := fake.New(fake.Config{Capabilities: fake.FullCapabilities(), Version: platform.PlatformVersion{Release: "actual"}, ExpectedRelease: "expected"})
	if _, err := bad.Version(context.Background()); platform.ErrorClassOf(err) != platform.ErrAdmissionDenied {
		t.Fatalf("%v", err)
	}
	mismatch := fullFake()
	mismatch.SetActualPlacement("local", "remote")
	s := spec()
	s.Placement.Mode = "local"
	h, _ := mismatch.Create(context.Background(), s)
	if _, err := mismatch.Info(context.Background(), h); platform.ErrorClassOf(err) != platform.ErrPlacementVerificationFailed {
		t.Fatalf("%v", err)
	}
}
