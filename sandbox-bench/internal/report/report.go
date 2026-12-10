package report

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"sandbox-bench/internal/analyze"
	"sandbox-bench/internal/domain"
)

type CorePoint struct {
	VCPUCount   int                        `json:"vcpu_count"`
	N           int                        `json:"n"`
	WorkloadID  string                     `json:"workload_id"`
	NUMAMode    string                     `json:"numa_mode"`
	P50         float64                    `json:"p50_ms"`
	P95         float64                    `json:"p95_ms"`
	TELP50      float64                    `json:"tel_p50_ms"`
	TELP95      float64                    `json:"tel_p95_ms"`
	P50CI       analyze.ConfidenceInterval `json:"p50_ci"`
	P95CI       analyze.ConfidenceInterval `json:"p95_ci"`
	TELP50CI    analyze.ConfidenceInterval `json:"tel_p50_ci"`
	TELP95CI    analyze.ConfidenceInterval `json:"tel_p95_ci"`
	Speedup     float64                    `json:"speedup"`
	Efficiency  float64                    `json:"efficiency"`
	ToolSpeedup float64                    `json:"tool_speedup"`
}

func CoreChartData(results []domain.TaskResult) []CorePoint {
	type key struct {
		vcpu     int
		workload string
		numaMode string
	}
	type values struct {
		ae2el, tel []float64
	}
	groups := map[key]values{}
	for _, r := range results {
		if r.ExperimentType == "core" && r.ActiveDensity == 1 && (r.NeighborProfile == "" || r.NeighborProfile == "idle") && r.Role == domain.RoleVictim && r.Valid && r.Success && r.QualityPass {
			k := key{r.VCPUCount, r.WorkloadID, r.NUMAModeActual}
			group := groups[k]
			group.ae2el = append(group.ae2el, r.AE2ELMS)
			group.tel = append(group.tel, r.TELMS)
			groups[k] = group
		}
	}
	keys := make([]key, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].workload != keys[j].workload {
			return keys[i].workload < keys[j].workload
		}
		if keys[i].numaMode != keys[j].numaMode {
			return keys[i].numaMode < keys[j].numaMode
		}
		return keys[i].vcpu < keys[j].vcpu
	})
	baselines := map[string]CorePoint{}
	out := make([]CorePoint, 0, len(keys))
	for _, k := range keys {
		group := groups[k]
		p50, _ := analyze.Percentile(group.ae2el, .5)
		p95, _ := analyze.Percentile(group.ae2el, .95)
		telP50, _ := analyze.Percentile(group.tel, .5)
		telP95, _ := analyze.Percentile(group.tel, .95)
		seed := int64(42 + k.vcpu)
		p50CI, _ := analyze.BootstrapCI(group.ae2el, .5, .95, 200, seed)
		p95CI, _ := analyze.BootstrapCI(group.ae2el, .95, .95, 200, seed+1)
		telP50CI, _ := analyze.BootstrapCI(group.tel, .5, .95, 200, seed+2)
		telP95CI, _ := analyze.BootstrapCI(group.tel, .95, .95, 200, seed+3)
		point := CorePoint{VCPUCount: k.vcpu, N: len(group.ae2el), WorkloadID: k.workload, NUMAMode: k.numaMode, P50: p50, P95: p95, TELP50: telP50, TELP95: telP95, P50CI: p50CI, P95CI: p95CI, TELP50CI: telP50CI, TELP95CI: telP95CI}
		if k.vcpu == 1 {
			baselines[k.workload+"|"+k.numaMode] = point
		}
		out = append(out, point)
	}
	for i := range out {
		baseline, ok := baselines[out[i].WorkloadID+"|"+out[i].NUMAMode]
		if ok && out[i].P50 > 0 && out[i].TELP50 > 0 {
			out[i].Speedup = baseline.P50 / out[i].P50
			out[i].Efficiency = out[i].Speedup / float64(out[i].VCPUCount)
			out[i].ToolSpeedup = baseline.TELP50 / out[i].TELP50
		}
	}
	return out
}

