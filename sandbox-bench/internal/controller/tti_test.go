package controller

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
)

type ttiDelayProvider struct {
	platform.SandboxPlatform
	createDelay time.Duration
	probeDelay  time.Duration
}

func (p *ttiDelayProvider) Create(ctx context.Context, spec platform.SandboxSpec) (platform.SandboxHandle, error) {
	time.Sleep(p.createDelay)
	return p.SandboxPlatform.Create(ctx, spec)
}

func (p *ttiDelayProvider) Probe(ctx context.Context, handle platform.SandboxHandle) (platform.ProbeResult, error) {
	time.Sleep(p.probeDelay)
	return p.SandboxPlatform.Probe(ctx, handle)
}

// 规范第123/217/894行：TTI从Create调用开始，到Probe成功才结束，Create返回不代表Guest可交互。
func TestM4TTICoversCreateAndProbe(t *testing.T) {
	const (
		createDelay = 80 * time.Millisecond
		probeDelay  = 40 * time.Millisecond
	)
	base := fake.New(fake.Config{Capabilities: fake.FullCapabilities()})
	provider := &ttiDelayProvider{SandboxPlatform: base, createDelay: createDelay, probeDelay: probeDelay}
	guest := &scriptedGuest{run: func(_ context.Context, _ platform.SandboxHandle, _ Cell, taskID string) domain.TaskResult {
		return domain.TaskResult{TaskID: taskID, Success: true, QualityPass: true, Valid: true, AE2ELMS: 10, TELMS: 8}
	}}
	cfg := experimentConfig()
	cfg.Matrix.VCPUCounts = []int{1}
	cfg.Execution.TasksPerCell = 1
	runDir := t.TempDir()
	if _, err := NewRunner(provider, guest).Run(context.Background(), cfg, []string{"EXP-CORE"}, runDir); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(filepath.Join(runDir, "task_results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var task domain.TaskResult
	if err := json.NewDecoder(file).Decode(&task); err != nil {
		t.Fatal(err)
	}
	expectedMS := float64((createDelay + probeDelay).Microseconds()) / 1000
	if task.TTIMS < expectedMS*0.8 || math.Abs(task.TTIMS-expectedMS) > 50 {
		t.Fatalf("persisted TTI = %.3fms, want Create + Probe = %.3fms (Create=%s Probe=%s)", task.TTIMS, expectedMS, createDelay, probeDelay)
	}
}
