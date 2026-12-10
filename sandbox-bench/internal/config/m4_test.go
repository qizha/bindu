package config

import (
	"strings"
	"testing"

	"sandbox-bench/internal/workload"
)

func TestM4WorkloadVersionAndV2ExecutionDefaults(t *testing.T) {
	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workload.Version != workload.VersionV1 {
		t.Fatalf("default workload version = %q", cfg.Workload.Version)
	}
	if cfg.Execution.TasksPerCell != 12 || cfg.Execution.WarmupTasks != 2 || cfg.Execution.WarmupRuns != 1 || cfg.Execution.TimeoutSeconds != 600 {
		t.Fatalf("V1.1 execution defaults not applied: %+v", cfg.Execution)
	}

	raw := strings.Replace(validYAML, "  version: v1\n", "  version: v2\n", 1)
	cfg, err = Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workload.Version != workload.VersionV2 {
		t.Fatalf("v2 was not preserved: %+v", cfg.Workload)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	raw = strings.Replace(validYAML, "  version: v1\n", "", 1)
	cfg, err = Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workload.Version != workload.VersionV1 {
		t.Fatalf("missing version did not default to v1: %+v", cfg.Workload)
	}
}
