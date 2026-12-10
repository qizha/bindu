package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
)

func (c *Experiment) Validate() error {
	if c.ExperimentID == "" {
		return errors.New("experiment_id: required")
	}
	if err := c.ValidateProvider(); err != nil {
		return err
	}
	if len(c.Matrix.VCPUCounts) == 0 {
		return errors.New("matrix.vcpu_counts: must not be empty")
	}
	for _, v := range c.Matrix.VCPUCounts {
		if v <= 0 {
			return errors.New("matrix.vcpu_counts: values must be positive")
		}
	}
	if len(c.Matrix.ActiveDensities) == 0 {
		return errors.New("matrix.active_densities: must not be empty")
	}
	for _, d := range c.Matrix.ActiveDensities {
		if d <= 0 {
			return errors.New("matrix.active_densities: values must be positive")
		}
	}
	if len(c.Matrix.NUMAModes) == 0 || len(c.Matrix.NeighborProfiles) == 0 || len(c.Matrix.PressureLevels) == 0 {
		return errors.New("matrix: all dimensions must not be empty")
	}
	for _, mode := range c.Matrix.NUMAModes {
		switch mode {
		case "platform_default", "local", "remote", "spread":
		default:
			return fmt.Errorf("matrix.numa_modes: invalid value %q", mode)
		}
	}
	for _, level := range c.Matrix.PressureLevels {
		if level != "L0" && c.Execution.Mode != "smoke" {
			if c.CalibrationFiles[level] == "" {
				return fmt.Errorf("matrix.pressure_levels: %s requires a calibration file; run calibrate first", level)
			}
		}
	}
	if c.Workload.ID == "" || c.Workload.Version == "" || c.Workload.SLOMS <= 0 || c.Workload.SuccessRateMin < 0 || c.Workload.SuccessRateMin > 1 {
		return errors.New("workload: invalid ID, version, SLO or success rate")
	}
	if c.Execution.TasksPerCell <= 0 || c.Execution.IndependentRuns <= 0 || c.Execution.TimeoutSeconds <= 0 {
		return errors.New("execution: counts and timeout must be positive")
	}
	if c.Statistics.ConfidenceLevel <= 0 || c.Statistics.ConfidenceLevel >= 1 || c.Statistics.BootstrapSamples <= 0 {
		return errors.New("statistics: invalid confidence or bootstrap samples")
	}
	if c.HostObservation.AvailablePhysicalCPUs < 0 {
		return errors.New("host_observation.available_physical_cpus: must not be negative")
	}
	p := c.SandboxPlatform.Providers[c.SandboxPlatform.DefaultProvider]
	if p.Type == "kuasar_sandbox" {
		if p.AggregateRelease == "" || p.E2B.SDKVersion == "" || p.E2B.APIEndpoint == "" {
			return errors.New("sandbox_platform: aggregate release, SDK version and endpoint must be fixed")
		}
	}
	for _, experimentType := range c.ExperimentTypes {
		if experimentType == "EXP-XNEIGHBOR" {
			if err := c.ValidateXNeighbor(); err != nil {
				return err
			}
		}
	}
	return validateNUMAPlacement(p.NUMAPlacement)
}

func (c *Experiment) ValidateXNeighbor() error {
	if len(c.Matrix.NeighborCounts) == 0 {
		return errors.New("matrix.neighbor_counts: must not be empty for EXP-XNEIGHBOR")
	}
	seen := map[int]bool{}
	for _, count := range c.Matrix.NeighborCounts {
		if count < 0 {
			return errors.New("matrix.neighbor_counts: values must be non-negative")
		}
		if seen[count] {
			return fmt.Errorf("matrix.neighbor_counts: duplicate value %d", count)
		}
		seen[count] = true
	}
	return nil
}

