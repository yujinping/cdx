package web

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	mg "github.com/yujinping/cdx/internal/modelgw"
)

type loginManagedSource struct {
	webManagedSource
	mu       sync.Mutex
	status   mg.LoginStatus
	starts   int
	logout   int
	beginErr error
}

func (s *loginManagedSource) LoginCapable(instance mg.InstanceID) bool {
	return instance == "acct"
}

func (s *loginManagedSource) BeginLogin(context.Context, mg.InstanceID) (mg.LoginStatus, error) {
	if s.beginErr != nil {
		return mg.LoginStatus{}, s.beginErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starts++
	s.status = mg.LoginStatus{State: mg.LoginPending, URL: "https://example.test/login?state=st-1", ExpiresAt: time.Now().Add(time.Minute)}
	return s.status, nil
}

func (s *loginManagedSource) LoginStatus(mg.InstanceID) mg.LoginStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *loginManagedSource) CancelLogin(mg.InstanceID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.State == mg.LoginPending {
		s.status = mg.LoginStatus{State: mg.LoginCanceled}
	}
	return nil
}

func (s *loginManagedSource) Logout(context.Context, mg.InstanceID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logout++
	s.status = mg.LoginStatus{State: mg.LoginNone}
	return nil
}

func (s *loginManagedSource) authorize() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = mg.LoginStatus{State: mg.LoginAuthorized}
}

// TestModelgwLoginAPI: the login endpoints expose only the auth URL while a
// login is pending and only the state afterwards.
func TestModelgwLoginAPI(t *testing.T) {
	source := &loginManagedSource{}
	_, ts, _ := newServerWithConfig(t, func(cfg *Config) {
		cfg.CodexHome = t.TempDir()
		cfg.ManagedProviders = source
	})

	res := request(t, ts, "POST", "/api/modelgw/instances/acct/login", map[string]any{}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("login status = %d", res.StatusCode)
	}
	body := decode(t, res)
	if body["status"] != "pending" || !strings.Contains(fmt.Sprint(body["url"]), "https://example.test/login") || body["expiresAt"] == nil {
		t.Fatalf("login body = %#v", body)
	}
	if _, ok := body["state"]; ok {
		t.Fatalf("login response must not expose the opaque state: %#v", body)
	}

	res = request(t, ts, "GET", "/api/modelgw/instances/acct/login", nil, nil)
	status := decode(t, res)
	if status["status"] != "pending" || status["url"] == nil {
		t.Fatalf("login status = %#v", status)
	}

	source.authorize()
	res = request(t, ts, "GET", "/api/modelgw/instances/acct/login", nil, nil)
	status = decode(t, res)
	if status["status"] != "authorized" {
		t.Fatalf("login status after authorize = %#v", status)
	}
	if _, ok := status["url"]; ok {
		t.Fatalf("the auth URL must disappear after the login ends: %#v", status)
	}

	res = request(t, ts, "POST", "/api/modelgw/instances/acct/logout", map[string]any{}, nil)
	if res.StatusCode != 200 || decode(t, res)["ok"] != true {
		t.Fatalf("logout failed: %d", res.StatusCode)
	}
	if source.logout != 1 {
		t.Fatalf("logout calls = %d, want 1", source.logout)
	}
}

func TestModelgwLoginAPIErrors(t *testing.T) {
	source := &loginManagedSource{beginErr: mg.ErrLoginUnsupported}
	_, ts, _ := newServerWithConfig(t, func(cfg *Config) {
		cfg.ManagedProviders = source
	})
	res := request(t, ts, "POST", "/api/modelgw/instances/qoder/login", map[string]any{}, nil)
	if res.StatusCode != 400 {
		t.Fatalf("unsupported login status = %d, want 400", res.StatusCode)
	}
	res.Body.Close()

	source.beginErr = mg.ErrInstanceNotFound
	res = request(t, ts, "POST", "/api/modelgw/instances/missing/login", map[string]any{}, nil)
	if res.StatusCode != 404 {
		t.Fatalf("unknown instance status = %d, want 404", res.StatusCode)
	}
	res.Body.Close()

	source.beginErr = mg.ErrAuthentication
	res = request(t, ts, "POST", "/api/modelgw/instances/acct/login", map[string]any{}, nil)
	if res.StatusCode != 502 {
		t.Fatalf("auth failure status = %d, want 502", res.StatusCode)
	}
	body := decode(t, res)
	if msg := fmt.Sprint(body["error"]); strings.Contains(msg, "token") || strings.Contains(msg, "secret") {
		t.Fatalf("error leaked a credential: %q", msg)
	}

	// Cancel turns a pending login into canceled.
	source.beginErr = nil
	if _, err := source.BeginLogin(context.Background(), "acct"); err != nil {
		t.Fatal(err)
	}
	res = request(t, ts, "POST", "/api/modelgw/instances/acct/login/cancel", map[string]any{}, nil)
	if res.StatusCode != 200 || decode(t, res)["status"] != "canceled" {
		t.Fatalf("cancel failed: %d", res.StatusCode)
	}
}
