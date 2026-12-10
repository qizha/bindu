package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validYAML = `
schema_version: v1alpha1
experiment_id: exp-test
sandbox_platform:
  default_provider: kuasar
  providers:
    kuasar:
      type: kuasar_sandbox
      enabled: true
      aggregate_release: release-v1
      e2b:
        api_endpoint: https://kuasar.invalid
        api_key_file: /run/secrets/kuasar
        sdk_package: e2b
        sdk_version: 1.2.3
matrix:
  vcpu_counts: [1, 2]
  active_densities: [1, 2, 4]
  numa_modes: [platform_default]
  neighbor_profiles: [idle]
  pressure_levels: [L0]
workload:
  id: WL-MIX
  version: v1
  slo_ms: 5000
  success_rate_min: 0.99
guest:
  agent_version: v1
  memory_mib: 4096
`

func parseValid(t *testing.T) *Experiment {
	t.Helper()
	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	return cfg
}

// UT-CFG-001
func TestUTCFG001ParseMinimalAndDefaults(t *testing.T) {
	cfg := parseValid(t)
	if cfg.SchemaVersion != "v1alpha1" || cfg.Execution.IndependentRuns != 5 || cfg.Execution.TasksPerCell != 12 || cfg.Execution.WarmupTasks != 2 || cfg.Execution.WarmupRuns != 1 || cfg.Execution.TimeoutSeconds != 600 || cfg.Statistics.BootstrapSamples != 2000 {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	if cfg.Storage.Mode != "platform_default" || cfg.Cleanup.Always != true {
		t.Fatalf("safe defaults missing: %+v", cfg)
	}
}

// UT-CFG-002
func TestUTCFG002UnknownFieldPath(t *testing.T) {
	_, err := Parse([]byte(strings.Replace(validYAML, "vcpu_counts:", "vcpu_conts:", 1)))
	if err == nil || !strings.Contains(err.Error(), "matrix.vcpu_conts") {
		t.Fatalf("want field path, got %v", err)
	}
}

// UT-CFG-003
func TestUTCFG003RejectInvalidMatrixBeforeCreate(t *testing.T) {
	cases := []struct{ name, old, new string }{
		{"empty", "vcpu_counts: [1, 2]", "vcpu_counts: []"},
		{"zero vcpu", "vcpu_counts: [1, 2]", "vcpu_counts: [0]"},
		{"negative density", "active_densities: [1, 2, 4]", "active_densities: [-1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(strings.Replace(validYAML, tc.old, tc.new, 1)))
			if err == nil {
				err = cfg.Validate()
			}
			if err == nil || !strings.Contains(err.Error(), "matrix") {
				t.Fatalf("want matrix error, got %v", err)
			}
		})
	}
}

// UT-CFG-004
func TestUTCFG004ReleaseSDKMismatch(t *testing.T) {
	cfg := parseValid(t)
	actual := PlatformRelease{AggregateRelease: "other", SDKVersion: "1.2.3"}
	if err := cfg.ValidatePlatformRelease(actual); err == nil {
		t.Fatal("expected release mismatch")
	}
	actual = PlatformRelease{AggregateRelease: "release-v1", SDKVersion: "9.9.9"}
	if err := cfg.ValidatePlatformRelease(actual); err == nil {
		t.Fatal("expected SDK mismatch")
	}
}

// UT-CFG-005
func TestUTCFG005OCRGroups(t *testing.T) {
	cfg := parseValid(t)
	cells, err := cfg.DensityCells(4)
	if err != nil {
		t.Fatal(err)
	}
	var nonOver, over int
	for _, cell := range cells {
		if cell.OCR <= 1 && cell.Group != "non_overcommit" {
			t.Fatalf("wrong group: %+v", cell)
		}
		if cell.OCR > 1 && cell.Group != "overcommit" {
			t.Fatalf("wrong independent cell: %+v", cell)
		}
		if cell.Group == "non_overcommit" {
			nonOver++
		} else {
			over++
		}
	}
	if nonOver == 0 || over == 0 {
		t.Fatalf("missing groups: %+v", cells)
	}
}

// UT-CFG-006
func TestUTCFG006MissingCalibration(t *testing.T) {
	raw := strings.Replace(validYAML, "pressure_levels: [L0]", "pressure_levels: [L1]", 1)
	cfg, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "calibrat") {
		t.Fatalf("want calibration guidance, got %v", err)
	}
	cfg.CalibrationFiles = map[string]string{"L1": "/missing/l1.yaml"}
	if err := cfg.ValidateCalibrationFiles(func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }); err == nil {
		t.Fatal("expected missing calibration file")
	}
}

// UT-CFG-007
func TestUTCFG007StableResolvedHash(t *testing.T) {
	a, b := parseValid(t), parseValid(t)
	ha, err := a.ResolvedHash()
	if err != nil {
		t.Fatal(err)
	}
	hb, err := b.ResolvedHash()
	if err != nil {
		t.Fatal(err)
	}
	if ha != hb || len(ha) != 64 {
		t.Fatalf("unstable hash %q %q", ha, hb)
	}
}

