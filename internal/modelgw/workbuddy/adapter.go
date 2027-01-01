package workbuddy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

var (
	ErrAuthentication = modelgw.ErrAuthentication
	ErrUpstream       = modelgw.ErrUpstream
)

type Config struct {
	BaseURL      string
	Realm        Realm
	Capabilities map[modelgw.ModelID]modelgw.ModelCapabilities
}

type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

type Adapter struct {
	config  Config
	account Account
	client  HTTPClient
}

func New(config Config, account Account, client HTTPClient) *Adapter {
	if config.Realm == "" {
		config.Realm = RealmCN
	}
	if config.BaseURL == "" {
		config.BaseURL = config.Realm.baseURL()
	}
	config.BaseURL = strings.TrimRight(config.BaseURL, "/")
	if client == nil {
		client = http.DefaultClient
	}
	return &Adapter{config: config, account: account, client: client}
}

func (a *Adapter) ListModels(ctx context.Context, instance modelgw.InstanceID) ([]modelgw.Model, error) {
	paths := []string{"/console/enterprises/personal/models", "/v2/enterprises/personal/models", "/v3/config"}
	if a.config.Realm == RealmGlobal {
		paths = []string{"/v2/enterprises/personal/models", "/console/enterprises/personal/models", "/v3/config"}
	}
	for _, path := range paths {
		response, err := a.do(ctx, http.MethodGet, path, nil, false)
		if err != nil {
			if errors.Is(err, ErrAuthentication) {
				return nil, err
			}
			continue
		}
		body, readErr := readLimited(response.Body, 4<<20)
		response.Body.Close()
		if readErr != nil || response.StatusCode < 200 || response.StatusCode >= 300 {
			continue
		}
		catalog, parseErr := parseCatalog(body)
		if parseErr != nil || len(catalog) == 0 {
			continue
		}
		models := make([]modelgw.Model, 0, len(catalog))
		for _, model := range catalog {
			models = append(models, modelFromCatalog(instance, model, a.config.Capabilities))
		}
		return models, nil
	}
	return nil, fmt.Errorf("%w: model catalog unavailable", ErrUpstream)
}

func (a *Adapter) Open(ctx context.Context, _ modelgw.InstanceID, model modelgw.ModelID, req modelgw.TurnRequest) (modelgw.TurnStream, error) {
	body, tools, err := translateRequest(model, req)
	if err != nil {
		return nil, err
	}
	response, err := a.do(ctx, http.MethodPost, "/v2/chat/completions", body, true)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusUnauthorized {
		response.Body.Close()
		return nil, fmt.Errorf("%w: access token rejected", ErrAuthentication)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		response.Body.Close()
		return nil, fmt.Errorf("%w: status %d", ErrUpstream, response.StatusCode)
	}
	return newChatStreamWithTools(response.Body, tools), nil
}

func (a *Adapter) do(ctx context.Context, method, path string, body []byte, chat bool) (*http.Response, error) {
	if a.account == nil {
		return nil, fmt.Errorf("%w: account is not configured", ErrAuthentication)
	}
	credentials, err := a.account.Current(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: account is not available", ErrAuthentication)
	}
	for attempt := 0; attempt < 2; attempt++ {
		request, err := http.NewRequestWithContext(ctx, method, a.config.BaseURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("%w: request could not be built", ErrUpstream)
		}
		if chat {
			applyChatHeaders(request, a.config.Realm, credentials)
		} else {
			applyCommonHeaders(request, a.config.Realm, credentials)
		}
		response, err := a.client.Do(request)
		if err != nil {
			return nil, fmt.Errorf("%w: network request failed", ErrUpstream)
		}
		if response.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return response, nil
		}
		response.Body.Close()
		refreshed, refreshErr := a.account.Refresh(ctx, credentials.AccessToken)
		if refreshErr != nil {
			return nil, fmt.Errorf("%w: token refresh failed", ErrAuthentication)
		}
		credentials = refreshed
	}
	return nil, fmt.Errorf("%w: access token rejected", ErrAuthentication)
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(reader, limit+1))
}
