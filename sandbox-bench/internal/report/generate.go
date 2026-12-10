package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"
	plotdraw "gonum.org/v1/plot/vg/draw"

	"sandbox-bench/internal/domain"
)

type GenerateOptions struct {
	BootstrapSamples int
	Seed             int64
}

func Generate(results []domain.TaskResult, directory string, options GenerateOptions) (Summary, error) {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return Summary{}, err
	}
	summary := BuildSummary(results)
	if len(summary.Core) > 0 {
		if err := saveCoreChart(summary.Core, filepath.Join(directory, "core_count_latency.png"), summary); err != nil {
			return summary, err
		}
	} else {
		summary.Charts["core_count_latency"] = ChartStatus{Generated: false, Reason: "no valid D=1 idle core data"}
	}
	if len(summary.Density) > 0 && summary.Charts["density_p95_goodput"].Generated {
		if err := saveDensityChart(summary.Density, summary.DSLO, filepath.Join(directory, "density_p95_goodput.png"), summary); err != nil {
			return summary, err
		}
	} else {
		summary.Charts["density_p95_goodput"] = ChartStatus{Generated: false, Reason: "no valid measured_worker density data"}
	}
	if len(summary.NUMA) > 0 {
		if err := saveNUMAChart(summary.NUMA, filepath.Join(directory, "numa_layout_degradation.png"), summary); err != nil {
			return summary, err
		}
	} else {
		summary.Charts["numa_layout_degradation"] = ChartStatus{Generated: false, Reason: "no comparable verified NUMA data"}
	}
	if len(summary.Neighbor) > 0 {
		if err := saveNeighborChart(summary.Neighbor, filepath.Join(directory, "neighbor_type_victim_latency.png"), summary); err != nil {
			return summary, err
		}
	} else {
		summary.Charts["neighbor_type_victim_latency"] = ChartStatus{Generated: false, Reason: "no valid victim neighbor data with idle baseline"}
	}
	if err := writeChartCSV(summary, filepath.Join(directory, "chart_data.csv")); err != nil {
		return summary, err
	}
	if err := writeXNeighborCSV(summary.XNeighbor, filepath.Join(directory, "xneighbor_summary.csv")); err != nil {
		return summary, err
	}
	data, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return summary, err
	}
	if err := os.WriteFile(filepath.Join(directory, "summary.json"), data, 0o644); err != nil {
		return summary, err
	}
	markdown := "# Sandbox bench offline report\n\nGenerated from validated task_results.jsonl. Missing charts and unavailable metrics are listed in summary.json.\n\n"
	markdown += fmt.Sprintf("workload_duration_out_of_band: %t\n", summary.WorkloadDurationOutOfBand)
	if summary.WorkloadTELMedianMS != nil {
		markdown += fmt.Sprintf("workload_tel_median_ms: %.3f\n", *summary.WorkloadTELMedianMS)
	}
	if summary.WorkloadDurationOutOfBand && summary.WorkloadTELMedianMS != nil {
		markdown += fmt.Sprintf("\n**WARNING:** WL-MIX v2 measured TEL median %.3f ms is outside the valid 45000-90000 ms band. Charts are diagnostic and must not be used for formal conclusions.\n", *summary.WorkloadTELMedianMS)
	}
	if len(summary.XNeighbor) > 0 {
		markdown += "\n## EXP-XNEIGHBOR: cross-sandbox neighbor harm\n\n| neighbors | profile | samples | success rate | P50 ms | P95 ms | degradation ratio | harm P50 % | harm P95 % |\n|---:|---|---:|---:|---:|---:|---:|---:|---:|\n"
		for _, point := range summary.XNeighbor {
			markdown += fmt.Sprintf("| %d | %s | %d | %.6f | %.3f | %.3f | %s | %s | %s |\n", point.NeighborCount, point.Profile, point.N, point.SuccessRate, point.P50, point.P95, optionalNumber(point.DegradationRatio), optionalNumber(point.HarmPct.P50), optionalNumber(point.HarmPct.P95))
		}
	}
	if err := os.WriteFile(filepath.Join(directory, "report.md"), []byte(markdown), 0o644); err != nil {
		return summary, err
	}
	return summary, nil
}

