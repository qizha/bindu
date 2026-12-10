package kuasar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sync"

	"sandbox-bench/internal/config"
	"sandbox-bench/internal/domain"
	"sandbox-bench/internal/platform"
)

type route struct {
	DomainID      string `json:"domain_id"`
	EndpointAlias string `json:"endpoint_alias"`
	Generation    uint64 `json:"generation"`
}

type RouteStore interface {
	save(string, route, string) error
	get(string) (route, bool)
	byKey(string) (string, bool)
	remove(string) error
	saveIntent(CreateIntent) error
	Intent(string) (CreateIntent, bool)
}
type MemoryRouteStore struct {
	mu          sync.RWMutex
	routes      map[string]route
	idempotency map[string]string
	intents     map[string]CreateIntent
}

func NewMemoryRouteStore() *MemoryRouteStore {
	return &MemoryRouteStore{routes: map[string]route{}, idempotency: map[string]string{}, intents: map[string]CreateIntent{}}
}
func (s *MemoryRouteStore) save(id string, r route, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[id] = r
	if key != "" {
		s.idempotency[key] = id
	}
	return nil
}
func (s *MemoryRouteStore) get(id string) (route, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.routes[id]
	return r, ok
}
func (s *MemoryRouteStore) byKey(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.idempotency[key]
	return id, ok
}

// remove drops the route and every idempotency key pointing at it, so a
// deleted sandbox can never be resurrected by a later Create with a reused
// idempotency key.
func (s *MemoryRouteStore) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.routes, id)
	for key, candidate := range s.idempotency {
		if candidate == id {
			delete(s.idempotency, key)
		}
	}
	return nil
}
func (s *MemoryRouteStore) saveIntent(i CreateIntent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.intents[i.RequestID] = i
	return nil
}
func (s *MemoryRouteStore) Intent(requestID string) (CreateIntent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	i, ok := s.intents[requestID]
	return i, ok
}

type PlacementResolver struct{ cfg config.ProviderConfig }

func NewPlacementResolver(cfg config.ProviderConfig) *PlacementResolver {
	return &PlacementResolver{cfg: cfg}
}
func (r *PlacementResolver) Resolve(mode string) (config.PlacementDomain, error) {
	if mode == "" {
		mode = "platform_default"
	}
	if mode == "platform_default" {
		return config.PlacementDomain{ID: "platform_default", NUMAMode: "platform_default", EndpointAlias: "platform_default", APIEndpoint: r.cfg.E2B.APIEndpoint}, nil
	}
	for _, d := range r.cfg.NUMAPlacement.Domains {
		if d.NUMAMode == mode {
			return d, nil
		}
	}
	return config.PlacementDomain{}, platform.NewError(platform.ErrCapabilityUnsupported, "resolve", "kuasar_sandbox", fmt.Errorf("no verified placement domain for %s", mode))
}

type Adapter struct {
	cfg      config.ProviderConfig
	bridge   Bridge
	routes   RouteStore
	resolver *PlacementResolver
}