func (c *Experiment) ValidateProvider() error {
	p, ok := c.SandboxPlatform.Providers[c.SandboxPlatform.DefaultProvider]
	if !ok {
		return fmt.Errorf("sandbox_platform.default_provider: provider %q is not configured", c.SandboxPlatform.DefaultProvider)
	}
	if ok {
		if !p.Enabled {
			return fmt.Errorf("sandbox_platform.default_provider: provider %q is disabled", c.SandboxPlatform.DefaultProvider)
		}
		switch p.Type {
		case "kuasar_sandbox", "cloud_hypervisor_direct", "fake":
		default:
			return fmt.Errorf("sandbox_platform.default_provider: unknown provider type %q", p.Type)
		}
	}
	return nil
}

func (c *Experiment) ValidatePlatformRelease(actual PlatformRelease) error {
	p := c.SandboxPlatform.Providers[c.SandboxPlatform.DefaultProvider]
	if actual.AggregateRelease != p.AggregateRelease {
		return fmt.Errorf("platform release mismatch: expected %q got %q", p.AggregateRelease, actual.AggregateRelease)
	}
	if actual.SDKVersion != p.E2B.SDKVersion {
		return fmt.Errorf("E2B SDK version mismatch: expected %q got %q", p.E2B.SDKVersion, actual.SDKVersion)
	}
	return nil
}
func (c *Experiment) DensityCells(physicalCores int) ([]DensityCell, error) {
	if physicalCores <= 0 {
		return nil, errors.New("physical cores must be positive")
	}
	var cells []DensityCell
	for _, n := range c.Matrix.VCPUCounts {
		for _, d := range c.Matrix.ActiveDensities {
			ocr := float64(d*n) / float64(physicalCores)
			group := "non_overcommit"
			if ocr > 1 {
				group = "overcommit"
			}
			cells = append(cells, DensityCell{VCPUCount: n, Density: d, OCR: ocr, Group: group})
		}
	}
	return cells, nil
}
func (c *Experiment) ValidateCalibrationFiles(stat func(string) (os.FileInfo, error)) error {
	for _, level := range c.Matrix.PressureLevels {
		if level == "L0" || c.Execution.Mode == "smoke" {
			continue
		}
		path := c.CalibrationFiles[level]
		if path == "" {
			return fmt.Errorf("pressure level %s requires calibration; run calibrate first", level)
		}
		if _, err := stat(path); err != nil {
			return fmt.Errorf("calibration file for %s: %w; run calibrate first", level, err)
		}
	}
	return nil
}
func (c *Experiment) ValidateObserverAdmission() error {
	if !c.HostObservation.RequireVerifiedSandboxMapping {
		return nil
	}
	p := c.SandboxPlatform.Providers[c.SandboxPlatform.DefaultProvider]
	if !p.NodeObserver.Enabled || !p.NodeObserver.Trusted {
		return errors.New("host_observation.require_verified_sandbox_mapping: trusted observer mapping required before create")
	}
	return nil
}
func (c *Experiment) ValidateCapabilities(caps CapabilityView) error {
	for _, mode := range c.Matrix.NUMAModes {
		switch mode {
		case "local":
			if !caps.NUMALocal || caps.NUMAVerification != "guest_memory_verified" {
				return errors.New("capability_unsupported: local NUMA is not verified; platform_default cannot substitute")
			}
		case "remote":
			if !caps.NUMARemote || caps.NUMAVerification != "guest_memory_verified" {
				return errors.New("capability_unsupported: remote NUMA is not verified")
			}
		case "spread":
			if !caps.NUMASpread || caps.NUMAVerification != "guest_memory_verified" {
				return errors.New("capability_unsupported: spread NUMA is not verified")
			}
		}
	}
	if c.Storage.Mode == "shared" && !caps.SharedStorage {
		return errors.New("capability_unsupported: shared storage")
	}
	if c.Storage.Mode == "isolated" && !caps.IsolatedStorage {
		return errors.New("capability_unsupported: isolated storage")
	}
	return nil
}

