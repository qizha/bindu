package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/guest"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/workload"
)

type execCapture struct {
	platform.SandboxPlatform
	request  platform.ExecRequest
	guest    guest.Request
	deadline time.Duration
}

func (p *execCapture) Execute(ctx context.Context, _ platform.SandboxHandle, request platform.ExecRequest) (platform.ExecResult, error) {
	p.request = request
	if deadline, ok := ctx.Deadline(); ok {
		p.deadline = time.Until(deadline)
	}
	for index, argument := range request.Command {
		if argument == "--request" && index+1 < len(request.Command) {
			encoded, err := base64.RawURLEncoding.DecodeString(request.Command[index+1])
			if err != nil {
				return platform.ExecResult{}, err
			}
			if err := json.Unmarshal(encoded, &p.guest); err != nil {
				return platform.ExecResult{}, err
			}
		}
	}
	payload, err := json.Marshal(guest.Response{ProtocolVersion: "v1", TaskResult: domain.TaskResult{Success: true, QualityPass: true, Valid: true}})
	return platform.ExecResult{Payload: payload}, err
}

func TestM4SPIGuestResolvesV2AndPropagates600SecondTimeout(t *testing.T) {
	capture := &execCapture{}
	client := &SPIGuest{Provider: capture, Timeout: 600 * time.Second}
	cell := Cell{Workload: config.WorkloadConfig{ID: "WL-MIX", Version: workload.VersionV2, CacheState: "hot"}}
	_, _, err := client.RunWorkload(context.Background(), platform.SandboxHandle{SandboxID: "sb"}, cell, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if capture.request.Timeout != 600*time.Second || capture.guest.TimeoutMS != 600000 {
		t.Fatalf("600s timeout did not reach execute and agent: exec=%s guest_timeout_ms=%d", capture.request.Timeout, capture.guest.TimeoutMS)
	}
	if capture.deadline < 590*time.Second || capture.deadline > 600*time.Second {
		t.Fatalf("execute context deadline = %s", capture.deadline)
	}
	resolved, err := workload.BuiltinVersion("WL-MIX", workload.VersionV2)
	if err != nil {
		t.Fatal(err)
	}
	if capture.guest.Workload.InputHash != resolved.InputHash || capture.guest.Workload.WorkingSetBytes != 256<<20 || capture.guest.Workload.DataBytes != 128<<20 || capture.guest.Workload.PersistenceBytes != 32<<20 {
		t.Fatalf("v2 spec was not resolved before guest call: %+v", capture.guest.Workload)
	}
}