// UT-CFG-008
func TestUTCFG008DefaultProvider(t *testing.T) {
	raw := strings.Replace(validYAML, "  default_provider: kuasar\n", "", 1)
	cfg, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.ResolvedProviderType(); got != "kuasar_sandbox" {
		t.Fatalf("got %q", got)
	}
}

// UT-CFG-009
func TestUTCFG009DisabledUnknownProvider(t *testing.T) {
	cfg := parseValid(t)
	cfg.SandboxPlatform.DefaultProvider = "missing"
	if err := cfg.ValidateProvider(); err == nil {
		t.Fatal("unknown provider accepted")
	}
	cfg = parseValid(t)
	p := cfg.SandboxPlatform.Providers["kuasar"]
	p.Enabled = false
	cfg.SandboxPlatform.Providers["kuasar"] = p
	cfg = parseValid(t)
	cfg.SandboxPlatform.Providers = nil
	if err := cfg.ValidateProvider(); err == nil {
		t.Fatal("missing default provider accepted")
	}
}

// UT-CFG-010
func TestUTCFG010ExactTemplateBinding(t *testing.T) {
	bindings := []TemplateBinding{{TemplateID: "tpl-1", VCPUCount: 1, MemoryMiB: 4096, GuestAgentVersion: "v1", ContentHash: "abc", Ready: true}}
	req := TemplateRequest{VCPUCount: 1, MemoryMiB: 4096, GuestAgentVersion: "v1", ContentHash: "abc"}
	if got, err := ResolveTemplateBinding(bindings, req); err != nil || got.TemplateID != "tpl-1" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, mutate := range []func(*TemplateRequest){func(r *TemplateRequest) { r.VCPUCount = 2 }, func(r *TemplateRequest) { r.MemoryMiB = 2048 }, func(r *TemplateRequest) { r.GuestAgentVersion = "v2" }, func(r *TemplateRequest) { r.ContentHash = "other" }} {
		r := req
		mutate(&r)
		if _, err := ResolveTemplateBinding(bindings, r); err == nil {
			t.Fatalf("accepted mismatch %+v", r)
		}
	}
	bindings[0].Ready = false
	if _, err := ResolveTemplateBinding(bindings, req); err == nil {
		t.Fatal("accepted non-READY template")
	}
}

// UT-CFG-011
func TestUTCFG011NUMACapabilityGate(t *testing.T) {
	cfg := parseValid(t)
	if err := cfg.ValidateCapabilities(CapabilityView{}); err != nil {
		t.Fatalf("platform_default must be allowed: %v", err)
	}
	cfg.Matrix.NUMAModes = []string{"local"}
	if err := cfg.ValidateCapabilities(CapabilityView{}); err == nil {
		t.Fatal("local masqueraded as platform_default")
	}
	if err := cfg.ValidateCapabilities(CapabilityView{NUMALocal: true, NUMAVerification: "guest_memory_verified"}); err != nil {
		t.Fatal(err)
	}
}

// UT-CFG-012
func TestUTCFG012CredentialRedaction(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "key")
	if err := os.WriteFile(secret, []byte("TOP-SECRET-KEY"), 0600); err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(validYAML, "/run/secrets/kuasar", secret, 1)
	cfg, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := cfg.ResolvedYAML()
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := cfg.ResolvedHash()
	for _, output := range []string{string(resolved), hash, Redact(string(resolved))} {
		if strings.Contains(output, "TOP-SECRET-KEY") {
			t.Fatal("credential leaked")
		}
	}
}

// UT-CFG-013
func TestUTCFG013ObserverAdmission(t *testing.T) {
	cfg := parseValid(t)
	if err := cfg.ValidateObserverAdmission(); err != nil {
		t.Fatalf("guest-only default rejected: %v", err)
	}
	cfg.HostObservation.RequireVerifiedSandboxMapping = true
	if err := cfg.ValidateObserverAdmission(); err == nil {
		t.Fatal("missing trusted mapping accepted")
	}
	p := cfg.SandboxPlatform.Providers["kuasar"]
	p.NodeObserver.Enabled = true
	p.NodeObserver.Trusted = true
	cfg.SandboxPlatform.Providers["kuasar"] = p
	if err := cfg.ValidateObserverAdmission(); err != nil {
		t.Fatal(err)
	}
}

// UT-CFG-014
func TestUTCFG014StorageCapabilityGate(t *testing.T) {
	cfg := parseValid(t)
	if cfg.Storage.Mode != "platform_default" {
		t.Fatal("default storage mislabeled")
	}
	if err := cfg.ValidateCapabilities(CapabilityView{}); err != nil {
		t.Fatal(err)
	}
	cfg.Storage.Mode = "shared"
	if err := cfg.ValidateCapabilities(CapabilityView{}); err == nil {
		t.Fatal("unsupported shared storage accepted")
	}
	if err := cfg.ValidateCapabilities(CapabilityView{SharedStorage: true}); err != nil {
		t.Fatal(err)
	}
}

