package modelgw

import (
	"context"
	"errors"
	"testing"
)

type allowlistFake struct {
	models []Model
	opened []ModelID
}

func (f *allowlistFake) ListModels(context.Context, InstanceID) ([]Model, error) {
	return f.models, nil
}

func (f *allowlistFake) Open(_ context.Context, _ InstanceID, model ModelID, _ TurnRequest) (TurnStream, error) {
	f.opened = append(f.opened, model)
	return nil, errors.New("opened")
}

// TestWithModelAllowlistFiltersAndOrders: only the named models remain, in the
// order the user wrote them; ids the catalog lacks are ignored.
func TestWithModelAllowlistFiltersAndOrders(t *testing.T) {
	keys := func(ids ...string) []Model {
		out := make([]Model, 0, len(ids))
		for _, id := range ids {
			out = append(out, Model{Key: ModelKey{Instance: "work", Model: ModelID(id)}})
		}
		return out
	}
	inner := &allowlistFake{models: keys("a", "b", "c", "d")}
	adapter := WithModelAllowlist(inner, []ModelID{"c", "missing", "a", "c"})
	models, err := adapter.ListModels(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].Key.Model != "c" || models[1].Key.Model != "a" {
		t.Fatalf("models = %+v, want c then a", models)
	}

	// A model outside the allowlist never reaches the upstream adapter.
	if _, err := adapter.Open(context.Background(), "work", "b", TurnRequest{}); !errors.Is(err, ErrModelNotFound) {
		t.Fatalf("open b err = %v, want ErrModelNotFound", err)
	}
	if len(inner.opened) != 0 {
		t.Fatalf("disallowed model reached the adapter: %v", inner.opened)
	}
	if _, err := adapter.Open(context.Background(), "work", "a", TurnRequest{}); err == nil || err.Error() != "opened" {
		t.Fatalf("allowed model did not reach the adapter: %v", err)
	}
	if len(inner.opened) != 1 || inner.opened[0] != "a" {
		t.Fatalf("opened = %v, want [a]", inner.opened)
	}
}

func TestWithModelAllowlistEmptyKeepsAdapter(t *testing.T) {
	inner := &allowlistFake{models: []Model{{Key: ModelKey{Instance: "work", Model: "a"}}}}
	if WithModelAllowlist(inner, nil) != inner {
		t.Fatal("nil allowlist must keep the adapter unchanged")
	}
	if WithModelAllowlist(inner, []ModelID{}) != inner {
		t.Fatal("empty allowlist must keep the adapter unchanged")
	}
}
