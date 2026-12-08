package collect

import (
	"io/fs"
	"reflect"
	"testing"

	"sandbox-bench/internal/domain"
)

const fixtures = "../../tests/fixtures/"

func reader(files map[string][]byte) ReaderFunc {
	return func(path string) ([]byte, error) {
		data, ok := files[path]
		if !ok {
			return nil, fs.ErrNotExist
		}
		return data, nil
	}
}

// UT-COL-001
func TestUTCOL001ProcfsFixture(t *testing.T) {
	r := OSReader{Root: fixtures + "proc/dual_numa"}
	got, err := ReadProcess(r, "4242", "4247")
	if err != nil {
		t.Fatal(err)
	}
	if got.PID != 4242 || got.TID != 4247 || got.Threads != 3 || got.UTime != 120 || got.STime != 30 || got.RSSPages != 2048 || got.MinorFaults != 12 || got.MajorFaults != 2 {
		t.Fatalf("%+v", got)
	}
	if !reflect.DeepEqual(got.CPUsAllowed, []int{2, 3, 4, 5}) || !reflect.DeepEqual(got.MemsAllowed, []int{0}) {
		t.Fatalf("masks %+v", got)
	}
}

// UT-COL-002
func TestUTCOL002ProcessExitAndPermissionNoZero(t *testing.T) {
	for _, injected := range []error{fs.ErrNotExist, fs.ErrPermission} {
		r := ReaderFunc(func(string) ([]byte, error) { return nil, injected })
		got, err := ReadProcess(r, "1", "1")
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Metrics) == 0 || got.Metrics[0].Value != nil || got.Metrics[0].Quality != domain.QualityUnavailable {
			t.Fatalf("%v: %+v", injected, got)
		}
	}
	r := reader(map[string][]byte{"/proc/1/status": {}, "/proc/1/task/1/status": {}, "/proc/1/task/1/stat": {}})
	if _, err := ReadProcess(r, "1", "1"); err == nil {
		t.Fatal("empty files accepted")
	}
}

// UT-COL-003
func TestUTCOL003CgroupMissingField(t *testing.T) {
	got, err := ReadCgroupV2(OSReader{Root: fixtures + "cgroup/missing"}, "")
	if err != nil {
		t.Fatal(err)
	}
	usage := got.Metrics["cpu.usage_usec"]
	if usage.Value == nil || *usage.Value != 123456 {
		t.Fatalf("present field lost: %+v", usage)
	}
	memory := got.Metrics["memory.current"]
	if memory.Value != nil || memory.Quality != domain.QualityUnavailable {
		t.Fatalf("missing field became zero: %+v", memory)
	}
}

// UT-COL-004
func TestUTCOL004NUMAMapsPagesOnly(t *testing.T) {
	r := OSReader{Root: fixtures + "proc/dual_numa"}
	pages, err := ParseNUMAMaps(r, "numa_maps_remote")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pages, map[int]uint64{0: 16, 1: 240}) {
		t.Fatalf("%+v", pages)
	}
}

func TestCgroupCompleteAndCpusetParsing(t *testing.T) {
	got, err := ReadCgroupV2(OSReader{Root: fixtures + "cgroup/complete"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.CPUSetCPUs != "2-5" || got.CPUSetMEMs != "0" {
		t.Fatalf("%+v", got)
	}
	throttled := got.Metrics["cpu.throttled_usec"]
	if throttled.Value == nil || *throttled.Value != 700 {
		t.Fatalf("%+v", throttled)
	}
}

// UT-COL-005
func TestUTCOL005PMUUnsupported(t *testing.T) {
	metric := NewUnavailableMetric("pmu.cycles", domain.QualityUnsupported, "virtual PMU not exposed")
	if metric.Value != nil || metric.Quality != domain.QualityUnsupported || metric.Error == "" {
		t.Fatalf("%+v", metric)
	}
}

// UT-COL-006
func TestUTCOL006NUMAEvidenceCombination(t *testing.T) {
	base := NUMAEvidenceInput{RequestedMode: "remote", DeclaredCPUNodes: []int{0}, DeclaredMemoryNodes: []int{1}, ProcessCPUNodes: []int{0}, ProcessMemoryNodes: []int{1}, CgroupCPUNodes: []int{0}, GuestPages: map[int]uint64{1: 256}}
	if got := VerifyNUMAEvidence(base); got.Verification != domain.NUMAVerificationGuestMemoryVerified || got.ActualMode != "remote" {
		t.Fatalf("%+v", got)
	}
	mismatch := base
	mismatch.GuestPages = map[int]uint64{0: 256}
	if got := VerifyNUMAEvidence(mismatch); got.Verification == domain.NUMAVerificationGuestMemoryVerified || got.ActualMode != "unverified" {
		t.Fatalf("bad evidence verified: %+v", got)
	}
	spread := base
	spread.RequestedMode = "spread"
	spread.DeclaredCPUNodes = []int{0, 1}
	spread.DeclaredMemoryNodes = []int{0, 1}
	spread.ProcessCPUNodes = []int{0, 1}
	spread.ProcessMemoryNodes = []int{0, 1}
	spread.CgroupCPUNodes = []int{0, 1}
	spread.GuestPages = map[int]uint64{0: 128, 1: 128}
	if got := VerifyNUMAEvidence(spread); got.Verification != domain.NUMAVerificationGuestMemoryVerified {
		t.Fatalf("%+v", got)
	}
}
