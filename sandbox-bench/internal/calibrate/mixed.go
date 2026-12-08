package calibrate

import (
	"errors"

	"sandbox-bench/internal/neighbor"
)

func validateMixedKinds(kinds []string) error {
	mixed, components := false, 0
	seen := map[string]bool{}
	for _, kind := range kinds {
		if kind == "mixed" {
			mixed = true
			continue
		}
		if kind == "idle" {
			continue
		}
		if seen[kind] {
			return errors.New("capability_unsupported: mixed contains duplicate component " + kind)
		}
		seen[kind] = true
		components++
	}
	if mixed && components < 2 {
		return errors.New("capability_unsupported: mixed requires at least two calibrated components")
	}
	return nil
}

func composeMixed(points map[string]PressurePoint, kinds []string) (PressurePoint, error) {
	mixed := PressurePoint{Kind: "mixed", Composition: "sum_of_calibrated_component_pressure_vectors", OpenLoop: true, Stability: "stable"}
	seen := map[string]bool{}
	for _, kind := range kinds {
		if kind == "idle" || kind == "mixed" {
			continue
		}
		if seen[kind] {
			return PressurePoint{}, errors.New("capability_unsupported: mixed contains duplicate component " + kind)
		}
		seen[kind] = true
		point, ok := points[kind]
		if !ok || point.Stability != "stable" {
			return PressurePoint{}, errors.New("capability_unsupported: mixed component " + kind + " lacks stable calibration")
		}
		parameters := make(map[string]float64, len(point.Parameters))
		for name, value := range point.Parameters {
			parameters[name] = value
		}
		mixed.Components = append(mixed.Components, neighbor.WorkerConfig{Kind: kind, Parameters: parameters})
		mixed.OpenLoop = mixed.OpenLoop && point.OpenLoop
		if mixed.IndependentRuns == 0 || point.IndependentRuns < mixed.IndependentRuns {
			mixed.IndependentRuns = point.IndependentRuns
		}
		mixed.Target = addResourceVectors(mixed.Target, point.Target)
		mixed.MeasuredMean = addResourceVectors(mixed.MeasuredMean, point.MeasuredMean)
		mixed.MeasuredP95 = addResourceVectors(mixed.MeasuredP95, point.MeasuredP95)
		mixed.Tolerance = addResourceVectors(mixed.Tolerance, point.Tolerance)
	}
	if len(mixed.Components) < 2 {
		return PressurePoint{}, errors.New("capability_unsupported: mixed requires at least two calibrated components")
	}
	return mixed, nil
}

func addResourceVectors(a, b ResourceVector) ResourceVector {
	mode := a.NUMAMode
	if mode == "" {
		mode = b.NUMAMode
	}
	return ResourceVector{
		CPUWorkers:           a.CPUWorkers + b.CPUWorkers,
		CPUDutyCycle:         a.CPUDutyCycle + b.CPUDutyCycle,
		ResidentMemoryBytes:  a.ResidentMemoryBytes + b.ResidentMemoryBytes,
		WorkingSetBytes:      a.WorkingSetBytes + b.WorkingSetBytes,
		MemoryBytes:          a.MemoryBytes + b.MemoryBytes,
		MetadataOpsPerSecond: a.MetadataOpsPerSecond + b.MetadataOpsPerSecond,
		FileBytesPerSecond:   a.FileBytesPerSecond + b.FileBytesPerSecond,
		IOQueueDepth:         a.IOQueueDepth + b.IOQueueDepth,
		FsyncPerSecond:       a.FsyncPerSecond + b.FsyncPerSecond,
		NUMAMode:             mode,
	}
}
