package platform

import (
	"fmt"
	"sync"

	"sandbox-bench/internal/config"
)

type Factory func(config.ProviderConfig) (SandboxPlatform, error)
type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
}

func NewRegistry() *Registry { return &Registry{factories: map[string]Factory{}} }
func (r *Registry) Register(name string, factory Factory) error {
	if name == "" || factory == nil {
		return fmt.Errorf("provider name and factory required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.factories[name]; ok {
		return fmt.Errorf("provider %q already registered", name)
	}
	r.factories[name] = factory
	return nil
}
func (r *Registry) Create(name string, cfg config.ProviderConfig) (SandboxPlatform, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("admission_denied: provider %q disabled", name)
	}
	r.mu.RLock()
	factory, ok := r.factories[cfg.Type]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("admission_denied: unknown provider type %q", cfg.Type)
	}
	return factory(cfg)
}
