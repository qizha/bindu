package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"sandbox-bench/internal/calibrate"
	"sandbox-bench/internal/config"
	"sandbox-bench/internal/controller"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/guest"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/fake"
	"sandbox-bench/internal/platform/kuasar"
	"sandbox-bench/internal/report"
	"sandbox-bench/internal/workload"
)

func loadExperiment(path string) (*config.Experiment, error) {
	return loadExperimentWith(path, true)
}

func loadExperimentWith(path string, requireCalibration bool) (*config.Experiment, error) {
	if path == "" {
		return nil, errors.New("--experiment is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg, err := config.Parse(data)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.ValidateObserverAdmission(); err != nil {
		return nil, err
	}
	if !requireCalibration {
		return cfg, nil
	}
	return cfg, cfg.ValidateCalibrationFiles(os.Stat)
}

func experimentProvider(ctx context.Context, cfg *config.Experiment, state string) (platform.SandboxPlatform, error) {
	providerConfig := cfg.SandboxPlatform.Providers[cfg.SandboxPlatform.DefaultProvider]
	switch providerConfig.Type {
	case "fake":
		return fake.New(fake.Config{Capabilities: fake.FullCapabilities(), Version: platform.PlatformVersion{Provider: "fake", Version: "m1"}}), nil
	case "kuasar_sandbox":
		if state == "" {
			state = filepath.Join(".sandbox-bench", "routes")
		}
		routes, err := kuasar.NewDiskRouteStore(state)
		if err != nil {
			return nil, err
		}
		provider, err := kuasar.New(providerConfig, kuasar.NewUDSBridge(providerConfig.E2B.BridgeUDS), routes)
		if err != nil {
			return nil, err
		}
		version, err := provider.Version(ctx)
		if err != nil {
			return nil, err
		}
		if err := cfg.ValidatePlatformRelease(config.PlatformRelease{AggregateRelease: version.Release, SDKVersion: version.SDKVersion}); err != nil {
			return nil, err
		}
		return provider, nil
	default:
		return nil, fmt.Errorf("unknown provider %q", providerConfig.Type)
	}
}

func runExperimentCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	experiment := flags.String("experiment", "", "experiment YAML")
	runDir := flags.String("run-dir", "", "output directory")
	types := flags.String("types", "EXP-CORE", "comma-separated EXP-CORE,EXP-DENSITY,EXP-NEIGHBOR,EXP-XNEIGHBOR")
	state := flags.String("state", "", "persistent adapter route directory")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	cfg, err := loadExperiment(*experiment)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	ctx := context.Background()
	provider, err := experimentProvider(ctx, cfg, *state)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	guestClient := &controller.SPIGuest{Provider: provider, Timeout: time.Duration(cfg.Execution.TimeoutSeconds) * time.Second}
	runner := controller.NewRunner(provider, guestClient)
	key := calibrationKey(cfg, cfg.SandboxPlatform.Providers[cfg.SandboxPlatform.DefaultProvider])
	runner.CalibrationKey = &key
	result, runErr := runner.Run(ctx, cfg, strings.Split(*types, ","), *runDir)
	fmt.Fprintf(stdout, "run_dir=%s tasks=%d metrics=%d cleanup_errors=%d\n", result.RunDir, len(result.Results), len(result.Metrics), len(result.CleanupErrors))
	if runErr != nil {
		fmt.Fprintln(stderr, runErr)
		return 1
	}
	return 0
}

