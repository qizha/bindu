package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"sandbox-bench/internal/guest"
)

const defaultAgentSocketPath = "/tmp/sandbox-bench-agent.sock"

func agentSocketPath() string {
	if path := os.Getenv("SANDBOX_BENCH_AGENT_SOCK"); path != "" {
		return path
	}
	return defaultAgentSocketPath
}

func neighborDaemonClient(socketPath string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
	}}
}

func neighborDaemonHealthy(socketPath string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/v1/health", nil)
	if err != nil {
		return false
	}
	client := neighborDaemonClient(socketPath)
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	var health guest.Response
	return json.NewDecoder(response.Body).Decode(&health) == nil && health.Healthy
}

func startNeighborDaemon(socketPath string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	cmd := exec.Command(executable, "agent", "neighbors-daemon")
	cmd.Stdin = null
	cmd.Stdout = null
	cmd.Stderr = null
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		null.Close()
		return err
	}
	null.Close()
	_ = cmd.Process.Release()
	return nil
}

func ensureNeighborDaemon(socketPath string) error {
	if neighborDaemonHealthy(socketPath) {
		return nil
	}
	lockFile, err := os.OpenFile(socketPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open neighbor daemon lock: %w", err)
	}
	defer lockFile.Close()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock neighbor daemon start: %w", err)
	}
	defer func() { _ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN) }()
	if neighborDaemonHealthy(socketPath) {
		return nil
	}
	if err := startNeighborDaemon(socketPath); err != nil {
		return fmt.Errorf("start neighbor daemon: %w", err)
	}
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		if neighborDaemonHealthy(socketPath) {
			return nil
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			return fmt.Errorf("neighbor daemon did not become ready on %s", socketPath)
		}
	}
}

func forwardNeighborRequest(ctx context.Context, request guest.Request, output io.Writer) error {
	socketPath := agentSocketPath()
	if err := ensureNeighborDaemon(socketPath); err != nil {
		return err
	}
	var method, path string
	switch request.Operation {
	case guest.OperationStartNeighbor:
		method, path = http.MethodPost, "/v1/neighbors/start"
	case guest.OperationStopNeighbor:
		method, path = http.MethodPost, "/v1/neighbors/"+url.PathEscape(request.NeighborID)+"/stop"
	case guest.OperationNeighborStatus:
		method, path = http.MethodGet, "/v1/neighbors/"+url.PathEscape(request.NeighborID)+"/status"
	default:
		return fmt.Errorf("unsupported neighbor daemon operation %q", request.Operation)
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	if request.Token != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+request.Token)
	}
	client := neighborDaemonClient(socketPath)
	defer client.CloseIdleConnections()
	response, err := client.Do(httpRequest)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(response.Body)
		if text := strings.TrimSpace(string(message)); text != "" {
			return errors.New(text)
		}
		return fmt.Errorf("neighbor daemon returned %s", response.Status)
	}
	_, err = io.Copy(output, response.Body)
	return err
}

func runNeighborDaemon() error {
	socketPath := agentSocketPath()
	if neighborDaemonHealthy(socketPath) {
		return fmt.Errorf("neighbor daemon already running on %s", socketPath)
	}
	if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return err
	}
	defer os.Remove(socketPath)
	defer listener.Close()
	if err := os.Chmod(socketPath, 0o600); err != nil {
		return err
	}
	agent := guest.NewAgent("v1", os.Getenv("SANDBOX_BENCH_AGENT_TOKEN"))
	server := &http.Server{Handler: guest.DirectHTTPHandler(agent)}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	signalContext, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-signalContext.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownContext)
	}
}