type DensityPoint struct {
	D                  int                         `json:"d"`
	N                  int                         `json:"n"`
	Submitted          int                         `json:"submitted"`
	VCPUCount          int                         `json:"vcpu_count"`
	WorkloadID         string                      `json:"workload_id"`
	NUMAMode           string                      `json:"numa_mode"`
	OCRGroup           string                      `json:"ocr_group"`
	OCR                float64                     `json:"ocr,omitempty"`
	OCRAvailable       bool                        `json:"ocr_available"`
	P95                *float64                    `json:"p95_ms"`
	P95CI              *analyze.ConfidenceInterval `json:"p95_ci"`
	Goodput            *float64                    `json:"goodput_tasks_per_second"`
	MeasurementSeconds float64                     `json:"measurement_seconds"`
	SuccessRate        float64                     `json:"success_rate"`
	SLOMS              float64                     `json:"slo_ms,omitempty"`
	SuccessRateMin     float64                     `json:"success_rate_min"`
	sloComparable      bool
}

type densityKey struct {
	d, n                  int
	workload, numa, group string
}

func DensityChartData(results []domain.TaskResult) []DensityPoint {
	groups := map[densityKey][]domain.TaskResult{}
	for _, r := range results {
		if r.ExperimentType != "density" || r.Role != domain.RoleMeasuredWorker {
			continue
		}
		group := "unavailable"
		if r.OCRAvailable {
			group = "non_overcommit"
			if r.OCR > 1 {
				group = "overcommit"
			}
		}
		numaMode := r.NUMAModeRequested
		if numaMode == "" {
			numaMode = r.NUMAModeActual
		}
		k := densityKey{d: r.ActiveDensity, n: r.VCPUCount, workload: r.WorkloadID, numa: numaMode, group: group}
		groups[k] = append(groups[k], r)
	}
	keys := make([]densityKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].d != keys[j].d {
			return keys[i].d < keys[j].d
		}
		if keys[i].n != keys[j].n {
			return keys[i].n < keys[j].n
		}
		if keys[i].workload != keys[j].workload {
			return keys[i].workload < keys[j].workload
		}
		if keys[i].numa != keys[j].numa {
			return keys[i].numa < keys[j].numa
		}
		return keys[i].group < keys[j].group
	})
	out := make([]DensityPoint, 0, len(keys))
	for _, k := range keys {
		tasks := groups[k]
		point := DensityPoint{D: k.d, VCPUCount: k.n, WorkloadID: k.workload, NUMAMode: k.numa, OCRGroup: k.group, Submitted: len(tasks), sloComparable: true}
		var values []float64
		successes, good := 0, 0
		for i, r := range tasks {
			if r.Success && r.QualityPass {
				successes++
			}
			if r.Valid && r.Success && r.QualityPass {
				values = append(values, r.AE2ELMS)
				if r.SLOPass {
					good++
				}
			}
			if i == 0 {
				point.OCR, point.OCRAvailable = r.OCR, r.OCRAvailable
				point.SLOMS, point.SuccessRateMin = r.SLOMS, r.SuccessRateMin
			} else if point.SLOMS != r.SLOMS || point.SuccessRateMin != r.SuccessRateMin {
				point.sloComparable = false
			}
		}
		point.N = len(values)
		point.SuccessRate = float64(successes) / float64(len(tasks))
		if len(values) > 0 {
			p95, _ := analyze.Percentile(values, .95)
			ci, _ := analyze.BootstrapCI(values, .95, .95, 200, int64(42+k.d))
			point.P95, point.P95CI = &p95, &ci
		}
		if seconds, ok := densityMeasurementSeconds(tasks); ok {
			goodput := float64(good) / seconds
			point.MeasurementSeconds, point.Goodput = seconds, &goodput
		}
		out = append(out, point)
	}
	return out
}

func densityMeasurementSeconds(tasks []domain.TaskResult) (float64, bool) {
	type window struct{ start, end time.Time }
	windows := map[string]window{}
	for _, task := range tasks {
		if task.SubmitTime.IsZero() || task.AvailableTime.IsZero() {
			return 0, false
		}
		key := independentRunBlock(task) + "|" + task.CellID
		w := windows[key]
		if w.start.IsZero() || task.SubmitTime.Before(w.start) {
			w.start = task.SubmitTime
		}
		if task.AvailableTime.After(w.end) {
			w.end = task.AvailableTime
		}
		windows[key] = w
	}
	seconds := 0.0
	for _, w := range windows {
		if !w.end.After(w.start) {
			return 0, false
		}
		seconds += w.end.Sub(w.start).Seconds()
	}
	return seconds, seconds > 0
}

type DensitySLOPoint struct {
	WorkloadID string `json:"workload_id"`
	VCPUCount  int    `json:"vcpu_count"`
	NUMAMode   string `json:"numa_mode"`
	OCRGroup   string `json:"ocr_group"`
	D          *int   `json:"d"`
	Available  bool   `json:"available"`
	Reason     string `json:"reason,omitempty"`
}

