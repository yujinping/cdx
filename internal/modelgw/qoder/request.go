package qoder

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

type tokenRefresher interface {
	Refresh(context.Context, string, string) (string, error)
}

func (a *Adapter) doRequest(ctx context.Context, method, scope, path string, body []byte, accept string, anthropic bool) (*http.Response, error) {
	token, err := a.account.Token(ctx, scope)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		httpReq, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, errors.New("could not create Qoder model request")
		}
		httpReq.Header.Set("Authorization", "Bearer "+token)
		if len(body) > 0 {
			httpReq.Header.Set("Content-Type", "application/json")
		}
		if accept != "" {
			httpReq.Header.Set("Accept", accept)
		}
		if anthropic {
			httpReq.Header.Set("anthropic-version", "2023-06-01")
		}
		response, err := a.client.Do(httpReq)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: Qoder model request failed", modelgw.ErrUpstream)
		}
		if response.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return response, nil
		}
		refresher, ok := a.account.(tokenRefresher)
		if !ok {
			return response, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		response.Body.Close()
		refreshed, err := refresher.Refresh(ctx, scope, token)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("%w: Qoder credential refresh failed", modelgw.ErrAuthentication)
		}
		if strings.TrimSpace(refreshed) == "" {
			return nil, fmt.Errorf("%w: Qoder credential refresh returned no token", modelgw.ErrAuthentication)
		}
		token = refreshed
	}
	return nil, fmt.Errorf("%w: Qoder credential refresh failed", modelgw.ErrAuthentication)
}
