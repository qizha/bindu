package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"sandbox-bench/internal/calibrate"
	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/workload"
)

type neighborWithState interface {
	StartNeighborWithState(context.Context, platform.SandboxHandle, Cell) (string, string, []domain.MetricSample, error)
}

type xNeighborRuntime struct {
	handle     platform.SandboxHandle
	pressureID string
	samples    []domain.MetricSample
}

func (r *Runner) runXNeighborCell(ctx context.Context, cfg *config.Experiment, cell Cell) (taskResults []domain.TaskResult, metricSamples []domain.MetricSample, entries []domain.SandboxManifestEntry, cleanupErrors []error) {
	timeout := time.Duration(cfg.Execution.TimeoutSeconds) * time.Second
	cellCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var neighbors []xNeighborRuntime
	var victim platform.SandboxHandle
	defer func() {
		for index := len(neighbors) - 1; index >= 0; index-- {
			if neighbors[index].pressureID == "" {
				continue
			}
			stopCtx, stopCancel := context.WithTimeout(context.Background(), timeout)
			err := r.guest.StopNeighbor(stopCtx, neighbors[index].handle, neighbors[index].pressureID)
			stopCancel()
			if err != nil {
				cleanupErrors = append(cleanupErrors, err)
			}
		}
		if victim.SandboxID != "" {
			if err := r.deleteXNeighborSandbox(victim, timeout); err != nil {
				cleanupErrors = append(cleanupErrors, err)
			}
		}
		for index := len(neighbors) - 1; index >= 0; index-- {
			if err := r.deleteXNeighborSandbox(neighbors[index].handle, timeout); err != nil {
				cleanupErrors = append(cleanupErrors, err)
			}
		}
	}()

	if err := r.validateNUMACapability(cell); err != nil {
		return r.failedCell(cell, 0, "", err), nil, nil, nil
	}
	if cell.NeighborCount > 0 {
		file, ok := r.calibrations[cell.PressureLevel]
		if !ok {
			return r.failedCell(cell, 0, "", fmt.Errorf("calibration %s is not loaded", cell.PressureLevel)), nil, nil, nil
		}
		point, ok := file.Levels[cell.PressureLevel][cell.NeighborProfile]
		if !ok {
			return r.failedCell(cell, 0, "", fmt.Errorf("calibration %s/%s is missing", cell.PressureLevel, cell.NeighborProfile)), nil, nil, nil
		}
		cell.NeighborParameters = point.Parameters
		cell.NeighborComponents = point.Components
	}

	for index := 0; index < cell.NeighborCount; index++ {
		requestID := fmt.Sprintf("%s/%s/neighbor-%02d", r.RunID, cell.ID, index)
		spec := r.xNeighborSandboxSpec(cfg, cell, domain.RoleNeighbor, requestID, fmt.Sprintf("neighbor-%02d", index), timeout)
		handle, err := r.provider.Create(cellCtx, spec)
		if err != nil {
			return r.failedCell(cell, 0, "", err), metricSamples, entries, cleanupErrors
		}
		neighbors = append(neighbors, xNeighborRuntime{handle: handle})
		entries = append(entries, xNeighborManifestEntry(cfg, cell, domain.RoleNeighbor, handle.SandboxID))
		probe, err := r.provider.Probe(cellCtx, handle)
		if err != nil || !probe.TTICompleted {
			if err == nil {
				err = errors.New("neighbor probe did not complete TTI")
			}
			return r.failedCell(cell, 0, "", err), metricSamples, entries, cleanupErrors
		}
		if info, infoErr := r.provider.Info(cellCtx, handle); infoErr == nil {
			entry := &entries[len(entries)-1]
			entry.ExecutionID, entry.ActualVCPUCount, entry.ActualMemoryMiB = info.ExecutionID, info.VCPUCount, info.MemoryMiB
			entry.ResourceEvidence = "unavailable"
			if info.VCPUCount > 0 && info.MemoryMiB > 0 {
				entry.ResourceEvidence = "measured"
			}
		}

		neighborID, samples, err := r.startXNeighbor(cellCtx, handle, cell)
		neighbors[index].pressureID = neighborID
		tagXNeighborMetrics(samples, r.RunID, cell, handle.SandboxID, domain.RoleNeighbor, r.provider.Name())
		neighbors[index].samples = samples
		metricSamples = append(metricSamples, samples...)
		if err != nil {
			return r.failedCell(cell, 0, "", err), metricSamples, entries, cleanupErrors
		}
		if neighborID == "" || !hasPressureSample(samples) {
			return r.failedCell(cell, 0, "", errors.New("neighbor pressure did not return a running ID and first measured sample")), metricSamples, entries, cleanupErrors
		}
	}

	createStarted := time.Now()
	requestID := fmt.Sprintf("%s/%s/victim", r.RunID, cell.ID)
	spec := r.xNeighborSandboxSpec(cfg, cell, domain.RoleVictim, requestID, "victim", timeout)
	var err error
	victim, err = r.provider.Create(cellCtx, spec)
	if err != nil {
		return r.failedCell(cell, 0, "", err), metricSamples, entries, cleanupErrors
	}
	entries = append(entries, xNeighborManifestEntry(cfg, cell, domain.RoleVictim, victim.SandboxID))
	probe, err := r.provider.Probe(cellCtx, victim)
	ttiMS := float64(time.Since(createStarted).Microseconds()) / 1000
	if err != nil || !probe.TTICompleted {
		if err == nil {
			err = errors.New("victim probe did not complete TTI")
		}
		return r.failedCell(cell, 0, victim.SandboxID, err), metricSamples, entries, cleanupErrors
	}
	info, infoErr := r.provider.Info(cellCtx, victim)
	if infoErr == nil {
		entry := &entries[len(entries)-1]
		entry.ExecutionID, entry.ActualVCPUCount, entry.ActualMemoryMiB = info.ExecutionID, info.VCPUCount, info.MemoryMiB
		entry.ResourceEvidence = "unavailable"
		if info.VCPUCount > 0 && info.MemoryMiB > 0 {
			entry.ResourceEvidence = "measured"
		}
	}
	if cell.NUMAMode != "" && cell.NUMAMode != "platform_default" && (infoErr != nil || info.Verification != platform.VerificationGuestMemoryVerified) {
		cause := infoErr
		if cause == nil {
			cause = platform.NewError(platform.ErrPlacementVerificationFailed, "info", r.provider.Name(), fmt.Errorf("placement %s runtime verification is %s", cell.NUMAMode, info.Verification))
		}
		return r.failedCell(cell, 0, victim.SandboxID, cause), metricSamples, entries, cleanupErrors
	}

	for warmup := 0; warmup < cfg.Execution.WarmupTasks; warmup++ {
		taskID := fmt.Sprintf("%s-warmup-%04d", cell.ID, warmup)
		result, _, runErr := r.guest.RunWorkload(cellCtx, victim, cell, taskID)
		if runErr != nil || !result.Success || !result.QualityPass {
			if runErr == nil {
				runErr = errors.New("warmup quality validation failed")
			}
			return r.failedCell(cell, 0, victim.SandboxID, runErr), metricSamples, entries, cleanupErrors
		}
	}

	results := make([]domain.TaskResult, 0, cfg.Execution.TasksPerCell)
	for index := 0; index < cfg.Execution.TasksPerCell; index++ {
		taskID := fmt.Sprintf("%s-task-%04d", cell.ID, index)
		task, samples, runErr := r.guest.RunWorkload(cellCtx, victim, cell, taskID)
		if runErr != nil || !task.Success || !task.QualityPass {
			if runErr == nil {
				runErr = errors.New("victim workload failed")
			}
			return r.failedCell(cell, 0, victim.SandboxID, runErr), metricSamples, entries, cleanupErrors
		}
		task.RunID, task.IndependentRun, task.CellID, task.TaskID = r.RunID, cell.IndependentRun, cell.ID, taskID
		task.WarmupRun = r.warmup
		task.SandboxID, task.PlatformSandboxID = victim.SandboxID, victim.SandboxID
		task.Role, task.Provider = domain.RoleVictim, r.provider.Name()
		task.ExperimentType, task.ActiveDensity, task.NeighborCount, task.VCPUCount = cell.ExperimentType, cell.ActiveDensity, cell.NeighborCount, cell.VCPUCount
		task.NeighborProfile, task.PressureLevel, task.StorageMode = cell.NeighborProfile, cell.PressureLevel, cfg.Storage.Mode
		task.NUMAModeRequested, task.NUMAModeActual, task.NUMAVerification = cell.NUMAMode, "unverified", "unverified"
		task.TTIMS = ttiMS
		task.WorkloadID, task.WorkloadVersion = cell.Workload.ID, string(cell.Workload.Version)
		task.SLOMS, task.SuccessRateMin = cell.Workload.SLOMS, cell.Workload.SuccessRateMin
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
		if cfg.Execution.Mode == "formal" {
			for _, neighbor := range neighbors {
				if r.pressureMismatch(cell, neighbor.samples) {
					task.Valid = false
					task.ErrorClass = string(calibrate.PressureMismatch)
				}
			}
		}
		results = append(results, task)
		tagXNeighborMetrics(samples, r.RunID, cell, victim.SandboxID, domain.RoleVictim, r.provider.Name())
		metricSamples = append(metricSamples, samples...)
	}
	return results, metricSamples, entries, cleanupErrors
}

