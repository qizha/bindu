package analyze

import (
	"math"
	"reflect"
	"testing"

	"sandbox-bench/internal/domain"
)

func closeEnough(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// UT-STAT-001
func TestUTSTAT001Percentiles(t *testing.T) {
	p50, err := Percentile([]float64{4, 1, 3, 2}, .50)
	if err != nil {
		t.Fatal(err)
	}
	p95, err := Percentile([]float64{4, 1, 3, 2}, .95)
	if err != nil {
		t.Fatal(err)
	}
	if !closeEnough(p50, 2.5) || !closeEnough(p95, 3.85) {
		t.Fatalf("P50=%v P95=%v", p50, p95)
	}
}

// UT-STAT-002
func TestUTSTAT002BootstrapReproducible(t *testing.T) {
	values := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	a, err := BootstrapCI(values, .95, .95, 500, 42)
	if err != nil {
		t.Fatal(err)
	}
	b, err := BootstrapCI(values, .95, .95, 500, 42)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) || a.Lower > a.Upper || a.Samples != 500 {
		t.Fatalf("not reproducible: %+v %+v", a, b)
	}
	c, _ := BootstrapCI(values, .95, .95, 500, 43)
	if reflect.DeepEqual(a, c) {
		t.Fatal("seed had no effect")
	}
}

// UT-STAT-003
func TestUTSTAT003P99SampleGate(t *testing.T) {
	values := make([]float64, 99)
	for i := range values {
		values[i] = float64(i)
	}
	if got := FormalP99(values, 100); got.Available {
		t.Fatalf("formal P99 emitted: %+v", got)
	}
	values = append(values, 99)
	if got := FormalP99(values, 100); !got.Available || got.N != 100 {
		t.Fatalf("valid P99 withheld: %+v", got)
	}
}

func task(id string, success, quality, slo bool, role domain.TaskRole) domain.TaskResult {
	return domain.TaskResult{TaskID: id, Success: success, QualityPass: quality, SLOPass: slo, Role: role, AE2ELMS: 10}
}

// UT-STAT-004
func TestUTSTAT004Goodput(t *testing.T) {
	tasks := []domain.TaskResult{task("good", true, true, true, domain.RoleMeasuredWorker), task("quality", true, false, true, domain.RoleMeasuredWorker), task("failed", false, true, true, domain.RoleMeasuredWorker), task("slow", true, true, false, domain.RoleMeasuredWorker), task("timeout", false, false, false, domain.RoleMeasuredWorker)}
	got, err := SLOGoodput(tasks, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got.SLOSuccess != 1 || got.TasksPerSecond != .1 || got.Submitted != 5 {
		t.Fatalf("%+v", got)
	}
	if _, err := SLOGoodput(tasks, 0); err == nil {
		t.Fatal("zero measurement window accepted")
	}
}

// UT-STAT-005
func TestUTSTAT005EffectiveDensity(t *testing.T) {
	points := []DensityPoint{{D: 1, SuccessRate: 1, P95: 80, Stable: true}, {D: 2, SuccessRate: .99, P95: 90, Stable: true}, {D: 4, SuccessRate: .99, P95: 90, Stable: false}, {D: 8, SuccessRate: .80, P95: 90, Stable: true}, {D: 3, SuccessRate: .99, P95: 90, Stable: true}}
	got, ok := EffectiveDensity(points, .99, 100)
	if !ok || got != 3 {
		t.Fatalf("D_SLO=%d %v", got, ok)
	}
}

// UT-STAT-006
func TestUTSTAT006Speedups(t *testing.T) {
	got := Speedup(Baseline{AE2ELMS: 100, TELMS: 40}, Measurement{VCPUCount: 4, AE2ELMS: 50, TELMS: 20})
	if got.S != 2 || got.E != .5 || got.ToolSpeedup != 2 {
		t.Fatalf("%+v", got)
	}
}

// UT-STAT-007
func TestUTSTAT007NUMADegradationVerifiedLocalOnly(t *testing.T) {
	base := domain.TaskResult{NUMAModeActual: "local", NUMAVerification: "guest_memory_verified", AE2ELMS: 100, Success: true, QualityPass: true}
	remote := domain.TaskResult{NUMAModeActual: "remote", NUMAVerification: "guest_memory_verified", AE2ELMS: 125, Success: true, QualityPass: true}
	unverified := domain.TaskResult{NUMAModeActual: "local", NUMAVerification: "unverified", AE2ELMS: 1, Success: true, QualityPass: true}
	got, err := NUMADegradation([]domain.TaskResult{unverified, base, remote}, "remote")
	if err != nil {
		t.Fatal(err)
	}
	if got.BaselineP95 != 100 || got.TestP95 != 125 || !closeEnough(got.Ratio, .25) {
		t.Fatalf("%+v", got)
	}
	if _, err := NUMADegradation([]domain.TaskResult{unverified, remote}, "remote"); err == nil {
		t.Fatal("unverified baseline accepted")
	}
}

// UT-STAT-008
func TestUTSTAT008NeighborDegradation(t *testing.T) {
	got, err := NeighborDegradation([]domain.TaskResult{{NeighborProfile: "idle", AE2ELMS: 100, Success: true, QualityPass: true}, {NeighborProfile: "cpu", AE2ELMS: 150, Success: true, QualityPass: true}}, "cpu")
	if err != nil || !closeEnough(got.Ratio, .5) || got.BaselineP95 != 100 {
		t.Fatalf("%+v %v", got, err)
	}
}

// UT-STAT-009
func TestUTSTAT009PlatformComparison(t *testing.T) {
	a := PlatformResult{Name: "a", WorkloadID: "WL", WorkloadVersion: "v1", QualityValidator: "q1", SLOMS: 100}
	one, err := ComparePlatforms([]PlatformResult{a})
	if err != nil || one.Status != "unresolved_requires_second_platform" {
		t.Fatalf("%+v %v", one, err)
	}
	b := a
	b.Name = "b"
	b.WorkloadVersion = "v2"
	if _, err := ComparePlatforms([]PlatformResult{a, b}); err == nil {
		t.Fatal("incomparable platforms ranked")
	}
	b = a
	b.Name = "b"
	two, err := ComparePlatforms([]PlatformResult{a, b})
	if err != nil || two.Status != "comparable" {
		t.Fatalf("%+v %v", two, err)
	}
}