type errorXYs struct {
	plotter.XYs
	plotter.YErrors
}

func saveCoreChart(points []CorePoint, path string, summary Summary) error {
	chart := plot.New()
	chart.Title.Text = withWorkloadDurationWarning("EXP-CORE: vCPU count and task latency", summary)
	chart.X.Label.Text = "vCPU count"
	chart.Y.Label.Text = "latency (ms)"
	series := map[string]plotter.XYs{}
	errorSeries := map[string]errorXYs{}
	for _, point := range points {
		for name, value := range map[string]float64{"AE2EL P50": point.P50, "AE2EL P95": point.P95, "TEL P50": point.TELP50, "TEL P95": point.TELP95} {
			key := point.WorkloadID + " " + point.NUMAMode + " " + name
			series[key] = append(series[key], plotter.XY{X: float64(point.VCPUCount), Y: value})
			errors := errorSeries[key]
			errors.XYs = series[key]
			errorSeries[key] = errors
		}
		for name, interval := range map[string][2]float64{"AE2EL P50": {point.P50 - point.P50CI.Lower, point.P50CI.Upper - point.P50}, "AE2EL P95": {point.P95 - point.P95CI.Lower, point.P95CI.Upper - point.P95}, "TEL P50": {point.TELP50 - point.TELP50CI.Lower, point.TELP50CI.Upper - point.TELP50}, "TEL P95": {point.TELP95 - point.TELP95CI.Lower, point.TELP95CI.Upper - point.TELP95}} {
			key := point.WorkloadID + " " + point.NUMAMode + " " + name
			errors := errorSeries[key]
			errors.XYs = series[key]
			errors.YErrors = append(errors.YErrors, struct{ Low, High float64 }{interval[0], interval[1]})
			errorSeries[key] = errors
		}
	}
	names := make([]string, 0, len(series))
	for name := range series {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		values := series[name]
		line, err := plotter.NewLine(values)
		if err != nil {
			return err
		}
		chart.Legend.Add(name, line)
		chart.Add(line)
		scatter, err := plotter.NewScatter(series[name])
		if err != nil {
			return err
		}
		chart.Add(scatter)
		bars, err := plotter.NewYErrorBars(errorSeries[name])
		if err != nil {
			return err
		}
		chart.Add(bars)
	}
	return chart.Save(10*vg.Inch, 6*vg.Inch, path)
}

func saveNUMAChart(points []NUMAPoint, path string, summary Summary) error {
	latency := plot.New()
	latency.Title.Text = withWorkloadDurationWarning("EXP-NUMA: absolute P95 latency", summary)
	latency.X.Label.Text = "verified NUMA layout"
	latency.Y.Label.Text = "P95 latency (ms)"
	degradation := plot.New()
	degradation.Title.Text = withWorkloadDurationWarning("P95 degradation relative to verified local", summary)
	degradation.X.Label.Text = "verified NUMA layout"
	degradation.Y.Label.Text = "degradation ratio"
	modes := make([]string, 0, len(points))
	latencyValues := make(plotter.XYs, 0, len(points))
	degradationValues := make(plotter.XYs, 0, len(points))
	for i, point := range points {
		modes = append(modes, point.Mode)
		latencyValues = append(latencyValues, plotter.XY{X: float64(i), Y: point.P95})
		degradationValues = append(degradationValues, plotter.XY{X: float64(i), Y: point.Degradation})
	}
	latency.NominalX(modes...)
	degradation.NominalX(modes...)
	for _, item := range []struct {
		chart  *plot.Plot
		name   string
		values plotter.XYs
	}{{latency, "P95", latencyValues}, {degradation, "degradation", degradationValues}} {
		scatter, err := plotter.NewScatter(item.values)
		if err != nil {
			return err
		}
		item.chart.Legend.Add(item.name, scatter)
		item.chart.Add(scatter)
	}
	canvas, err := plotdraw.NewFormattedCanvas(10*vg.Inch, 10*vg.Inch, "png")
	if err != nil {
		return err
	}
	panels := plot.Align([][]*plot.Plot{{latency}, {degradation}}, plotdraw.Tiles{Rows: 2, Cols: 1}, plotdraw.New(canvas))
	latency.Draw(panels[0][0])
	degradation.Draw(panels[1][0])
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = canvas.WriteTo(file)
	return err
}

