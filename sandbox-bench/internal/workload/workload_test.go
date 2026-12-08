package workload

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltinWorkloadDeclarations(t *testing.T) {
	for _, id := range []string{"WL-CPU-S", "WL-CPU-P", "WL-MEM", "WL-FIO-META", "WL-FIO-DATA", "WL-FSYNC", "WL-MIX"} {
		spec, err := Builtin(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if spec.Version == "" || spec.InputHash == "" || spec.CacheState == "" || spec.QualityValidator == "" || len(spec.Phases) == 0 || len(spec.Deliverables) == 0 || spec.Limits.MaxBytes == 0 || spec.Limits.MaxDuration == 0 {
			t.Fatalf("incomplete declaration %s: %+v", id, spec)
		}
	}
	if _, err := Builtin("unknown"); err == nil {
		t.Fatal("unknown workload accepted")
	}
}

func TestVictimWorkloadsQualityAndArtifacts(t *testing.T) {
	for _, id := range []string{"WL-CPU-S", "WL-CPU-P", "WL-MEM", "WL-FIO-META", "WL-FIO-DATA", "WL-FSYNC", "WL-MIX"} {
		t.Run(id, func(t *testing.T) {
			spec, _ := Builtin(id)
			spec.Limits.MaxDuration = 0
			result, err := Run(context.Background(), spec, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if !result.QualityPass || result.TELMS <= 0 || result.ArtifactHash == "" || len(result.Metrics) == 0 {
				t.Fatalf("invalid result: %+v", result)
			}
			if _, err := os.Stat(filepath.Join(result.ArtifactDir, "result.json")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestVictimDeterminismAndInputDigest(t *testing.T) {
	spec, _ := Builtin("WL-CPU-P")
	spec.Workers = 2
	a, err := Run(context.Background(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Run(context.Background(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if a.ArtifactHash != b.ArtifactHash || a.InputHash != b.InputHash {
		t.Fatalf("same input not reproducible: %+v %+v", a, b)
	}
	spec.Seed++
	c, err := Run(context.Background(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.InputHash == a.InputHash {
		t.Fatal("input digest did not change")
	}
}

func TestVictimArtifactDigestValidationAndCancellation(t *testing.T) {
	spec, _ := Builtin("WL-CPU-S")
	result, err := Run(context.Background(), spec, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(result.ArtifactDir, "result.json")
	if err := os.WriteFile(artifact, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyArtifact(artifact, result.ArtifactHash); err == nil {
		t.Fatal("tampered artifact accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, spec, t.TempDir()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}
