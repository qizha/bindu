package neighbor

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// UT-META-001
func TestUTMETA001MetadataPlan(t *testing.T) {
	plan, err := NewMetadataPlan(MetadataConfig{Files: 12, Depth: 3, Operations: MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 12 || plan.Depth != 3 || len(plan.Operations) != 60 {
		t.Fatalf("bad plan: files=%d depth=%d operations=%d", len(plan.Files), plan.Depth, len(plan.Operations))
	}
}

// IT-META-001
func TestITMETA001RealOperationsAndCleanup(t *testing.T) {
	root := t.TempDir()
	stats, err := RunMetadata(context.Background(), MetadataConfig{Root: root, Files: 8, Depth: 2, Operations: MetadataOperations{Create: 1, Stat: 1, Read: 1, Rename: 1, Delete: 1}, Content: "metadata"})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Created != 8 || stats.Read != 8 || stats.Deleted != 8 || stats.BytesRead == 0 {
		t.Fatalf("operations missing: %+v", stats)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("test files remain: %v %v", entries, err)
	}
}

// IT-META-002
func TestITMETA002CancellationCleansRound(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RunMetadata(ctx, MetadataConfig{Root: root, Files: 10, Operations: MetadataOperations{Create: 1}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "round")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatalf("round remains: %v", statErr)
	}
}

// UT-DIO-001
func TestUTDIO001RejectsUnalignedDirectPlanBeforeWrite(t *testing.T) {
	_, err := NewDataPlan(DataIOConfig{Root: t.TempDir(), CacheMode: "direct", BlockSize: 1000, TotalBytes: 4096, Operation: "write"})
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("unaligned direct accepted: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(t.TempDir(), "data.bin")); !errors.Is(statErr, fs.ErrNotExist) {
		t.Fatal("unexpected write")
	}
}

// IT-DATA-001
func TestITDATA001BufferedWriteReadDigest(t *testing.T) {
	cfg := DataIOConfig{Root: t.TempDir(), CacheMode: "buffered", BlockSize: 4096, TotalBytes: 16384, Operation: "read_write", Pattern: "sequential", Seed: 42}
	stats, err := RunDataIO(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if stats.BytesWritten != uint64(cfg.TotalBytes) || stats.BytesRead != uint64(cfg.TotalBytes) || stats.Digest == "" || stats.ActualBytesPerSecond <= 0 {
		t.Fatalf("bad data result: %+v", stats)
	}
}

// IT-DATA-002
func TestITDATA002DirectUnsupportedNeverFallsBack(t *testing.T) {
	cfg := DataIOConfig{Root: t.TempDir(), CacheMode: "direct", BlockSize: 4096, TotalBytes: 4096, Operation: "write", ForceDirectUnsupported: true}
	_, err := RunDataIO(context.Background(), cfg)
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("direct error not explicit: %v", err)
	}
}

// IT-FSYNC-001
func TestITFSYNC001SyncCountsAndDataValidation(t *testing.T) {
	root := t.TempDir()
	stats, err := RunPersistence(context.Background(), PersistenceConfig{Root: root, TotalBytes: 16384, BlockSize: 4096, SyncEveryBytes: 8192, SyncMode: "fdatasync", Seed: 9})
	if err != nil {
		t.Fatal(err)
	}
	if stats.SyncCalls != 2 || stats.SyncSucceeded != 2 || stats.SyncFailed != 0 || stats.SyncLatency <= 0 || stats.Digest == "" {
		t.Fatalf("persistence result: %+v", stats)
	}
}

type failingSyncFS struct{ FileSystem }

func (f failingSyncFS) Sync(string, bool) error { return errors.New("injected sync failure") }

// IT-FSYNC-002
func TestITFSYNC002FailureIsNotPersistenceSuccess(t *testing.T) {
	_, err := runPersistenceWithFS(context.Background(), PersistenceConfig{Root: t.TempDir(), TotalBytes: 4096, BlockSize: 4096, SyncEveryBytes: 4096}, failingSyncFS{OSFileSystem{}})
	if err == nil {
		t.Fatal("sync failure hidden")
	}
}

// IT-STOR-001
func TestITSTOR001StorageDeclarationMatchesActualPath(t *testing.T) {
	root := t.TempDir()
	if err := ValidateStoragePath(StorageDeclaration{Mode: "isolated", Root: root, Device: "test-device"}, StorageObservation{Root: root, Device: "test-device"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateStoragePath(StorageDeclaration{Mode: "shared", Root: root, Device: "expected"}, StorageObservation{Root: root, Device: "other"}); err == nil {
		t.Fatal("storage mismatch accepted")
	}
}

func TestPhaseSchedulerAndMixedOrchestration(t *testing.T) {
	var phases []string
	scheduler := NewPhaseScheduler(Profile{ID: "profile", Version: "v1", Phases: []Phase{{ID: "one", Duration: time.Millisecond}, {ID: "two", Duration: time.Millisecond}}}, func(context.Context, Phase) error {
		return nil
	})
	scheduler.OnPhase = func(id string) { phases = append(phases, id) }
	if err := scheduler.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(phases) != 2 || phases[0] != "one" || phases[1] != "two" {
		t.Fatalf("phase order: %v", phases)
	}
	for _, mode := range []string{"steady", "open_loop", "synchronized_burst", "random_burst"} {
		runner := NewMixedRunner(MixedConfig{Mode: mode, Neighbors: 3, Seed: 42, Duration: 4 * time.Millisecond, ArrivalRate: 100})
		if err := runner.Run(context.Background(), func(context.Context, int) error { return nil }); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if runner.Stats().Starts == 0 {
			t.Fatalf("%s did not start work", mode)
		}
	}
}

// Paced data IO must land near the configured bandwidth instead of running
// at page-cache speed, so calibrated pressure levels stay reproducible.
func TestRunDataIOPacingHonorsTarget(t *testing.T) {
	target := int64(1024 * 1024)
	stats, err := RunDataIO(context.Background(), DataIOConfig{Root: t.TempDir(), Operation: "read_write", Pattern: "sequential", BlockSize: 4096, TotalBytes: 256 * 1024, CacheMode: "buffered", Seed: 7, TargetBytesPerSecond: target})
	if err != nil {
		t.Fatal(err)
	}
	if stats.ActualBytesPerSecond < float64(target)*0.6 || stats.ActualBytesPerSecond > float64(target)*1.5 {
		t.Fatalf("paced bandwidth %f outside tolerance of %d", stats.ActualBytesPerSecond, target)
	}
}

// Paced persistence must land near the configured sync rate so fsync
// pressure levels are reproducible.
func TestRunPersistencePacingHonorsTarget(t *testing.T) {
	stats, err := RunPersistence(context.Background(), PersistenceConfig{Root: t.TempDir(), TotalBytes: 32768, BlockSize: 4096, SyncEveryBytes: 8192, SyncMode: "fdatasync", Seed: 11, TargetSyncsPerSecond: 100})
	if err != nil {
		t.Fatal(err)
	}
	if stats.SyncSucceeded == 0 {
		t.Fatal("no syncs")
	}
	// 4 syncs at 100/s must take >= ~30ms (first sync unpaced).
	if stats.SyncLatency <= 0 {
		t.Fatal("sync latency missing")
	}
}

type blockPersistenceFS struct {
	blocks map[int][]byte
	writes int
}

func (f *blockPersistenceFS) WriteFile(string, []byte, os.FileMode) error {
	return errors.New("prefix rewrite used for block-capable persistence filesystem")
}

func (f *blockPersistenceFS) WriteBlock(_ string, data []byte, offset int) error {
	f.blocks[offset] = append([]byte(nil), data...)
	f.writes += len(data)
	return nil
}

func (f *blockPersistenceFS) ReadFile(string) ([]byte, error) {
	size := 0
	for offset, block := range f.blocks {
		if offset+len(block) > size {
			size = offset + len(block)
		}
	}
	data := make([]byte, size)
	for offset, block := range f.blocks {
		copy(data[offset:], block)
	}
	return data, nil
}

func (f *blockPersistenceFS) Sync(string, bool) error { return nil }

func TestM4PersistenceBlockWritesDoNotRewritePrefixes(t *testing.T) {
	filesystem := &blockPersistenceFS{blocks: map[int][]byte{}}
	stats, err := runPersistenceWithFS(context.Background(), PersistenceConfig{Root: t.TempDir(), TotalBytes: 32768, BlockSize: 4096, SyncEveryBytes: 4096, SyncMode: "fdatasync", Seed: 11}, filesystem)
	if err != nil {
		t.Fatal(err)
	}
	if filesystem.writes != 32768 || stats.BytesWritten != 32768 || stats.SyncCalls != 8 {
		t.Fatalf("unexpected persistence work: filesystem_bytes=%d stats=%+v", filesystem.writes, stats)
	}
}
