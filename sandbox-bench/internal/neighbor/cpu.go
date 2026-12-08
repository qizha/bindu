package neighbor

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

type CPUTracePoint struct {
	At        time.Duration `json:"at"`
	Workers   int           `json:"workers"`
	DutyCycle float64       `json:"duty_cycle"`
}

type CPUConfig struct {
	Mode         string          `json:"mode"`
	Workers      int             `json:"workers"`
	DutyCycle    float64         `json:"duty_cycle"`
	Period       time.Duration   `json:"period"`
	Duration     time.Duration   `json:"duration"`
	BurstWorkers int             `json:"burst_workers"`
	Trace        []CPUTracePoint `json:"trace"`
}

type CPUStats struct {
	WorkersExited int           `json:"workers_exited"`
	PeakWorkers   int           `json:"peak_workers"`
	Bursts        int           `json:"bursts"`
	ActualRuntime time.Duration `json:"actual_runtime"`
	CPUTime       time.Duration `json:"cpu_time"`
	Checksum      uint64        `json:"checksum"`
	BusyTime      time.Duration `json:"busy_time"`
}

type CPUWorker struct {
	cfg     CPUConfig
	mu      sync.RWMutex
	stats   CPUStats
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
	sink    atomic.Uint64
	busyNS  atomic.Int64
}

func NewCPUWorker(cfg CPUConfig) *CPUWorker { return &CPUWorker{cfg: cfg} }

func (w *CPUWorker) validate() error {
	if w.cfg.Workers < 0 || w.cfg.BurstWorkers < 0 {
		return fmt.Errorf("%w: negative worker count", ErrInvalidConfig)
	}
	if w.cfg.DutyCycle < 0 || w.cfg.DutyCycle > 1 || math.IsNaN(w.cfg.DutyCycle) {
		return fmt.Errorf("%w: duty_cycle outside [0,1]", ErrInvalidConfig)
	}
	switch w.cfg.Mode {
	case "constant", "duty_cycle", "burst", "trace":
	default:
		return fmt.Errorf("%w: unknown CPU mode %q", ErrInvalidConfig, w.cfg.Mode)
	}
	if w.cfg.Mode != "trace" && w.cfg.Workers == 0 && w.cfg.BurstWorkers == 0 {
		return fmt.Errorf("%w: workers required", ErrInvalidConfig)
	}
	return nil
}

func processCPUTime() time.Duration {
	var usage syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
		return 0
	}
	return time.Duration(usage.Utime.Sec)*time.Second + time.Duration(usage.Utime.Usec)*time.Microsecond + time.Duration(usage.Stime.Sec)*time.Second + time.Duration(usage.Stime.Usec)*time.Microsecond
}