func ValidatePlacementDomain(d PlacementDomain) error {
	if d.ID == "" {
		return errors.New("placement domain id: required")
	}
	if len(d.CPUNodes) == 0 || len(d.MemoryNodes) == 0 {
		return fmt.Errorf("placement domain %s: CPU and memory nodes required", d.ID)
	}
	switch d.NUMAMode {
	case "local":
		if !reflect.DeepEqual(d.CPUNodes, d.MemoryNodes) || d.MemoryPolicy != "bind" {
			return fmt.Errorf("placement domain %s: local requires identical nodes and bind", d.ID)
		}
	case "remote":
		if len(d.CPUNodes) != 1 || len(d.MemoryNodes) != 1 || d.CPUNodes[0] == d.MemoryNodes[0] || d.MemoryPolicy != "bind" {
			return fmt.Errorf("placement domain %s: remote requires fixed distinct nodes and bind", d.ID)
		}
	case "spread":
		if len(d.CPUNodes) < 2 || len(d.MemoryNodes) < 2 || d.MemoryPolicy != "interleave" || d.SpreadTolerancePercent <= 0 {
			return fmt.Errorf("placement domain %s: spread requires multiple nodes, interleave and a distribution tolerance", d.ID)
		}
	default:
		return fmt.Errorf("placement domain %s: invalid NUMA mode %q", d.ID, d.NUMAMode)
	}
	return nil
}

func validateNUMAPlacement(p NUMAPlacementConfig) error {
	if p.Mode == "" || p.Mode == "single_endpoint" {
		return nil
	}
	if p.Mode != "multi_endpoint" && p.Mode != "multi_pool" {
		return fmt.Errorf("numa_placement.mode: invalid %q", p.Mode)
	}
	if p.DefaultDomain == "" {
		return errors.New("numa_placement.default_domain: required")
	}
	seen := map[string]bool{}
	foundDefault := p.DefaultDomain == "platform_default"
	for _, d := range p.Domains {
		if seen[d.ID] {
			return fmt.Errorf("numa_placement.domains: duplicate id %q", d.ID)
		}
		seen[d.ID] = true
		if d.ID == p.DefaultDomain {
			foundDefault = true
		}
		if err := ValidatePlacementDomain(d); err != nil {
			return err
		}
		if p.Mode == "multi_endpoint" && (d.APIEndpoint == "" || d.APIKeyFile == "") {
			return fmt.Errorf("placement domain %s: endpoint and credential reference required", d.ID)
		}
		if p.Mode == "multi_pool" && (!p.DeterministicRoute || !p.RouteVerified) {
			return errors.New("admission_denied: multi_pool NUMA requires deterministic verified routing before create")
		}
	}
	if !foundDefault {
		return fmt.Errorf("numa_placement.default_domain: unknown domain %q", p.DefaultDomain)
	}
	return nil
}

func ResolveTemplateBinding(bindings []TemplateBinding, req TemplateRequest) (TemplateBinding, error) {
	for _, b := range bindings {
		if b.VCPUCount == req.VCPUCount && b.MemoryMiB == req.MemoryMiB && b.GuestAgentVersion == req.GuestAgentVersion && b.ContentHash == req.ContentHash && b.Ready && b.TemplateID != "" {
			return b, nil
		}
	}
	return TemplateBinding{}, errors.New("template_binding_missing: no READY exact resource, agent and content match")
}
func (p ProviderConfig) ResolveDomainTemplate(domainID string, req TemplateRequest) (TemplateBinding, error) {
	for _, d := range p.NUMAPlacement.Domains {
		if d.ID == domainID && d.TemplateBindings != nil {
			if binding, err := ResolveTemplateBinding(d.TemplateBindings, req); err == nil {
				return binding, nil
			}
			break
		}
	}
	return ResolveTemplateBinding(p.TemplateBindings, req)
}
func (p ProviderConfig) Domain(id string) (PlacementDomain, bool) {
	for _, d := range p.NUMAPlacement.Domains {
		if d.ID == id {
			return d, true
		}
	}
	return PlacementDomain{}, false
}
func ValidStorageMode(mode string) bool {
	return strings.Contains("|platform_default|shared|isolated|", "|"+mode+"|")
}