func saveDensityChart(points []DensityPoint, effective []DensitySLOPoint, path string, summary Summary) error {
	latency := plot.New()
	latency.Title.Text = withWorkloadDurationWarning("EXP-DENSITY: active density and P95 latency", summary)
	latency.X.Label.Text = "active sandboxes (D)"
	latency.Y.Label.Text = "P95 latency (ms)"
	throughput := plot.New()
	throughput.Title.Text = withWorkloadDurationWarning("SLO Goodput", summary)
	throughput.X.Label.Text = "active sandboxes (D)"
	throughput.Y.Label.Text = "SLO tasks / second"
	latencySeries := map[string]plotter.XYs{}
	goodputSeries := map[string]plotter.XYs{}
	for _, point := range points {
		name := point.WorkloadID + " n=" + strconv.Itoa(point.VCPUCount) + " " + point.NUMAMode + " " + point.OCRGroup
		if point.P95 != nil {
			latencySeries[name] = append(latencySeries[name], plotter.XY{X: float64(point.D), Y: *point.P95})
		}
		if point.Goodput != nil {
			goodputSeries[name] = append(goodputSeries[name], plotter.XY{X: float64(point.D), Y: *point.Goodput})
		}
	}
	for _, series := range []struct {
		chart  *plot.Plot
		values map[string]plotter.XYs
	}{{latency, latencySeries}, {throughput, goodputSeries}} {
		names := make([]string, 0, len(series.values))
		for name := range series.values {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			line, err := plotter.NewLine(series.values[name])
			if err != nil {
				return err
			}
			series.chart.Legend.Add(name, line)
			series.chart.Add(line)
			scatter, err := plotter.NewScatter(series.values[name])
			if err != nil {
				return err
			}
			series.chart.Add(scatter)
		}
	}
	seenSLO := map[string]bool{}
	for _, point := range points {
		if point.P95 == nil || point.SLOMS <= 0 {
			continue
		}
		name := point.WorkloadID + " SLO"
		line, err := plotter.NewLine(plotter.XYs{{X: float64(point.D) - .25, Y: point.SLOMS}, {X: float64(point.D) + .25, Y: point.SLOMS}})
		if err != nil {
			return err
		}
		line.LineStyle.Dashes = []vg.Length{vg.Points(2), vg.Points(2)}
		if !seenSLO[name] {
			latency.Legend.Add(name, line)
			seenSLO[name] = true
		}
		latency.Add(line)
	}
	for _, point := range effective {
		if !point.Available || point.D == nil {
			continue
		}
		for _, chart := range []*plot.Plot{latency, throughput} {
			line, err := plotter.NewLine(plotter.XYs{{X: float64(*point.D), Y: 0}, {X: float64(*point.D), Y: 1}})
			if err != nil {
				return err
			}
			line.LineStyle.Dashes = []vg.Length{vg.Points(3), vg.Points(3)}
			chart.Legend.Add("D_SLO="+strconv.Itoa(*point.D), line)
			chart.Add(line)
		}
	}
	canvas, err := plotdraw.NewFormattedCanvas(10*vg.Inch, 10*vg.Inch, "png")
	if err != nil {
		return err
	}
	panels := plot.Align([][]*plot.Plot{{latency}, {throughput}}, plotdraw.Tiles{Rows: 2, Cols: 1}, plotdraw.New(canvas))
	latency.Draw(panels[0][0])
	throughput.Draw(panels[1][0])
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = canvas.WriteTo(file)
	return err
}

