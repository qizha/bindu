package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/guest"
	"sandbox-bench/internal/neighbor"
)

const agentHelperMode = "SANDBOX_BENCH_AGENT_TEST_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(agentHelperMode) == "1" {
		args := os.Args[1:]
		for index, arg := range args {
			if arg == "--" {
				args = args[index+1:]
				break
			}
		}
		if len(args) == 0 || args[0] != "agent" {
			os.Exit(2)
		}
		os.Exit(run(args, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

func runAgentProcess(socketPath, token string, args ...string) ([]byte, []byte, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	commandArgs := append([]string{"-test.run=^$", "--", "agent"}, args...)
	cmd := exec.Command(executable, commandArgs...)
	cmd.Env = append(os.Environ(), agentHelperMode+"=1", "SANDBOX_BENCH_AGENT_SOCK="+socketPath, "SANDBOX_BENCH_AGENT_TOKEN="+token)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func encodedAgentRequest(t *testing.T, request guest.Request) string {
	t.Helper()
	data, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeAgentResponse(t *testing.T, data []byte) guest.Response {
	t.Helper()
	var response guest.Response
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatalf("invalid agent response %q: %v", data, err)
	}
	return response
}

func daemonPID(t *testing.T, socketPath string) int {
	t.Helper()
	conn, err := net.DialTimeout("unix", socketPath, time.Second)
	if err != nil {
		t.Fatalf("connect to persistent agent daemon: %v", err)
	}
	defer conn.Close()
	raw, err := conn.(*net.UnixConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var credentials *syscall.Ucred
	var socketErr error
	if err := raw.Control(func(fd uintptr) {
		credentials, socketErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil {
		t.Fatal(err)
	}
	if socketErr != nil {
		t.Fatal(socketErr)
	}
	if credentials == nil || credentials.Pid <= 0 {
		t.Fatalf("invalid daemon credentials: %+v", credentials)
	}
	return int(credentials.Pid)
}

func daemonCPUTime(t *testing.T, pid int) time.Duration {
	t.Helper()
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	closingParen := bytes.LastIndexByte(data, ')')
	if closingParen < 0 || closingParen+2 >= len(data) {
		t.Fatalf("invalid process stat: %q", data)
	}
	fields := strings.Fields(string(data[closingParen+2:]))
	if len(fields) < 13 {
		t.Fatalf("short process stat: %q", data)
	}
	userTicks, err := strconv.ParseUint(fields[11], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	systemTicks, err := strconv.ParseUint(fields[12], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return time.Duration(userTicks+systemTicks) * time.Second / 100
}

func TestAgentNeighborDaemonEmptyToken(t *testing.T) {
	testDir, err := os.MkdirTemp("/tmp", "agent-daemon-empty-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(testDir) })
	socketPath := testDir + "/agent.sock"
	start := guest.Request{
		ProtocolVersion: "v1",
		Operation:       guest.OperationStartNeighbor,
		IdempotencyKey:  "empty-token",
		NeighborKind:    "cpu",
		Parameters:      map[string]float64{"workers": 1},
		Profile:         neighbor.Profile{ID: "cpu-v1", Version: "v1", Phases: []neighbor.Phase{{ID: "pressure", Duration: time.Hour}}},
	}
	stdout, stderr, err := runAgentProcess(socketPath, "", "neighbors", "start", "--request", encodedAgentRequest(t, start), "--json")
	if err != nil {
		t.Fatalf("empty-token start: stdout=%s stderr=%s err=%v", stdout, stderr, err)
	}
	started := decodeAgentResponse(t, stdout)
	if started.NeighborState != "running" {
		t.Fatalf("empty-token state = %q", started.NeighborState)
	}
	pid := daemonPID(t, socketPath)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGTERM) })
	if _, stderr, err = runAgentProcess(socketPath, "", "neighbors", "stop", started.NeighborID, "--json"); err != nil {
		t.Fatalf("empty-token stop: stderr=%s err=%v", stderr, err)
	}
}

func TestAgentNeighborDaemonConcurrentAutoStart(t *testing.T) {
	testDir, err := os.MkdirTemp("/tmp", "agent-daemon-race-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(testDir) })
	socketPath := testDir + "/agent.sock"
	const token = "neighbor-daemon-race-token"
	const workers = 4

	type outcome struct {
		stdout []byte
		stderr []byte
		err    error
	}
	results := make([]outcome, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			req := guest.Request{
				ProtocolVersion: "v1",
				Operation:       guest.OperationStartNeighbor,
				IdempotencyKey:  fmt.Sprintf("parallel-%d", index),
				NeighborKind:    "cpu",
				Parameters:      map[string]float64{"workers": 1},
				Profile:         neighbor.Profile{ID: "cpu-v1", Version: "v1", Phases: []neighbor.Phase{{ID: "pressure", Duration: time.Hour}}},
			}
			out, errOut, runErr := runAgentProcess(socketPath, token, "neighbors", "start", "--request", encodedAgentRequest(t, req), "--json")
			results[index] = outcome{stdout: out, stderr: errOut, err: runErr}
		}(i)
	}
	wg.Wait()

	var daemonPIDValue int
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("parallel start %d: stdout=%s stderr=%s err=%v", i, res.stdout, res.stderr, res.err)
		}
		resp := decodeAgentResponse(t, res.stdout)
		if resp.NeighborState != "running" {
			t.Fatalf("parallel start %d state = %q", i, resp.NeighborState)
		}
	}
	daemonPIDValue = daemonPID(t, socketPath)
	t.Cleanup(func() {
		_ = syscall.Kill(daemonPIDValue, syscall.SIGTERM)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(socketPath); os.IsNotExist(err) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	aliveDaemons := 0
	for _, entry := range entries {
		pid, convErr := strconv.Atoi(entry.Name())
		if convErr != nil || pid == daemonPIDValue {
			continue
		}
		environ, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
		if readErr == nil && bytes.Contains(environ, []byte("SANDBOX_BENCH_AGENT_SOCK="+socketPath)) {
			aliveDaemons++
		}
	}
	if aliveDaemons != 0 {
		t.Fatalf("found %d orphaned daemons racing on %s", aliveDaemons, socketPath)
	}
	for i := 0; i < workers; i++ {
		_, _, _ = runAgentProcess(socketPath, token, "neighbors", "stop", fmt.Sprintf("neighbor-parallel-%d", i), "--json")
	}
}

func TestAgentNeighborDaemonSurvivesCLIProcess(t *testing.T) {
	testDir, err := os.MkdirTemp("/tmp", "agent-daemon-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(testDir) })
	socketPath := testDir + "/agent.sock"
	const token = "neighbor-daemon-test-token"
	daemonProcessID := 0
	t.Cleanup(func() {
		if daemonProcessID == 0 {
			return
		}
		_ = syscall.Kill(daemonProcessID, syscall.SIGTERM)
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(socketPath); os.IsNotExist(err) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Errorf("daemon did not remove socket during shutdown")
	})

	start := guest.Request{
		ProtocolVersion: "v1",
		Operation:       guest.OperationStartNeighbor,
		IdempotencyKey:  "cross-process",
		NeighborKind:    "cpu",
		Parameters:      map[string]float64{"workers": 1},
		Profile: neighbor.Profile{ID: "cpu-v1", Version: "v1", Phases: []neighbor.Phase{
			{ID: "pressure", Duration: time.Hour},
		}},
	}
	stdout, stderr, err := runAgentProcess(socketPath, token, "neighbors", "start", "--request", encodedAgentRequest(t, start), "--json")
	if err != nil {
		t.Fatalf("start neighbor: stdout=%s stderr=%s err=%v", stdout, stderr, err)
	}
	started := decodeAgentResponse(t, stdout)
	if started.NeighborState != "running" || started.NeighborID == "" {
		t.Fatalf("unexpected start response: %+v", started)
	}
	measured := false
	for _, sample := range started.Metrics {
		if sample.MetricName == "neighbor.cpu_duty_cycle" && sample.Quality == domain.QualityMeasured && sample.Value != nil && *sample.Value > 0 {
			measured = true
		}
	}
	if !measured {
		t.Fatalf("start response has no measured CPU pressure: %+v", started.Metrics)
	}

	daemonProcessID = daemonPID(t, socketPath)
	socketInfo, err := os.Stat(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	if socketInfo.Mode().Perm() != 0o600 {
		t.Fatalf("socket permissions = %o, want 600", socketInfo.Mode().Perm())
	}
	stdout, stderr, err = runAgentProcess(socketPath, "wrong-token", "neighbors", "stop", started.NeighborID, "--json")
	if err == nil || !strings.Contains(string(stderr), guest.ErrUnauthenticated.Error()) {
		t.Fatalf("wrong-token stop: stdout=%s stderr=%s err=%v", stdout, stderr, err)
	}
	unauthorizedStart := start
	unauthorizedStart.IdempotencyKey = "unauthorized-start"
	stdout, stderr, err = runAgentProcess(socketPath, "wrong-token", "neighbors", "start", "--request", encodedAgentRequest(t, unauthorizedStart), "--json")
	if err == nil || !strings.Contains(string(stderr), guest.ErrUnauthenticated.Error()) {
		t.Fatalf("wrong-token start: stdout=%s stderr=%s err=%v", stdout, stderr, err)
	}

	cpuBefore := daemonCPUTime(t, daemonProcessID)
	time.Sleep(300 * time.Millisecond)
	stdout, stderr, err = runAgentProcess(socketPath, token, "neighbors", "status", started.NeighborID, "--json")
	if err != nil {
		t.Fatalf("status from independent process: stdout=%s stderr=%s err=%v", stdout, stderr, err)
	}
	status := decodeAgentResponse(t, stdout)
	if status.NeighborState != "running" {
		t.Fatalf("neighbor did not survive start process: %+v", status)
	}
	cpuAfter := daemonCPUTime(t, daemonProcessID)
	if delta := cpuAfter - cpuBefore; delta <= 150*time.Millisecond {
		t.Fatalf("daemon CPU pressure delta = %s, want > 150ms", delta)
	}

	stdout, stderr, err = runAgentProcess(socketPath, token, "neighbors", "stop", started.NeighborID, "--json")
	if err != nil {
		t.Fatalf("stop neighbor: stdout=%s stderr=%s err=%v", stdout, stderr, err)
	}
	stopped := decodeAgentResponse(t, stdout)
	if stopped.NeighborState != "stopped" {
		t.Fatalf("unexpected stop response: %+v", stopped)
	}
	cpuBefore = daemonCPUTime(t, daemonProcessID)
	time.Sleep(300 * time.Millisecond)
	cpuAfter = daemonCPUTime(t, daemonProcessID)
	if delta := cpuAfter - cpuBefore; delta >= 50*time.Millisecond {
		t.Fatalf("daemon CPU delta after stop = %s, want < 50ms", delta)
	}
}
