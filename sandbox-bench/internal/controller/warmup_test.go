package controller

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
	"sandbox-bench/internal/report"
)

func TestM4WarmupRunIsHomogeneousTraceableAndExcluded(t *testing.T) {
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Execution.IndependentRuns = 3
	cfg.Execution.TasksPerCell = 2
	cfg.Execution.WarmupTasks = 0
	cfg.Execution.WarmupRuns = 1
	calls := 0
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		calls++
		latency := 10.0
		if calls <= 2 {
			latency = 10000
		}
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, SLOPass: true, Valid: true, AE2ELMS: latency, TELMS: latency - 2}
	}}
	runDir := t.TempDir()
	result, err := NewRunner(fake.New(fake.Config{Capabilities: fake.FullCapabilities()}), guest).Run(context.Background(), cfg, []string{"EXP-CORE"}, runDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 6 || len(result.WarmupRuns) != 1 || len(result.WarmupRuns[0].Results) != 2 {
		t.Fatalf("warmup/formal result counts are wrong: formal=%d warmup=%+v", len(result.Results), result.WarmupRuns)
	}
	if result.Manifest.WarmupRun || !result.WarmupRuns[0].Manifest.WarmupRun {
		t.Fatalf("manifest warmup flags are wrong: formal=%+v warmup=%+v", result.Manifest, result.WarmupRuns[0].Manifest)
	}
	warmupDir := filepath.Join(runDir, "warmup-run-01")
	manifestData, err := os.ReadFile(filepath.Join(warmupDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest domain.RunManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatal(err)
	}
	if !manifest.WarmupRun {
		t.Fatal("persisted warmup manifest is not marked")
	}
	for _, name := range []string{"task_results.jsonl", "metric_samples.jsonl"} {
		if _, err := os.Stat(filepath.Join(warmupDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, task := range result.WarmupRuns[0].Results {
		if !task.WarmupRun {
			t.Fatalf("warmup task is not marked: %+v", task)
		}
	}
	formalSummary := report.BuildSummary(result.Results)
	combined := append(append([]domain.TaskResult(nil), result.Results...), result.WarmupRuns[0].Results...)
	if combinedSummary := report.BuildSummary(combined); !reflect.DeepEqual(combinedSummary, formalSummary) {
		t.Fatalf("warmup changed statistics:\nformal=%+v\ncombined=%+v", formalSummary, combinedSummary)
	}
}