func densitySLO(points []DensityPoint) []DensitySLOPoint {
	type key struct {
		workload, numa, group string
		n                     int
	}
	groups := map[key][]DensityPoint{}
	for _, point := range points {
		k := key{workload: point.WorkloadID, n: point.VCPUCount, numa: point.NUMAMode, group: point.OCRGroup}
		groups[k] = append(groups[k], point)
	}
	keys := make([]key, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].workload != keys[j].workload {
			return keys[i].workload < keys[j].workload
		}
		if keys[i].n != keys[j].n {
			return keys[i].n < keys[j].n
		}
		if keys[i].numa != keys[j].numa {
			return keys[i].numa < keys[j].numa
		}
		return keys[i].group < keys[j].group
	})
	out := make([]DensitySLOPoint, 0, len(keys))
	for _, k := range keys {
		group := groups[k]
		result := DensitySLOPoint{WorkloadID: k.workload, VCPUCount: k.n, NUMAMode: k.numa, OCRGroup: k.group}
		sloMS, minSuccess := group[0].SLOMS, group[0].SuccessRateMin
		var statistics []analyze.DensityPoint
		comparable := sloMS > 0 && minSuccess >= 0 && minSuccess <= 1
		for _, point := range group {
			comparable = comparable && point.sloComparable && point.SLOMS == sloMS && point.SuccessRateMin == minSuccess
			if point.P95 != nil {
				statistics = append(statistics, analyze.DensityPoint{D: point.D, SuccessRate: point.SuccessRate, P95: *point.P95, Stable: true})
			}
		}
		if !comparable {
			result.Reason = "consistent slo_ms and success_rate_min unavailable"
			out = append(out, result)
			continue
		}
		d, ok := analyze.EffectiveDensity(statistics, minSuccess, sloMS)
		if !ok {
			result.Reason = "no density satisfies success rate and P95 SLO"
			out = append(out, result)
			continue
		}
		result.D, result.Available = &d, true
		out = append(out, result)
	}
	return out
}

type NUMAPoint struct {
	Mode        string  `json:"mode"`
	N           int     `json:"n"`
	P95         float64 `json:"p95_ms"`
	BaselineP95 float64 `json:"baseline_p95_ms"`
	Degradation float64 `json:"degradation"`
}

func NUMAChartData(results []domain.TaskResult) ([]NUMAPoint, error) {
	filtered := make([]domain.TaskResult, 0, len(results))
	for _, r := range results {
		if r.ExperimentType == "numa" && r.Role == domain.RoleVictim {
			filtered = append(filtered, r)
		}
	}
	results = filtered
	if len(results) == 0 {
		return nil, errors.New("no NUMA data")
	}
	first := results[0]
	for _, r := range results[1:] {
		if r.VCPUCount != first.VCPUCount || r.ActiveDensity != first.ActiveDensity || r.WorkloadID != first.WorkloadID || r.WorkloadVersion != first.WorkloadVersion || r.StorageMode != first.StorageMode {
			return nil, errors.New("NUMA comparison differs in resources, workload or storage")
		}
	}
	baseline := []domain.TaskResult{}
	for _, r := range results {
		if r.NUMAModeActual == "local" && r.NUMAVerification == "guest_memory_verified" && r.Valid && r.Success && r.QualityPass {
			baseline = append(baseline, r)
		}
	}
	if len(baseline) == 0 {
		return nil, errors.New("verified local baseline unavailable")
	}
	var bv []float64
	for _, r := range baseline {
		bv = append(bv, r.AE2ELMS)
	}
	bp, _ := analyze.Percentile(bv, .95)
	groups := map[string][]float64{}
	for _, r := range results {
		if r.Valid && r.Success && r.QualityPass && r.NUMAVerification == "guest_memory_verified" {
			groups[r.NUMAModeActual] = append(groups[r.NUMAModeActual], r.AE2ELMS)
		}
	}
	modes := []string{"local", "remote", "spread"}
	out := []NUMAPoint{}
	for _, mode := range modes {
		values := groups[mode]
		if len(values) == 0 {
			continue
		}
		p, _ := analyze.Percentile(values, .95)
		out = append(out, NUMAPoint{Mode: mode, N: len(values), P95: p, BaselineP95: bp, Degradation: (p - bp) / bp})
	}
	return out, nil
}

