package collect

import (
	"context"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
)

func TestGuestCollectorPSITotalsAndCPUBreakdown(t *testing.T) {
	files := map[string][]byte{
		"/proc/stat":            []byte("cpu  100 7 50 800 10 2 5 0 0 0\ncpu0 50 0 25 400 5 0 2 0 0 0\n"),
		"/proc/meminfo":         []byte("MemTotal: 1024 kB\nMemAvailable: 256 kB\nDirty: 16 kB\n"),
		"/proc/vmstat":          []byte("pgfault 123\npgmajfault 4\n"),
		"/proc/pressure/cpu":    []byte("some avg10=1.25 avg60=1.00 avg300=0.50 total=123456\nfull avg10=0.50 avg60=0.00 avg300=0.00 total=789\n"),
		"/proc/pressure/memory": []byte("some avg10=0.10 avg60=0.00 avg300=0.00 total=12\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=3\n"),
		"/proc/pressure/io":     []byte("some avg10=0.20 avg60=0.00 avg300=0.00 total=4567\nfull avg10=0.10 avg60=0.00 avg300=0.00 total=890\n"),
		"/proc/diskstats":       []byte("8 0 sda 10 0 100 5 20 0 200 8 0 0 13 0 0 0 0 0 0 0\n"),
	}
	collector := NewGuestCollector(OSReader{Root: ""})
	collector.reader = reader(files)
	collector.now = func() time.Time { return time.Unix(20, 0) }
	if err := collector.Start(context.Background(), platform.SandboxInventory{SandboxID: "sb-m8"}); err != nil {
		t.Fatal(err)
	}
	samples, err := collector.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		val   float64
		unit  string
		qual  domain.Quality
		found bool
	}
	got := map[string]entry{}
	for _, s := range samples {
		if s.Value != nil {
			got[s.MetricName] = entry{val: *s.Value, unit: s.Unit, qual: s.Quality, found: true}
		} else {
			got[s.MetricName] = entry{qual: s.Quality, found: true}
		}
	}
	want := map[string]entry{
		"guest.psi_cpu_some_total_us":    {val: 123456, unit: "us", qual: domain.QualityMeasured},
		"guest.psi_cpu_full_total_us":    {val: 789, unit: "us", qual: domain.QualityMeasured},
		"guest.psi_io_some_total_us":     {val: 4567, unit: "us", qual: domain.QualityMeasured},
		"guest.psi_io_full_total_us":     {val: 890, unit: "us", qual: domain.QualityMeasured},
		"guest.psi_memory_some_total_us": {val: 12, unit: "us", qual: domain.QualityMeasured},
		"guest.psi_memory_full_total_us": {val: 3, unit: "us", qual: domain.QualityMeasured},
		"guest.cpu_user_ticks":           {val: 107, unit: "ticks", qual: domain.QualityMeasured},
		"guest.cpu_system_ticks":         {val: 57, unit: "ticks", qual: domain.QualityMeasured},
		"guest.cpu_iowait_ticks":         {val: 10, unit: "ticks", qual: domain.QualityMeasured},
	}
	for name, w := range want {
		g, ok := got[name]
		if !ok || !g.found {
			t.Fatalf("missing metric %s in %+v", name, got)
		}
		if g.qual != domain.QualityMeasured || g.val != w.val || g.unit != w.unit {
			t.Fatalf("metric %s = %+v, want %+v", name, g, w)
		}
	}

	// Missing pressure file must mark both avg10 and total unavailable, never zero.
	delete(files, "/proc/pressure/io")
	samples, err = collector.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	unavail := map[string]bool{}
	for _, s := range samples {
		if s.Quality == domain.QualityUnavailable {
			unavail[s.MetricName] = true
		}
	}
	for _, name := range []string{"guest.psi_io_some_avg10", "guest.psi_io_some_total_us", "guest.psi_io_full_total_us"} {
		if !unavail[name] {
			t.Fatalf("expected %s unavailable when /proc/pressure/io missing", name)
		}
	}
}
