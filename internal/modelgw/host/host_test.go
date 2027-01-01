package host

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	mg "github.com/yujinping/cdx/internal/modelgw"
)

type hostTestAdapter struct {
	models []mg.Model
	block  bool
}

func (a hostTestAdapter) ListModels(ctx context.Context, instance mg.InstanceID) ([]mg.Model, error) {
	if a.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return a.models, nil
}

func (a hostTestAdapter) Open(context.Context, mg.InstanceID, mg.ModelID, mg.TurnRequest) (mg.TurnStream, error) {
	return nil, errors.New("not implemented")
}

func TestHostUsesLoopbackRandomCredentialAndIsolatesInstanceFailures(t *testing.T) {
	host := NewHost()
	good := hostTestAdapter{models: []mg.Model{{Key: mg.ModelKey{Instance: "good", Model: "m"}, DisplayName: "M"}}}
	if err := host.Register(InstanceConfig{ID: "good", DisplayName: "Good", AdapterName: "test"}, good); err != nil {
		t.Fatal(err)
	}
	if err := host.Register(InstanceConfig{ID: "bad", DisplayName: "Bad", AdapterName: "test"}, badHostAdapter{}); err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	if !strings.HasPrefix(host.BaseURL(), "http://127.0.0.1:") {
		t.Fatalf("base URL = %q, want IPv4 loopback", host.BaseURL())
	}
	if len(host.Token()) < 32 {
		t.Fatalf("token is too short")
	}
	second := NewHost()
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if host.Token() == second.Token() {
		t.Fatal("two hosts used the same credential")
	}

	request, _ := http.NewRequest(http.MethodGet, host.BaseURL()+"/v1/models", nil)
	request.Header.Set("Authorization", "Bearer "+host.Token())
	res, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"id":"m"`) {
		t.Fatalf("models response = %d %s", res.StatusCode, body)
	}
}

type badHostAdapter struct{}

func (badHostAdapter) ListModels(context.Context, mg.InstanceID) ([]mg.Model, error) {
	return nil, errors.New("catalog unavailable")
}

func (badHostAdapter) Open(context.Context, mg.InstanceID, mg.ModelID, mg.TurnRequest) (mg.TurnStream, error) {
	return nil, errors.New("not implemented")
}

func TestHostCloseCancelsActiveRequest(t *testing.T) {
	host := NewHost()
	blocker := hostTestAdapter{block: true}
	if err := host.Register(InstanceConfig{ID: "slow", AdapterName: "test"}, blocker); err != nil {
		t.Fatal(err)
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		request, _ := http.NewRequest(http.MethodGet, host.BaseURL()+"/v1/models", nil)
		request.Header.Set("Authorization", "Bearer "+host.Token())
		res, err := http.DefaultClient.Do(request)
		if res != nil {
			res.Body.Close()
		}
		status := 0
		if res != nil {
			status = res.StatusCode
		}
		done <- result{status: status, err: err}
	}()
	time.Sleep(30 * time.Millisecond)
	if err := host.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.err == nil && result.status >= 200 && result.status < 300 {
			t.Fatalf("active request unexpectedly completed successfully with HTTP %d", result.status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not cancel the active request")
	}
}

func TestHostTargetIdentityDoesNotUseDisplayName(t *testing.T) {
	host := NewHost()
	for _, id := range []mg.InstanceID{"one", "two"} {
		if err := host.Register(InstanceConfig{ID: id, DisplayName: "Same", AdapterName: "test"}, hostTestAdapter{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	one, err := host.Target("one")
	if err != nil {
		t.Fatal(err)
	}
	two, err := host.Target("two")
	if err != nil {
		t.Fatal(err)
	}
	if one.ProviderID == two.ProviderID || one.BaseURL == two.BaseURL {
		t.Fatalf("same-name instances collided: %+v %+v", one, two)
	}
	if one.EnvKey != GatewayTokenEnvironment || one.EnvKey == host.Token() {
		t.Fatalf("credential environment = %q", one.EnvKey)
	}
}
