package fake

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"sandbox-bench/internal/platform"
)

type RouteStore struct {
	mu     sync.RWMutex
	routes map[string]string
}

func NewRouteStore() *RouteStore           { return &RouteStore{routes: map[string]string{}} }
func (s *RouteStore) put(id, token string) { s.mu.Lock(); defer s.mu.Unlock(); s.routes[id] = token }
func (s *RouteStore) get(id string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	token, ok := s.routes[id]
	return token, ok
}

type Config struct {
	Capabilities    platform.PlatformCapabilities
	Version         platform.PlatformVersion
	ExpectedRelease string
	Delay           time.Duration
	Failures        map[string]platform.ErrorClass
	Timeouts        map[string]bool
	DomainRoutes    map[string]string
	Routes          *RouteStore
}
type sandbox struct {
	handle             platform.SandboxHandle
	spec               platform.SandboxSpec
	executionID, state string
}
type Operation struct{ Name, SandboxID string }
type Platform struct {
	mu              sync.Mutex
	cfg             Config
	caps            platform.PlatformCapabilities
	sandboxes       map[string]*sandbox
	idempotency     map[string]string
	operations      []Operation
	next            int
	missingInfo     bool
	delays          map[string]time.Duration
	actualPlacement map[string]string
	routes          *RouteStore
}