func (r *Runner) startXNeighbor(ctx context.Context, handle platform.SandboxHandle, cell Cell) (string, []domain.MetricSample, error) {
	if starter, ok := r.guest.(neighborWithState); ok {
		id, state, samples, err := starter.StartNeighborWithState(ctx, handle, cell)
		if err == nil && state != "running" {
			err = fmt.Errorf("neighbor pressure state = %q, want running", state)
		}
		return id, samples, err
	}
	return r.guest.StartNeighbor(ctx, handle, cell)
}

func hasPressureSample(samples []domain.MetricSample) bool {
	for _, sample := range samples {
		if _, ok := sample.NumericValue(); ok && sample.Quality == domain.QualityMeasured {
			return true
		}
	}
	return false
}

func tagXNeighborMetrics(samples []domain.MetricSample, runID string, cell Cell, sandboxID string, role domain.TaskRole, provider string) {
	for index := range samples {
		sample := &samples[index]
		sample.RunID, sample.CellID, sample.SandboxID, sample.Provider = runID, cell.ID, sandboxID, provider
		if sample.EntityType == "" {
			sample.EntityType = "sandbox"
		}
		if sample.EntityID == "" {
			sample.EntityID = sandboxID
		}
		if sample.Labels == nil {
			sample.Labels = map[string]string{}
		}
		sample.Labels["role"] = string(role)
		sample.Labels["neighbor_profile"] = cell.NeighborProfile
		sample.Labels["pressure_level"] = cell.PressureLevel
	}
}

