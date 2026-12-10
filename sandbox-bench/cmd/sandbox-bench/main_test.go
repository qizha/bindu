package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cliExperiment = `schema_version: v1alpha1
experiment_id: cli
sandbox_platform:
  default_provider: kuasar
  providers:
    kuasar:
      type: kuasar_sandbox
      enabled: true
      aggregate_release: release-v1
      e2b:
        api_endpoint: https://invalid.example
        api_key_file: /secret-reference-only
        sdk_package: e2b
        sdk_version: 1.2.3
matrix:
  vcpu_counts: [1]
  active_densities: [1]
  numa_modes: [platform_default]
  neighbor_profiles: [idle]
  pressure_levels: [L0]
workload:
  id: WL-MIX
  version: v1
  slo_ms: 1000
  success_rate_min: 0.99
guest:
  agent_version: v1
  memory_mib: 4096
`

func TestCapabilitiesCommands(t *testing.T) {
	for _, args := range [][]string{{"capabilities"}, {"capabilities", "--provider", "fake"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 0 {
			t.Fatalf("%v: %d %s", args, code, errOut.String())
		}
		if !strings.Contains(out.String(), "provider") || !strings.Contains(out.String(), "capabilities") {
			t.Fatalf("%v: %s", args, out.String())
		}
	}
}
func TestValidateDoesNotCreateVM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "experiment.yaml")
	if err := os.WriteFile(path, []byte(cliExperiment), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"validate", "--experiment", path}, &out, &errOut); code != 0 {
		t.Fatalf("%d %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "valid") || !strings.Contains(out.String(), "kuasar_sandbox") {
		t.Fatalf("%s", out.String())
	}
}
func TestValidateRejectsUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	raw := strings.Replace(cliExperiment, "vcpu_counts:", "vcpu_conts:", 1)
	_ = os.WriteFile(path, []byte(raw), 0600)
	var out, errOut bytes.Buffer
	if code := run([]string{"validate", "--experiment", path}, &out, &errOut); code == 0 || !strings.Contains(errOut.String(), "matrix.vcpu_conts") {
		t.Fatalf("%d %s", code, errOut.String())
	}
}
func TestM5RunTypesHelpIncludesXNeighbor(t *testing.T) {
	var out, errOut bytes.Buffer
	_ = run([]string{"run", "--help"}, &out, &errOut)
	if !strings.Contains(errOut.String(), "EXP-XNEIGHBOR") {
		t.Fatalf("run --help does not advertise M5: %s", errOut.String())
	}
}

func TestM1CommandsRequireInputs(t *testing.T) {
	for _, command := range []string{"calibrate", "run", "analyze", "report", "clean"} {
		var out, errOut bytes.Buffer
		if code := run([]string{command}, &out, &errOut); code == 0 {
			t.Fatalf("%s unexpectedly succeeded without input: %s", command, out.String())
		}
	}
}

func TestM1OfflineAnalyzeAndReport(t *testing.T) {
	dir := t.TempDir()
	runDir := filepath.Join(dir, "run")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	result := `{"run_id":"r","cell_id":"c","task_id":"t","role":"victim","experiment_type":"core","active_density":1,"vcpu_count":1,"workload_id":"WL-CPU-S","workload_version":"v1","neighbor_profile":"idle","success":true,"quality_pass":true,"valid":true,"ae2el_ms":10,"tel_ms":8}`
	if err := os.WriteFile(filepath.Join(runDir, "task_results.jsonl"), []byte(result+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, command := range [][]string{{"analyze", "--run", runDir}, {"report", "--run", runDir}} {
		var out, errOut bytes.Buffer
		if code := run(command, &out, &errOut); code != 0 {
			t.Fatalf("%v: %s", command, errOut.String())
		}
	}
	if _, err := os.Stat(filepath.Join(runDir, "report", "core_count_latency.png")); err != nil {
		t.Fatal(err)
	}
}

func TestAgentCLIHealth(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runWithInput([]string{"agent", "health", "--json"}, strings.NewReader(`{"protocol_version":"v1"}`), &out, &errOut); code != 0 {
		t.Fatalf("%d %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"healthy":true`) {
		t.Fatalf("%s", out.String())
	}
}

// The host fingerprint must be stable across frequency scaling changes:
// volatile cpuinfo fields are excluded from the calibration key.
func TestStableCPUInfoDropsVolatileFields(t *testing.T) {
	base := "processor\t: 0\nmodel name\t: Test CPU\ncpu MHz\t\t: 3400.000\nbogomips\t: 6800.00\nmicrocode\t: 0x123\nflags\t\t: fpu vme\n"
	scaled := "processor\t: 0\nmodel name\t: Test CPU\ncpu MHz\t\t: 1200.000\nbogomips\t: 2400.00\nmicrocode\t: 0x456\nflags\t\t: fpu vme\n"
	if string(stableCPUInfo([]byte(base))) != string(stableCPUInfo([]byte(scaled))) {
		t.Fatal("volatile fields leak into the host fingerprint")
	}
	if !strings.Contains(string(stableCPUInfo([]byte(base))), "model name") {
		t.Fatal("static identity fields must be kept")
	}
}
