package controller

import (
	"sandbox-bench/internal/calibrate"
	"sandbox-bench/internal/domain"
)

func (r *Runner) pressureMismatch(cell Cell, samples []domain.MetricSample) bool {
	file, ok := r.calibrations[cell.PressureLevel]
	if !ok {
		return true
	}
	point, ok := file.Levels[cell.PressureLevel][cell.NeighborProfile]
	if !ok {
		return true
	}
	var vector calibrate.ResourceVector
	found := false
	for _, sample := range samples {
		if sample.Value == nil || sample.Quality != domain.QualityMeasured {
			continue
		}
		value := *sample.Value
		switch sample.MetricName {
		case "neighbor.runnable_workers":
			vector.CPUWorkers = value
		case "neighbor.cpu_duty_cycle":
			vector.CPUDutyCycle = value
		case "neighbor.resident_memory":
			vector.ResidentMemoryBytes = value
		case "neighbor.memory_working_set":
			vector.WorkingSetBytes = value
		case "neighbor.memory_bandwidth":
			vector.MemoryBytes = value
		case "neighbor.metadata_ops_per_second":
			vector.MetadataOpsPerSecond = value
		case "neighbor.file_bandwidth":
			vector.FileBytesPerSecond = value
		case "neighbor.io_queue_depth":
			vector.IOQueueDepth = value
		case "neighbor.fsync_frequency":
			vector.FsyncPerSecond = value
		default:
			continue
		}
		found = true
	}
	return !found || calibrate.ValidatePressure(point, vector) == calibrate.PressureMismatch
}
