package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sync"
	"time"

	"sandbox-bench/internal/calibrate"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/neighbor"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/workload"
)

type Cell struct {
	ID                 string                  `json:"cell_id"`
	ExperimentType     string                  `json:"experiment_type"`
	VCPUCount          int                     `json:"vcpu_count"`
	ActiveDensity      int                     `json:"active_density"`
	NeighborCount      int                     `json:"neighbor_count"`
	NUMAMode           string                  `json:"numa_mode"`
	NeighborProfile    string                  `json:"neighbor_profile"`
	PressureLevel      string                  `json:"pressure_level"`
	Role               domain.TaskRole         `json:"role"`
	Workload           config.WorkloadConfig   `json:"workload"`
	IndependentRun     int                     `json:"independent_run"`
	NeighborParameters map[string]float64      `json:"neighbor_parameters,omitempty"`
	NeighborComponents []neighbor.WorkerConfig `json:"neighbor_components,omitempty"`
}

func ExpandCells(cfg *config.Experiment, experimentTypes []string) ([]Cell, error) {
	if cfg == nil || len(experimentTypes) == 0 {
		return nil, errors.New("experiment configuration and type required")
	}
	for _, experimentType := range experimentTypes {
		if experimentType == "EXP-XNEIGHBOR" {
			if err := cfg.ValidateXNeighbor(); err != nil {
				return nil, err
			}
		}
	}
	workloads := cfg.Workloads
	if len(workloads) == 0 {
		workloads = []config.WorkloadConfig{cfg.Workload}
	}
	var cells []Cell
	sequence := 0
	for _, experimentType := range experimentTypes {
		for run := 0; run < cfg.Execution.IndependentRuns; run++ {
			for _, vcpu := range cfg.Matrix.VCPUCounts {
				if experimentType == "EXP-NEIGHBOR" && vcpu != cfg.Matrix.VCPUCounts[0] {
					continue
				}
				for _, mode := range cfg.Matrix.NUMAModes {
					for _, workloadConfig := range workloads {
						switch experimentType {
						case "EXP-CORE":
							sequence++
							cells = append(cells, Cell{ID: fmt.Sprintf("core-%03d-r%02d", sequence, run), ExperimentType: "core", VCPUCount: vcpu, ActiveDensity: 1, NUMAMode: mode, NeighborProfile: "idle", PressureLevel: "L0", Role: domain.RoleVictim, Workload: workloadConfig, IndependentRun: run})
						case "EXP-DENSITY":
							for _, density := range cfg.Matrix.ActiveDensities {
								sequence++
								cells = append(cells, Cell{ID: fmt.Sprintf("density-%03d-r%02d", sequence, run), ExperimentType: "density", VCPUCount: vcpu, ActiveDensity: density, NUMAMode: mode, NeighborProfile: "idle", PressureLevel: "L0", Role: domain.RoleMeasuredWorker, Workload: workloadConfig, IndependentRun: run})
							}
						case "EXP-NEIGHBOR":
							for _, profile := range cfg.Matrix.NeighborProfiles {
								for _, level := range cfg.Matrix.PressureLevels {
									if profile == "idle" && level != "L0" || profile != "idle" && level == "L0" && hasNonZeroLevel(cfg.Matrix.PressureLevels) {
										continue
									}
									sequence++
									cells = append(cells, Cell{ID: fmt.Sprintf("neighbor-%03d-r%02d", sequence, run), ExperimentType: "neighbor", VCPUCount: vcpu, ActiveDensity: 1, NUMAMode: mode, NeighborProfile: profile, PressureLevel: level, Role: domain.RoleVictim, Workload: workloadConfig, IndependentRun: run})
								}
							}
						case "EXP-XNEIGHBOR":
							for _, count := range cfg.Matrix.NeighborCounts {
								if count == 0 {
									sequence++
									cells = append(cells, Cell{ID: fmt.Sprintf("xneighbor-%03d-r%02d", sequence, run), ExperimentType: "xneighbor", VCPUCount: vcpu, ActiveDensity: 1, NeighborCount: 0, NUMAMode: mode, NeighborProfile: "idle", PressureLevel: "L0", Role: domain.RoleVictim, Workload: workloadConfig, IndependentRun: run})
									continue
								}
								for _, profile := range cfg.Matrix.NeighborProfiles {
									for _, level := range cfg.Matrix.PressureLevels {
										sequence++
										cells = append(cells, Cell{ID: fmt.Sprintf("xneighbor-%03d-r%02d", sequence, run), ExperimentType: "xneighbor", VCPUCount: vcpu, ActiveDensity: count + 1, NeighborCount: count, NUMAMode: mode, NeighborProfile: profile, PressureLevel: level, Role: domain.RoleVictim, Workload: workloadConfig, IndependentRun: run})
									}
								}
							}
						default:
							return nil, fmt.Errorf("experiment type not implemented: %s", experimentType)
						}
					}
				}
			}
		}
	}
	if cfg.Execution.RandomizeCellOrder {
		rand.New(rand.NewSource(cfg.Seed)).Shuffle(len(cells), func(i, j int) { cells[i], cells[j] = cells[j], cells[i] })
	}
	return cells, nil
}

