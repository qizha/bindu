package calibrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"sandbox-bench/internal/neighbor"
)

const SchemaVersion = "calibration/v1alpha1"

var (
	ErrRecalibrationRequired = errors.New("recalibration_required")
	ErrPressureMismatch      = errors.New("pressure_mismatch")
)

type CalibrationKey struct {
	HostFingerprint   string `json:"host_fingerprint"`
	Kernel            string `json:"kernel"`
	PlatformRelease   string `json:"platform_release"`
	GuestAgentVersion string `json:"guest_agent_version"`
	GuestImage        string `json:"guest_image"`
	Filesystem        string `json:"filesystem"`
	Storage           string `json:"storage"`
	ProfileVersion    string `json:"profile_version"`
	WorkloadVersion   string `json:"workload_version"`
	Cgroup            string `json:"cgroup"`
	SMT               bool   `json:"smt"`
	FrequencyPolicy   string `json:"frequency_policy"`
}

type ResourceVector struct {
	CPUWorkers           float64 `json:"runnable_workers"`
	CPUDutyCycle         float64 `json:"cpu_duty_cycle"`
	ResidentMemoryBytes  float64 `json:"resident_memory"`
	WorkingSetBytes      float64 `json:"memory_working_set"`
	MemoryBytes          float64 `json:"memory_bandwidth"`
	MetadataOpsPerSecond float64 `json:"metadata_ops_per_second"`
	FileBytesPerSecond   float64 `json:"file_bandwidth"`
	IOQueueDepth         float64 `json:"io_queue_depth"`
	FsyncPerSecond       float64 `json:"fsync_frequency"`
	NUMAMode             string  `json:"numa_mode,omitempty"`
}

type ProbeRequest struct {
	Kind       string             `json:"kind"`
	Parameters map[string]float64 `json:"parameters"`
}

type Observation struct {
	Vector ResourceVector `json:"vector"`
	P95    ResourceVector `json:"p95"`
	Stable bool           `json:"stable"`
}

type Prober interface {
	Probe(context.Context, ProbeRequest) (Observation, error)
}

type PressurePoint struct {
	Kind            string                  `json:"kind"`
	Parameters      map[string]float64      `json:"parameters"`
	Components      []neighbor.WorkerConfig `json:"components,omitempty"`
	Composition     string                  `json:"composition,omitempty"`
	OpenLoop        bool                    `json:"open_loop"`
	Target          ResourceVector          `json:"target"`
	MeasuredMean    ResourceVector          `json:"measured_mean"`
	MeasuredP95     ResourceVector          `json:"measured_p95"`
	Tolerance       ResourceVector          `json:"tolerance"`
	Stability       string                  `json:"stability"`
	IndependentRuns int                     `json:"independent_runs"`
}

type CalibrationFile struct {
	SchemaVersion string                              `json:"schema_version"`
	Key           CalibrationKey                      `json:"key"`
	CreatedAt     time.Time                           `json:"created_at"`
	IdleBaseline  ResourceVector                      `json:"idle_baseline"`
	Levels        map[string]map[string]PressurePoint `json:"levels"`
}

type Request struct {
	Key    CalibrationKey `json:"key"`
	Levels []string       `json:"levels"`
	Kinds  []string       `json:"kinds"`
}

type Calibrator struct{ prober Prober }

func New(prober Prober) *Calibrator { return &Calibrator{prober: prober} }

func (c *Calibrator) Run(ctx context.Context, request Request) (CalibrationFile, error) {
	if c.prober == nil || len(request.Levels) == 0 || len(request.Kinds) == 0 {
		return CalibrationFile{}, errors.New("calibration prober, levels and kinds required")
	}
	if err := validateMixedKinds(request.Kinds); err != nil {
		return CalibrationFile{}, err
	}
	idle, err := c.prober.Probe(ctx, ProbeRequest{Kind: "idle", Parameters: map[string]float64{}})
	if err != nil {
		return CalibrationFile{}, err
	}
	file := CalibrationFile{SchemaVersion: SchemaVersion, Key: request.Key, CreatedAt: time.Now().UTC(), IdleBaseline: idle.Vector, Levels: map[string]map[string]PressurePoint{}}
	for levelIndex, level := range request.Levels {
		file.Levels[level] = map[string]PressurePoint{}
		mixed := false
		for _, kind := range request.Kinds {
			mixed = mixed || kind == "mixed"
		}
		for _, kind := range request.Kinds {
			if kind == "idle" || kind == "mixed" {
				continue
			}
			parameters := map[string]float64{"workers": float64(levelIndex + 1), "target": float64((levelIndex + 1) * 100)}
			probeRequest := ProbeRequest{Kind: kind, Parameters: parameters}
			first, err := c.prober.Probe(ctx, probeRequest)
			if err != nil {
				return CalibrationFile{}, err
			}
			second, err := c.prober.Probe(ctx, probeRequest)
			if err != nil {
				return CalibrationFile{}, err
			}
			if !first.Stable || !second.Stable {
				return CalibrationFile{}, fmt.Errorf("%w: %s %s unstable", ErrPressureMismatch, level, kind)
			}
			mean := average(first.Vector, second.Vector)
			point := PressurePoint{Kind: kind, Parameters: parameters, OpenLoop: true, Target: first.Vector, MeasuredMean: mean, MeasuredP95: first.P95, Tolerance: tolerance(mean, .2), Stability: "stable", IndependentRuns: 2}
			if ValidatePressure(point, second.Vector) == PressureMismatch {
				return CalibrationFile{}, fmt.Errorf("%w: independent verification for %s %s", ErrPressureMismatch, level, kind)
			}
			file.Levels[level][kind] = point
		}
		if mixed {
			point, err := composeMixed(file.Levels[level], request.Kinds)
			if err != nil {
				return CalibrationFile{}, fmt.Errorf("%s: %w", level, err)
			}
			file.Levels[level]["mixed"] = point
		}
	}
	return file, nil
}

