package kuasar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

type diskState struct {
	Routes      map[string]route        `json:"routes"`
	Idempotency map[string]string       `json:"idempotency"`
	Intents     map[string]CreateIntent `json:"intents"`
}

type DiskRouteStore struct {
	mu    sync.RWMutex
	root  string
	state diskState
}

func NewDiskRouteStore(root string) (*DiskRouteStore, error) {
	if root == "" {
		return nil, errors.New("route store root required")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	store := &DiskRouteStore{root: root, state: diskState{Routes: map[string]route{}, Idempotency: map[string]string{}, Intents: map[string]CreateIntent{}}}
	for _, name := range []string{"routes.json", "intents.json"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			continue
		}
		if err := json.Unmarshal(data, &store.state); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func (s *DiskRouteStore) save(id string, r route, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Routes[id] = r
	if key != "" {
		s.state.Idempotency[key] = id
	}
	return s.writeLocked("routes.json")
}
func (s *DiskRouteStore) get(id string) (route, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.state.Routes[id]
	return r, ok
}
func (s *DiskRouteStore) byKey(key string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.state.Idempotency[key]
	return id, ok
}

// remove drops the route and every idempotency key pointing at it, so a
// deleted sandbox can never be resurrected by a later Create with a reused
// idempotency key.
func (s *DiskRouteStore) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state.Routes, id)
	for key, candidate := range s.state.Idempotency {
		if candidate == id {
			delete(s.state.Idempotency, key)
		}
	}
	if err := s.writeLocked("routes.json"); err != nil {
		return err
	}
	return nil
}
func (s *DiskRouteStore) saveIntent(intent CreateIntent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Intents[intent.RequestID] = intent
	return s.writeLocked("intents.json")
}
func (s *DiskRouteStore) Intent(requestID string) (CreateIntent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	intent, ok := s.state.Intents[requestID]
	return intent, ok
}
func (s *DiskRouteStore) writeLocked(name string) error {
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(s.root, ".route-*.tmp")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer os.Remove(temporaryName)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryName, filepath.Join(s.root, name))
}
