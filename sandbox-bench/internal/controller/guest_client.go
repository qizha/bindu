package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/guest"
	"sandbox-bench/internal/neighbor"
	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/workload"
)

type SPIGuest struct {
	Provider platform.SandboxPlatform
	Timeout  time.Duration
}

func (g *SPIGuest) call(ctx context.Context, handle platform.SandboxHandle, request guest.Request) (guest.Response, error) {
	request.ProtocolVersion = "v1"
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining < timeout {
			timeout = remaining
		}
	}
	if timeout <= 0 {
		return guest.Response{}, context.DeadlineExceeded
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	request.TimeoutMS = timeout.Milliseconds()
	result, err := g.Provider.Execute(callCtx, handle, platform.ExecRequest{Command: guest.PlatformExecCommand(request), Timeout: timeout, IdempotencyKey: request.IdempotencyKey})
	if err != nil {
		return guest.Response{}, err
	}
	if result.ExitCode != 0 {
		return guest.Response{}, fmt.Errorf("guest command exit %d: %s", result.ExitCode, result.Stderr)
	}
	payload := result.Payload
	if len(payload) == 0 {
		payload = []byte(result.Stdout)
	}
	var response guest.Response
	if err := json.Unmarshal(payload, &response); err != nil {
		return guest.Response{}, errors.New("invalid guest JSON response")
	}
	if response.ProtocolVersion != request.ProtocolVersion {
		return guest.Response{}, guest.ErrProtocolMismatch
	}
	return response, nil
}

func (g *SPIGuest) RunWorkload(ctx context.Context, handle platform.SandboxHandle, cell Cell, taskID string) (domain.TaskResult, []domain.MetricSample, error) {
	spec, err := workload.BuiltinVersion(cell.Workload.ID, cell.Workload.Version)
	if err != nil {
		return domain.TaskResult{}, nil, err
	}
	spec.CacheState = cell.Workload.CacheState
	response, err := g.call(ctx, handle, guest.Request{Operation: guest.OperationRunWorkload, IdempotencyKey: taskID, Workload: spec})
	return response.TaskResult, response.Metrics, err
}

func (g *SPIGuest) StartNeighbor(ctx context.Context, handle platform.SandboxHandle, cell Cell) (string, []domain.MetricSample, error) {
	id, _, samples, err := g.StartNeighborWithState(ctx, handle, cell)
	return id, samples, err
}

func (g *SPIGuest) StartNeighborWithState(ctx context.Context, handle platform.SandboxHandle, cell Cell) (string, string, []domain.MetricSample, error) {
	response, err := g.call(ctx, handle, guest.Request{Operation: guest.OperationStartNeighbor, IdempotencyKey: cell.ID, NeighborKind: cell.NeighborKind(), Parameters: cell.NeighborParameters, Components: cell.NeighborComponents, Profile: neighbor.Profile{ID: cell.NeighborProfile, Version: "v1", Seed: int64(cell.VCPUCount), Phases: []neighbor.Phase{{ID: "pressure", Duration: g.Timeout}}}})
	return response.NeighborID, response.NeighborState, response.Metrics, err
}

func (g *SPIGuest) StopNeighbor(ctx context.Context, handle platform.SandboxHandle, id string) error {
	_, err := g.call(ctx, handle, guest.Request{Operation: guest.OperationStopNeighbor, IdempotencyKey: "stop-" + id, NeighborID: id})
	return err
}

func (c Cell) NeighborKind() string {
	if c.NeighborProfile == "mixed" {
		return "mixed"
	}
	return c.NeighborProfile
}
