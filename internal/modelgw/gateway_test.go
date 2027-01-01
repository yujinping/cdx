package modelgw

import (
	"context"
	"errors"
	"io"
	"reflect"
	"testing"
)

func TestGatewayListsSameModelFromDistinctInstances(t *testing.T) {
	a := &fakeAdapter{models: []Model{{Key: ModelKey{Instance: "a", Model: "same"}, DisplayName: "A"}}}
	b := &fakeAdapter{models: []Model{{Key: ModelKey{Instance: "b", Model: "same"}, DisplayName: "B"}}}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"b": b, "a": a})

	catalog := gateway.ListModels(context.Background())
	if len(catalog.Issues) != 0 {
		t.Fatalf("ListModels() issues = %+v, want none", catalog.Issues)
	}
	if len(catalog.Models) != 2 {
		t.Fatalf("ListModels() returned %d models, want 2", len(catalog.Models))
	}
	got := []ModelKey{catalog.Models[0].Key, catalog.Models[1].Key}
	want := []ModelKey{{Instance: "a", Model: "same"}, {Instance: "b", Model: "same"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("model keys = %v, want %v", got, want)
	}
}

func TestGatewayIsolatesCatalogErrors(t *testing.T) {
	broken := &fakeAdapter{listErr: errors.New("private upstream detail")}
	healthy := &fakeAdapter{models: []Model{{Key: ModelKey{Instance: "healthy", Model: "one"}}}}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"broken": broken, "healthy": healthy})

	catalog := gateway.ListModels(context.Background())
	if len(catalog.Models) != 1 || catalog.Models[0].Key.Instance != "healthy" {
		t.Fatalf("models = %+v, want only healthy instance", catalog.Models)
	}
	if len(catalog.Issues) != 1 || catalog.Issues[0].Instance != "broken" || catalog.Issues[0].Err == nil {
		t.Fatalf("issues = %+v, want one broken-instance issue", catalog.Issues)
	}
}

func TestGatewayRoutesOnlyToExactInstance(t *testing.T) {
	a := &fakeAdapter{models: []Model{testGatewayModel("shared", "a")}, open: newDoneStream()}
	b := &fakeAdapter{models: []Model{testGatewayModel("shared", "b")}, open: newDoneStream()}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"a": a, "b": b})
	req := TurnRequest{Model: ModelKey{Instance: "b", Model: "shared"}, Items: []InputItem{messageText("hi")}}

	stream, err := gateway.Run(context.Background(), req)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	_ = stream.Close()
	if a.openCalls != 0 || b.openCalls != 1 {
		t.Fatalf("open calls = a:%d b:%d, want 0/1", a.openCalls, b.openCalls)
	}
}

func TestGatewayValidatesCapabilitiesBeforeOpeningAdapter(t *testing.T) {
	model := testGatewayModel("text", "a")
	adapter := &fakeAdapter{models: []Model{model}}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"a": adapter})
	req := TurnRequest{
		Model: model.Key,
		Items: []InputItem{{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{{
			Kind: ContentImage, Image: &Image{Data: []byte{1}, MediaType: "image/png"},
		}}}},
	}

	_, err := gateway.Run(context.Background(), req)
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Run() error = %v, want ErrUnsupported", err)
	}
	if adapter.openCalls != 0 {
		t.Fatalf("adapter Open calls = %d, want 0", adapter.openCalls)
	}
}

func TestGatewayRejectsUnknownInstanceAndModel(t *testing.T) {
	adapter := &fakeAdapter{models: []Model{testGatewayModel("known", "a")}}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"a": adapter})

	tests := []struct {
		key  ModelKey
		want error
	}{
		{key: ModelKey{Instance: "missing", Model: "known"}, want: ErrInstanceNotFound},
		{key: ModelKey{Instance: "a", Model: "missing"}, want: ErrModelNotFound},
	}
	for _, tt := range tests {
		_, err := gateway.Run(context.Background(), TurnRequest{Model: tt.key, Items: []InputItem{messageText("hi")}})
		if !errors.Is(err, tt.want) {
			t.Fatalf("Run(%v) error = %v, want errors.Is(_, %v)", tt.key, err, tt.want)
		}
	}
}

