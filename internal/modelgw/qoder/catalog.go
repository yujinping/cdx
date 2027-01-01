package qoder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/yujinping/cdx/internal/modelgw"
)

const catalogScope = "models.read"

type catalogModel struct {
	ID             modelgw.ModelID
	DisplayName    string
	Format         string
	Vision         bool
	ContextWindow  int
	DefaultContext int
}

type catalogCache struct {
	mu      sync.Mutex
	models  []catalogModel
	expires time.Time
}

func (a *Adapter) catalog(ctx context.Context) ([]catalogModel, error) {
	a.catalogCache.mu.Lock()
	defer a.catalogCache.mu.Unlock()
	if len(a.catalogCache.models) > 0 && time.Now().Before(a.catalogCache.expires) {
		return append([]catalogModel(nil), a.catalogCache.models...), nil
	}

	res, err := a.doRequest(ctx, http.MethodGet, catalogScope, "/v1/service-accounts/models", nil, "application/json", false)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil, fmt.Errorf("Qoder model catalog returned HTTP %d", res.StatusCode)
	}
	var wire struct {
		Models []struct {
			ModelID       string `json:"modelId"`
			DisplayName   string `json:"displayName"`
			Format        string `json:"format"`
			IsVL          bool   `json:"isVl"`
			MaxInput      int    `json:"maxInputTokens"`
			Enabled       *bool  `json:"enabled"`
			ContextConfig map[string]struct {
				TokenCount int  `json:"token_count"`
				IsDefault  bool `json:"is_default"`
			} `json:"contextConfig"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&wire); err != nil {
		return nil, errors.New("Qoder model catalog returned invalid JSON")
	}
	models := make([]catalogModel, 0, len(wire.Models))
	seen := make(map[modelgw.ModelID]bool, len(wire.Models))
	for _, item := range wire.Models {
		if item.Enabled != nil && !*item.Enabled {
			continue
		}
		id := modelgw.ModelID(strings.TrimSpace(item.ModelID))
		format := strings.ToLower(strings.TrimSpace(item.Format))
		if id == "" || seen[id] || (format != "openai" && format != "anthropic") {
			continue
		}
		seen[id] = true
		contextWindow := item.MaxInput
		defaultContext := 0
		for _, option := range item.ContextConfig {
			if option.TokenCount > contextWindow {
				contextWindow = option.TokenCount
			}
			if option.IsDefault {
				defaultContext = option.TokenCount
			}
		}
		models = append(models, catalogModel{
			ID: id, DisplayName: item.DisplayName, Format: format, Vision: item.IsVL,
			ContextWindow: contextWindow, DefaultContext: defaultContext,
		})
	}
	a.catalogCache.models = append([]catalogModel(nil), models...)
	a.catalogCache.expires = time.Now().Add(5 * time.Minute)
	return models, nil
}
