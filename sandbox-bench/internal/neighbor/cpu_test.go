package neighbor

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

// UT-CPU-001
func TestUTCPU001StartStopJoinsWorkers(t *testing.T) {
	worker := NewCPUWorker(CPUConfig{Mode: "constant", Workers: 3})
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := worker.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if worker.Running() || worker.Stats().WorkersExited != 3 {
		t.Fatalf("workers leaked: %+v", worker.Stats())
	}
}

// UT-CPU-002
func TestUTCPU002DutyCycleBoundaries(t *testing.T) {
	for _, duty := range []float64{0, 1} {
		worker := NewCPUWorker(CPUConfig{Mode: "duty_cycle", Workers: 1, DutyCycle: duty, Period: time.Millisecond})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		if err := worker.Run(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("duty=%v: %v", duty, err)
		}
		cancel()
	}
	worker := NewCPUWorker(CPUConfig{Mode: "duty_cycle", Workers: 1, DutyCycle: 1.01})
	if err := worker.Run(context.Background()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid duty accepted: %v", err)
	}
}

// UT-CPU-003
func TestUTCPU003BurstAndTraceSchedule(t *testing.T) {
	worker := NewCPUWorker(CPUConfig{Mode: "burst", Workers: 2, BurstWorkers: 4, Period: 4 * time.Millisecond, Duration: 9 * time.Millisecond})
	if err := worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	stats := worker.Stats()
	if stats.Bursts < 2 || stats.PeakWorkers != 4 || stats.WorkersExited == 0 {
		t.Fatalf("burst not scheduled: %+v", stats)
	}
	trace := NewCPUWorker(CPUConfig{Mode: "trace", Trace: []CPUTracePoint{{At: 0, Workers: 1, DutyCycle: .5}, {At: 2 * time.Millisecond, Workers: 2, DutyCycle: 1}}, Duration: 5 * time.Millisecond})
	if err := trace.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if trace.Stats().PeakWorkers != 2 {
		t.Fatalf("trace ignored: %+v", trace.Stats())
	}
}

// UT-CPU-004
func TestUTCPU004ActualRuntimeMeasured(t *testing.T) {
	worker := NewCPUWorker(CPUConfig{Mode: "constant", Workers: 1, Duration: 15 * time.Millisecond})
	before := time.Now()
	if err := worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	stats := worker.Stats()
	if stats.ActualRuntime <= 0 || stats.ActualRuntime > time.Since(before)+time.Millisecond || stats.Checksum == 0 {
		t.Fatalf("runtime or busy-loop sink missing: %+v", stats)
	}
}

// IT-CPU-001
func TestITCPU001MoreWorkersProduceMoreCPUTime(t *testing.T) {
	if runtime.GOMAXPROCS(0) < 2 {
		t.Skip("needs two logical CPUs")
	}
	run := func(n int) time.Duration {
		worker := NewCPUWorker(CPUConfig{Mode: "constant", Workers: n, Duration: 30 * time.Millisecond})
		if err := worker.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		return worker.Stats().CPUTime
	}
	one, two := run(1), run(2)
	if one <= 0 || two <= one {
		t.Fatalf("CPU pressure did not increase: one=%v two=%v", one, two)
	}
}