type NeighborPoint struct {
	Profile        string                      `json:"profile"`
	PressureLevel  string                      `json:"pressure_level"`
	StorageMode    string                      `json:"storage_mode"`
	WorkloadID     string                      `json:"workload_id"`
	VCPUCount      int                         `json:"vcpu_count"`
	NUMAMode       string                      `json:"numa_mode"`
	N              int                         `json:"n"`
	P50            float64                     `json:"p50_ms"`
	P95            float64                     `json:"p95_ms"`
	P50CI          analyze.ConfidenceInterval  `json:"p50_ci"`
	P95CI          analyze.ConfidenceInterval  `json:"p95_ci"`
	BaselineP95    *float64                    `json:"baseline_p95_ms"`
	Degradation    *float64                    `json:"degradation"`
	DegradationCI  *analyze.ConfidenceInterval `json:"degradation_ci"`
	PairedRuns     int                         `json:"paired_runs"`
	BaselineMethod string                      `json:"baseline_method"`
}

type neighborKey struct {
	profile, level, storage string
	workload, numa          string
	vcpu, density           int
}

type neighborScope struct {
	workload, storage, numa string
	vcpu, density           int
	run                     string
}

type neighborValues struct {
	all   []float64
	byRun map[string][]float64
}

func NeighborChartData(results []domain.TaskResult) []NeighborPoint {
	groups := map[neighborKey]*neighborValues{}
	idle := map[neighborScope][]float64{}
	for _, r := range results {
		if r.ExperimentType != "neighbor" || r.Role != domain.RoleVictim || !r.Valid || !r.Success || !r.QualityPass {
			continue
		}
		k := neighborKey{profile: r.NeighborProfile, level: r.PressureLevel, storage: r.StorageMode, workload: r.WorkloadID, numa: r.NUMAModeActual, vcpu: r.VCPUCount, density: r.ActiveDensity}
		group := groups[k]
		if group == nil {
			group = &neighborValues{byRun: map[string][]float64{}}
			groups[k] = group
		}
		run := independentRunBlock(r)
		group.all = append(group.all, r.AE2ELMS)
		group.byRun[run] = append(group.byRun[run], r.AE2ELMS)
		if r.NeighborProfile == "idle" {
			scope := neighborScope{workload: r.WorkloadID, storage: r.StorageMode, numa: r.NUMAModeActual, vcpu: r.VCPUCount, density: r.ActiveDensity, run: run}
			idle[scope] = append(idle[scope], r.AE2ELMS)
		}
	}
	if len(idle) == 0 {
		return nil
	}
	keys := make([]neighborKey, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if (keys[i].profile == "idle") != (keys[j].profile == "idle") {
			return keys[i].profile == "idle"
		}
		if keys[i].profile != keys[j].profile {
			return keys[i].profile < keys[j].profile
		}
		if keys[i].level != keys[j].level {
			return keys[i].level < keys[j].level
		}
		if keys[i].storage != keys[j].storage {
			return keys[i].storage < keys[j].storage
		}
		if keys[i].workload != keys[j].workload {
			return keys[i].workload < keys[j].workload
		}
		if keys[i].numa != keys[j].numa {
			return keys[i].numa < keys[j].numa
		}
		if keys[i].vcpu != keys[j].vcpu {
			return keys[i].vcpu < keys[j].vcpu
		}
		return keys[i].density < keys[j].density
	})
	out := make([]NeighborPoint, 0, len(keys))
	for _, k := range keys {
		group := groups[k]
		p50, _ := analyze.Percentile(group.all, .5)
		p95, _ := analyze.Percentile(group.all, .95)
		p50CI, _ := analyze.BootstrapCI(group.all, .5, .95, 200, 42)
		p95CI, _ := analyze.BootstrapCI(group.all, .95, .95, 200, 43)
		point := NeighborPoint{Profile: k.profile, PressureLevel: k.level, StorageMode: k.storage, WorkloadID: k.workload, VCPUCount: k.vcpu, NUMAMode: k.numa, N: len(group.all), P50: p50, P95: p95, P50CI: p50CI, P95CI: p95CI, BaselineMethod: "unavailable_no_paired_idle"}
		var baselines, degradations []float64
		runs := make([]string, 0, len(group.byRun))
		for run := range group.byRun {
			runs = append(runs, run)
		}
		sort.Strings(runs)
		for _, run := range runs {
			values := group.byRun[run]
			scope := neighborScope{workload: k.workload, storage: k.storage, numa: k.numa, vcpu: k.vcpu, density: k.density, run: run}
			baselineValues := idle[scope]
			if len(baselineValues) == 0 {
				continue
			}
			baseline, _ := analyze.Percentile(baselineValues, .95)
			testP95, _ := analyze.Percentile(values, .95)
			if baseline <= 0 {
				continue
			}
			baselines = append(baselines, baseline)
			degradations = append(degradations, (testP95-baseline)/baseline)
		}
		if len(degradations) > 0 {
			baselineMean := mean(baselines)
			degradationCI, _ := analyze.BootstrapMeanCI(degradations, .95, 200, 44)
			point.BaselineP95 = &baselineMean
			point.Degradation = &degradationCI.Estimate
			point.DegradationCI = &degradationCI
			point.PairedRuns = len(degradations)
			point.BaselineMethod = "run_block_p95_mean"
		}
		out = append(out, point)
	}
	return out
}

