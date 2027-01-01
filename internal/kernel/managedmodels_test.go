package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	mg "github.com/yujinping/cdx/internal/modelgw"
)

type kernelManagedSource struct {
	infos   []mg.InstanceInfo
	catalog mg.Catalog
	targets map[mg.InstanceID]mg.ProviderTarget
	env     []string
}

func (s kernelManagedSource) Instances() []mg.InstanceInfo       { return s.infos }
func (s kernelManagedSource) Catalog(context.Context) mg.Catalog { return s.catalog }
func (s kernelManagedSource) Target(instance mg.InstanceID) (mg.ProviderTarget, error) {
	target, ok := s.targets[instance]
	if !ok {
		return mg.ProviderTarget{}, mg.ErrInstanceNotFound
	}
	return target, nil
}
func (s kernelManagedSource) Environment() []string { return s.env }

func managedTestModel(instance mg.InstanceID, model string, vision bool) mg.Model {
	state := mg.CapabilityUnsupported
	image := mg.ImageCapability{State: state}
	if vision {
		image = mg.ImageCapability{State: mg.CapabilitySupported, MaxImages: 2, MaxBytesPerImage: 100, MaxTotalBytes: 200,
			MediaTypes: []string{"image/png"}, Sources: []mg.ImageSource{mg.ImageSourceData}, Placements: []mg.ImagePlacement{mg.ImagePlacementMessage}}
	}
	return mg.Model{
		Key: mg.ModelKey{Instance: instance, Model: mg.ModelID(model)}, DisplayName: model + " display", ContextWindow: 64000,
		Capabilities: mg.ModelCapabilities{Vision: image, Tools: mg.ToolSupport{Function: mg.CapabilitySupported, Custom: mg.CapabilityUnsupported}},
	}
}