func TestGatewayPassesCancellationToAdapterStream(t *testing.T) {
	model := testGatewayModel("one", "a")
	started := make(chan struct{})
	blocked := &blockingStream{started: started}
	adapter := &fakeAdapter{models: []Model{model}, open: blocked}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"a": adapter})
	stream, err := gateway.Run(context.Background(), TurnRequest{Model: model.Key, Items: []InputItem{messageText("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		_, err := stream.Next(ctx)
		result <- err
	}()
	<-started
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("Next() error = %v, want context.Canceled", err)
	}
}

func TestGatewayRequiresExplicitCompletedEvent(t *testing.T) {
	model := testGatewayModel("one", "a")
	tests := []struct {
		name   string
		stream TurnStream
		want   error
	}{
		{name: "completed", stream: newStream([]Event{{Kind: EventCompleted, FinishReason: FinishStop}}), want: io.EOF},
		{name: "premature EOF", stream: newStream(nil), want: ErrStreamTruncated},
		{name: "error", stream: newStream(nil, errors.New("upstream broke")), want: errors.New("upstream broke")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := &fakeAdapter{models: []Model{model}, open: tt.stream}
			gateway := newTestGateway(t, map[InstanceID]Adapter{"a": adapter})
			stream, err := gateway.Run(context.Background(), TurnRequest{Model: model.Key, Items: []InputItem{messageText("hi")}})
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			for {
				_, err = stream.Next(context.Background())
				if err != nil {
					break
				}
			}
			if tt.name == "error" {
				if err == nil || err.Error() != tt.want.Error() {
					t.Fatalf("Next() error = %v, want %v", err, tt.want)
				}
			} else if !errors.Is(err, tt.want) {
				t.Fatalf("Next() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestGatewayDoesNotReplayAfterStreamFailure(t *testing.T) {
	model := testGatewayModel("one", "a")
	adapter := &fakeAdapter{
		models: []Model{model},
		open: newStream([]Event{
			{Kind: EventOutputStarted, ItemID: "one", OutputKind: OutputText},
			{Kind: EventTextDelta, ItemID: "one", Delta: "partial"},
		}, errors.New("connection reset")),
	}
	gateway := newTestGateway(t, map[InstanceID]Adapter{"a": adapter})
	stream, err := gateway.Run(context.Background(), TurnRequest{Model: model.Key, Items: []InputItem{messageText("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	for {
		if _, err = stream.Next(context.Background()); err != nil {
			break
		}
	}
	if err == nil || adapter.openCalls != 1 {
		t.Fatalf("stream error = %v, Open calls = %d, want error and exactly one attempt", err, adapter.openCalls)
	}
}

func TestRegistryRejectsDuplicateInstance(t *testing.T) {
	registry := NewRegistry()
	adapter := &fakeAdapter{}
	if err := registry.Register("a", adapter); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("a", adapter); !errors.Is(err, ErrInstanceExists) {
		t.Fatalf("Register() error = %v, want ErrInstanceExists", err)
	}
}

func newTestGateway(t *testing.T, adapters map[InstanceID]Adapter) *Gateway {
	t.Helper()
	registry := NewRegistry()
	for instance, adapter := range adapters {
		if err := registry.Register(instance, adapter); err != nil {
			t.Fatal(err)
		}
	}
	return NewGateway(registry)
}

func testGatewayModel(model, instance string) Model {
	return Model{Key: ModelKey{Instance: InstanceID(instance), Model: ModelID(model)}}
}

type fakeAdapter struct {
	models    []Model
	listErr   error
	open      TurnStream
	openErr   error
	openCalls int
}

func (a *fakeAdapter) ListModels(context.Context, InstanceID) ([]Model, error) {
	return append([]Model(nil), a.models...), a.listErr
}

func (a *fakeAdapter) Open(context.Context, InstanceID, ModelID, TurnRequest) (TurnStream, error) {
	a.openCalls++
	return a.open, a.openErr
}

type sliceStream struct {
	events []Event
	index  int
	err    error
	closed bool
}

func newStream(events []Event, terminal ...error) *sliceStream {
	stream := &sliceStream{events: append([]Event(nil), events...)}
	if len(terminal) > 0 {
		stream.err = terminal[0]
	}
	return stream
}

func newDoneStream() *sliceStream {
	return newStream([]Event{{Kind: EventCompleted, FinishReason: FinishStop}})
}

func (s *sliceStream) Next(ctx context.Context) (Event, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, err
	}
	if s.index < len(s.events) {
		event := s.events[s.index]
		s.index++
		return event, nil
	}
	if s.err != nil {
		err := s.err
		s.err = nil
		return Event{}, err
	}
	return Event{}, io.EOF
}

func (s *sliceStream) Close() error {
	s.closed = true
	return nil
}

type blockingStream struct {
	started chan struct{}
}

func (s *blockingStream) Next(ctx context.Context) (Event, error) {
	close(s.started)
	<-ctx.Done()
	return Event{}, ctx.Err()
}

func (s *blockingStream) Close() error { return nil }