func independentRunBlock(r domain.TaskResult) string {
	if r.IndependentRun != 0 {
		return strconv.Itoa(r.IndependentRun)
	}
	if index := strings.LastIndex(r.CellID, "-r"); index >= 0 && index+2 < len(r.CellID) {
		return r.CellID[index+1:]
	}
	return "0"
}

func mean(values []float64) float64 {
	total := 0.0
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}

type ChartStatus struct {
	Generated bool   `json:"generated"`
	Reason    string `json:"reason,omitempty"`
}
type Summary struct {
	SchemaVersion             string                 `json:"schema_version"`
	Charts                    map[string]ChartStatus `json:"charts"`
	Core                      []CorePoint            `json:"core,omitempty"`
	Density                   []DensityPoint         `json:"density,omitempty"`
	DSLO                      []DensitySLOPoint      `json:"d_slo,omitempty"`
	NUMA                      []NUMAPoint            `json:"numa,omitempty"`
	Neighbor                  []NeighborPoint        `json:"neighbor,omitempty"`
	XNeighbor                 []XNeighborPoint       `json:"xneighbor,omitempty"`
	WorkloadDurationOutOfBand bool                   `json:"workload_duration_out_of_band"`
	WorkloadTELMedianMS       *float64               `json:"workload_tel_median_ms,omitempty"`
}

func workloadDurationValidity(results []domain.TaskResult) (bool, *float64) {
	var values []float64
	for _, result := range results {
		if result.WorkloadID == "WL-MIX" && result.WorkloadVersion == "v2" && !result.WarmupRun && result.Valid && result.Success && result.QualityPass && result.TELMS > 0 {
			values = append(values, result.TELMS)
		}
	}
	if len(values) == 0 {
		return false, nil
	}
	median, _ := analyze.Percentile(values, .5)
	return median < 45000 || median > 90000, &median
}

func withWorkloadDurationWarning(title string, summary Summary) string {
	if !summary.WorkloadDurationOutOfBand || summary.WorkloadTELMedianMS == nil {
		return title
	}
	return fmt.Sprintf("%s [workload_duration_out_of_band: measured TEL median %.3f ms; valid band 45000-90000 ms]", title, *summary.WorkloadTELMedianMS)
}

func BuildSummary(results []domain.TaskResult) Summary {
	formal := make([]domain.TaskResult, 0, len(results))
	for _, result := range results {
		if !result.WarmupRun {
			formal = append(formal, result)
		}
	}
	results = formal
	s := Summary{SchemaVersion: "v1alpha1", Charts: map[string]ChartStatus{}, Core: CoreChartData(results), Density: DensityChartData(results), Neighbor: NeighborChartData(results), XNeighbor: XNeighborChartData(results)}
	s.DSLO = densitySLO(s.Density)
	s.NUMA, _ = NUMAChartData(results)
	s.WorkloadDurationOutOfBand, s.WorkloadTELMedianMS = workloadDurationValidity(results)
	set := func(name string, present bool, reason string) {
		if present {
			reason = ""
		}
		s.Charts[name] = ChartStatus{Generated: present, Reason: reason}
	}
	set("core_count_latency", len(s.Core) > 0, "no valid D=1 idle core data")
	densityAvailable := false
	for _, point := range s.Density {
		densityAvailable = densityAvailable || point.P95 != nil
	}
	set("density_p95_goodput", densityAvailable, "no valid measured_worker density data")
	set("numa_layout_degradation", len(s.NUMA) > 0, "no comparable verified NUMA data")
	set("neighbor_type_victim_latency", len(s.Neighbor) > 0, "no valid victim neighbor data")
	return s
}
func OfflineSummaryJSON(results []domain.TaskResult) ([]byte, error) {
	return json.MarshalIndent(BuildSummary(results), "", "  ")
}