func New(cfg config.ProviderConfig, bridge Bridge, routes RouteStore) (*Adapter, error) {
	if !cfg.Enabled {
		return nil, errors.New("admission_denied: kuasar provider disabled")
	}
	if cfg.NUMAPlacement.Mode == "multi_pool" && (!cfg.NUMAPlacement.DeterministicRoute || !cfg.NUMAPlacement.RouteVerified) {
		return nil, errors.New("admission_denied: multi_pool deterministic verified route required")
	}
	seen := map[string]bool{}
	for _, d := range cfg.NUMAPlacement.Domains {
		if seen[d.ID] {
			return nil, fmt.Errorf("duplicate placement domain %s", d.ID)
		}
		seen[d.ID] = true
		if err := config.ValidatePlacementDomain(d); err != nil {
			return nil, err
		}
	}
	if routes == nil {
		routes = NewMemoryRouteStore()
	}
	return &Adapter{cfg: cfg, bridge: bridge, routes: routes, resolver: NewPlacementResolver(cfg)}, nil
}
func (a *Adapter) Name() string { return "kuasar_sandbox" }
func (a *Adapter) Version(ctx context.Context) (platform.PlatformVersion, error) {
	if a.bridge == nil {
		return platform.PlatformVersion{Provider: a.Name(), Version: "m0", Release: a.cfg.AggregateRelease, SDKVersion: a.cfg.E2B.SDKVersion}, nil
	}
	v, err := a.bridge.Version(ctx)
	if err != nil {
		return v, wrapBridge("version", err)
	}
	v.Provider = a.Name()
	if v.Release != "" && a.cfg.AggregateRelease != "" && v.Release != a.cfg.AggregateRelease {
		return v, platform.NewError(platform.ErrAdmissionDenied, "version", a.Name(), fmt.Errorf("platform release mismatch: expected %s got %s", a.cfg.AggregateRelease, v.Release))
	}
	if v.SDKVersion != "" && a.cfg.E2B.SDKVersion != "" && v.SDKVersion != a.cfg.E2B.SDKVersion {
		return v, platform.NewError(platform.ErrAdmissionDenied, "version", a.Name(), fmt.Errorf("E2B SDK mismatch: expected %s got %s", a.cfg.E2B.SDKVersion, v.SDKVersion))
	}
	v.Release = a.cfg.AggregateRelease
	v.SDKVersion = a.cfg.E2B.SDKVersion
	return v, nil
}
func (a *Adapter) Capabilities(ctx context.Context) (platform.PlatformCapabilities, error) {
	caps := platform.PlatformCapabilities{Create: true, Execute: true, Probe: true, Delete: true, Pause: true, ConnectResume: true, TemplateResourceBinding: true, NUMAControlScope: platform.ScopeInstance, NUMAVerification: platform.VerificationUnconfigured}
	for _, d := range a.cfg.NUMAPlacement.Domains {
		verified := d.Verification == string(platform.VerificationGuestMemoryVerified)
		if a.bridge != nil {
			health, err := a.bridge.Health(ctx, d.ID)
			if err != nil {
				return caps, wrapBridge("health", err)
			}
			verified = verified && health.ActualNUMAMode == d.NUMAMode
		} else {
			verified = false
		}
		if verified {
			caps.NUMAVerification = platform.VerificationGuestMemoryVerified
			switch d.NUMAMode {
			case "local":
				caps.NUMALocal = true
			case "remote":
				caps.NUMARemote = true
			case "spread":
				caps.NUMASpread = true
			}
		} else if caps.NUMAVerification == platform.VerificationUnconfigured {
			caps.NUMAVerification = platform.VerificationConfiguredUnverified
		}
	}
	return caps, nil
}
func (a *Adapter) Validate(ctx context.Context, s platform.SandboxSpec) error {
	if s.Resources.VCPUCount <= 0 || s.Resources.MemoryMiB <= 0 {
		return platform.NewError(platform.ErrAdmissionDenied, "validate", a.Name(), errors.New("invalid resources"))
	}
	domain, err := a.resolver.Resolve(s.Placement.Mode)
	if err != nil {
		return err
	}
	_, err = a.cfg.ResolveDomainTemplate(domain.ID, config.TemplateRequest{VCPUCount: s.Resources.VCPUCount, MemoryMiB: s.Resources.MemoryMiB, GuestAgentVersion: s.GuestAgentVersion, ContentHash: s.ContentHash})
	if err != nil {
		return platform.NewError(platform.ErrTemplateBindingMissing, "validate", a.Name(), err)
	}
	return nil
}
func (a *Adapter) Create(ctx context.Context, s platform.SandboxSpec) (platform.SandboxHandle, error) {
	if err := a.Validate(ctx, s); err != nil {
		return platform.SandboxHandle{}, err
	}
	if id, ok := a.routes.byKey(s.IdempotencyKey); ok {
		r, _ := a.routes.get(id)
		return handle(id, r, s.RequestID), nil
	}
	domain, _ := a.resolver.Resolve(s.Placement.Mode)
	binding, _ := a.cfg.ResolveDomainTemplate(domain.ID, config.TemplateRequest{VCPUCount: s.Resources.VCPUCount, MemoryMiB: s.Resources.MemoryMiB, GuestAgentVersion: s.GuestAgentVersion, ContentHash: s.ContentHash})
	if err := a.routes.saveIntent(CreateIntent{RequestID: s.RequestID, DomainID: domain.ID, TemplateID: binding.TemplateID, IdempotencyKey: s.IdempotencyKey}); err != nil {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrPlatformError, "persist_create_intent", a.Name(), err)
	}
	if a.bridge == nil {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrCapabilityUnsupported, "create", a.Name(), errors.New("real E2B SDK bridge is outside M0"))
	}
	resp, err := a.bridge.Create(ctx, BridgeRequest{ProtocolVersion: BridgeProtocolVersion, RequestID: s.RequestID, PlacementDomainID: domain.ID, IdempotencyKey: s.IdempotencyKey, TemplateID: binding.TemplateID})
	if err != nil {
		return platform.SandboxHandle{}, wrapBridge("create", err)
	}
	if resp.SandboxID == "" {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrPlatformError, "create", a.Name(), errors.New("empty public sandbox ID"))
	}
	r := route{DomainID: domain.ID, EndpointAlias: domain.EndpointAlias, Generation: 1}
	if err := a.routes.save(resp.SandboxID, r, s.IdempotencyKey); err != nil {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrPlatformError, "persist_route", a.Name(), err)
	}
	if err := a.routes.saveIntent(CreateIntent{RequestID: s.RequestID, DomainID: domain.ID, TemplateID: binding.TemplateID, IdempotencyKey: s.IdempotencyKey, SandboxID: resp.SandboxID}); err != nil {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrPlatformError, "persist_create_result", a.Name(), err)
	}
	return handle(resp.SandboxID, r, s.RequestID), nil
}
func handle(id string, r route, requestID string) platform.SandboxHandle {
	raw, _ := json.Marshal(r)
	return platform.SandboxHandle{SandboxID: id, ProviderRouteToken: base64.RawURLEncoding.EncodeToString(raw), RequestID: requestID}
}
func decode(h platform.SandboxHandle) (route, error) {
	raw, err := base64.RawURLEncoding.DecodeString(h.ProviderRouteToken)
	if err != nil {
		return route{}, platform.NewError(platform.ErrPlacementRouteMissing, "route", "kuasar_sandbox", err)
	}
	var r route
	if err := json.Unmarshal(raw, &r); err != nil || r.DomainID == "" {
		return route{}, platform.NewError(platform.ErrPlacementRouteMissing, "route", "kuasar_sandbox", errors.New("invalid opaque route token"))
	}
	return r, nil
}
func (a *Adapter) request(h platform.SandboxHandle) (BridgeRequest, route, error) {
	r, err := decode(h)
	return BridgeRequest{ProtocolVersion: BridgeProtocolVersion, RequestID: h.RequestID, SandboxID: h.SandboxID, PlacementDomainID: r.DomainID}, r, err
}
func (a *Adapter) Probe(ctx context.Context, h platform.SandboxHandle) (platform.ProbeResult, error) {
	req, _, err := a.request(h)
	if err != nil {
		return platform.ProbeResult{}, err
	}
	req.Command = []string{"sandbox-bench-agent", "agent", "probe", "--json"}
	resp, err := a.bridge.Exec(ctx, req)
	if err != nil {
		return platform.ProbeResult{}, wrapBridge("probe", err)
	}
	var payload struct {
		Ready      bool    `json:"ready"`
		DurationMS float64 `json:"duration_ms"`
		Message    string  `json:"message"`
	}
	if err := json.Unmarshal(resp.Payload, &payload); err != nil {
		return platform.ProbeResult{}, platform.NewError(platform.ErrProbeFailed, "probe", a.Name(), err)
	}
	if !payload.Ready {
		return platform.ProbeResult{Message: payload.Message}, platform.NewError(platform.ErrProbeFailed, "probe", a.Name(), errors.New("guest probe returned not ready"))
	}
	return platform.ProbeResult{Ready: true, TTICompleted: true, GuestDurationMS: payload.DurationMS, Message: payload.Message}, nil
}
func (a *Adapter) Execute(ctx context.Context, h platform.SandboxHandle, exec platform.ExecRequest) (platform.ExecResult, error) {
	if exec.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, exec.Timeout)
		defer cancel()
	}
	req, _, err := a.request(h)
	if err != nil {
		return platform.ExecResult{}, err
	}
	req.Command = exec.Command
	req.IdempotencyKey = exec.IdempotencyKey
	if deadline, ok := ctx.Deadline(); ok {
		req.Deadline = deadline
	}
	resp, err := a.bridge.Exec(ctx, req)
	if err != nil {
		return platform.ExecResult{}, wrapBridge("execute", err)
	}
	return platform.ExecResult{ExitCode: resp.ExitCode, Stdout: resp.Stdout, Stderr: resp.Stderr, DurationMS: resp.DurationMS, Payload: resp.Payload}, nil
}
func (a *Adapter) Info(ctx context.Context, h platform.SandboxHandle) (platform.SandboxInfo, error) {
	req, r, err := a.request(h)
	if err != nil {
		return platform.SandboxInfo{}, err
	}
	resp, err := a.bridge.Info(ctx, req)
	if err != nil {
		return platform.SandboxInfo{}, wrapBridge("info", err)
	}
	d, _ := a.cfg.Domain(r.DomainID)
	requestedMode := d.NUMAMode
	if r.DomainID == "platform_default" {
		requestedMode = "platform_default"
	}
	if requestedMode != "" && requestedMode != "platform_default" && resp.ActualNUMAMode != requestedMode {
		return platform.SandboxInfo{}, platform.NewError(platform.ErrPlacementVerificationFailed, "info", a.Name(), fmt.Errorf("domain %s requested %s actual %s", r.DomainID, d.NUMAMode, resp.ActualNUMAMode))
	}
	verification := platform.VerificationConfiguredUnverified
	if d.Verification == string(platform.VerificationGuestMemoryVerified) {
		verification = platform.VerificationGuestMemoryVerified
	}
	actualMode := resp.ActualNUMAMode
	if actualMode == "" {
		actualMode = "unverified"
	}
	return platform.SandboxInfo{SandboxID: resp.SandboxID, ExecutionID: resp.ExecutionID, TemplateID: resp.TemplateID, State: resp.State, RequestedNUMAMode: requestedMode, ActualNUMAMode: actualMode, VCPUCount: resp.VCPUCount, MemoryMiB: resp.MemoryMiB, Verification: verification}, nil
}
func (a *Adapter) Pause(ctx context.Context, h platform.SandboxHandle) error {
	req, _, err := a.request(h)
	if err != nil {
		return err
	}
	return wrapBridge("pause", a.bridge.Pause(ctx, req))
}
func (a *Adapter) ConnectResume(ctx context.Context, id string) (platform.SandboxHandle, error) {
	r, ok := a.routes.get(id)
	if !ok {
		return platform.SandboxHandle{}, platform.NewError(platform.ErrPlacementRouteMissing, "connect_resume", a.Name(), errors.New("persistent domain route missing"))
	}
	resp, err := a.bridge.ConnectResume(ctx, BridgeRequest{ProtocolVersion: BridgeProtocolVersion, SandboxID: id, PlacementDomainID: r.DomainID})
	if err != nil {
		return platform.SandboxHandle{}, wrapBridge("connect_resume", err)
	}
	return handle(resp.SandboxID, r, ""), nil
}
func (a *Adapter) Delete(ctx context.Context, h platform.SandboxHandle) error {
	req, _, err := a.request(h)
	if err != nil {
		return err
	}
	if err := a.bridge.Kill(ctx, req); err != nil {
		return platform.NewError(platform.ErrCleanupFailed, "delete", a.Name(), err)
	}
	// The sandbox is gone: drop its route and idempotency mapping so a later
	// Create reusing the key provisions a fresh sandbox instead of
	// resurrecting a dead ID.
	if err := a.routes.remove(h.SandboxID); err != nil {
		return platform.NewError(platform.ErrCleanupFailed, "delete_route", a.Name(), err)
	}
	return nil
}
func (a *Adapter) ForceCleanup(ctx context.Context, h platform.SandboxHandle) error {
	return a.Delete(ctx, h)
}
func (a *Adapter) Inventory(ctx context.Context, h platform.SandboxHandle) (platform.SandboxInventory, error) {
	req, r, err := a.request(h)
	if err != nil {
		return platform.SandboxInventory{}, err
	}
	resp, err := a.bridge.Info(ctx, req)
	if err != nil {
		return platform.SandboxInventory{}, wrapBridge("inventory", err)
	}
	inv := platform.SandboxInventory{SandboxID: h.SandboxID, NodeID: resp.NodeID, PID: resp.PID, TIDs: resp.TIDs, CgroupPath: resp.CgroupPath, Trusted: resp.ObserverTrusted, PlacementDomainID: r.DomainID}
	if !inv.Trusted {
		for _, metric := range []string{"cpu", "memory", "io"} {
			inv.HostMetrics = append(inv.HostMetrics, domain.MetricSample{SandboxID: h.SandboxID, MetricName: "host." + metric, Quality: domain.QualityUnavailable, Error: "trusted sandbox mapping unavailable"})
		}
		inv.PID = nil
		inv.TIDs = nil
	}
	return inv, nil
}

