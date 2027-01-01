package workbuddy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yujinping/cdx/internal/modelgw"
)

func TestAdapterListsCatalogWithVerifiedToolCapabilitiesOnly(t *testing.T) {
	body, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/console/enterprises/personal/models" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("X-User-Id"); got != "user-1" {
			t.Errorf("X-User-Id = %q", got)
		}
		if r.Header.Get("X-Machine-ID") == "" || r.Header.Get("X-Session-ID") == "" {
			t.Error("stable machine/session headers are missing")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	adapter := New(Config{BaseURL: server.URL, Realm: RealmCN}, &fakeAccount{current: testCredentials()}, server.Client())
	models, err := adapter.ListModels(context.Background(), "wb")
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v, want one enabled model", models)
	}
	model := models[0]
	if model.Key != (modelgw.ModelKey{Instance: "wb", Model: "fixture-model"}) || model.ContextWindow != 131072 {
		t.Fatalf("model = %+v", model)
	}
	if model.Capabilities.Tools.Function != modelgw.CapabilitySupported || model.Capabilities.Tools.Custom != modelgw.CapabilitySupported {
		t.Fatalf("verified tool capabilities = %+v, want function and custom supported", model.Capabilities.Tools)
	}
	if model.Capabilities.Vision.State == modelgw.CapabilitySupported {
		t.Fatal("model advertised vision without an explicit verified image contract")
	}
}

func TestAdapterStreamsTextAndUsage(t *testing.T) {
	fixture, err := os.ReadFile("testdata/chat_text.sse")
	if err != nil {
		t.Fatal(err)
	}
	requestBody := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/chat/completions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			t.Errorf("Accept = %q", r.Header.Get("Accept"))
		}
		var body map[string]any
		if err := jsonDecode(r.Body, &body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		requestBody <- body
		w.Header().Set("Content-Type", "text/event-stream")
		for start := 0; start < len(fixture); start += 17 {
			end := start + 17
			if end > len(fixture) {
				end = len(fixture)
			}
			_, _ = w.Write(fixture[start:end])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
	}))
	defer server.Close()

	adapter := New(Config{BaseURL: server.URL, Realm: RealmCN}, &fakeAccount{current: testCredentials()}, server.Client())
	req := modelgw.TurnRequest{
		Model:        modelgw.ModelKey{Instance: "wb", Model: "fixture-model"},
		Instructions: "Be concise",
		Items: []modelgw.InputItem{{
			Kind: modelgw.ItemMessage, Role: modelgw.RoleUser,
			Parts: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: "hello"}},
		}},
	}
	stream, err := adapter.Open(context.Background(), "wb", "fixture-model", req)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer stream.Close()
	events := collectEvents(t, stream)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventOutputStarted,
		modelgw.EventTextDelta,
		modelgw.EventTextDelta,
		modelgw.EventUsage,
		modelgw.EventCompleted,
	})
	if events[1].Delta != "Fixture " || events[2].Delta != "response" {
		t.Fatalf("text deltas = %q, %q", events[1].Delta, events[2].Delta)
	}
	if events[3].Usage == nil || events[3].Usage.TotalTokens != 14 {
		t.Fatalf("usage = %+v", events[3].Usage)
	}
	if events[4].FinishReason != modelgw.FinishStop {
		t.Fatalf("finish reason = %q, want stop", events[4].FinishReason)
	}
	body := <-requestBody
	if body["model"] != "fixture-model" || body["stream"] != true {
		t.Fatalf("upstream body = %#v", body)
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("messages = %#v, want instructions and user", messages)
	}
}

func TestAdapterRefreshesOn401BeforeRetryingCatalog(t *testing.T) {
	body, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	var currentCalls, refreshCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer old-access":
			currentCalls++
			w.WriteHeader(http.StatusUnauthorized)
		case "Bearer new-access":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		default:
			http.Error(w, "bad token", http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	account := &fakeAccount{
		current: Credentials{AccessToken: "old-access", RefreshToken: "old-refresh", UID: "user-1"},
		refresh: Credentials{AccessToken: "new-access", RefreshToken: "new-refresh", UID: "user-1"},
		onRefresh: func(rejected string) {
			refreshCalls++
			if rejected != "old-access" {
				t.Errorf("refresh rejected token = %q", rejected)
			}
		},
	}
	adapter := New(Config{BaseURL: server.URL, Realm: RealmCN}, account, server.Client())
	if _, err := adapter.ListModels(context.Background(), "wb"); err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if currentCalls != 1 || refreshCalls != 1 {
		t.Fatalf("current calls = %d, refresh calls = %d, want 1/1", currentCalls, refreshCalls)
	}
}

func TestAdapterErrorDoesNotLeakAccessToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "access-secret appears in an upstream body", http.StatusInternalServerError)
	}))
	defer server.Close()
	adapter := New(Config{BaseURL: server.URL, Realm: RealmCN}, &fakeAccount{current: testCredentials()}, server.Client())
	_, err := adapter.ListModels(context.Background(), "wb")
	if err == nil {
		t.Fatal("ListModels() succeeded, want upstream failure")
	}
	if strings.Contains(err.Error(), "access-secret") {
		t.Fatalf("error leaked access token: %v", err)
	}
}

func testCredentials() Credentials {
	return Credentials{AccessToken: "access-secret", RefreshToken: "refresh-secret", UID: "user-1"}
}

func jsonDecode(reader io.Reader, value any) error {
	return json.NewDecoder(reader).Decode(value)
}

type fakeAccount struct {
	mu        sync.Mutex
	current   Credentials
	refresh   Credentials
	onRefresh func(string)
}

func (a *fakeAccount) Current(context.Context) (Credentials, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.current, nil
}

func (a *fakeAccount) Refresh(_ context.Context, rejected string) (Credentials, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.onRefresh != nil {
		a.onRefresh(rejected)
	}
	if a.refresh.AccessToken == "" {
		return Credentials{}, errors.New("refresh failed")
	}
	a.current = a.refresh
	return a.current, nil
}

func collectEvents(t *testing.T, stream modelgw.TurnStream) []modelgw.Event {
	t.Helper()
	var events []modelgw.Event
	for {
		event, err := stream.Next(context.Background())
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		events = append(events, event)
	}
}

func assertEventKinds(t *testing.T, events []modelgw.Event, want []modelgw.EventKind) {
	t.Helper()
	if len(events) != len(want) {
		t.Fatalf("events = %+v, want kinds %v", events, want)
	}
	for index := range want {
		if events[index].Kind != want[index] {
			t.Fatalf("event %d kind = %q, want %q", index, events[index].Kind, want[index])
		}
	}
}
