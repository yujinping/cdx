package workbuddy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestFileAccountDeviceLogin(t *testing.T) {
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/plugin/auth/state":
			if r.Method != http.MethodPost || r.URL.Query().Get("platform") != "CLI" {
				t.Errorf("start request = %s %s", r.Method, r.URL.String())
			}
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"state":"st-1","authUrl":"https://example.test/login?state=st-1"}}`)
		case "/v2/plugin/auth/token":
			if r.URL.Query().Get("state") != "st-1" {
				t.Errorf("poll state = %q", r.URL.Query().Get("state"))
			}
			if polls.Add(1) == 1 {
				_, _ = fmt.Fprint(w, `{"code":0,"data":{}}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"accessToken":"at-new","refreshToken":"rt-new","expiresIn":3600}}`)
		case "/v2/plugin/login/account":
			if r.Header.Get("Authorization") != "Bearer at-new" {
				t.Errorf("account auth = %q", r.Header.Get("Authorization"))
			}
			_, _ = fmt.Fprint(w, `{"code":0,"data":{"uid":"uid-1","nickname":"Nick"}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "credentials", "workbuddy.json")
	account, err := NewFileAccount(FileAccountConfig{Path: path, BaseURL: server.URL, Client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	start, err := account.StartLogin(context.Background())
	if err != nil {
		t.Fatalf("StartLogin: %v", err)
	}
	if start.AuthURL != "https://example.test/login?state=st-1" || start.State != "st-1" || start.ExpiresAt.IsZero() {
		t.Fatalf("start = %+v", start)
	}
	done, err := account.PollLogin(context.Background(), start.State)
	if err != nil || done {
		t.Fatalf("first poll: done=%v err=%v, want pending", done, err)
	}
	if _, err := account.Current(context.Background()); err == nil {
		t.Fatal("credentials must not exist before the login completes")
	}
	done, err = account.PollLogin(context.Background(), start.State)
	if err != nil || !done {
		t.Fatalf("second poll: done=%v err=%v, want authorized", done, err)
	}
	credentials, err := account.Current(context.Background())
	if err != nil || credentials.AccessToken != "at-new" || credentials.RefreshToken != "rt-new" || credentials.UID != "uid-1" {
		t.Fatalf("credentials = %+v, %v", credentials, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("credential file mode = %v, %v", info.Mode().Perm(), err)
	}
	if err := account.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("credential file should be removed: %v", err)
	}
	if _, err := account.Current(context.Background()); err == nil {
		t.Fatal("Current after Logout must fail")
	}
}

func TestAdapterWithoutFileLoginIsNotLoginCapable(t *testing.T) {
	adapter := New(Config{BaseURL: "http://127.0.0.1:1"}, keyOnlyAccount{}, nil)
	if _, err := adapter.StartLogin(context.Background()); err == nil {
		t.Fatal("an account without login must not start a login")
	}
}

type keyOnlyAccount struct{}

func (keyOnlyAccount) Current(context.Context) (Credentials, error) { return Credentials{}, nil }
func (keyOnlyAccount) Refresh(context.Context, string) (Credentials, error) {
	return Credentials{}, nil
}
