package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"sandbox-bench/internal/platform"
	"sandbox-bench/internal/platform/kuasar"
)

type BridgeOperation struct{ Operation, Domain, SandboxID string }
type bridgeSandbox struct {
	response kuasar.BridgeResponse
	domain   string
}
type Bridge struct {
	mu              sync.Mutex
	domains         map[string]bool
	sandboxes       map[string]map[string]*bridgeSandbox
	operations      []BridgeOperation
	next            int
	execPayload     json.RawMessage
	crashed         bool
	observerTrusted bool
	platformError   string
	actualNUMA      map[string]string
}

func NewBridge(domains []string) *Bridge {
	b := &Bridge{domains: map[string]bool{}, sandboxes: map[string]map[string]*bridgeSandbox{}, observerTrusted: true, actualNUMA: map[string]string{}}
	for _, d := range domains {
		b.domains[d] = true
		b.sandboxes[d] = map[string]*bridgeSandbox{}
	}
	return b
}
func (b *Bridge) check(domain string) error {
	if b.crashed {
		return errors.New("bridge process unavailable")
	}
	if b.platformError != "" {
		return errors.New(b.platformError)
	}
	if !b.domains[domain] {
		return errors.New("placement domain unknown")
	}
	return nil
}
func (b *Bridge) record(op, domain, id string) {
	b.operations = append(b.operations, BridgeOperation{Operation: op, Domain: domain, SandboxID: id})
}
func (b *Bridge) Health(ctx context.Context, domain string) (kuasar.BridgeHealth, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("health", domain, "")
	if err := b.check(domain); err != nil {
		return kuasar.BridgeHealth{}, err
	}
	actual := b.actualNUMA[domain]
	if actual == "" {
		actual = domain
	}
	return kuasar.BridgeHealth{ProtocolVersion: kuasar.BridgeProtocolVersion, ActualNUMAMode: actual}, nil
}
func (b *Bridge) Version(ctx context.Context) (platform.PlatformVersion, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("version", "", "")
	if b.crashed {
		return platform.PlatformVersion{}, errors.New("bridge process unavailable")
	}
	return platform.PlatformVersion{Version: "bridge-v1", Release: "release-v1", SDKVersion: "1.2.3"}, nil
}
func (b *Bridge) Create(ctx context.Context, req kuasar.BridgeRequest) (kuasar.BridgeResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("create", req.PlacementDomainID, "")
	if err := b.check(req.PlacementDomainID); err != nil {
		return kuasar.BridgeResponse{}, err
	}
	if req.TemplateID == "" {
		return kuasar.BridgeResponse{}, errors.New("template required")
	}
	b.next++
	id := fmt.Sprintf("kuasar-%04d", b.next)
	actual := b.actualNUMA[req.PlacementDomainID]
	if actual == "" {
		actual = req.PlacementDomainID
	}
	resp := kuasar.BridgeResponse{SandboxID: id, ExecutionID: fmt.Sprintf("e2b-exec-%04d", b.next), TemplateID: req.TemplateID, State: "created", ActualNUMAMode: actual, NodeID: "fake-node", ObserverTrusted: b.observerTrusted, PID: []int{2000}, TIDs: []int{2000, 2001}, CgroupPath: "/kuasar.slice"}
	b.sandboxes[req.PlacementDomainID][id] = &bridgeSandbox{response: resp, domain: req.PlacementDomainID}
	return resp, nil
}
func (b *Bridge) get(domain, id string) (*bridgeSandbox, error) {
	domainSandboxes := b.sandboxes[domain]
	s := domainSandboxes[id]
	if s == nil {
		return nil, errors.New("sandbox not visible in requested domain")
	}
	return s, nil
}
func (b *Bridge) Exec(ctx context.Context, req kuasar.BridgeRequest) (kuasar.BridgeResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("exec", req.PlacementDomainID, req.SandboxID)
	if err := b.check(req.PlacementDomainID); err != nil {
		return kuasar.BridgeResponse{}, err
	}
	s, err := b.get(req.PlacementDomainID, req.SandboxID)
	if err != nil {
		return kuasar.BridgeResponse{}, err
	}
	if s.response.State == "paused" {
		return kuasar.BridgeResponse{}, errors.New("sandbox paused")
	}
	payload := b.execPayload
	if len(payload) == 0 {
		payload = json.RawMessage(`{"ready":true,"duration_ms":1}`)
	}
	resp := s.response
	resp.ExitCode = 0
	resp.DurationMS = 1
	resp.Payload = payload
	return resp, nil
}
func (b *Bridge) Info(ctx context.Context, req kuasar.BridgeRequest) (kuasar.BridgeResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("info", req.PlacementDomainID, req.SandboxID)
	if err := b.check(req.PlacementDomainID); err != nil {
		return kuasar.BridgeResponse{}, err
	}
	s, err := b.get(req.PlacementDomainID, req.SandboxID)
	if err != nil {
		return kuasar.BridgeResponse{}, err
	}
	s.response.ActualNUMAMode = b.actualNUMA[req.PlacementDomainID]
	if s.response.ActualNUMAMode == "" {
		s.response.ActualNUMAMode = req.PlacementDomainID
	}
	s.response.ObserverTrusted = b.observerTrusted
	return s.response, nil
}
func (b *Bridge) Pause(ctx context.Context, req kuasar.BridgeRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("pause", req.PlacementDomainID, req.SandboxID)
	if err := b.check(req.PlacementDomainID); err != nil {
		return err
	}
	s, err := b.get(req.PlacementDomainID, req.SandboxID)
	if err == nil {
		s.response.State = "paused"
	}
	return err
}
func (b *Bridge) ConnectResume(ctx context.Context, req kuasar.BridgeRequest) (kuasar.BridgeResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("connect_resume", req.PlacementDomainID, req.SandboxID)
	if err := b.check(req.PlacementDomainID); err != nil {
		return kuasar.BridgeResponse{}, err
	}
	s, err := b.get(req.PlacementDomainID, req.SandboxID)
	if err != nil {
		return kuasar.BridgeResponse{}, err
	}
	s.response.State = "running"
	return s.response, nil
}
func (b *Bridge) Kill(ctx context.Context, req kuasar.BridgeRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.record("kill", req.PlacementDomainID, req.SandboxID)
	if err := b.check(req.PlacementDomainID); err != nil {
		return err
	}
	delete(b.sandboxes[req.PlacementDomainID], req.SandboxID)
	return nil
}
func (b *Bridge) Operations() []BridgeOperation {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]BridgeOperation(nil), b.operations...)
}
func (b *Bridge) OperationCount(op, domain string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, o := range b.operations {
		if o.Operation == op && o.Domain == domain {
			n++
		}
	}
	return n
}
func (b *Bridge) SetExecPayload(payload json.RawMessage) {
	b.mu.Lock()
	b.execPayload = payload
	b.mu.Unlock()
}
func (b *Bridge) Crash()                    { b.mu.Lock(); b.crashed = true; b.mu.Unlock() }
func (b *Bridge) Restart()                  { b.mu.Lock(); b.crashed = false; b.mu.Unlock() }
func (b *Bridge) SetObserverTrusted(v bool) { b.mu.Lock(); b.observerTrusted = v; b.mu.Unlock() }
func (b *Bridge) SetPlatformError(message string) {
	b.mu.Lock()
	b.platformError = message
	b.mu.Unlock()
}
func (b *Bridge) SetActualNUMA(domain, actual string) {
	b.mu.Lock()
	b.actualNUMA[domain] = actual
	b.mu.Unlock()
}
func (b *Bridge) SandboxCount(domain string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.sandboxes[domain])
}