func average(vectors ...ResourceVector) ResourceVector {
	var result ResourceVector
	for _, vector := range vectors {
		result.CPUWorkers += vector.CPUWorkers
		result.CPUDutyCycle += vector.CPUDutyCycle
		result.ResidentMemoryBytes += vector.ResidentMemoryBytes
		result.WorkingSetBytes += vector.WorkingSetBytes
		result.MemoryBytes += vector.MemoryBytes
		result.MetadataOpsPerSecond += vector.MetadataOpsPerSecond
		result.FileBytesPerSecond += vector.FileBytesPerSecond
		result.IOQueueDepth += vector.IOQueueDepth
		result.FsyncPerSecond += vector.FsyncPerSecond
	}
	factor := 1 / float64(len(vectors))
	result.CPUWorkers *= factor
	result.CPUDutyCycle *= factor
	result.ResidentMemoryBytes *= factor
	result.WorkingSetBytes *= factor
	result.MemoryBytes *= factor
	result.MetadataOpsPerSecond *= factor
	result.FileBytesPerSecond *= factor
	result.IOQueueDepth *= factor
	result.FsyncPerSecond *= factor
	result.NUMAMode = vectors[0].NUMAMode
	return result
}

func tolerance(vector ResourceVector, ratio float64) ResourceVector {
	return ResourceVector{CPUWorkers: math.Abs(vector.CPUWorkers) * ratio, CPUDutyCycle: math.Abs(vector.CPUDutyCycle) * ratio, ResidentMemoryBytes: math.Abs(vector.ResidentMemoryBytes) * ratio, WorkingSetBytes: math.Abs(vector.WorkingSetBytes) * ratio, MemoryBytes: math.Abs(vector.MemoryBytes) * ratio, MetadataOpsPerSecond: math.Abs(vector.MetadataOpsPerSecond) * ratio, FileBytesPerSecond: math.Abs(vector.FileBytesPerSecond) * ratio, IOQueueDepth: math.Abs(vector.IOQueueDepth) * ratio, FsyncPerSecond: math.Abs(vector.FsyncPerSecond) * ratio}
}

type PressureStatus string

const (
	PressureValid    PressureStatus = "valid"
	PressureMismatch PressureStatus = "pressure_mismatch"
)

func ValidatePressure(point PressurePoint, actual ResourceVector) PressureStatus {
	checks := [][3]float64{{point.MeasuredMean.CPUWorkers, actual.CPUWorkers, point.Tolerance.CPUWorkers}, {point.MeasuredMean.CPUDutyCycle, actual.CPUDutyCycle, point.Tolerance.CPUDutyCycle}, {point.MeasuredMean.ResidentMemoryBytes, actual.ResidentMemoryBytes, point.Tolerance.ResidentMemoryBytes}, {point.MeasuredMean.WorkingSetBytes, actual.WorkingSetBytes, point.Tolerance.WorkingSetBytes}, {point.MeasuredMean.MemoryBytes, actual.MemoryBytes, point.Tolerance.MemoryBytes}, {point.MeasuredMean.MetadataOpsPerSecond, actual.MetadataOpsPerSecond, point.Tolerance.MetadataOpsPerSecond}, {point.MeasuredMean.FileBytesPerSecond, actual.FileBytesPerSecond, point.Tolerance.FileBytesPerSecond}, {point.MeasuredMean.IOQueueDepth, actual.IOQueueDepth, point.Tolerance.IOQueueDepth}, {point.MeasuredMean.FsyncPerSecond, actual.FsyncPerSecond, point.Tolerance.FsyncPerSecond}}
	for _, check := range checks {
		if check[0] == 0 && check[2] == 0 {
			continue
		}
		tolerance := math.Max(check[2], math.Abs(check[0])*.2)
		if math.Abs(check[1]-check[0]) > tolerance {
			return PressureMismatch
		}
	}
	return PressureValid
}

func (f CalibrationFile) ValidateKey(key CalibrationKey) error {
	if f.SchemaVersion != SchemaVersion || !reflect.DeepEqual(f.Key, key) {
		return fmt.Errorf("%w: calibration key changed", ErrRecalibrationRequired)
	}
	return nil
}

func Save(path string, file CalibrationFile) error {
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

func Load(path string) (CalibrationFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CalibrationFile{}, err
	}
	var file CalibrationFile
	if err := json.Unmarshal(data, &file); err != nil {
		return CalibrationFile{}, err
	}
	if file.SchemaVersion != SchemaVersion {
		return CalibrationFile{}, errors.New("unsupported calibration schema")
	}
	return file, nil
}

func (f CalibrationFile) Digest() (string, error) {
	data, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
