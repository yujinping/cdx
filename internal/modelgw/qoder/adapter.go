package qoder

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

// Config contains non-secret Qoder adapter configuration. Capabilities must only
// be supplied for concrete models whose protocol samples have been verified.
type Config struct {
	BaseURL      string
	HTTPClient   *http.Client
	Mode         string
	Capabilities map[modelgw.ModelID]modelgw.ModelCapabilities
}

// Adapter calls Qoder's model-level protocols. It never starts Qoder CLI, a Cloud
// Agent, or an agent session.
type Adapter struct {
	baseURL      string
	client       *http.Client
	account      TokenSource
	capabilities map[modelgw.ModelID]modelgw.ModelCapabilities
	catalogCache catalogCache
}

func New(config Config, account TokenSource) (*Adapter, error) {
	mode := strings.ToLower(strings.TrimSpace(config.Mode))
	if mode != "" && mode != "model" {
		return nil, errors.New("Qoder adapter only accepts the model inference mode")
	}
	if account == nil {
		return nil, fmt.Errorf("%w: Qoder model interface unavailable: credential source is missing", modelgw.ErrAuthentication)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	client := config.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	capabilities := make(map[modelgw.ModelID]modelgw.ModelCapabilities, len(config.Capabilities))
	for model, capability := range config.Capabilities {
		capabilities[model] = capability
	}
	return &Adapter{baseURL: baseURL, client: client, account: account, capabilities: capabilities}, nil
}

func (a *Adapter) ListModels(ctx context.Context, instance modelgw.InstanceID) ([]modelgw.Model, error) {
	if instance == "" {
		return nil, errors.New("Qoder provider instance is required")
	}
	catalog, err := a.catalog(ctx)
	if err != nil {
		return nil, err
	}
	models := make([]modelgw.Model, 0, len(catalog))
	for _, item := range catalog {
		capability := modelgw.ModelCapabilities{
			Vision: modelgw.ImageCapability{State: modelgw.CapabilityUnsupported},
			Tools:  modelgw.ToolSupport{Function: modelgw.CapabilityUnknown, Custom: modelgw.CapabilityUnknown},
		}
		if item.Vision {
			capability.Vision.State = modelgw.CapabilitySupported
		}
		if confirmed, ok := a.capabilities[item.ID]; ok {
			if confirmed.Vision.State != "" {
				capability.Vision = confirmed.Vision
			}
			if confirmed.Tools.Function != "" {
				capability.Tools.Function = confirmed.Tools.Function
			}
			if confirmed.Tools.Custom != "" {
				capability.Tools.Custom = confirmed.Tools.Custom
			}
			if !item.Vision && capability.Vision.State == modelgw.CapabilitySupported {
				capability.Vision = modelgw.ImageCapability{State: modelgw.CapabilityUnsupported}
			}
		}
		if item.Format != "openai" {
			capability.Tools.Custom = modelgw.CapabilityUnsupported
		}
		models = append(models, modelgw.Model{
			Key:           modelgw.ModelKey{Instance: instance, Model: item.ID},
			DisplayName:   item.DisplayName,
			ContextWindow: item.ContextWindow,
			Capabilities:  capability,
		})
	}
	return models, nil
}

func (a *Adapter) Open(ctx context.Context, instance modelgw.InstanceID, model modelgw.ModelID, req modelgw.TurnRequest) (modelgw.TurnStream, error) {
	if instance == "" || model == "" || req.Model.Instance != instance || req.Model.Model != model {
		return nil, fmt.Errorf("%w: invalid Qoder model key", modelgw.ErrInvalidRequest)
	}
	catalog, err := a.catalog(ctx)
	if err != nil {
		return nil, err
	}
	var selected *catalogModel
	for i := range catalog {
		if catalog[i].ID == model {
			selected = &catalog[i]
			break
		}
	}
	if selected == nil {
		return nil, modelgw.ErrModelNotFound
	}
	switch selected.Format {
	case "openai":
		return a.openChat(ctx, model, req)
	case "anthropic":
		return a.openMessages(ctx, model, req)
	default:
		return nil, fmt.Errorf("%w: Qoder model protocol %q is not verified", modelgw.ErrUnsupported, selected.Format)
	}
}