func (r *Runner) xNeighborSandboxSpec(cfg *config.Experiment, cell Cell, role domain.TaskRole, requestID, sandboxIndex string, timeout time.Duration) platform.SandboxSpec {
	spec := platform.SandboxSpec{Resources: platform.ResourceSpec{VCPUCount: cell.VCPUCount, MemoryMiB: cfg.Guest.MemoryMiB}, Role: role, Labels: map[string]string{"run_id": r.RunID, "cell_id": cell.ID, "sandbox_index": sandboxIndex}, Timeout: timeout, Placement: platform.PlacementRequest{Mode: cell.NUMAMode}, IdempotencyKey: requestID, RequestID: requestID, GuestAgentVersion: cfg.Guest.AgentVersion}
	if workloadSpec, err := workload.BuiltinVersion(cell.Workload.ID, cell.Workload.Version); err == nil {
		spec.ContentHash = workloadSpec.InputHash
	}
	if cell.Workload.ContentHash != "" {
		spec.ContentHash = cell.Workload.ContentHash
	}
	return spec
}

func xNeighborManifestEntry(cfg *config.Experiment, cell Cell, role domain.TaskRole, sandboxID string) domain.SandboxManifestEntry {
	return domain.SandboxManifestEntry{SandboxID: sandboxID, VCPUCount: cell.VCPUCount, MemoryMiB: cfg.Guest.MemoryMiB, StorageMode: cfg.Storage.Mode, Role: role}
}

func (r *Runner) deleteXNeighborSandbox(handle platform.SandboxHandle, timeout time.Duration) error {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := r.provider.Delete(cleanupCtx, handle); err != nil {
		if forceErr := r.provider.ForceCleanup(cleanupCtx, handle); forceErr != nil {
			return errors.Join(err, forceErr)
		}
	}
	return nil
}
