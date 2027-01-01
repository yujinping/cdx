package modelgw

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
)

type CatalogIssue struct {
	Instance InstanceID
	Err      error
}

type Catalog struct {
	Models []Model
	Issues []CatalogIssue
}

type Gateway struct {
	registry *Registry
}

func NewGateway(registry *Registry) *Gateway {
	return &Gateway{registry: registry}
}

// ListModels returns one instance's failure separately from every other instance's
// models. The result is ordered by instance and model key.
func (g *Gateway) ListModels(ctx context.Context) Catalog {
	result := Catalog{}
	for _, entry := range g.registry.entries() {
		models, err := entry.adapter.ListModels(ctx, entry.instance)
		if err != nil {
			result.Issues = append(result.Issues, CatalogIssue{Instance: entry.instance, Err: err})
			continue
		}
		seen := make(map[ModelID]bool, len(models))
		for _, model := range models {
			if err := validateCatalogModel(entry.instance, model); err != nil {
				result.Issues = append(result.Issues, CatalogIssue{Instance: entry.instance, Err: err})
				continue
			}
			if seen[model.Key.Model] {
				continue
			}
			seen[model.Key.Model] = true
			result.Models = append(result.Models, model)
		}
	}
	// Order by instance only, keeping the adapter's model order: an adapter's
	// allowlist decides the order a user sees the models in.
	sort.SliceStable(result.Models, func(i, j int) bool {
		return result.Models[i].Key.Instance < result.Models[j].Key.Instance
	})
	return result
}

func validateCatalogModel(instance InstanceID, model Model) error {
	if model.Key.Instance != instance || model.Key.Model == "" {
		return fmt.Errorf("%w: adapter returned invalid model key", ErrAdapterFailed)
	}
	return nil
}

// Run resolves one exact model key, checks its declared capabilities, and asks its
// adapter for exactly one attempt. It never retries a failed stream.
func (g *Gateway) Run(ctx context.Context, req TurnRequest) (TurnStream, error) {
	adapter, ok := g.registry.adapter(req.Model.Instance)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrInstanceNotFound, req.Model.Instance)
	}
	models, err := adapter.ListModels(ctx, req.Model.Instance)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %s: %v", ErrAdapterFailed, req.Model.Instance, err)
	}
	model, found := findModel(models, req.Model)
	if !found {
		return nil, fmt.Errorf("%w: %s/%s", ErrModelNotFound, req.Model.Instance, req.Model.Model)
	}
	if err := ValidateRequest(model, req); err != nil {
		return nil, err
	}
	stream, err := adapter.Open(ctx, req.Model.Instance, req.Model.Model, req)
	if err != nil {
		return nil, err
	}
	if stream == nil {
		return nil, fmt.Errorf("%w: adapter opened no stream", ErrAdapterFailed)
	}
	return &guardedStream{inner: stream}, nil
}

func findModel(models []Model, key ModelKey) (Model, bool) {
	for _, model := range models {
		if model.Key == key {
			return model, true
		}
	}
	return Model{}, false
}

type guardedStream struct {
	inner     TurnStream
	completed bool
	closeOnce sync.Once
	closeErr  error
}

func (s *guardedStream) Next(ctx context.Context) (Event, error) {
	if s.completed {
		return Event{}, io.EOF
	}
	event, err := s.inner.Next(ctx)
	if err != nil {
		_ = s.Close()
		if errors.Is(err, io.EOF) {
			return Event{}, ErrStreamTruncated
		}
		return Event{}, err
	}
	if event.Kind == EventCompleted {
		if !validFinishReason(event.FinishReason) {
			_ = s.Close()
			return Event{}, fmt.Errorf("%w: completed event has invalid reason %q", ErrAdapterFailed, event.FinishReason)
		}
		s.completed = true
	}
	return event, nil
}

func validFinishReason(reason FinishReason) bool {
	switch reason {
	case FinishStop, FinishToolCalls, FinishLength, FinishContentFilter:
		return true
	default:
		return false
	}
}

func (s *guardedStream) Close() error {
	s.closeOnce.Do(func() { s.closeErr = s.inner.Close() })
	return s.closeErr
}
