package modelgw

import (
	"context"
	"errors"
	"sort"
	"sync"
)

var (
	ErrInstanceExists   = errors.New("model provider instance already exists")
	ErrInstanceNotFound = errors.New("model provider instance not found")
	ErrModelNotFound    = errors.New("model not found")
	ErrAdapterFailed    = errors.New("model adapter failed")
	ErrStreamTruncated  = errors.New("model stream ended without completion")
	ErrAuthentication   = errors.New("model provider authentication failed")
	ErrUpstream         = errors.New("model provider upstream request failed")
)

// Adapter owns one provider protocol. It lists models for an instance and opens one
// complete model turn. An adapter must not execute tools or retain authoritative chat state.
type Adapter interface {
	ListModels(context.Context, InstanceID) ([]Model, error)
	Open(context.Context, InstanceID, ModelID, TurnRequest) (TurnStream, error)
}

// Registry owns provider instances. Instance IDs, rather than adapter or model names,
// are routing identities.
type Registry struct {
	mu        sync.RWMutex
	instances map[InstanceID]Adapter
}

func NewRegistry() *Registry {
	return &Registry{instances: make(map[InstanceID]Adapter)}
}

func (r *Registry) Register(instance InstanceID, adapter Adapter) error {
	if instance == "" || adapter == nil {
		return errors.New("model provider instance and adapter are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.instances[instance]; exists {
		return ErrInstanceExists
	}
	r.instances[instance] = adapter
	return nil
}

// Adapter returns the adapter registered for instance.
func (r *Registry) Adapter(instance InstanceID) (Adapter, bool) {
	return r.adapter(instance)
}

func (r *Registry) adapter(instance InstanceID) (Adapter, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	adapter, ok := r.instances[instance]
	return adapter, ok
}

func (r *Registry) entries() []registryEntry {
	r.mu.RLock()
	entries := make([]registryEntry, 0, len(r.instances))
	for instance, adapter := range r.instances {
		entries = append(entries, registryEntry{instance: instance, adapter: adapter})
	}
	r.mu.RUnlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].instance < entries[j].instance })
	return entries
}

type registryEntry struct {
	instance InstanceID
	adapter  Adapter
}