func saveNeighborChart(points []NeighborPoint, path string, summary Summary) error {
	chart := plot.New()
	chart.Title.Text = withWorkloadDurationWarning("EXP-NEIGHBOR: victim latency by neighbor profile", summary)
	chart.X.Label.Text = "neighbor profile"
	chart.Y.Label.Text = "victim latency (ms)"
	profiles := []string{}
	seen := map[string]bool{}
	for _, point := range points {
		if !seen[point.Profile] {
			profiles = append(profiles, point.Profile)
			seen[point.Profile] = true
		}
	}
	chart.NominalX(profiles...)
	series := map[string]plotter.XYs{}
	errorSeries := map[string]errorXYs{}
	for _, point := range points {
		x := float64(seenIndex(profiles, point.Profile))
		p50Name, p95Name := point.PressureLevel+" P50", point.PressureLevel+" P95"
		series[p50Name] = append(series[p50Name], plotter.XY{X: x, Y: point.P50})
		series[p95Name] = append(series[p95Name], plotter.XY{X: x, Y: point.P95})
		p50Errors := errorSeries[p50Name]
		p50Errors.XYs = series[p50Name]
		p50Errors.YErrors = append(p50Errors.YErrors, struct{ Low, High float64 }{point.P50 - point.P50CI.Lower, point.P50CI.Upper - point.P50})
		errorSeries[p50Name] = p50Errors
		p95Errors := errorSeries[p95Name]
		p95Errors.XYs = series[p95Name]
		p95Errors.YErrors = append(p95Errors.YErrors, struct{ Low, High float64 }{point.P95 - point.P95CI.Lower, point.P95CI.Upper - point.P95})
		errorSeries[p95Name] = p95Errors
	}
	names := make([]string, 0, len(series))
	for name := range series {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		line, err := plotter.NewLine(series[name])
		if err != nil {
			return err
		}
		chart.Legend.Add(name, line)
		chart.Add(line)
		scatter, err := plotter.NewScatter(series[name])
		if err != nil {
			return err
		}
		chart.Add(scatter)
		bars, err := plotter.NewYErrorBars(errorSeries[name])
		if err != nil {
			return err
		}
		chart.Add(bars)
	}
	degradation := plot.New()
	degradation.Title.Text = withWorkloadDurationWarning("Victim P95 degradation relative to idle", summary)
	degradation.X.Label.Text = "neighbor profile"
	degradation.Y.Label.Text = "degradation ratio"
	degradation.NominalX(profiles...)
	degradationSeries := map[string]plotter.XYs{}
	for _, point := range points {
		if point.Degradation == nil {
			continue
		}
		name := point.PressureLevel + " degradation"
		degradationSeries[name] = append(degradationSeries[name], plotter.XY{X: float64(seenIndex(profiles, point.Profile)), Y: *point.Degradation})
	}
	degradationNames := make([]string, 0, len(degradationSeries))
	for name := range degradationSeries {
		degradationNames = append(degradationNames, name)
	}
	sort.Strings(degradationNames)
	for _, name := range degradationNames {
		scatter, err := plotter.NewScatter(degradationSeries[name])
		if err != nil {
			return err
		}
		degradation.Legend.Add(name, scatter)
		degradation.Add(scatter)
	}
	canvas, err := plotdraw.NewFormattedCanvas(10*vg.Inch, 10*vg.Inch, "png")
	if err != nil {
		return err
	}
	panels := plot.Align([][]*plot.Plot{{chart}, {degradation}}, plotdraw.Tiles{Rows: 2, Cols: 1}, plotdraw.New(canvas))
	chart.Draw(panels[0][0])
	degradation.Draw(panels[1][0])
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = canvas.WriteTo(file)
	return err
}

func seenIndex(values []string, wanted string) int {
	for index, value := range values {
		if value == wanted {
			return index
		}
	}
	return -1
}

