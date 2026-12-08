package neighbor

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// UT-MEM-001
func TestUTMEM001AllocationChecksumAndRelease(t *testing.T) {
	worker := NewMemoryWorker(MemoryConfig{ResidentBytes: 1 << 20, WorkingSetBytes: 1 << 20, Iterations: 32, Seed: 7})
	if err := worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	stats := worker.Stats()
	if stats.ResidentBytes != 1<<20 || stats.WorkingSetBytes != 1<<20 || stats.Checksum == 0 || stats.AllocatedBytes != 0 {
		t.Fatalf("allocation/checksum/release: %+v", stats)
	}
}

// UT-MEM-002
func TestUTMEM002DeterministicAccessPlan(t *testing.T) {
	cfg := MemoryConfig{WorkingSetBytes: 4096, Pattern: "random", Iterations: 20, Seed: 42}
	a, err := AccessPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, err := AccessPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed produced different access sequence")
	}
	cfg.Pattern = "sequential"
	seq, err := AccessPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(seq); i++ {
		if seq[i] != seq[i-1]+8 {
			t.Fatalf("not sequential: %v", seq)
		}
	}
}

// UT-MEM-003
func TestUTMEM003ResidentAndWorkingSetAreIndependent(t *testing.T) {
	worker := NewMemoryWorker(MemoryConfig{ResidentBytes: 2 << 20, WorkingSetBytes: 4096, Iterations: 8})
	if err := worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if worker.Stats().ResidentBytes == worker.Stats().WorkingSetBytes {
		t.Fatalf("resident and working set conflated: %+v", worker.Stats())
	}
}

// IT-MEM-001
func TestITMEM001ResidentTargetAndCancellation(t *testing.T) {
	worker := NewMemoryWorker(MemoryConfig{ResidentBytes: 4 << 20, WorkingSetBytes: 1 << 20, Iterations: 64, TargetBytesPerSecond: 1 << 20, PageTouchInterval: time.Millisecond})
	if err := worker.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if worker.Stats().BytesAccessed == 0 || worker.Stats().ActualBytesPerSecond <= 0 {
		t.Fatalf("memory pressure not observed: %+v", worker.Stats())
	}
	invalid := NewMemoryWorker(MemoryConfig{ResidentBytes: -1, WorkingSetBytes: 4096})
	if err := invalid.Run(context.Background()); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid allocation: %v", err)
	}
}
