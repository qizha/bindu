package analyze

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sort"

	"sandbox-bench/internal/domain"
)

func Percentile(values []float64, p float64) (float64, error) {
	if len(values) == 0 {
		return 0, errors.New("percentile requires samples")
	}
	if p < 0 || p > 1 || math.IsNaN(p) {
		return 0, errors.New("percentile must be in [0,1]")
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	if len(sorted) == 1 {
		return sorted[0], nil
	}
	position := p * float64(len(sorted)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return sorted[lower], nil
	}
	fraction := position - float64(lower)
	return sorted[lower] + fraction*(sorted[upper]-sorted[lower]), nil
}

type ConfidenceInterval struct {
	Estimate   float64 `json:"estimate"`
	Lower      float64 `json:"lower"`
	Upper      float64 `json:"upper"`
	Confidence float64 `json:"confidence"`
	Samples    int     `json:"samples"`
	Seed       int64   `json:"seed"`
}

func BootstrapCI(values []float64, percentile, confidence float64, samples int, seed int64) (ConfidenceInterval, error) {
	estimate, err := Percentile(values, percentile)
	if err != nil {
		return ConfidenceInterval{}, err
	}
	if samples <= 0 || confidence <= 0 || confidence >= 1 {
		return ConfidenceInterval{}, errors.New("invalid bootstrap configuration")
	}
	rng := rand.New(rand.NewSource(seed))
	distribution := make([]float64, samples)
	resampled := make([]float64, len(values))
	for i := 0; i < samples; i++ {
		for j := range resampled {
			resampled[j] = values[rng.Intn(len(values))]
		}
		distribution[i], _ = Percentile(resampled, percentile)
	}
	lower, _ := Percentile(distribution, (1-confidence)/2)
	upper, _ := Percentile(distribution, 1-(1-confidence)/2)
	return ConfidenceInterval{Estimate: estimate, Lower: lower, Upper: upper, Confidence: confidence, Samples: samples, Seed: seed}, nil
}

func BootstrapMeanCI(values []float64, confidence float64, samples int, seed int64) (ConfidenceInterval, error) {
	if len(values) == 0 {
		return ConfidenceInterval{}, errors.New("mean requires samples")
	}
	if samples <= 0 || confidence <= 0 || confidence >= 1 {
		return ConfidenceInterval{}, errors.New("invalid bootstrap configuration")
	}
	mean := func(values []float64) float64 {
		total := 0.0
		for _, value := range values {
			total += value
		}
		return total / float64(len(values))
	}
	rng := rand.New(rand.NewSource(seed))
	distribution := make([]float64, samples)
	resampled := make([]float64, len(values))
	for i := 0; i < samples; i++ {
		for j := range resampled {
			resampled[j] = values[rng.Intn(len(values))]
		}
		distribution[i] = mean(resampled)
	}
	lower, _ := Percentile(distribution, (1-confidence)/2)
	upper, _ := Percentile(distribution, 1-(1-confidence)/2)
	return ConfidenceInterval{Estimate: mean(values), Lower: lower, Upper: upper, Confidence: confidence, Samples: samples, Seed: seed}, nil
}

type FormalQuantile struct {
	Value     float64
	N         int
	Available bool
	Reason    string
}

func FormalP99(values []float64, minSamples int) FormalQuantile {
	if minSamples < 100 {
		minSamples = 100
	}
	if len(values) < minSamples {
		return FormalQuantile{N: len(values), Reason: fmt.Sprintf("P99 requires at least %d samples", minSamples)}
	}
	value, _ := Percentile(values, .99)
	return FormalQuantile{Value: value, N: len(values), Available: true}
}

type Goodput struct {
	SLOSuccess, Submitted              int
	MeasurementSeconds, TasksPerSecond float64
}

func SLOGoodput(tasks []domain.TaskResult, seconds float64) (Goodput, error) {
	if seconds <= 0 {
		return Goodput{}, errors.New("measurement seconds must be positive")
	}
	g := Goodput{Submitted: len(tasks), MeasurementSeconds: seconds}
	for _, t := range tasks {
		if t.Success && t.QualityPass && t.SLOPass {
			g.SLOSuccess++
		}
	}
	g.TasksPerSecond = float64(g.SLOSuccess) / seconds
	return g, nil
}

type DensityPoint struct {
	D                int
	SuccessRate, P95 float64
	Stable           bool
}

func EffectiveDensity(points []DensityPoint, minSuccess, sloMS float64) (int, bool) {
	best := 0
	found := false
	for _, p := range points {
		if p.SuccessRate >= minSuccess && p.P95 <= sloMS && p.Stable && p.D > best {
			best = p.D
			found = true
		}
	}
	return best, found
}

type Baseline struct{ AE2ELMS, TELMS float64 }
type Measurement struct {
	VCPUCount      int
	AE2ELMS, TELMS float64
}
type SpeedupResult struct{ S, E, ToolSpeedup float64 }

func Speedup(b Baseline, m Measurement) SpeedupResult {
	s := b.AE2ELMS / m.AE2ELMS
	return SpeedupResult{S: s, E: s / float64(m.VCPUCount), ToolSpeedup: b.TELMS / m.TELMS}
}

type Degradation struct{ BaselineP95, TestP95, Ratio float64 }

func validLatencies(tasks []domain.TaskResult) []float64 {
	var out []float64
	for _, t := range tasks {
		if t.Success && t.QualityPass {
			out = append(out, t.AE2ELMS)
		}
	}
	return out
}
func NUMADegradation(tasks []domain.TaskResult, testMode string) (Degradation, error) {
	var baseline, test []float64
	for _, t := range tasks {
		if !t.Success || !t.QualityPass || t.NUMAVerification != "guest_memory_verified" {
			continue
		}
		switch t.NUMAModeActual {
		case "local":
			baseline = append(baseline, t.AE2ELMS)
		case testMode:
			test = append(test, t.AE2ELMS)
		}
	}
	if len(baseline) == 0 || len(test) == 0 {
		return Degradation{}, errors.New("verified local baseline and test samples required")
	}
	b, _ := Percentile(baseline, .95)
	v, _ := Percentile(test, .95)
	return Degradation{BaselineP95: b, TestP95: v, Ratio: (v - b) / b}, nil
}
func NeighborDegradation(tasks []domain.TaskResult, profile string) (Degradation, error) {
	var baseline, test []domain.TaskResult
	for _, t := range tasks {
		if t.NeighborProfile == "idle" {
			baseline = append(baseline, t)
		}
		if t.NeighborProfile == profile {
			test = append(test, t)
		}
	}
	bv, tv := validLatencies(baseline), validLatencies(test)
	if len(bv) == 0 || len(tv) == 0 {
		return Degradation{}, errors.New("idle baseline and neighbor samples required")
	}
	b, _ := Percentile(bv, .95)
	v, _ := Percentile(tv, .95)
	return Degradation{BaselineP95: b, TestP95: v, Ratio: (v - b) / b}, nil
}

type PlatformResult struct {
	Name, WorkloadID, WorkloadVersion, QualityValidator string
	SLOMS                                               float64
}
type PlatformComparison struct {
	Status  string
	Results []PlatformResult
}

func ComparePlatforms(results []PlatformResult) (PlatformComparison, error) {
	if len(results) < 2 {
		return PlatformComparison{Status: "unresolved_requires_second_platform", Results: results}, nil
	}
	for _, r := range results[1:] {
		if r.WorkloadID != results[0].WorkloadID || r.WorkloadVersion != results[0].WorkloadVersion || r.QualityValidator != results[0].QualityValidator || r.SLOMS != results[0].SLOMS {
			return PlatformComparison{}, errors.New("platform ranking requires identical workload, quality validator and SLO")
		}
	}
	return PlatformComparison{Status: "comparable", Results: results}, nil
}