func writeChartCSV(summary Summary, path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	header := []string{"chart", "workload_or_profile", "dimension", "pressure_level", "storage_mode", "n", "p50_ms", "p95_ms", "p50_ci_lower", "p50_ci_upper", "p95_ci_lower", "p95_ci_upper", "tel_p50_ms", "tel_p95_ms", "speedup", "efficiency", "tool_speedup", "baseline_p95_ms", "degradation", "submitted", "success_rate", "goodput_tasks_per_second", "measurement_seconds", "slo_ms", "success_rate_min", "ocr", "ocr_available", "d_slo", "d_slo_available", "degradation_ci_lower", "degradation_ci_upper", "paired_runs", "baseline_method"}
	if err := writer.Write(header); err != nil {
		return err
	}
	write := func(record []string) error {
		for len(record) < len(header) {
			record = append(record, "")
		}
		return writer.Write(record)
	}
	for _, point := range summary.Core {
		record := []string{"core", point.WorkloadID, strconv.Itoa(point.VCPUCount), "L0", "", strconv.Itoa(point.N), number(point.P50), number(point.P95), number(point.P50CI.Lower), number(point.P50CI.Upper), number(point.P95CI.Lower), number(point.P95CI.Upper), number(point.TELP50), number(point.TELP95), number(point.Speedup), number(point.Efficiency), number(point.ToolSpeedup), "", ""}
		if err := write(record); err != nil {
			return err
		}
	}
	for _, point := range summary.NUMA {
		record := []string{"numa", point.Mode, "", "", "", strconv.Itoa(point.N), "", number(point.P95), "", "", "", "", "", "", "", "", "", number(point.BaselineP95), number(point.Degradation)}
		if err := write(record); err != nil {
			return err
		}
	}
	for _, point := range summary.Neighbor {
		baseline, degradation, degradationLower, degradationUpper := "", "", "", ""
		if point.BaselineP95 != nil {
			baseline = number(*point.BaselineP95)
		}
		if point.Degradation != nil {
			degradation = number(*point.Degradation)
		}
		if point.DegradationCI != nil {
			degradationLower, degradationUpper = number(point.DegradationCI.Lower), number(point.DegradationCI.Upper)
		}
		record := []string{"neighbor", point.Profile, "", point.PressureLevel, point.StorageMode, strconv.Itoa(point.N), number(point.P50), number(point.P95), number(point.P50CI.Lower), number(point.P50CI.Upper), number(point.P95CI.Lower), number(point.P95CI.Upper), "", "", "", "", "", baseline, degradation}
		for len(record) < len(header)-4 {
			record = append(record, "")
		}
		record = append(record, degradationLower, degradationUpper, strconv.Itoa(point.PairedRuns), point.BaselineMethod)
		if err := write(record); err != nil {
			return err
		}
	}
	for _, point := range summary.Density {
		p95, p95Lower, p95Upper, goodput, measurementSeconds := "", "", "", "", ""
		if point.P95 != nil {
			p95 = number(*point.P95)
		}
		if point.P95CI != nil {
			p95Lower, p95Upper = number(point.P95CI.Lower), number(point.P95CI.Upper)
		}
		if point.Goodput != nil {
			goodput = number(*point.Goodput)
			measurementSeconds = number(point.MeasurementSeconds)
		}
		ocr := ""
		if point.OCRAvailable {
			ocr = number(point.OCR)
		}
		dSLO, dSLOAvailable := "", "false"
		for _, candidate := range summary.DSLO {
			if candidate.WorkloadID == point.WorkloadID && candidate.VCPUCount == point.VCPUCount && candidate.NUMAMode == point.NUMAMode && candidate.OCRGroup == point.OCRGroup && candidate.Available && candidate.D != nil {
				dSLO, dSLOAvailable = strconv.Itoa(*candidate.D), "true"
			}
		}
		record := []string{"density", point.WorkloadID, strconv.Itoa(point.D), "", "", strconv.Itoa(point.N), "", p95, "", "", p95Lower, p95Upper, "", "", "", "", "", "", "", strconv.Itoa(point.Submitted), number(point.SuccessRate), goodput, measurementSeconds, number(point.SLOMS), number(point.SuccessRateMin), ocr, strconv.FormatBool(point.OCRAvailable), dSLO, dSLOAvailable}
		if err := write(record); err != nil {
			return err
		}
	}
	return writer.Error()
}

func number(value float64) string { return fmt.Sprintf("%.6f", value) }