func readTaskResults(runDir string) ([]domain.TaskResult, error) {
	if runDir == "" {
		return nil, errors.New("--run is required")
	}
	file, err := os.Open(filepath.Join(runDir, "task_results.jsonl"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return domain.ReadJSONL[domain.TaskResult](file)
}

func analyzeCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("analyze", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runDir := flags.String("run", "", "run directory")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	results, err := readTaskResults(*runDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	summary := report.BuildSummary(results)
	data, err := json.MarshalIndent(summary, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(*runDir, "analysis.json"), data, 0o644)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stdout, string(data))
	return 0
}

func reportCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runDir := flags.String("run", "", "run directory")
	output := flags.String("output", "", "report output directory")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	results, err := readTaskResults(*runDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if *output == "" {
		*output = filepath.Join(*runDir, "report")
	}
	summary, err := report.Generate(results, *output, report.GenerateOptions{BootstrapSamples: 200, Seed: 42})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "report=%s core=%t neighbor=%t\n", *output, summary.Charts["core_count_latency"].Generated, summary.Charts["neighbor_type_victim_latency"].Generated)
	return 0
}

func calibrateCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("calibrate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	experiment := flags.String("experiment", "", "experiment YAML")
	output := flags.String("output", "", "calibration JSON output")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	cfg, err := loadExperimentWith(*experiment, false)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if *output == "" {
		fmt.Fprintln(stderr, "calibrate: --output is required")
		return 2
	}
	var levels, kinds []string
	for _, level := range cfg.Matrix.PressureLevels {
		if level != "L0" {
			levels = append(levels, level)
		}
	}
	for _, kind := range cfg.Matrix.NeighborProfiles {
		if kind != "idle" {
			kinds = append(kinds, kind)
		}
	}
	if len(levels) == 0 || len(kinds) == 0 {
		fmt.Fprintln(stderr, "calibrate: non-L0 levels and non-idle neighbors are required")
		return 2
	}
	providerConfig := cfg.SandboxPlatform.Providers[cfg.SandboxPlatform.DefaultProvider]
	ctx := context.Background()
	provider, err := experimentProvider(ctx, cfg, "")
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	guestClient := &controller.SPIGuest{Provider: provider, Timeout: time.Duration(cfg.Execution.TimeoutSeconds) * time.Second}
	prober := &platformCalibrationProber{provider: provider, guest: guestClient, cfg: cfg}
	key := calibrationKey(cfg, providerConfig)
	file, err := calibrate.New(prober).Run(ctx, calibrate.Request{Key: key, Levels: levels, Kinds: kinds})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := calibrate.Save(*output, file); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "calibration=%s levels=%d kinds=%d\n", *output, len(levels), len(kinds))
	return 0
}

func calibrationKey(cfg *config.Experiment, provider config.ProviderConfig) calibrate.CalibrationKey {
	cpuData, _ := os.ReadFile("/proc/cpuinfo")
	kernel, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return calibrate.CalibrationKey{HostFingerprint: fmt.Sprintf("%s|%s|%d", runtime.GOARCH, domain.ArtifactDigest(stableCPUInfo(cpuData)), runtime.GOMAXPROCS(0)), Kernel: strings.TrimSpace(string(kernel)), PlatformRelease: provider.AggregateRelease, GuestAgentVersion: cfg.Guest.AgentVersion, GuestImage: "template-bindings", Filesystem: "declared-by-template", Storage: cfg.HostObservation.StorageRoot, ProfileVersion: "v1", WorkloadVersion: string(cfg.Workload.Version), Cgroup: "v2", FrequencyPolicy: "unverified"}
}

// stableCPUInfo strips volatile /proc/cpuinfo fields (e.g. the live "cpu MHz"
// frequency) so the host fingerprint identifies the hardware, not the moment
// it was sampled.
func stableCPUInfo(data []byte) []byte {
	lines := strings.Split(string(data), "\n")
	kept := lines[:0]
	for _, line := range lines {
		field, _, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(field) {
		case "cpu MHz", "bogomips", "microcode", "apicid", "initial apicid":
			continue
		}
		kept = append(kept, line)
	}
	return []byte(strings.Join(kept, "\n"))
}

type platformCalibrationProber struct {
	provider platform.SandboxPlatform
	guest    *controller.SPIGuest
	cfg      *config.Experiment
	sequence int
}

