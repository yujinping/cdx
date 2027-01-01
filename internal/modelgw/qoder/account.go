package qoder

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yujinping/cdx/internal/modelgw"
)

const defaultBaseURL = "https://api.qoder.com"

// TokenSource supplies credentials for one model-call permission scope.
type TokenSource interface {
	Token(context.Context, string) (string, error)
}

type cachedToken struct {
	value  string
	expiry time.Time
}

// ServiceAccount exchanges a Qoder service-account key for short-lived tokens.
// The long-lived key and issued tokens stay in memory and never appear in errors.
type ServiceAccount struct {
	key    string
	base   string
	client *http.Client

	mu     sync.Mutex
	tokens map[string]cachedToken
}

func NewServiceAccount(key, baseURL string, client *http.Client) *ServiceAccount {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultBaseURL
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &ServiceAccount{
		key:    key,
		base:   strings.TrimRight(baseURL, "/"),
		client: client,
		tokens: make(map[string]cachedToken),
	}
}

func (a *ServiceAccount) Token(ctx context.Context, scope string) (string, error) {
	if strings.TrimSpace(a.key) == "" {
		return "", fmt.Errorf("%w: Qoder service-account credential is unavailable", modelgw.ErrAuthentication)
	}
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "", fmt.Errorf("%w: Qoder credential scope is required", modelgw.ErrAuthentication)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if cached, ok := a.tokens[scope]; ok && cached.value != "" && cached.expiry.After(now.Add(time.Minute)) {
		return cached.value, nil
	}
	return a.fetchLocked(ctx, scope, now)
}

// Refresh replaces a token rejected by the model interface. A concurrent caller
// that already replaced the rejected value wins without issuing another token.
func (a *ServiceAccount) Refresh(ctx context.Context, scope, rejected string) (string, error) {
	if strings.TrimSpace(a.key) == "" {
		return "", fmt.Errorf("%w: Qoder service-account credential is unavailable", modelgw.ErrAuthentication)
	}
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "", fmt.Errorf("%w: Qoder credential scope is required", modelgw.ErrAuthentication)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if cached, ok := a.tokens[scope]; ok && cached.value != "" && cached.value != rejected && cached.expiry.After(now.Add(time.Minute)) {
		return cached.value, nil
	}
	return a.fetchLocked(ctx, scope, now)
}

func (a *ServiceAccount) fetchLocked(ctx context.Context, scope string, now time.Time) (string, error) {
	body, _ := json.Marshal(map[string]any{"scope": scope, "expirationSeconds": 3600})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"/v1/service-accounts/tokens", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("%w: could not create Qoder token request", modelgw.ErrAuthentication)
	}
	req.Header.Set("Authorization", "Bearer "+a.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: Qoder credential refresh failed", modelgw.ErrAuthentication)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return "", fmt.Errorf("%w: Qoder credential refresh returned HTTP %d", modelgw.ErrAuthentication, res.StatusCode)
	}
	var issued struct {
		AccessToken string `json:"accessToken"`
		ExpiresIn   int64  `json:"expiresIn"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&issued); err != nil || issued.AccessToken == "" {
		return "", fmt.Errorf("%w: Qoder credential refresh returned an invalid response", modelgw.ErrAuthentication)
	}
	lifetime := time.Duration(issued.ExpiresIn) * time.Second
	if lifetime <= 0 {
		lifetime = 5 * time.Minute
	}
	a.tokens[scope] = cachedToken{value: issued.AccessToken, expiry: now.Add(lifetime)}
	return issued.AccessToken, nil
}