func (w *CPUWorker) runOne(ctx context.Context, duty float64, period time.Duration) {
	startedCPU := processCPUTime()
	defer func() {
		w.mu.Lock()
		w.stats.CPUTime += processCPUTime() - startedCPU
		w.stats.WorkersExited++
		w.mu.Unlock()
	}()
	var state uint64 = 0x9e3779b97f4a7c15
	if period <= 0 {
		period = 10 * time.Millisecond
	}
	for {
		busyFor := time.Duration(float64(period) * duty)
		if w.cfg.Mode == "constant" {
			busyFor = period
		}
		busyStart := time.Now()
		for time.Since(busyStart) < busyFor {
			for i := 0; i < 128; i++ {
				state ^= state << 7
				state ^= state >> 9
				state += uint64(i)*0x9e3779b1 + 3
			}
			select {
			case <-ctx.Done():
				w.sink.Add(state)
				w.busyNS.Add(time.Since(busyStart).Nanoseconds())
				return
			default:
			}
		}
		w.sink.Add(state)
		w.busyNS.Add(time.Since(busyStart).Nanoseconds())
		if duty == 0 || w.cfg.Mode == "duty_cycle" {
			timer := time.NewTimer(period - busyFor)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (w *CPUWorker) launch(ctx context.Context, count int, duty float64) context.CancelFunc {
	workerCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(count)
	for i := 0; i < count; i++ {
		go func() {
			defer wg.Done()
			w.runOne(workerCtx, duty, w.cfg.Period)
		}()
	}
	go func() {
		wg.Wait()
	}()
	w.mu.Lock()
	if count > w.stats.PeakWorkers {
		w.stats.PeakWorkers = count
	}
	w.mu.Unlock()
	return func() {
		cancel()
		wg.Wait()
	}
}

func (w *CPUWorker) Start(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	w.mu.Lock()
	if w.running {
		w.mu.Unlock()
		return nil
	}
	w.running = true
	w.done = make(chan struct{})
	w.mu.Unlock()
	runCtx, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	go func() {
		defer close(w.done)
		switch w.cfg.Mode {
		case "burst":
			w.runBurst(runCtx)
		case "trace":
			w.runTrace(runCtx)
		default:
			count := w.cfg.Workers
			stop := w.launch(runCtx, count, w.cfg.DutyCycle)
			defer stop()
			<-runCtx.Done()
		}
	}()
	return nil
}

func (w *CPUWorker) runBurst(ctx context.Context) {
	period := w.cfg.Period
	if period <= 0 {
		period = 100 * time.Millisecond
	}
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		count := w.cfg.BurstWorkers
		if count == 0 {
			count = w.cfg.Workers
		}
		stop := w.launch(ctx, count, 1)
		w.mu.Lock()
		w.stats.Bursts++
		w.mu.Unlock()
		select {
		case <-ctx.Done():
			stop()
			return
		case <-ticker.C:
			stop()
		}
	}
}

func (w *CPUWorker) runTrace(ctx context.Context) {
	if len(w.cfg.Trace) == 0 {
		return
	}
	started := time.Now()
	for i, point := range w.cfg.Trace {
		if point.Workers < 0 || point.DutyCycle < 0 || point.DutyCycle > 1 {
			return
		}
		end := w.cfg.Duration - point.At
		if i+1 < len(w.cfg.Trace) {
			end = w.cfg.Trace[i+1].At - point.At
		}
		if end <= 0 {
			end = time.Millisecond
		}
		if wait := point.At - time.Since(started); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		pointCtx, cancel := context.WithCancel(ctx)
		stop := w.launch(pointCtx, point.Workers, point.DutyCycle)
		timer := time.NewTimer(end)
		select {
		case <-ctx.Done():
			timer.Stop()
			stop()
			cancel()
			return
		case <-timer.C:
			stop()
			cancel()
		}
	}
}

func (w *CPUWorker) Run(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	started := time.Now()
	runCtx := ctx
	cancel := func() {}
	if w.cfg.Duration > 0 {
		runCtx, cancel = context.WithTimeout(ctx, w.cfg.Duration)
	}
	defer cancel()
	if err := w.Start(runCtx); err != nil {
		return err
	}
	<-w.done
	w.mu.Lock()
	w.stats.ActualRuntime = time.Since(started)
	w.stats.Checksum = w.sink.Load()
	w.stats.BusyTime = time.Duration(w.busyNS.Load())
	w.mu.Unlock()
	if err := runCtx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

func (w *CPUWorker) Stop(ctx context.Context) error {
	w.mu.Lock()
	if !w.running {
		w.mu.Unlock()
		return nil
	}
	cancel, done := w.cancel, w.done
	w.mu.Unlock()
	cancel()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	w.mu.Lock()
	w.running = false
	w.stats.Checksum = w.sink.Load()
	w.stats.BusyTime = time.Duration(w.busyNS.Load())
	w.mu.Unlock()
	return nil
}

func (w *CPUWorker) Running() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.running
}

func (w *CPUWorker) Stats() CPUStats {
	w.mu.RLock()
	defer w.mu.RUnlock()
	stats := w.stats
	stats.Checksum = w.sink.Load()
	stats.BusyTime = time.Duration(w.busyNS.Load())
	return stats
}