func TestManagedModelsCoexistWithConfiguredSources(t *testing.T) {
	dir := t.TempDir()
	catalog := writeModelCatalogFixture(t, dir, "base.json", catalogEntry("base-a", "Base A", "base", "", nil, "list"))
	writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "base-a"
model_provider = "base-provider"
model_catalog_json = %q
[model_providers.base-provider]
name = "Base"
base_url = "https://base.invalid/v1"
`, catalog))
	source := kernelManagedSource{
		infos: []mg.InstanceInfo{{ID: "acct", DisplayName: "Account", AdapterName: "workbuddy"}},
		catalog: mg.Catalog{Models: []mg.Model{
			managedTestModel("acct", "text", false),
			managedTestModel("acct", "vision", true),
		}},
		targets: map[mg.InstanceID]mg.ProviderTarget{"acct": {ProviderID: "cdx_modelgw_acct", BaseURL: "http://127.0.0.1:4100/providers/acct/v1", EnvKey: "CDX_MODEL_GATEWAY_TOKEN"}},
	}
	k := New(Config{ModelConfigDir: dir, ManagedProviders: source})
	choices := k.ModelChoices(context.Background(), "", "")
	if len(choices) != 3 {
		t.Fatalf("choices = %+v, want base plus two managed models", choices)
	}
	byModel := map[string]ModelChoice{}
	for _, choice := range choices {
		byModel[choice.Value] = choice
	}
	if byModel["base-a"].SourceID != "base" || byModel["text"].SourceID != "managed:acct" {
		t.Fatalf("source identities = %+v", byModel)
	}
	if byModel["text"].ProviderID != "cdx_modelgw_acct" || byModel["text"].VisionInput != "unsupported" ||
		byModel["vision"].VisionInput != "supported" || byModel["vision"].FunctionTools != "supported" {
		t.Fatalf("managed capabilities/provider = text:%+v vision:%+v", byModel["text"], byModel["vision"])
	}
}

func TestManagedModelLayerUsesLocalResponsesProviderAndCatalog(t *testing.T) {
	stateDir := t.TempDir()
	source := kernelManagedSource{
		infos: []mg.InstanceInfo{{ID: "acct", DisplayName: "Work Account", AdapterName: "workbuddy"}},
		catalog: mg.Catalog{Models: []mg.Model{
			managedTestModel("acct", "text", false),
			managedTestModel("acct", "vision", true),
		}},
		targets: map[mg.InstanceID]mg.ProviderTarget{"acct": {ProviderID: "cdx_modelgw_acct", BaseURL: "http://127.0.0.1:4100/providers/acct/v1", EnvKey: "CDX_MODEL_GATEWAY_TOKEN"}},
		env:     []string{"CDX_MODEL_GATEWAY_TOKEN=process-secret"},
	}
	var rpcParams map[string]any
	k := New(Config{StateDir: stateDir, ManagedProviders: source})
	k.SetRPCCall(func(_ context.Context, method string, params any, _ time.Duration) (json.RawMessage, error) {
		if method != "thread/start" {
			t.Fatalf("method = %s", method)
		}
		encoded, err := json.Marshal(params)
		if err != nil || json.Unmarshal(encoded, &rpcParams) != nil {
			t.Fatalf("decode RPC params: %v", err)
		}
		return json.RawMessage(`{"thread":{"id":"t1"},"model":"vision","modelProvider":"cdx_modelgw_acct"}`), nil
	})
	selection := ModelSelection{Source: "managed:acct", Provider: "cdx_modelgw_acct", Model: "vision"}
	if _, err := k.RPCWithModelSelection(context.Background(), "thread/start", json.RawMessage(`{}`), time.Second, &selection); err != nil {
		t.Fatalf("RPCWithModelSelection: %v", err)
	}
	config := rpcParams["config"].(map[string]any)
	if config["model"] != "vision" || config["model_provider"] != "cdx_modelgw_acct" {
		t.Fatalf("model config = %#v", config)
	}
	if config["web_search"] != "disabled" {
		t.Fatalf("managed model hosted web search = %#v, want disabled", config["web_search"])
	}
	provider := config["model_providers"].(map[string]any)["cdx_modelgw_acct"].(map[string]any)
	if provider["name"] != "Work Account" || provider["base_url"] != "http://127.0.0.1:4100/providers/acct/v1" ||
		provider["wire_api"] != "responses" || provider["env_key"] != "CDX_MODEL_GATEWAY_TOKEN" || provider["api_key"] != nil {
		t.Fatalf("managed provider = %#v", provider)
	}
	catalogPath := config["model_catalog_json"].(string)
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		t.Fatalf("managed catalog: %v", err)
	}
	var document struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(raw, &document); err != nil || len(document.Models) != 2 {
		t.Fatalf("catalog = %s, %v", raw, err)
	}
	bySlug := map[string]map[string]any{}
	for _, model := range document.Models {
		bySlug[model["slug"].(string)] = model
	}
	if modalities := bySlug["text"]["input_modalities"].([]any); len(modalities) != 1 || modalities[0] != "text" {
		t.Fatalf("text modalities = %#v", modalities)
	}
	if modalities := bySlug["vision"]["input_modalities"].([]any); len(modalities) != 2 || modalities[1] != "image" {
		t.Fatalf("vision modalities = %#v", modalities)
	}
	if bySlug["vision"]["apply_patch_tool_type"] != nil {
		t.Fatalf("unsupported custom tools were enabled: %#v", bySlug["vision"])
	}
}

func TestManagedSelectionRejectsWrongIdentity(t *testing.T) {
	source := kernelManagedSource{
		infos: []mg.InstanceInfo{{ID: "acct"}}, catalog: mg.Catalog{Models: []mg.Model{managedTestModel("acct", "m", false)}},
		targets: map[mg.InstanceID]mg.ProviderTarget{"acct": {ProviderID: "p", BaseURL: "http://127.0.0.1:1/providers/acct/v1", EnvKey: "KEY"}},
	}
	k := New(Config{ManagedProviders: source})
	for _, selection := range []ModelSelection{
		{Source: "managed:other", Provider: "p", Model: "m"},
		{Source: "managed:acct", Provider: "wrong", Model: "m"},
		{Source: "managed:acct", Provider: "p", Model: "missing"},
	} {
		if _, err := k.modelConfigLayer(context.Background(), selection); err == nil {
			t.Fatalf("selection %+v was accepted", selection)
		}
	}
	if _, err := New(Config{}).modelConfigLayer(context.Background(), ModelSelection{Source: "managed:acct", Provider: "p", Model: "m"}); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("missing managed source error = %v", err)
	}
}

func TestManagedCatalogIssueUsesStableNonSensitiveReason(t *testing.T) {
	source := kernelManagedSource{
		infos: []mg.InstanceInfo{{ID: "acct", DisplayName: "Account", AdapterName: "qoder"}},
		catalog: mg.Catalog{Issues: []mg.CatalogIssue{{
			Instance: "acct",
			Err:      fmt.Errorf("%w: Bearer leaked-token from https://private.invalid", mg.ErrAuthentication),
		}}},
	}
	k := New(Config{ManagedProviders: source})
	choices := k.managedModelChoices(context.Background())
	if len(choices) != 1 || choices[0].DisabledReason != "账号凭据不可用" {
		t.Fatalf("managed unavailable reason = %+v", choices)
	}
}
