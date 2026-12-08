package config

import (
	"strings"
	"testing"
)

func TestM2AvailablePhysicalCPUConfiguration(t *testing.T) {
	raw := strings.Replace(validYAML, "matrix:\n", "host_observation:\n  available_physical_cpus: 4\nmatrix:\n", 1)
	cfg, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HostObservation.AvailablePhysicalCPUs != 4 {
		t.Fatalf("physical CPU count not resolved: %+v", cfg.HostObservation)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestM2NegativeAvailablePhysicalCPUsRejected(t *testing.T) {
	cfg := parseValid(t)
	cfg.HostObservation.AvailablePhysicalCPUs = -1
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "available_physical_cpus") {
		t.Fatalf("negative physical CPU count accepted: %v", err)
	}
}
