package host

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	mg "github.com/yujinping/cdx/internal/modelgw"
)

type loginFakeAdapter struct {
	mu       sync.Mutex
	starts   int
	polls    int
	doneAt   int
	logout   int
	lastURL  string
	failPoll bool
}

func (f *loginFakeAdapter) ListModels(context.Context, mg.InstanceID) ([]mg.Model, error) {
	return nil, nil
}

func (f *loginFakeAdapter) Open(context.Context, mg.InstanceID, mg.ModelID, mg.TurnRequest) (mg.TurnStream, error) {
	return nil, errors.New("not used")
}

func (f *loginFakeAdapter) StartLogin(context.Context) (mg.LoginChallenge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts++
	url := "https://example.test/login?state=s" + string(rune('0'+f.starts))
	f.lastURL = url
	return mg.LoginChallenge{URL: url, State: "state", ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func (f *loginFakeAdapter) PollLogin(context.Context, string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	if f.failPoll {
		return false, mg.ErrUpstream
	}
	return f.doneAt > 0 && f.polls >= f.doneAt, nil
}

func (f *loginFakeAdapter) Logout(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.logout++
	return nil
}

func newLoginHost(t *testing.T, adapter mg.Adapter) *Host {
	t.Helper()
	h := NewHost()
	if err := h.Register(InstanceConfig{ID: "work", DisplayName: "WorkBuddy", AdapterName: "workbuddy"}, adapter); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHostLoginFlowAndSingleFlight(t *testing.T) {
	old := loginPollInterval
	loginPollInterval = 5 * time.Millisecond
	defer func() { loginPollInterval = old }()

	adapter := &loginFakeAdapter{doneAt: 2}
	h := newLoginHost(t, adapter)
	status, err := h.BeginLogin(context.Background(), "work")
	if err != nil || status.State != mg.LoginPending || status.URL == "" {
		t.Fatalf("BeginLogin = %+v, %v", status, err)
	}
	second, err := h.BeginLogin(context.Background(), "work")
	if err != nil || second.URL != status.URL {
		t.Fatalf("second BeginLogin = %+v, %v, want the same pending login", second, err)
	}
	if adapter.starts != 1 {
		t.Fatalf("starts = %d, want a single in-flight login", adapter.starts)
	}
	deadline := time.Now().Add(2 * time.Second)
	for h.LoginStatus("work").State == mg.LoginPending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	final := h.LoginStatus("work")
	if final.State != mg.LoginAuthorized {
		t.Fatalf("final login status = %+v, want authorized", final)
	}
	if final.URL != "" {
		t.Fatalf("the auth URL must not be reported after the login ends: %+v", final)
	}
}

func TestHostLoginCancelAndLogout(t *testing.T) {
	old := loginPollInterval
	loginPollInterval = time.Hour
	defer func() { loginPollInterval = old }()

	adapter := &loginFakeAdapter{}
	h := newLoginHost(t, adapter)
	if _, err := h.BeginLogin(context.Background(), "work"); err != nil {
		t.Fatal(err)
	}
	if err := h.CancelLogin("work"); err != nil {
		t.Fatal(err)
	}
	if status := h.LoginStatus("work"); status.State != mg.LoginCanceled {
		t.Fatalf("status after cancel = %+v", status)
	}
	if err := h.Logout(context.Background(), "work"); err != nil {
		t.Fatal(err)
	}
	if adapter.logout != 1 {
		t.Fatalf("logout calls = %d, want 1", adapter.logout)
	}
	if status := h.LoginStatus("work"); status.State != mg.LoginNone {
		t.Fatalf("status after logout = %+v", status)
	}
}

func TestHostLoginFailureAndUnsupported(t *testing.T) {
	old := loginPollInterval
	loginPollInterval = 5 * time.Millisecond
	defer func() { loginPollInterval = old }()

	adapter := &loginFakeAdapter{failPoll: true}
	h := newLoginHost(t, adapter)
	if _, err := h.BeginLogin(context.Background(), "work"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for h.LoginStatus("work").State == mg.LoginPending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if status := h.LoginStatus("work"); status.State != mg.LoginFailed || status.Error == "" {
		t.Fatalf("status = %+v, want failed with a reason", status)
	}

	plain := NewHost()
	if err := plain.Register(InstanceConfig{ID: "qoder", AdapterName: "qoder"}, noLoginAdapter{}); err != nil {
		t.Fatal(err)
	}
	if plain.LoginCapable("qoder") {
		t.Fatal("an adapter without login must not report login capability")
	}
	if _, err := plain.BeginLogin(context.Background(), "qoder"); !errors.Is(err, mg.ErrLoginUnsupported) {
		t.Fatalf("BeginLogin on qoder err = %v, want ErrLoginUnsupported", err)
	}
	if _, err := plain.BeginLogin(context.Background(), "missing"); !errors.Is(err, mg.ErrInstanceNotFound) {
		t.Fatalf("BeginLogin on unknown instance err = %v", err)
	}
}

type noLoginAdapter struct{}

func (noLoginAdapter) ListModels(context.Context, mg.InstanceID) ([]mg.Model, error) { return nil, nil }
func (noLoginAdapter) Open(context.Context, mg.InstanceID, mg.ModelID, mg.TurnRequest) (mg.TurnStream, error) {
	return nil, errors.New("not used")
}