func hasNonZeroLevel(levels []string) bool {
	for _, level := range levels {
		if level != "L0" {
			return true
		}
	}
	return false
}

type Guest interface {
	RunWorkload(context.Context, platform.SandboxHandle, Cell, string) (domain.TaskResult, []domain.MetricSample, error)
	StartNeighbor(context.Context, platform.SandboxHandle, Cell) (string, []domain.MetricSample, error)
	StopNeighbor(context.Context, platform.SandboxHandle, string) error
}

type Runner struct {
	provider       platform.SandboxPlatform
	guest          Guest
	RunID          string
	CalibrationKey *calibrate.CalibrationKey
	calibrations   map[string]calibrate.CalibrationFile
	capabilities   platform.PlatformCapabilities
	PhysicalCores  int
	physicalCores  int
	warmup         bool
}

func NewRunner(provider platform.SandboxPlatform, guest Guest) *Runner {
	return &Runner{provider: provider, guest: guest}
}

type RunResult struct {
	Results       []domain.TaskResult
	Metrics       []domain.MetricSample
	Manifest      domain.RunManifest
	CleanupErrors []error
	RunDir        string
	WarmupRuns    []RunResult
}

func (r *Runner) Run(ctx context.Context, cfg *config.Experiment, experimentTypes []string, runDir string) (RunResult, error) {
	if cfg.Execution.WarmupRuns <= 0 {
		return r.run(ctx, cfg, experimentTypes, runDir, false)
	}
	baseRunID := r.RunID
	if baseRunID == "" {
		baseRunID = fmt.Sprintf("%s-%d", cfg.ExperimentID, cfg.Seed)
	}
	if runDir == "" {
		runDir = filepath.Join("runs", baseRunID)
	}
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return RunResult{}, err
	}
	warmups := make([]RunResult, 0, cfg.Execution.WarmupRuns)
	var warmupErrors []error
	for index := 0; index < cfg.Execution.WarmupRuns; index++ {
		warmupConfig := *cfg
		warmupConfig.Execution = cfg.Execution
		warmupConfig.Execution.IndependentRuns = 1
		warmupConfig.Execution.WarmupRuns = 0
		r.RunID = fmt.Sprintf("%s-warmup-%02d", baseRunID, index+1)
		warmupDir := filepath.Join(runDir, fmt.Sprintf("warmup-run-%02d", index+1))
		warmup, err := r.run(ctx, &warmupConfig, experimentTypes, warmupDir, true)
		warmups = append(warmups, warmup)
		if err != nil {
			warmupErrors = append(warmupErrors, err)
		}
	}
	r.RunID = baseRunID
	result, formalErr := r.run(ctx, cfg, experimentTypes, runDir, false)
	result.WarmupRuns = warmups
	warmupErrors = append(warmupErrors, formalErr)
	return result, errors.Join(warmupErrors...)
}

