package modelgw

import "context"

// WithModelAllowlist restricts an adapter to the models a user named, in the
// order given. IDs that the upstream catalog does not contain are ignored, so
// a model that disappears upstream never disables the instance.
func WithModelAllowlist(adapter Adapter, models []ModelID) Adapter {
	if adapter == nil || len(models) == 0 {
		return adapter
	}
	seen := make(map[ModelID]bool, len(models))
	ids := make([]ModelID, 0, len(models))
	for _, model := range models {
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		ids = append(ids, model)
	}
	if len(ids) == 0 {
		return adapter
	}
	return &allowlistAdapter{adapter: adapter, models: ids}
}

type allowlistAdapter struct {
	adapter Adapter
	models  []ModelID
}

func (a *allowlistAdapter) ListModels(ctx context.Context, instance InstanceID) ([]Model, error) {
	models, err := a.adapter.ListModels(ctx, instance)
	if err != nil {
		return nil, err
	}
	byID := make(map[ModelID]Model, len(models))
	for _, model := range models {
		if _, exists := byID[model.Key.Model]; !exists {
			byID[model.Key.Model] = model
		}
	}
	filtered := make([]Model, 0, len(a.models))
	for _, id := range a.models {
		if model, ok := byID[id]; ok {
			filtered = append(filtered, model)
		}
	}
	return filtered, nil
}

func (a *allowlistAdapter) Open(ctx context.Context, instance InstanceID, model ModelID, req TurnRequest) (TurnStream, error) {
	for _, allowed := range a.models {
		if allowed == model {
			return a.adapter.Open(ctx, instance, model, req)
		}
	}
	return nil, ErrModelNotFound
}
