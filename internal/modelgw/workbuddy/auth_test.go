package workbuddy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFileAccountImportsNestedAuthAndRefreshesOnceConcurrently(t *testing.T) {
	var refreshCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/plugin/auth/token/refresh" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("X-Refresh-Token"); got != "refresh-old" {
			t.Errorf("X-Refresh-Token = %q", got)
		}
		if got := r.Header.Get("X-User-Id"); got != "user-1" {
			t.Errorf("X-User-Id = %q", got)
		}
		refreshCalls.Add(1)
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"accessToken":"access-new","refreshToken":"refresh-new","expiresIn":3600}}`))
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "auth.json")
	original := `{
  "auth": {"accessToken":"access-old","refreshToken":"refresh-old","expiresAt":1,"domain":"cn"},
  "account": {"uid":"user-1","enterpriseId":"enterprise-1"}
}`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	account, err := NewFileAccount(FileAccountConfig{Path: path, Realm: RealmCN, BaseURL: server.URL, Client: server.Client()})
	if err != nil {
		t.Fatalf("NewFileAccount() error = %v", err)
	}

	const callers = 8
	var wait sync.WaitGroup
	results := make(chan Credentials, callers)
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			credentials, err := account.Current(context.Background())
			if err != nil {
				errs <- err
				return
			}
			results <- credentials
		}()
	}
	wait.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("Current() error = %v", err)
	}
	for credentials := range results {
		if credentials.AccessToken != "access-new" || credentials.RefreshToken != "refresh-new" || credentials.UID != "user-1" || credentials.EnterpriseID != "enterprise-1" {
			t.Fatalf("credentials = %+v", credentials)
		}
	}
	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("refresh calls = %d, want 1", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("auth mode = %o, want 600", got)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(saved, &stored); err != nil {
		t.Fatalf("saved auth is not JSON: %v", err)
	}
	if stored["accessToken"] != "access-new" {
		t.Fatalf("saved access token = %v, want access-new", stored["accessToken"])
	}
}

func TestFileAccountRefreshReusesTokenAlreadyChangedByAnotherCaller(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(`{"data":{"accessToken":"unexpected"}}`))
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "auth.json")
	auth := `{"accessToken":"access-new","refreshToken":"refresh-new","expiresAt":4102444800,"uid":"user-1"}`
	if err := os.WriteFile(path, []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
	account, err := NewFileAccount(FileAccountConfig{Path: path, Realm: RealmCN, BaseURL: server.URL, Client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := account.Refresh(context.Background(), "access-old")
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if credentials.AccessToken != "access-new" || requests.Load() != 0 {
		t.Fatalf("credentials = %+v, requests = %d, want already-changed token without request", credentials, requests.Load())
	}
}