func placementYAML() string {
	return strings.Replace(validYAML, "      e2b:\n", "      numa_placement:\n        mode: multi_endpoint\n        default_domain: platform_default\n        domains:\n          - id: local-n0\n            numa_mode: local\n            endpoint_alias: local\n            api_endpoint: https://local.invalid\n            api_key_file: /run/secrets/local\n            cpu_nodes: [0]\n            memory_nodes: [0]\n            memory_policy: bind\n          - id: remote-n0-mem1\n            numa_mode: remote\n            api_endpoint: https://remote.invalid\n            api_key_file: /run/secrets/remote\n            cpu_nodes: [0]\n            memory_nodes: [1]\n            memory_policy: bind\n          - id: spread-n0-n1\n            numa_mode: spread\n            api_endpoint: https://spread.invalid\n            api_key_file: /run/secrets/spread\n            cpu_nodes: [0,1]\n            memory_nodes: [0,1]\n            memory_policy: interleave\n            spread_tolerance_percent: 10\n      e2b:\n", 1)
}

// UT-CFG-015
func TestUTCFG015PlacementDomainParsing(t *testing.T) {
	cfg, err := Parse([]byte(placementYAML()))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	p := cfg.SandboxPlatform.Providers["kuasar"]
	if len(p.NUMAPlacement.Domains) != 3 || p.NUMAPlacement.Domains[0].EndpointAlias != "local" {
		t.Fatalf("domains not resolved: %+v", p.NUMAPlacement)
	}
	resolved, _ := cfg.ResolvedYAML()
	if strings.Contains(string(resolved), "TOP-SECRET") {
		t.Fatal("secret leaked")
	}
}

// UT-CFG-016
func TestUTCFG016PlacementSemantics(t *testing.T) {
	valid := []PlacementDomain{
		{ID: "l", NUMAMode: "local", CPUNodes: []int{0}, MemoryNodes: []int{0}, MemoryPolicy: "bind"},
		{ID: "r", NUMAMode: "remote", CPUNodes: []int{0}, MemoryNodes: []int{1}, MemoryPolicy: "bind"},
		{ID: "s", NUMAMode: "spread", CPUNodes: []int{0, 1}, MemoryNodes: []int{0, 1}, MemoryPolicy: "interleave", SpreadTolerancePercent: 10},
	}
	for _, d := range valid {
		if err := ValidatePlacementDomain(d); err != nil {
			t.Fatalf("%s: %v", d.ID, err)
		}
	}
	invalid := valid
	invalid[0].MemoryNodes = []int{1}
	if err := ValidatePlacementDomain(invalid[0]); err == nil {
		t.Fatal("invalid local accepted")
	}
	invalid = valid
	invalid[1].MemoryNodes = []int{0}
	if err := ValidatePlacementDomain(invalid[1]); err == nil {
		t.Fatal("invalid remote accepted")
	}
	invalid = valid
	invalid[2].MemoryPolicy = "bind"
	if err := ValidatePlacementDomain(invalid[2]); err == nil {
		t.Fatal("invalid spread accepted")
	}
}

// UT-CFG-017
func TestUTCFG017DomainTemplateOverride(t *testing.T) {
	cfg := parseValid(t)
	p := cfg.SandboxPlatform.Providers["kuasar"]
	p.TemplateBindings = []TemplateBinding{{TemplateID: "top", VCPUCount: 1, MemoryMiB: 4096, GuestAgentVersion: "v1", ContentHash: "abc", Ready: true}}
	p.NUMAPlacement.Domains = []PlacementDomain{{ID: "local", NUMAMode: "local", CPUNodes: []int{0}, MemoryNodes: []int{0}, MemoryPolicy: "bind", TemplateBindings: []TemplateBinding{{TemplateID: "domain", VCPUCount: 2, MemoryMiB: 4096, GuestAgentVersion: "v1", ContentHash: "abc", Ready: true}}}}
	req := TemplateRequest{VCPUCount: 1, MemoryMiB: 4096, GuestAgentVersion: "v1", ContentHash: "abc"}
	if got, err := p.ResolveDomainTemplate("local", req); err != nil || got.TemplateID != "top" {
		t.Fatalf("fallback failed: %+v %v", got, err)
	}
	req.VCPUCount = 2
	if got, err := p.ResolveDomainTemplate("local", req); err != nil || got.TemplateID != "domain" {
		t.Fatalf("override failed: %+v %v", got, err)
	}
	if _, err := p.ResolveDomainTemplate("local", TemplateRequest{VCPUCount: 8}); err == nil {
		t.Fatal("missing domain binding accepted")
	}
}