func (r *Runner) run(ctx context.Context, cfg *config.Experiment, experimentTypes []string, runDir string, warmup bool) (RunResult, error) {
	r.warmup = warmup
	cells, err := ExpandCells(cfg, experimentTypes)
	if err != nil {
		return RunResult{}, err
	}
	if r.provider == nil || r.guest == nil {
		return RunResult{}, errors.New("provider and guest required")
	}
	r.calibrations = map[string]calibrate.CalibrationFile{}
	for level, path := range cfg.CalibrationFiles {
		file, err := calibrate.Load(path)
		if err != nil {
			return RunResult{}, err
		}
		if r.CalibrationKey != nil {
			if err := file.ValidateKey(*r.CalibrationKey); err != nil {
				return RunResult{}, err
			}
		}
		r.calibrations[level] = file
	}
	if r.RunID == "" {
		r.RunID = fmt.Sprintf("%s-%d", cfg.ExperimentID, cfg.Seed)
	}
	r.physicalCores = r.PhysicalCores
	if r.physicalCores <= 0 {
		r.physicalCores = cfg.HostObservation.AvailablePhysicalCPUs
	}
	if runDir == "" {
		runDir = filepath.Join("runs", r.RunID)
	}
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return RunResult{}, err
	}
	result := RunResult{RunDir: runDir, Manifest: domain.RunManifest{SchemaVersion: "v1alpha1", ToolVersion: "m2", WorkloadVersion: string(cfg.Workload.Version), RunID: r.RunID, ExperimentType: experimentTypes[0], Seed: cfg.Seed, Provider: r.provider.Name(), StartTime: time.Now().UTC(), ComponentVersions: map[string]string{}, WarmupRun: warmup}}
	version, err := r.provider.Version(ctx)
	if err != nil {
		return result, err
	}
	result.Manifest.ProviderVersion, result.Manifest.PlatformRelease, result.Manifest.SDKVersion = version.Version, version.Release, version.SDKVersion
	result.Manifest.ComponentVersions = version.Components
	capabilities, err := r.provider.Capabilities(ctx)
	if err != nil {
		return result, err
	}
	r.capabilities = capabilities
	capabilityData, _ := json.MarshalIndent(capabilities, "", "  ")
	if err := os.WriteFile(filepath.Join(runDir, "capabilities.json"), capabilityData, 0o644); err != nil {
		return result, err
	}
	result.Manifest.ResolvedConfigHash, _ = cfg.ResolvedHash()
	taskFile, err := os.Create(filepath.Join(runDir, "task_results.jsonl"))
	if err != nil {
		return result, err
	}
	metricFile, err := os.Create(filepath.Join(runDir, "metric_samples.jsonl"))
	if err != nil {
		taskFile.Close()
		return result, err
	}
	failedTasks := 0
	for _, cell := range cells {
		var cellResults []domain.TaskResult
		var cellMetrics []domain.MetricSample
		var manifestEntries []domain.SandboxManifestEntry
		var cleanupErrs []error
		if cell.ExperimentType == "xneighbor" {
			cellResults, cellMetrics, manifestEntries, cleanupErrs = r.runXNeighborCell(ctx, cfg, cell)
		} else {
			cellResults, cellMetrics, manifestEntries, cleanupErrs = r.runCell(ctx, cfg, cell)
		}
		result.Results = append(result.Results, cellResults...)
		result.Metrics = append(result.Metrics, cellMetrics...)
		result.Manifest.Sandboxes = append(result.Manifest.Sandboxes, manifestEntries...)
		result.CleanupErrors = append(result.CleanupErrors, cleanupErrs...)
		for _, task := range cellResults {
			if task.ErrorClass == string(platform.ErrCapabilityUnsupported) || task.ErrorClass == string(platform.ErrPlacementVerificationFailed) {
				result.Manifest.DegradedItems = append(result.Manifest.DegradedItems, fmt.Sprintf("%s/%s: %s %s", cell.ID, task.TaskID, task.ErrorClass, task.NUMAVerification))
			}
		}
		for _, task := range cellResults {
			if !task.Success || !task.QualityPass || task.ErrorClass == string(calibrate.PressureMismatch) {
				failedTasks++
			}
		}
		if err := domain.WriteJSONL(taskFile, cellResults); err != nil {
			result.CleanupErrors = append(result.CleanupErrors, err)
		}
		if err := domain.WriteJSONL(metricFile, cellMetrics); err != nil {
			result.CleanupErrors = append(result.CleanupErrors, err)
		}
	}
	taskFile.Close()
	metricFile.Close()
	result.Manifest.EndTime = time.Now().UTC()
	manifestData, _ := json.MarshalIndent(result.Manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(runDir, "manifest.json"), manifestData, 0o644); err != nil {
		result.CleanupErrors = append(result.CleanupErrors, err)
	}
	resolved, _ := cfg.ResolvedYAML()
	_ = os.WriteFile(filepath.Join(runDir, "experiment.resolved.yaml"), resolved, 0o644)
	inventoryFile, inventoryErr := os.Create(filepath.Join(runDir, "inventory.jsonl"))
	if inventoryErr == nil {
		inventoryErr = domain.WriteJSONL(inventoryFile, result.Manifest.Sandboxes)
	}
	if inventoryFile != nil {
		inventoryFile.Close()
	}
	validity := map[string]any{"valid": failedTasks == 0 && len(result.CleanupErrors) == 0 && inventoryErr == nil, "degraded": len(result.Manifest.DegradedItems) > 0, "failed_tasks": failedTasks, "cleanup_errors": len(result.CleanupErrors), "gaps": result.Manifest.DegradedItems}
	validityData, _ := json.MarshalIndent(validity, "", "  ")
	_ = os.WriteFile(filepath.Join(runDir, "validity.json"), validityData, 0o644)
	events := []map[string]any{{"event": "run_finished", "run_id": r.RunID, "timestamp": result.Manifest.EndTime, "cleanup_errors": len(result.CleanupErrors)}}
	eventsFile, eventsErr := os.Create(filepath.Join(runDir, "events.jsonl"))
	if eventsErr == nil {
		eventsErr = domain.WriteJSONL(eventsFile, events)
	}
	if eventsFile != nil {
		eventsFile.Close()
	}
	if inventoryErr != nil {
		result.CleanupErrors = append(result.CleanupErrors, inventoryErr)
	}
	if eventsErr != nil {
		result.CleanupErrors = append(result.CleanupErrors, eventsErr)
	}
	var errs []error
	if failedTasks > 0 {
		errs = append(errs, fmt.Errorf("%d tasks failed; partial results saved in %s", failedTasks, runDir))
	}
	errs = append(errs, result.CleanupErrors...)
	return result, errors.Join(errs...)
}