var secretPattern = regexp.MustCompile(`(?i)(api_key|apikey|token|access_token|authorization)(["'\s]*[:=]["'\s]*)([^ ,;"'}]+)`)

func sanitize(message string) string {
	return secretPattern.ReplaceAllString(message, "$1$2[REDACTED]")
}
func WrapBridgeError(op string, err error) error {
	if err == nil {
		return nil
	}
	class := platform.ErrPlatformError
	var bridgeErr *BridgeError
	if errors.As(err, &bridgeErr) {
		switch bridgeErr.Class {
		case "timeout":
			class = platform.ErrTimeout
		case "capability_unsupported":
			class = platform.ErrCapabilityUnsupported
		case "template_binding_missing":
			class = platform.ErrTemplateBindingMissing
		case "placement_route_missing":
			class = platform.ErrPlacementRouteMissing
		case "placement_verification_failed":
			class = platform.ErrPlacementVerificationFailed
		case "admission_denied":
			class = platform.ErrAdmissionDenied
		case "resource_exhausted":
			class = platform.ErrResourceExhausted
		case "cleanup_failed":
			class = platform.ErrCleanupFailed
		case "probe_failed":
			class = platform.ErrProbeFailed
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		class = platform.ErrTimeout
	}
	return platform.NewError(class, op, "kuasar_sandbox", errors.New(sanitize(err.Error())))
}
func wrapBridge(op string, err error) error { return WrapBridgeError(op, err) }
