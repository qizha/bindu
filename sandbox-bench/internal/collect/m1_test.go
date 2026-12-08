package collect

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
)

func TestGuestCollectorParsesProcAndPressure(t *testing.T) {
	files := map[string][]byte{
		"/proc/stat":               []byte("cpu  100 0 50 800 10 0 5 0 0 0\ncpu0 50 0 25 400 5 0 2 0 0 0\n"),
		"/proc/meminfo":            []byte("MemTotal: 1024 kB\nMemAvailable: 256 kB\nDirty: 16 kB\n"),
		"/proc/vmstat":             []byte("pgfault 123\npgmajfault 4\n"),
		"/proc/pressure/cpu":       []byte("some avg10=1.25 avg60=1.00 avg300=0.50 total=99\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"),
		"/proc/pressure/memory":    []byte("some avg10=0.10 avg60=0.00 avg300=0.00 total=2\n"),
		"/proc/pressure/io":        []byte("some avg10=0.20 avg60=0.00 avg300=0.00 total=3\n"),
		"/proc/diskstats":          []byte("8 0 sda 10 0 100 5 20 0 200 8 0 0 13 0 0 0 0 0 0 0\n"),
		"/proc/pressure/unrelated": []byte("ignored"),
	}
	collector := NewGuestCollector(OSReader{Root: ""})
	collector.reader = reader(files)
	collector.now = func() time.Time { return time.Unix(10, 0) }
	if err := collector.Start(context.Background(), platform.SandboxInventory{SandboxID: "sb", Trusted: false}); err != nil {
		t.Fatal(err)
	}
	samples, err := collector.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]float64{}
	for _, sample := range samples {
		if sample.Source != "guest.proc" || sample.Quality != domain.QualityMeasured || sample.SandboxID != "sb" {
			t.Fatalf("sample identity: %+v", sample)
		}
		if sample.Value != nil {
			values[sample.MetricName] = *sample.Value
		}
	}
	if values["guest.mem_total_kib"] != 1024 || values["guest.psi_cpu_some_avg10"] != 1.25 || values["guest.disk.sda.reads"] != 10 {
		t.Fatalf("guest fields missing: %+v", values)
	}
}

func TestCollectorMissingGuestFieldsAndCgroupPressure(t *testing.T) {
	guest := NewGuestCollector(reader(map[string][]byte{"/proc/stat": []byte("cpu 1 2 3 4 5 6 7 8 9 10\n")}))
	if err := guest.Start(context.Background(), platform.SandboxInventory{SandboxID: "sb"}); err != nil {
		t.Fatal(err)
	}
	samples, err := guest.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	foundUnavailable := false
	for _, sample := range samples {
		if sample.MetricName == "guest.mem_total_kib" && sample.Value == nil && sample.Quality == domain.QualityUnavailable {
			foundUnavailable = true
		}
	}
	if !foundUnavailable {
		t.Fatalf("missing guest field not represented: %+v", samples)
	}
	cgroup, err := ReadCgroupV2(reader(map[string][]byte{
		"/cg/cpu.stat":       []byte("usage_usec 10\n"),
		"/cg/memory.current": []byte("4096\n"),
		"/cg/cpu.pressure":   []byte("some avg10=2.5 avg60=2 avg300=1 total=10\n"),
		"/cg/io.stat":        []byte("8:0 rbytes=100 wbytes=200 rios=1 wios=2\n"),
	}), "/cg")
	if err != nil {
		t.Fatal(err)
	}
	if cgroup.Metrics["cpu.pressure.some.avg10"].Value == nil || cgroup.Metrics["io.8:0.wbytes"].Value == nil {
		t.Fatalf("cgroup extended fields missing: %+v", cgroup.Metrics)
	}
}

func TestProcCollectorTrustedMappingAndTerminated(t *testing.T) {
	collector := NewProcCollector(reader(map[string][]byte{}))
	if err := collector.Start(context.Background(), platform.SandboxInventory{SandboxID: "sb", Trusted: false}); err != nil {
		t.Fatal(err)
	}
	samples, err := collector.Snapshot(context.Background())
	if err != nil || len(samples) != 3 {
		t.Fatalf("untrusted mapping: %+v %v", samples, err)
	}
	for _, sample := range samples {
		if sample.Value != nil || sample.Quality != domain.QualityUnavailable {
			t.Fatalf("fabricated process metric: %+v", sample)
		}
	}
	terminated := NewProcCollector(ReaderFunc(func(string) ([]byte, error) { return nil, fs.ErrNotExist }))
	if err := terminated.Start(context.Background(), platform.SandboxInventory{SandboxID: "sb", Trusted: true, PID: []int{1}, TIDs: []int{1}}); err != nil {
		t.Fatal(err)
	}
	samples, err = terminated.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) == 0 || !strings.Contains(samples[0].Error, "terminated") {
		t.Fatalf("termination not preserved: %+v", samples)
	}
}

func TestCollectorFailureValidityAndOverhead(t *testing.T) {
	run := RunValidity{CoreCollector: true}
	run.Observe("proc", errors.New("crashed"), true)
	run.Observe("pmu", errors.New("unsupported"), false)
	if run.Valid || !run.Degraded || len(run.Gaps) != 2 {
		t.Fatalf("failure classification: %+v", run)
	}
	overhead := CollectionOverhead(120*time.Millisecond, 150*time.Millisecond)
	if overhead.Percent <= 0 || overhead.Conclusion == "" {
		t.Fatalf("overhead not reported: %+v", overhead)
	}
}