func (r *Runner) runCell(ctx context.Context, cfg *config.Experiment, cell Cell) (taskResults []domain.TaskResult, metricSamples []domain.MetricSample, entries []domain.SandboxManifestEntry, cleanupErrors []error) {
	type outcome struct {
		results []domain.TaskResult
		metrics []domain.MetricSample
		entry   domain.SandboxManifestEntry
		errs    []error
	}
	outcomes := make([]outcome, cell.ActiveDensity)
	var wg sync.WaitGroup
	for worker := 0; worker < cell.ActiveDensity; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			outcomes[worker].results, outcomes[worker].metrics, outcomes[worker].entry, outcomes[worker].errs = r.runWorker(ctx, cfg, cell, worker)
		}(worker)
	}
	wg.Wait()
	for _, outcome := range outcomes {
		taskResults = append(taskResults, outcome.results...)
		metricSamples = append(metricSamples, outcome.metrics...)
		entries = append(entries, outcome.entry)
		cleanupErrors = append(cleanupErrors, outcome.errs...)
	}
	return taskResults, metricSamples, entries, cleanupErrors
}

func (r *Runner) runWorker(ctx context.Context, cfg *config.Experiment, cell Cell, worker int) (taskResults []domain.TaskResult, metricSamples []domain.MetricSample, entry domain.SandboxManifestEntry, cleanupErrors []error) {
	timeout := time.Duration(cfg.Execution.TimeoutSeconds) * time.Second
	cellCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	role := cell.Role
	if role == "" {
		role = domain.RoleVictim
	}
	entry = domain.SandboxManifestEntry{VCPUCount: cell.VCPUCount, MemoryMiB: cfg.Guest.MemoryMiB, StorageMode: cfg.Storage.Mode, Role: role}
	if cell.NeighborProfile != "idle" && cell.NeighborProfile != "" {
		if file, ok := r.calibrations[cell.PressureLevel]; ok {
			if point, ok := file.Levels[cell.PressureLevel][cell.NeighborProfile]; ok {
				cell.NeighborParameters = point.Parameters
				cell.NeighborComponents = point.Components
			}
		}
		if cell.NeighborProfile == "mixed" && len(cell.NeighborComponents) < 2 {
			err := platform.NewError(platform.ErrCapabilityUnsupported, "start_neighbor", r.provider.Name(), errors.New("mixed requires at least two calibrated components"))
			return r.failedCell(cell, worker, "", err), nil, entry, nil
		}
	}
	if err := r.validateNUMACapability(cell); err != nil {
		return r.failedCell(cell, worker, "", err), nil, entry, nil
	}
	requestID := r.RunID + "/" + cell.ID
	if cell.ExperimentType == "density" {
		requestID += fmt.Sprintf("/worker-%02d", worker)
	}
	spec := platform.SandboxSpec{Resources: platform.ResourceSpec{VCPUCount: cell.VCPUCount, MemoryMiB: cfg.Guest.MemoryMiB}, Role: role, Labels: map[string]string{"run_id": r.RunID, "cell_id": cell.ID, "worker_index": fmt.Sprintf("%02d", worker)}, Timeout: timeout, Placement: platform.PlacementRequest{Mode: cell.NUMAMode}, IdempotencyKey: requestID, RequestID: requestID, GuestAgentVersion: cfg.Guest.AgentVersion}
	if workloadSpec, err := workload.BuiltinVersion(cell.Workload.ID, cell.Workload.Version); err == nil {
		spec.ContentHash = workloadSpec.InputHash
	}
	if cell.Workload.ContentHash != "" {
		spec.ContentHash = cell.Workload.ContentHash
	}
	createStarted := time.Now()
	handle, err := r.provider.Create(cellCtx, spec)
	if err != nil {
		return r.failedCell(cell, worker, "", err), nil, entry, nil
	}
	entry.SandboxID = handle.SandboxID
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), timeout)
		defer cleanupCancel()
		if err := r.provider.Delete(cleanupCtx, handle); err != nil {
			if forceErr := r.provider.ForceCleanup(cleanupCtx, handle); forceErr != nil {
				cleanupErrors = append(cleanupErrors, errors.Join(err, forceErr))
			}
		}
	}()
	probe, err := r.provider.Probe(cellCtx, handle)
	ttiMS := float64(time.Since(createStarted).Microseconds()) / 1000
	if err != nil || !probe.TTICompleted {
		if err == nil {
			err = errors.New("probe did not complete TTI")
		}
		results := r.failedCell(cell, worker, handle.SandboxID, err)
		for i := range results {
			results[i].SandboxID, results[i].PlatformSandboxID = handle.SandboxID, handle.SandboxID
		}
		return results, nil, entry, cleanupErrors
	}
	info, infoErr := r.provider.Info(cellCtx, handle)
	if infoErr == nil {
		entry.ActualVCPUCount, entry.ActualMemoryMiB = info.VCPUCount, info.MemoryMiB
		entry.ResourceEvidence = "unavailable"
		if info.VCPUCount > 0 && info.MemoryMiB > 0 {
			entry.ResourceEvidence = "measured"
		}
	}
	if cell.NUMAMode != "" && cell.NUMAMode != "platform_default" && (infoErr != nil || info.Verification != platform.VerificationGuestMemoryVerified) {
		cause := infoErr
		if cause == nil || platform.ErrorClassOf(cause) != platform.ErrPlacementVerificationFailed {
			cause = platform.NewError(platform.ErrPlacementVerificationFailed, "info", r.provider.Name(), fmt.Errorf("placement %s runtime verification is %s", cell.NUMAMode, info.Verification))
		}
		results := r.failedCell(cell, worker, handle.SandboxID, cause)
		for i := range results {
			results[i].NUMAVerification = string(info.Verification)
			if results[i].NUMAVerification == "" {
				results[i].NUMAVerification = "unverified"
			}
			if info.ActualNUMAMode != "" {
				results[i].NUMAModeActual = info.ActualNUMAMode
			}
		}
		return results, nil, entry, cleanupErrors
	}
	neighborID := ""
	var pressureMetrics []domain.MetricSample
	if cell.NeighborProfile != "idle" && cell.NeighborProfile != "" {
		neighborID, pressureMetrics, err = r.guest.StartNeighbor(cellCtx, handle, cell)
		if err != nil {
			return r.failedCell(cell, worker, handle.SandboxID, err), nil, entry, cleanupErrors
		}
	}
	for warmup := 0; warmup < cfg.Execution.WarmupTasks; warmup++ {
		warmupID := workerTaskID(cell, worker, fmt.Sprintf("warmup-%04d", warmup))
		warmupResult, _, warmupErr := r.guest.RunWorkload(cellCtx, handle, cell, warmupID)
		if warmupErr != nil || !warmupResult.Success || !warmupResult.QualityPass {
			if warmupErr == nil {
				warmupErr = errors.New("warmup quality validation failed")
			}
			return r.failedCell(cell, worker, handle.SandboxID, warmupErr), nil, entry, cleanupErrors
		}
	}
	tasks := cfg.Execution.TasksPerCell
	results := make([]domain.TaskResult, tasks)
	metrics := make([]domain.MetricSample, 0)
	var wg sync.WaitGroup
	var metricMu sync.Mutex
	interval := time.Duration(cfg.Execution.ArrivalIntervalMS) * time.Millisecond
	for index := 0; index < tasks; index++ {
		if index > 0 && interval > 0 {
			timer := time.NewTimer(interval)
			select {
			case <-cellCtx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			taskID := workerTaskID(cell, worker, fmt.Sprintf("task-%04d", index))
			task, samples, runErr := r.guest.RunWorkload(cellCtx, handle, cell, taskID)
			if runErr != nil && task.ErrorClass == "" {
				task.ErrorClass = string(platform.ErrorClassOf(runErr))
				if task.ErrorClass == "" {
					task.ErrorClass = runErr.Error()
				}
			}
			task.RunID, task.IndependentRun, task.CellID, task.TaskID = r.RunID, cell.IndependentRun, cell.ID, taskID
			task.WarmupRun = r.warmup
			task.SandboxID, task.PlatformSandboxID = handle.SandboxID, handle.SandboxID
			task.Role, task.Provider = role, r.provider.Name()
			task.ExperimentType, task.ActiveDensity, task.VCPUCount = cell.ExperimentType, cell.ActiveDensity, cell.VCPUCount
			task.NeighborProfile, task.PressureLevel, task.StorageMode = cell.NeighborProfile, cell.PressureLevel, cfg.Storage.Mode
			task.NUMAModeRequested = cell.NUMAMode
			task.NUMAModeActual = "unverified"
			task.TTIMS = ttiMS
			task.WorkloadID, task.WorkloadVersion = cell.Workload.ID, string(cell.Workload.Version)
			task.SLOMS, task.SuccessRateMin = cell.Workload.SLOMS, cell.Workload.SuccessRateMin
			physicalCores := r.physicalCores
			if cell.ExperimentType == "density" && physicalCores > 0 {
				task.OCR = float64(cell.ActiveDensity*cell.VCPUCount) / float64(physicalCores)
				task.OCRAvailable = true
			}
			if infoErr == nil {
				task.TemplateID = info.TemplateID
				task.NUMAModeActual = info.ActualNUMAMode
				task.NUMAVerification = string(info.Verification)
			}
			if task.SubmitTime.IsZero() {
				task.SubmitTime = time.Now().UTC()
			}
			if task.AvailableTime.IsZero() {
				task.AvailableTime = task.SubmitTime
			}
			task.SLOPass = task.Success && task.QualityPass && task.AE2ELMS <= cell.Workload.SLOMS
			if runErr != nil {
				task.Success, task.QualityPass, task.Valid = false, false, false
				task.Timeout = errors.Is(runErr, context.DeadlineExceeded)
			}
			if cfg.Execution.Mode == "formal" && cell.NeighborProfile != "idle" && r.pressureMismatch(cell, pressureMetrics) {
				task.Valid = false
				task.ErrorClass = string(calibrate.PressureMismatch)
			}
			results[index] = task
			metricMu.Lock()
			for i := range samples {
				samples[i].RunID, samples[i].CellID, samples[i].SandboxID = r.RunID, cell.ID, handle.SandboxID
			}
			metrics = append(metrics, samples...)
			metricMu.Unlock()
		}(index)
	}
	wg.Wait()
	for i := range pressureMetrics {
		pressureMetrics[i].RunID, pressureMetrics[i].CellID, pressureMetrics[i].SandboxID = r.RunID, cell.ID, handle.SandboxID
	}
	metrics = append(metrics, pressureMetrics...)
	if neighborID != "" {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), timeout)
		defer stopCancel()
		if err := r.guest.StopNeighbor(stopCtx, handle, neighborID); err != nil {
			cleanupErrors = append(cleanupErrors, err)
		}
	}
	return results, metrics, entry, cleanupErrors
}

