package report

import (
	"reflect"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
)

func TestM4WarmupTasksExcludedFromEverySummaryStatistic(t *testing.T) {
	base := time.Unix(100, 0).UTC()
	formal := []domain.TaskResult{
		{TaskID: "core", RunID: "formal", ExperimentType: "core", Role: domain.RoleVictim, ActiveDensity: 1, VCPUCount: 1, WorkloadID: "WL-MIX", WorkloadVersion: "v2", NeighborProfile: "idle", Success: true, QualityPass: true, Valid: true, AE2ELMS: 60000, TELMS: 59000},
		{TaskID: "density", RunID: "formal", CellID: "density-r00", ExperimentType: "density", Role: domain.RoleMeasuredWorker, ActiveDensity: 1, VCPUCount: 1, WorkloadID: "WL-MIX", WorkloadVersion: "v2", NeighborProfile: "idle", Success: true, QualityPass: true, SLOPass: true, Valid: true, SLOMS: 90000, SuccessRateMin: .99, AE2ELMS: 60000, TELMS: 59000, SubmitTime: base, AvailableTime: base.Add(time.Minute)},
		{TaskID: "idle", RunID: "formal", CellID: "idle-r00", ExperimentType: "neighbor", Role: domain.RoleVictim, ActiveDensity: 1, VCPUCount: 1, WorkloadID: "WL-MIX", WorkloadVersion: "v2", NeighborProfile: "idle", PressureLevel: "L0", Success: true, QualityPass: true, Valid: true, AE2ELMS: 60000, TELMS: 59000},
		{TaskID: "cpu", RunID: "formal", CellID: "cpu-r00", ExperimentType: "neighbor", Role: domain.RoleVictim, ActiveDensity: 1, VCPUCount: 1, WorkloadID: "WL-MIX", WorkloadVersion: "v2", NeighborProfile: "cpu", PressureLevel: "L1", Success: true, QualityPass: true, Valid: true, AE2ELMS: 66000, TELMS: 65000},
	}
	warmup := make([]domain.TaskResult, len(formal))
	for index, task := range formal {
		task.TaskID = "warmup-" + task.TaskID
		task.RunID = "warmup"
		task.WarmupRun = true
		task.AE2ELMS = 120000
		task.TELMS = 119000
		task.SLOPass = false
		warmup[index] = task
	}
	want := BuildSummary(formal)
	got := BuildSummary(append(append([]domain.TaskResult(nil), formal...), warmup...))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("warmup leaked into summary:\nwithout=%+v\nwith=%+v", want, got)
	}
}