func (p *platformCalibrationProber) Probe(ctx context.Context, request calibrate.ProbeRequest) (observation calibrate.Observation, err error) {
	timeout := time.Duration(p.cfg.Execution.TimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	contentHash := p.cfg.Workload.ContentHash
	if contentHash == "" {
		spec, builtinErr := workload.BuiltinVersion(p.cfg.Workload.ID, p.cfg.Workload.Version)
		if builtinErr != nil {
			return observation, builtinErr
		}
		contentHash = spec.InputHash
	}
	p.sequence++
	requestID := fmt.Sprintf("calibrate-%s-%d", request.Kind, p.sequence)
	spec := platform.SandboxSpec{Resources: platform.ResourceSpec{VCPUCount: p.cfg.Matrix.VCPUCounts[0], MemoryMiB: p.cfg.Guest.MemoryMiB}, Role: domain.RoleNeighbor, Timeout: timeout, Placement: platform.PlacementRequest{Mode: p.cfg.Matrix.NUMAModes[0]}, IdempotencyKey: requestID, RequestID: requestID, GuestAgentVersion: p.cfg.Guest.AgentVersion, ContentHash: contentHash}
	handle, err := p.provider.Create(ctx, spec)
	if err != nil {
		return observation, err
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), timeout)
		defer cleanupCancel()
		if cleanupErr := p.provider.Delete(cleanupCtx, handle); cleanupErr != nil {
			cleanupErr = p.provider.ForceCleanup(cleanupCtx, handle)
			if cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
			}
		}
	}()
	probe, err := p.provider.Probe(ctx, handle)
	if err != nil || !probe.TTICompleted {
		if err == nil {
			err = fmt.Errorf("probe not ready: ready=%v message=%s", probe.Ready, probe.Message)
		}
		return observation, fmt.Errorf("calibration probe failed: %w", err)
	}
	if request.Kind == "idle" {
		observation.Stable = true
		return observation, nil
	}
	cell := controller.Cell{ID: "calibrate-" + request.Kind, ExperimentType: "neighbor", VCPUCount: spec.Resources.VCPUCount, ActiveDensity: 1, NeighborProfile: request.Kind, Role: domain.RoleNeighbor, Workload: p.cfg.Workload, NeighborParameters: request.Parameters}
	neighborID, samples, err := p.guest.StartNeighbor(ctx, handle, cell)
	if err != nil {
		return observation, err
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), timeout)
		defer stopCancel()
		err = errors.Join(err, p.guest.StopNeighbor(stopCtx, handle, neighborID))
	}()
	observation.Stable = false
	for _, sample := range samples {
		if sample.Value == nil || sample.Quality != domain.QualityMeasured {
			continue
		}
		value := *sample.Value
		switch sample.MetricName {
		case "neighbor.runnable_workers":
			observation.Vector.CPUWorkers = value
		case "neighbor.cpu_duty_cycle":
			observation.Vector.CPUDutyCycle = value
		case "neighbor.resident_memory":
			observation.Vector.ResidentMemoryBytes = value
		case "neighbor.memory_working_set":
			observation.Vector.WorkingSetBytes = value
		case "neighbor.memory_bandwidth":
			observation.Vector.MemoryBytes = value
		case "neighbor.metadata_ops_per_second":
			observation.Vector.MetadataOpsPerSecond = value
		case "neighbor.file_bandwidth":
			observation.Vector.FileBytesPerSecond = value
		case "neighbor.io_queue_depth":
			observation.Vector.IOQueueDepth = value
		case "neighbor.fsync_frequency":
			observation.Vector.FsyncPerSecond = value
		default:
			continue
		}
		observation.Stable = true
	}
	observation.P95 = observation.Vector
	return observation, nil
}

func cleanCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("clean", flag.ContinueOnError)
	flags.SetOutput(stderr)
	runDir := flags.String("run", "", "run directory")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *runDir == "" || filepath.Clean(*runDir) == "/" {
		fmt.Fprintln(stderr, "clean: --run must identify a run directory")
		return 2
	}
	var removed []string
	for _, name := range []string{"tmp", "artifacts", "calibrate-work"} {
		path := filepath.Join(*runDir, name)
		if _, err := os.Stat(path); err == nil {
			if err := os.RemoveAll(path); err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			removed = append(removed, name)
		}
	}
	data, _ := json.Marshal(map[string]any{"run": *runDir, "removed": removed, "raw_results_preserved": true, "time": time.Now().UTC()})
	if err := os.WriteFile(filepath.Join(*runDir, "cleanup.json"), data, 0o644); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "cleaned=%s removed=%s raw_results_preserved=true\n", *runDir, strings.Join(removed, ","))
	return 0
}

func agentCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "neighbors-daemon" {
		if err := runNeighborDaemon(); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if len(args) >= 2 && args[0] == "neighbors" && (args[1] == "start" || args[1] == "stop" || args[1] == "status") {
		request, err := guest.ParseCLIRequest("v1", os.Getenv("SANDBOX_BENCH_AGENT_TOKEN"), args, stdin)
		if err == nil {
			err = forwardNeighborRequest(context.Background(), request, stdout)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	agent := guest.NewAgent("v1", os.Getenv("SANDBOX_BENCH_AGENT_TOKEN"))
	if err := agent.CLI(context.Background(), args, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