func workerTaskID(cell Cell, worker int, suffix string) string {
	if cell.ExperimentType == "density" {
		return fmt.Sprintf("%s-w%02d-%s", cell.ID, worker, suffix)
	}
	return cell.ID + "-" + suffix
}

func (r *Runner) validateNUMACapability(cell Cell) error {
	if cell.NUMAMode == "" || cell.NUMAMode == "platform_default" {
		return nil
	}
	supported := false
	switch cell.NUMAMode {
	case "local":
		supported = r.capabilities.NUMALocal
	case "remote":
		supported = r.capabilities.NUMARemote
	case "spread":
		supported = r.capabilities.NUMASpread
	}
	if !supported || r.capabilities.NUMAVerification != platform.VerificationGuestMemoryVerified {
		return platform.NewError(platform.ErrCapabilityUnsupported, "validate", r.provider.Name(), fmt.Errorf("placement %s is %s", cell.NUMAMode, r.capabilities.NUMAVerification))
	}
	return nil
}

func (r *Runner) failedCell(cell Cell, worker int, sandboxID string, cause error) []domain.TaskResult {
	class := string(platform.ErrorClassOf(cause))
	if class == "" {
		class = "platform_error"
	}
	role := cell.Role
	if role == "" {
		role = domain.RoleVictim
	}
	actualMode, verification := "unverified", "unverified"
	if class == string(platform.ErrCapabilityUnsupported) && cell.NUMAMode != "platform_default" {
		verification = string(r.capabilities.NUMAVerification)
		if verification == "" || verification == string(platform.VerificationUnconfigured) {
			verification = "unsupported"
		}
		actualMode = verification
	}
	now := time.Now().UTC()
	ocr, ocrAvailable := 0.0, false
	if cell.ExperimentType == "density" && r.physicalCores > 0 {
		ocr = float64(cell.ActiveDensity*cell.VCPUCount) / float64(r.physicalCores)
		ocrAvailable = true
	}
	return []domain.TaskResult{{RunID: r.RunID, IndependentRun: cell.IndependentRun, CellID: cell.ID, TaskID: workerTaskID(cell, worker, "infrastructure"), SandboxID: sandboxID, PlatformSandboxID: sandboxID, Role: role, Provider: r.provider.Name(), ExperimentType: cell.ExperimentType, ActiveDensity: cell.ActiveDensity, NeighborCount: cell.NeighborCount, VCPUCount: cell.VCPUCount, NeighborProfile: cell.NeighborProfile, PressureLevel: cell.PressureLevel, NUMAModeRequested: cell.NUMAMode, NUMAModeActual: actualMode, NUMAVerification: verification, WorkloadID: cell.Workload.ID, WorkloadVersion: string(cell.Workload.Version), SLOMS: cell.Workload.SLOMS, SuccessRateMin: cell.Workload.SuccessRateMin, OCR: ocr, OCRAvailable: ocrAvailable, Success: false, QualityPass: false, Valid: false, WarmupRun: r.warmup, ErrorClass: class, ErrorMessage: cause.Error(), Timeout: errors.Is(cause, context.DeadlineExceeded), SubmitTime: now, AvailableTime: now}}
}
