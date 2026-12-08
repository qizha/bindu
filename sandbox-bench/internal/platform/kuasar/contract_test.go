package kuasar_test

import (
	"context"
	"strings"
	"testing"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
	"sandbox-bench/internal/platform/kuasar"
)

func bindings() []config.TemplateBinding {
	return []config.TemplateBinding{{TemplateID: "tpl-1", VCPUCount: 1, MemoryMiB: 4096, GuestAgentVersion: "v1", ContentHash: "content", Ready: true}}
}
func provider() config.ProviderConfig {
	return config.ProviderConfig{Type: "kuasar_sandbox", Enabled: true, AggregateRelease: "release-v1", E2B: config.E2BConfig{APIEndpoint: "https://default.invalid", APIKeyFile: "/key", SDKVersion: "1.2.3"}, TemplateBindings: bindings(), NUMAPlacement: config.NUMAPlacementConfig{Mode: "multi_endpoint", DefaultDomain: "platform_default", Domains: []config.PlacementDomain{{ID: "local", NUMAMode: "local", APIEndpoint: "https://local.invalid", APIKeyFile: "/local", CPUNodes: []int{0}, MemoryNodes: []int{0}, MemoryPolicy: "bind", Verification: "guest_memory_verified"}, {ID: "remote", NUMAMode: "remote", APIEndpoint: "https://remote.invalid", APIKeyFile: "/remote", CPUNodes: []int{0}, MemoryNodes: []int{1}, MemoryPolicy: "bind", Verification: "guest_memory_verified"}, {ID: "spread", NUMAMode: "spread", APIEndpoint: "https://spread.invalid", APIKeyFile: "/spread", CPUNodes: []int{0, 1}, MemoryNodes: []int{0, 1}, MemoryPolicy: "interleave", SpreadTolerancePercent: 10, Verification: "guest_memory_verified"}}}}
}
func newAdapter(t *testing.T) (*kuasar.Adapter, *fake.Bridge, *kuasar.MemoryRouteStore) {
	t.Helper()
	bridge := fake.NewBridge([]string{"platform_default", "local", "remote", "spread"})
	routes := kuasar.NewMemoryRouteStore()
	a, err := kuasar.New(provider(), bridge, routes)
	if err != nil {
		t.Fatal(err)
	}
	return a, bridge, routes
}
func request(mode string) platform.SandboxSpec {
	return platform.SandboxSpec{Resources: platform.ResourceSpec{VCPUCount: 1, MemoryMiB: 4096}, GuestAgentVersion: "v1", ContentHash: "content", Placement: platform.PlacementRequest{Mode: mode}, RequestID: "request", IdempotencyKey: "idempotency"}
}

// CT-KS-001
func TestCTKS001DefaultCreateThroughBridge(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	h, err := a.Create(context.Background(), request("platform_default"))
	if err != nil {
		t.Fatal(err)
	}
	if h.SandboxID == "" || bridge.OperationCount("create", "platform_default") != 1 {
		t.Fatalf("%+v %+v", h, bridge.Operations())
	}
}

// CT-KS-002
func TestCTKS002ExactTemplateMappingBeforeBridge(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	s := request("platform_default")
	s.Resources.VCPUCount = 8
	if _, err := a.Create(context.Background(), s); platform.ErrorClassOf(err) != platform.ErrTemplateBindingMissing {
		t.Fatalf("%v", err)
	}
	if len(bridge.Operations()) != 0 {
		t.Fatal("bridge called without binding")
	}
}

// CT-KS-003
func TestCTKS003ProbeParsesGuestResult(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	h, _ := a.Create(context.Background(), request("platform_default"))
	bridge.SetExecPayload([]byte(`{"ready":false}`))
	probe, err := a.Probe(context.Background(), h)
	if platform.ErrorClassOf(err) != platform.ErrProbeFailed || probe.TTICompleted {
		t.Fatalf("%+v %v", probe, err)
	}
	bridge.SetExecPayload([]byte(`{"ready":true,"duration_ms":1.25}`))
	probe, err = a.Probe(context.Background(), h)
	if err != nil || !probe.TTICompleted || probe.GuestDurationMS != 1.25 {
		t.Fatalf("%+v %v", probe, err)
	}
}

