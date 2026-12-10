package report

import (
	"encoding/csv"
	"os"
	"sort"
	"strconv"

	"sandbox-bench/internal/analyze"
	"sandbox-bench/internal/domain"
)

type XNeighborHarm struct {
	P50 *float64 `json:"p50_pct,omitempty"`
	P95 *float64 `json:"p95_pct,omitempty"`
}

type XNeighborPoint struct {
	NeighborCount    int           `json:"neighbor_count"`
	Profile          string        `json:"profile"`
	PressureLevel    string        `json:"pressure_level"`
	WorkloadID       string        `json:"workload_id"`
	VCPUCount        int           `json:"vcpu_count"`
	NUMAMode         string        `json:"numa_mode"`
	StorageMode      string        `json:"storage_mode"`
	N                int           `json:"n"`
	Submitted        int           `json:"submitted"`
	SuccessRate      float64       `json:"success_rate"`
	P50              float64       `json:"p50_ms"`
	P95              float64       `json:"p95_ms"`
	BaselineP50      *float64      `json:"baseline_p50_ms,omitempty"`
	BaselineP95      *float64      `json:"baseline_p95_ms,omitempty"`
	DegradationRatio *float64      `json:"degradation_ratio,omitempty"`
	HarmPct          XNeighborHarm `json:"harm_pct"`
}

type xNeighborScope struct {
	workload, numa, storage string
	vcpu                    int
}

type xNeighborKey struct {
	xNeighborScope
	count    int
	profile  string
	pressure string
}

func XNeighborChartData(results []domain.TaskResult) []XNeighborPoint {
	groups := map[xNeighborKey][]domain.TaskResult{}
	baselineValues := map[xNeighborScope][]float64{}
	for _, result := range results {
		if result.ExperimentType != "xneighbor" || result.Role != domain.RoleVictim {
			continue
		}
		numa := result.NUMAModeActual
		if numa == "" {
			numa = result.NUMAModeRequested
		}
		scope := xNeighborScope{workload: result.WorkloadID, numa: numa, storage: result.StorageMode, vcpu: result.VCPUCount}
		key := xNeighborKey{xNeighborScope: scope, count: result.NeighborCount, profile: result.NeighborProfile, pressure: result.PressureLevel}
		groups[key] = append(groups[key], result)
		if result.NeighborCount == 0 && result.Valid && result.Success && result.QualityPass {
			baselineValues[scope] = append(baselineValues[scope], result.AE2ELMS)
		}
	}
	keys := make([]xNeighborKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].workload != keys[j].workload {
			return keys[i].workload < keys[j].workload
		}
		if keys[i].vcpu != keys[j].vcpu {
			return keys[i].vcpu < keys[j].vcpu
		}
		if keys[i].numa != keys[j].numa {
			return keys[i].numa < keys[j].numa
		}
		if keys[i].storage != keys[j].storage {
			return keys[i].storage < keys[j].storage
		}
		if keys[i].count != keys[j].count {
			return keys[i].count < keys[j].count
		}
		if keys[i].profile != keys[j].profile {
			return keys[i].profile < keys[j].profile
		}
		return keys[i].pressure < keys[j].pressure
	})
	points := make([]XNeighborPoint, 0, len(keys))
	for _, key := range keys {
		tasks := groups[key]
		point := XNeighborPoint{NeighborCount: key.count, Profile: key.profile, PressureLevel: key.pressure, WorkloadID: key.workload, VCPUCount: key.vcpu, NUMAMode: key.numa, StorageMode: key.storage, Submitted: len(tasks)}
		var values []float64
		successes := 0
		for _, task := range tasks {
			if task.Success && task.QualityPass {
				successes++
			}
			if task.Valid && task.Success && task.QualityPass {
				values = append(values, task.AE2ELMS)
			}
		}
		point.N = len(values)
		point.SuccessRate = float64(successes) / float64(len(tasks))
		if len(values) > 0 {
			point.P50, _ = analyze.Percentile(values, .5)
			point.P95, _ = analyze.Percentile(values, .95)
		}
		baselines := baselineValues[key.xNeighborScope]
		if len(baselines) > 0 && len(values) > 0 {
			baselineP50, _ := analyze.Percentile(baselines, .5)
			baselineP95, _ := analyze.Percentile(baselines, .95)
			point.BaselineP50, point.BaselineP95 = &baselineP50, &baselineP95
			if baselineP50 > 0 {
				ratio := point.P50 / baselineP50
				harm := (point.P50 - baselineP50) / baselineP50 * 100
				point.DegradationRatio, point.HarmPct.P50 = &ratio, &harm
			}
			if baselineP95 > 0 {
				harm := (point.P95 - baselineP95) / baselineP95 * 100
				point.HarmPct.P95 = &harm
			}
		}
		points = append(points, point)
	}
	return points
}

func writeXNeighborCSV(points []XNeighborPoint, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{"neighbor_count", "profile", "pressure_level", "workload_id", "vcpu_count", "numa_mode", "storage_mode", "n", "submitted", "success_rate", "p50_ms", "p95_ms", "baseline_p50_ms", "baseline_p95_ms", "degradation_ratio", "harm_p50_pct", "harm_p95_pct"}); err != nil {
		return err
	}
	for _, point := range points {
		record := []string{strconv.Itoa(point.NeighborCount), point.Profile, point.PressureLevel, point.WorkloadID, strconv.Itoa(point.VCPUCount), point.NUMAMode, point.StorageMode, strconv.Itoa(point.N), strconv.Itoa(point.Submitted), number(point.SuccessRate), number(point.P50), number(point.P95), optionalNumber(point.BaselineP50), optionalNumber(point.BaselineP95), optionalNumber(point.DegradationRatio), optionalNumber(point.HarmPct.P50), optionalNumber(point.HarmPct.P95)}
		if err := writer.Write(record); err != nil {
			return err
		}
	}
	return writer.Error()
}

func optionalNumber(value *float64) string {
	if value == nil {
		return ""
	}
	return number(*value)
}