func New(cfg Config) *Platform {
	routes := cfg.Routes
	if routes == nil {
		routes = NewRouteStore()
	}
	version := cfg.Version
	if version.Provider == "" {
		version.Provider = "fake"
		version.Version = "v1"
	}
	cfg.Version = version
	return &Platform{cfg: cfg, caps: cfg.Capabilities, sandboxes: map[string]*sandbox{}, idempotency: map[string]string{}, delays: map[string]time.Duration{}, actualPlacement: map[string]string{}, routes: routes}
}
func FullCapabilities() platform.PlatformCapabilities {
	return platform.PlatformCapabilities{Create: true, Execute: true, Probe: true, Delete: true, Pause: true, ConnectResume: true, TemplateResourceBinding: true, NUMALocal: true, NUMARemote: true, NUMASpread: true, NUMAControlScope: platform.ScopeInstance, NUMAVerification: platform.VerificationGuestMemoryVerified, PlatformMetrics: true, VerifiedNodeInventory: true, PerSandboxCPU: true, PerSandboxMemory: true, PerSandboxIO: true}
}
func (p *Platform) Name() string                        { return "fake" }
func (p *Platform) RouteStore() *RouteStore             { return p.routes }
func (p *Platform) SetMissingInfo(v bool)               { p.mu.Lock(); p.missingInfo = v; p.mu.Unlock() }
func (p *Platform) SetDelay(op string, d time.Duration) { p.mu.Lock(); p.delays[op] = d; p.mu.Unlock() }
func (p *Platform) SetActualPlacement(requested, actual string) {
	p.mu.Lock()
	p.actualPlacement[requested] = actual
	p.mu.Unlock()
}
func (p *Platform) ResourceCount() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.sandboxes) }
func (p *Platform) Operations() []Operation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Operation(nil), p.operations...)
}
func (p *Platform) before(ctx context.Context, op string) error {
	p.mu.Lock()
	delay := p.delays[op]
	if delay == 0 {
		delay = p.cfg.Delay
	}
	failure := p.cfg.Failures[op]
	timeout := p.cfg.Timeouts[op]
	p.operations = append(p.operations, Operation{Name: op})
	p.mu.Unlock()
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return platform.NewError(platform.ErrTimeout, op, "fake", ctx.Err())
		case <-timer.C:
		}
	}
	if timeout {
		return platform.NewError(platform.ErrTimeout, op, "fake", errors.New("injected timeout"))
	}
	if failure != "" {
		return platform.NewError(failure, op, "fake", errors.New("injected failure"))
	}
	return nil
}
func (p *Platform) Version(ctx context.Context) (platform.PlatformVersion, error) {
	if err := p.before(ctx, "version"); err != nil {
		return platform.PlatformVersion{}, err
	}
	if p.cfg.ExpectedRelease != "" && p.cfg.Version.Release != p.cfg.ExpectedRelease {
		return platform.PlatformVersion{}, platform.NewError(platform.ErrAdmissionDenied, "version", "fake", fmt.Errorf("release mismatch: expected %s got %s", p.cfg.ExpectedRelease, p.cfg.Version.Release))
	}
	return p.cfg.Version, nil
}
func (p *Platform) Capabilities(ctx context.Context) (platform.PlatformCapabilities, error) {
	if err := p.before(ctx, "capabilities"); err != nil {
		return platform.PlatformCapabilities{}, err
	}
	return p.caps, nil
}
func (p *Platform) Validate(ctx context.Context, s platform.SandboxSpec) error {
	if s.Resources.VCPUCount <= 0 || s.Resources.MemoryMiB <= 0 {
		return platform.NewError(platform.ErrAdmissionDenied, "validate", "fake", errors.New("invalid resources"))
	}
	mode := s.Placement.Mode
	if mode == "" {
		mode = "platform_default"
	}
	if mode == "local" && !p.caps.NUMALocal || mode == "remote" && !p.caps.NUMARemote || mode == "spread" && !p.caps.NUMASpread {
		return platform.NewError(platform.ErrCapabilityUnsupported, "validate", "fake", fmt.Errorf("placement %s unsupported", mode))
	}
	return nil
}
func (p *Platform) Create(ctx context.Context, s platform.SandboxSpec) (platform.SandboxHandle, error) {
	if err := p.Validate(ctx, s); err != nil {
		return platform.SandboxHandle{}, err
	}
	if err := p.before(ctx, "create"); err != nil {
		return platform.SandboxHandle{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if id, ok := p.idempotency[s.IdempotencyKey]; ok && s.IdempotencyKey != "" {
		return p.sandboxes[id].handle, nil
	}
	p.next++
	id := fmt.Sprintf("sandbox-%04d", p.next)
	mode := s.Placement.Mode
	if mode == "" {
		mode = "platform_default"
	}
	domain := p.cfg.DomainRoutes[mode]
	if domain == "" {
		domain = mode
	}
	token := fmt.Sprintf("fake-route:%s:1", domain)
	h := platform.SandboxHandle{SandboxID: id, ProviderRouteToken: token, RequestID: s.RequestID}
	p.sandboxes[id] = &sandbox{handle: h, spec: s, executionID: fmt.Sprintf("execution-%04d", p.next), state: "created"}
	p.idempotency[s.IdempotencyKey] = id
	p.routes.put(id, token)
	return h, nil
}
func (p *Platform) get(h platform.SandboxHandle) (*sandbox, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sandboxes[h.SandboxID]
	if !ok {
		return nil, platform.NewError(platform.ErrPlatformError, "lookup", "fake", errors.New("sandbox not found"))
	}
	return s, nil
}
func (p *Platform) Probe(ctx context.Context, h platform.SandboxHandle) (platform.ProbeResult, error) {
	if _, err := p.get(h); err != nil {
		return platform.ProbeResult{}, err
	}
	if err := p.before(ctx, "probe"); err != nil {
		return platform.ProbeResult{}, err
	}
	return platform.ProbeResult{Ready: true, TTICompleted: true, GuestDurationMS: 1}, nil
}
func (p *Platform) Execute(ctx context.Context, h platform.SandboxHandle, req platform.ExecRequest) (platform.ExecResult, error) {
	s, err := p.get(h)
	if err != nil {
		return platform.ExecResult{}, err
	}
	if s.state == "paused" {
		return platform.ExecResult{}, platform.NewError(platform.ErrPlatformError, "execute", "fake", errors.New("sandbox paused"))
	}
	if err := p.before(ctx, "execute"); err != nil {
		return platform.ExecResult{}, err
	}
	return platform.ExecResult{ExitCode: 0, DurationMS: 1}, nil
}
func (p *Platform) Info(ctx context.Context, h platform.SandboxHandle) (platform.SandboxInfo, error) {
	s, err := p.get(h)
	if err != nil {
		return platform.SandboxInfo{}, err
	}
	if err := p.before(ctx, "info"); err != nil {
		return platform.SandboxInfo{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.missingInfo {
		return platform.SandboxInfo{}, platform.NewError(platform.ErrPlatformError, "info", "fake", errors.New("required Info fields missing"))
	}
	requested := s.spec.Placement.Mode
	if requested == "" {
		requested = "platform_default"
	}
	actual := p.actualPlacement[requested]
	if actual == "" {
		actual = requested
	}
	if actual != requested {
		return platform.SandboxInfo{}, platform.NewError(platform.ErrPlacementVerificationFailed, "info", "fake", fmt.Errorf("requested %s actual %s", requested, actual))
	}
	return platform.SandboxInfo{SandboxID: s.handle.SandboxID, ExecutionID: s.executionID, TemplateID: s.spec.TemplateRef, State: s.state, RequestedNUMAMode: requested, ActualNUMAMode: actual, VCPUCount: s.spec.Resources.VCPUCount, MemoryMiB: s.spec.Resources.MemoryMiB, Verification: platform.VerificationGuestMemoryVerified}, nil
}
func (p *Platform) Pause(ctx context.Context, h platform.SandboxHandle) error {
	if !p.caps.Pause {
		return platform.NewError(platform.ErrCapabilityUnsupported, "pause", "fake", errors.New("pause unsupported"))
	}
	s, err := p.get(h)
	if err != nil {
		return err
	}
	if err := p.before(ctx, "pause"); err != nil {
		return err
	}
	s.state = "paused"
	return nil
}
func (p *Platform) ConnectResume(ctx context.Context, id string) (platform.SandboxHandle, error) {
	if !p.caps.ConnectResume {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrCapabilityUnsupported, "connect_resume", "fake", errors.New("connect resume unsupported"))
	}
	if err := p.before(ctx, "connect_resume"); err != nil {
		return platform.SandboxHandle{}, err
	}
	token, ok := p.routes.get(id)
	if !ok {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrPlacementRouteMissing, "connect_resume", "fake", errors.New("persistent route missing"))
	}
	p.mu.Lock()
	if s, ok := p.sandboxes[id]; ok {
		s.state = "running"
	}
	p.mu.Unlock()
	return platform.SandboxHandle{SandboxID: id, ProviderRouteToken: token}, nil
}
func (p *Platform) Delete(ctx context.Context, h platform.SandboxHandle) error {
	if err := p.before(ctx, "delete"); err != nil {
		return err
	}
	p.mu.Lock()
	delete(p.sandboxes, h.SandboxID)
	p.mu.Unlock()
	return nil
}
func (p *Platform) ForceCleanup(ctx context.Context, h platform.SandboxHandle) error {
	if err := p.before(ctx, "force_cleanup"); err != nil {
		return err
	}
	p.mu.Lock()
	delete(p.sandboxes, h.SandboxID)
	p.mu.Unlock()
	return nil
}
func (p *Platform) Inventory(ctx context.Context, h platform.SandboxHandle) (platform.SandboxInventory, error) {
	s, err := p.get(h)
	if err != nil {
		return platform.SandboxInventory{}, err
	}
	return platform.SandboxInventory{SandboxID: h.SandboxID, Trusted: p.caps.VerifiedNodeInventory, NodeID: "fake-node", PID: []int{1000}, TIDs: []int{1000, 1001}, CgroupPath: "/fake.slice", PlacementDomainID: s.spec.Placement.Mode}, nil
}