// CT-KS-004
func TestCTKS004PauseConnectResumeSameID(t *testing.T) {
	a, _, _ := newAdapter(t)
	h, _ := a.Create(context.Background(), request("local"))
	if err := a.Pause(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	resumed, err := a.ConnectResume(context.Background(), h.SandboxID)
	if err != nil || resumed.SandboxID != h.SandboxID {
		t.Fatalf("%+v %v", resumed, err)
	}
	version, err := a.Version(context.Background())
	if err != nil || version.SDKVersion != "1.2.3" {
		t.Fatalf("%+v %v", version, err)
	}
}

// CT-KS-005
func TestCTKS005BridgeCrashReconcileViaDomain(t *testing.T) {
	a, bridge, routes := newAdapter(t)
	h, _ := a.Create(context.Background(), request("remote"))
	bridge.Crash()
	if _, err := a.Info(context.Background(), h); err == nil {
		t.Fatal("crash hidden")
	}
	bridge.Restart()
	restarted, err := kuasar.New(provider(), bridge, routes)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.ForceCleanup(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if bridge.OperationCount("kill", "remote") != 1 || bridge.SandboxCount("remote") != 0 {
		t.Fatalf("not reconciled in original domain: %+v", bridge.Operations())
	}
}

// CT-KS-006
func TestCTKS006UntrustedObserverUnavailable(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	bridge.SetObserverTrusted(false)
	h, _ := a.Create(context.Background(), request("platform_default"))
	inv, err := a.Inventory(context.Background(), h)
	if err != nil {
		t.Fatal(err)
	}
	if inv.Trusted {
		t.Fatal("untrusted mapping trusted")
	}
	if len(inv.HostMetrics) == 0 || inv.HostMetrics[0].Quality != domain.QualityUnavailable || inv.HostMetrics[0].Value != nil {
		t.Fatalf("host metrics fabricated: %+v", inv.HostMetrics)
	}
}

// CT-KS-007
func TestCTKS007CredentialErrorRedaction(t *testing.T) {
	_, bridge, routes := newAdapter(t)
	bridge.SetPlatformError("api_key=TOP-SECRET token=SECRET")
	a, err := kuasar.New(provider(), bridge, routes)
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Create(context.Background(), request("local"))
	if err == nil || strings.Contains(err.Error(), "TOP-SECRET") || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("credential leaked: %v", err)
	}
}

// CT-KS-008
func TestCTKS008PlacementDomainCreateRouting(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	for _, mode := range []string{"local", "remote", "spread"} {
		s := request(mode)
		s.IdempotencyKey = mode
		if _, err := a.Create(context.Background(), s); err != nil {
			t.Fatal(err)
		}
		if bridge.OperationCount("create", mode) != 1 {
			t.Fatalf("%s routed incorrectly: %+v", mode, bridge.Operations())
		}
	}
}

// CT-KS-009
func TestCTKS009LifecycleDomainStickyAcrossRestart(t *testing.T) {
	a, bridge, routes := newAdapter(t)
	h, _ := a.Create(context.Background(), request("local"))
	restarted, _ := kuasar.New(provider(), bridge, routes)
	if _, err := restarted.Probe(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Execute(context.Background(), h, platform.ExecRequest{Command: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.Info(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Pause(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	resumed, err := restarted.ConnectResume(context.Background(), h.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Delete(context.Background(), resumed); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"create", "exec", "info", "pause", "connect_resume", "kill"} {
		if bridge.OperationCount(op, "local") == 0 {
			t.Errorf("%s did not use local: %+v", op, bridge.Operations())
		}
	}
}

// CT-KS-010
func TestCTKS010IndeterminateMultiPoolRejectedBeforeCreate(t *testing.T) {
	cfg := provider()
	cfg.NUMAPlacement.Mode = "multi_pool"
	cfg.NUMAPlacement.DeterministicRoute = false
	bridge := fake.NewBridge([]string{"local"})
	if _, err := kuasar.New(cfg, bridge, kuasar.NewMemoryRouteStore()); err == nil {
		t.Fatal("indeterminate multi_pool accepted")
	}
	if len(bridge.Operations()) != 0 {
		t.Fatal("platform called")
	}
}

// CT-KS-011
func TestCTKS011PlacementEvidenceMismatch(t *testing.T) {
	a, bridge, _ := newAdapter(t)
	bridge.SetActualNUMA("local", "remote")
	caps, err := a.Capabilities(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if caps.NUMALocal {
		t.Fatal("capability upgraded without matching evidence")
	}
	h, _ := a.Create(context.Background(), request("local"))
	if _, err := a.Info(context.Background(), h); platform.ErrorClassOf(err) != platform.ErrPlacementVerificationFailed {
		t.Fatalf("%v", err)
	}
}
