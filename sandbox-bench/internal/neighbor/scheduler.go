package neighbor

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"time"
)

type WorkerFactory func(context.Context, Phase) error

type Phase struct {
	ID       string         `json:"id"`
	Duration time.Duration  `json:"duration"`
	Workers  map[string]any `json:"workers,omitempty"`
}

type Profile struct {
	ID      string  `json:"profile_id"`
	Version string  `json:"version"`
	Seed    int64   `json:"seed"`
	Phases  []Phase `json:"phases"`
}

type PhaseScheduler struct {
	profile Profile
	run     WorkerFactory
	OnPhase func(string)
}

func NewPhaseScheduler(profile Profile, run WorkerFactory) *PhaseScheduler {
	return &PhaseScheduler{profile: profile, run: run}
}

func (s *PhaseScheduler) Run(ctx context.Context) error {
	if s.profile.ID == "" || s.profile.Version == "" || s.run == nil {
		return fmt.Errorf("%w: profile ID, version and runner required", ErrInvalidConfig)
	}
	for _, phase := range s.profile.Phases {
		if phase.ID == "" || phase.Duration < 0 {
			return fmt.Errorf("%w: invalid phase", ErrInvalidConfig)
		}
		if s.OnPhase != nil {
			s.OnPhase(phase.ID)
		}
		phaseCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- s.run(phaseCtx, phase) }()
		var timer <-chan time.Time
		if phase.Duration > 0 {
			t := time.NewTimer(phase.Duration)
			defer t.Stop()
			timer = t.C
		}
		select {
		case <-ctx.Done():
			cancel()
			<-done
			return ctx.Err()
		case err := <-done:
			cancel()
			if err != nil {
				return err
			}
		case <-timer:
			cancel()
			if err := <-done; err != nil && err != context.Canceled {
				return err
			}
		}
	}
	return nil
}

type MixedConfig struct {
	Mode              string        `json:"mode"`
	Neighbors         int           `json:"neighbors"`
	Duration          time.Duration `json:"duration"`
	ArrivalRate       float64       `json:"arrival_rate"`
	BurstInterval     time.Duration `json:"burst_interval"`
	Seed              int64         `json:"seed"`
	Fraction          float64       `json:"fraction"`
	FractionSemantics string        `json:"fraction_semantics"`
}

type MixedStats struct {
	Starts int `json:"starts"`
	Bursts int `json:"bursts"`
}

type MixedRunner struct {
	cfg   MixedConfig
	stats MixedStats
}

func NewMixedRunner(cfg MixedConfig) *MixedRunner { return &MixedRunner{cfg: cfg} }
func (r *MixedRunner) Stats() MixedStats          { return r.stats }

func (r *MixedRunner) Run(ctx context.Context, start func(context.Context, int) error) error {
	if r.cfg.Neighbors <= 0 || start == nil || r.cfg.Fraction < 0 || r.cfg.Fraction > 1 {
		return fmt.Errorf("%w: mixed neighbors or fraction", ErrInvalidConfig)
	}
	if r.cfg.Duration <= 0 {
		r.cfg.Duration = time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, r.cfg.Duration)
	defer cancel()
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	launch := func(id int) {
		r.stats.Starts++
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := start(ctx, id); err != nil && err != context.Canceled && err != context.DeadlineExceeded {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
			}
		}()
	}
	launchAll := func() {
		for i := 0; i < r.cfg.Neighbors; i++ {
			launch(i)
		}
	}
	switch r.cfg.Mode {
	case "steady":
		launchAll()
		<-ctx.Done()
	case "open_loop":
		if r.cfg.ArrivalRate <= 0 {
			return fmt.Errorf("%w: open-loop arrival rate", ErrInvalidConfig)
		}
		ticker := time.NewTicker(time.Duration(float64(time.Second) / r.cfg.ArrivalRate))
		defer ticker.Stop()
		next := 0
		launch(next % r.cfg.Neighbors)
		next++
		for {
			select {
			case <-ctx.Done():
				wg.Wait()
				return firstErr
			case <-ticker.C:
				launch(next % r.cfg.Neighbors)
				next++
			}
		}
	case "synchronized_burst":
		interval := r.cfg.BurstInterval
		if interval <= 0 {
			interval = r.cfg.Duration / 2
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			launchAll()
			r.stats.Bursts++
			select {
			case <-ctx.Done():
				wg.Wait()
				return firstErr
			case <-ticker.C:
			}
		}
	case "random_burst":
		rng := rand.New(rand.NewSource(r.cfg.Seed))
		for {
			delay := time.Duration(rng.Int63n(int64(r.cfg.Duration/2) + 1))
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				wg.Wait()
				return firstErr
			case <-timer.C:
			}
			launch(rng.Intn(r.cfg.Neighbors))
			r.stats.Bursts++
		}
	default:
		return fmt.Errorf("%w: mixed mode %q", ErrInvalidConfig, r.cfg.Mode)
	}
	wg.Wait()
	return firstErr
}
