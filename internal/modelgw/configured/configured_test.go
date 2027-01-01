package configured

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yujinping/cdx/internal/modelgw"
	"github.com/yujinping/cdx/internal/modelgw/host"
)

func TestInstallKeepsGoodInstancesAvailableWhenAnotherIsBroken(t *testing.T) {
	workbuddyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/console/enterprises/personal/models" {
			t.Errorf("workbuddy path = %s", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `{"models":[{"id":"wb-model","name":"WB Model","supportsToolCall":true,"maxInputTokens":64000}]}`)
	}))
	defer workbuddyServer.Close()
	qoderServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/service-accounts/tokens":
			if r.Header.Get("Authorization") != "Bearer qoder-secret" {
				t.Errorf("qoder token auth = %q", r.Header.Get("Authorization"))
			}
			_, _ = fmt.Fprint(w, `{"accessToken":"catalog-token","expiresIn":3600}`)
		case "/v1/service-accounts/models":
			_, _ = fmt.Fprint(w, `{"models":[{"modelId":"qoder-model","displayName":"Qoder Model","format":"openai","enabled":true,"maxInputTokens":128000}]}`)
		default:
			t.Errorf("qoder path = %s", r.URL.Path)
		}
	}))
	defer qoderServer.Close()

	dir := t.TempDir()
	authPath := filepath.Join(dir, "wb-auth.json")
	if err := os.WriteFile(authPath, []byte(`{"accessToken":"wb-access-secret","refreshToken":"wb-refresh-secret","uid":"user-1","expiresAt":4102444800}`), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "modelgw.toml")
	config := fmt.Sprintf(`[[instances]]
id = "work"
adapter = "workbuddy"
display_name = "Work Account"
base_url = %q
credential_file = "wb-auth.json"

[[instances]]
id = "qoder"
adapter = "qoder"
display_name = "Qoder Account"
base_url = %q
credential_env = "CDX_TEST_QODER_KEY"

[[instances]]
id = "broken"
adapter = "not-installed"
display_name = "Broken Account"
`, workbuddyServer.URL, qoderServer.URL)
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	gatewayHost := host.NewHost()
	env := func(name string) (string, bool) {
		if name == "CDX_TEST_QODER_KEY" {
			return "qoder-secret", true
		}
		return "", false
	}
	warnings := Install(gatewayHost, configPath, t.TempDir(), env, workbuddyServer.Client())
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want one broken-instance warning", warnings)
	}
	if err := gatewayHost.Start(); err != nil {
		t.Fatal(err)
	}
	defer gatewayHost.Close()

	infos := gatewayHost.Instances()
	if len(infos) != 3 {
		t.Fatalf("instances = %+v, want all configured instances", infos)
	}
	catalog := gatewayHost.Catalog(context.Background())
	if len(catalog.Models) != 2 {
		t.Fatalf("models = %+v, want the two working instances", catalog.Models)
	}
	if len(catalog.Issues) != 1 || catalog.Issues[0].Instance != "broken" {
		t.Fatalf("issues = %+v, want only the broken instance", catalog.Issues)
	}
	for _, value := range append(warnings, catalog.Issues[0].Err) {
		if strings.Contains(value.Error(), "secret") || strings.Contains(value.Error(), authPath) {
			t.Fatalf("diagnostic leaked credential or private path: %v", value)
		}
	}
}

func TestInstallMissingCredentialRegistersUnavailableInstance(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "modelgw.toml")
	if err := os.WriteFile(path, []byte(`[[instances]]
id = "work"
adapter = "workbuddy"
credential_file = "missing.json"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	gatewayHost := host.NewHost()
	if warnings := Install(gatewayHost, path, t.TempDir(), func(string) (string, bool) { return "", false }, nil); len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if err := gatewayHost.Start(); err != nil {
		t.Fatal(err)
	}
	defer gatewayHost.Close()
	catalog := gatewayHost.Catalog(context.Background())
	if len(catalog.Issues) != 1 || catalog.Issues[0].Instance != "work" {
		t.Fatalf("catalog = %+v, want unavailable work instance", catalog)
	}
	if strings.Contains(catalog.Issues[0].Err.Error(), dir) {
		t.Fatalf("credential path leaked: %v", catalog.Issues[0].Err)
	}
}

func TestInstallWithoutConfigRegistersNothing(t *testing.T) {
	gatewayHost := host.NewHost()
	if warnings := Install(gatewayHost, filepath.Join(t.TempDir(), "missing.toml"), t.TempDir(), nil, nil); len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if models := gatewayHost.Catalog(context.Background()).Models; len(models) != 0 {
		t.Fatalf("models without config = %+v", models)
	}
}

func TestInstallAppliesVerifiedCapabilitiesToOnlyTheNamedModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/console/enterprises/personal/models" {
			t.Errorf("path = %s", r.URL.Path)
			return
		}
		_, _ = fmt.Fprint(w, `{"models":[{"id":"vision","name":"Vision","supportsToolCall":true,"maxInputTokens":64000},{"id":"text","name":"Text","supportsToolCall":true,"maxInputTokens":64000}]}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wb-auth.json"), []byte(`{"accessToken":"token","refreshToken":"refresh","uid":"user","expiresAt":4102444800}`), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "modelgw.toml")
	config := fmt.Sprintf(`[[instances]]
id = "work"
adapter = "workbuddy"
base_url = %q
credential_file = "wb-auth.json"

[[instances.models]]
id = "vision"
vision = "supported"
max_images = 2
max_bytes_per_image = 1024
max_total_bytes = 2048
media_types = ["image/png"]
image_sources = ["data"]
image_placements = ["message"]
function_tools = "supported"
custom_tools = "unsupported"
`, server.URL)
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	gatewayHost := host.NewHost()
	if warnings := Install(gatewayHost, configPath, t.TempDir(), nil, server.Client()); len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	catalog := gatewayHost.Catalog(context.Background())
	if len(catalog.Models) != 2 {
		t.Fatalf("models = %+v, want two models", catalog.Models)
	}
	byID := make(map[modelgw.ModelID]modelgw.Model, len(catalog.Models))
	for _, model := range catalog.Models {
		byID[model.Key.Model] = model
	}
	vision := byID["vision"].Capabilities
	if vision.Vision.State != modelgw.CapabilitySupported || vision.Vision.MaxImages != 2 ||
		vision.Vision.MaxBytesPerImage != 1024 || vision.Vision.MaxTotalBytes != 2048 ||
		!equalStrings(vision.Vision.MediaTypes, []string{"image/png"}) ||
		vision.Tools.Function != modelgw.CapabilitySupported || vision.Tools.Custom != modelgw.CapabilityUnsupported {
		t.Fatalf("vision capability = %+v", vision)
	}
	text := byID["text"].Capabilities
	if text.Vision.State == modelgw.CapabilitySupported || text.Tools.Custom != modelgw.CapabilitySupported {
		t.Fatalf("text capability inherited another model's override: %+v", text)
	}
}

func TestInstallRejectsSupportedVisionWithoutConfirmedLimits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "modelgw.toml")
	if err := os.WriteFile(path, []byte(`[[instances]]
id = "qoder"
adapter = "qoder"
credential_env = "CDX_TEST_QODER_KEY"

[[instances.models]]
id = "vision"
vision = "supported"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	gatewayHost := host.NewHost()
	warnings := Install(gatewayHost, path, t.TempDir(), func(string) (string, bool) { return "secret", true }, nil)
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want one capability warning", warnings)
	}
	if err := gatewayHost.Start(); err != nil {
		t.Fatal(err)
	}
	defer gatewayHost.Close()
	catalog := gatewayHost.Catalog(context.Background())
	if len(catalog.Models) != 0 || len(catalog.Issues) != 1 || catalog.Issues[0].Instance != "qoder" {
		t.Fatalf("catalog = %+v, want unavailable instance without guessed image support", catalog)
	}
}

func TestParseModelCapabilitiesRejectsLimitsOutsideTheInternalContract(t *testing.T) {
	base := modelConfig{
		ID: "vision", Vision: "supported", MaxImages: 1, MaxBytesPerImage: 100, MaxTotalBytes: 100,
		MediaTypes: []string{"image/png"}, ImageSources: []string{"data"}, ImagePlacements: []string{"message"},
	}
	tests := []struct {
		name   string
		mutate func(*modelConfig)
	}{
		{name: "unknown source", mutate: func(item *modelConfig) { item.ImageSources = []string{"local-path"} }},
		{name: "unknown placement", mutate: func(item *modelConfig) { item.ImagePlacements = []string{"other"} }},
		{name: "not an image media type", mutate: func(item *modelConfig) { item.MediaTypes = []string{"text/plain"} }},
		{name: "total below one image", mutate: func(item *modelConfig) { item.MaxTotalBytes = 99 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := base
			tt.mutate(&item)
			if _, err := parseModelCapabilities([]modelConfig{item}); err == nil {
				t.Fatal("parseModelCapabilities accepted capabilities outside the adapter contract")
			}
		})
	}
}

func TestInstallRejectsCredentialFileReadableByOtherUsers(t *testing.T) {
	dir := t.TempDir()
	authPath := filepath.Join(dir, "wb-auth.json")
	if err := os.WriteFile(authPath, []byte(`{"accessToken":"token","refreshToken":"refresh","uid":"user"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(authPath, 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "modelgw.toml")
	if err := os.WriteFile(path, []byte(`[[instances]]
id = "work"
adapter = "workbuddy"
credential_file = "wb-auth.json"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	gatewayHost := host.NewHost()
	warnings := Install(gatewayHost, path, t.TempDir(), nil, nil)
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want insecure credential file rejected", warnings)
	}
	if err := gatewayHost.Start(); err != nil {
		t.Fatal(err)
	}
	defer gatewayHost.Close()
	if catalog := gatewayHost.Catalog(context.Background()); len(catalog.Models) != 0 || len(catalog.Issues) != 1 {
		t.Fatalf("catalog = %+v, want unavailable instance", catalog)
	}
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

// TestInstallAppliesModelAllowlist: model_ids keeps only the named models in
// the order written, ignores ids the catalog lacks, and rejects requests for
// the others without touching the upstream.
func TestInstallAppliesModelAllowlist(t *testing.T) {
	upstreamRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/console/enterprises/personal/models" {
			upstreamRequests++
			t.Errorf("unexpected upstream request %s", r.URL.Path)
			return
		}
		_, _ = fmt.Fprint(w, `{"models":[{"id":"a","name":"A","supportsToolCall":true,"maxInputTokens":1000},{"id":"b","name":"B","supportsToolCall":true,"maxInputTokens":1000},{"id":"c","name":"C","supportsToolCall":true,"maxInputTokens":1000}]}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wb-auth.json"), []byte(`{"accessToken":"token","refreshToken":"refresh","uid":"user-1","expiresAt":4102444800}`), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "model-gateway-config.toml")
	config := fmt.Sprintf(`[[instances]]
id = "work"
adapter = "workbuddy"
display_name = "WorkBuddy"
base_url = %q
credential_file = "wb-auth.json"
model_ids = ["c", "missing", "a"]
`, server.URL)
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	gatewayHost := host.NewHost()
	if warnings := Install(gatewayHost, configPath, t.TempDir(), func(string) (string, bool) { return "", false }, server.Client()); len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	models := gatewayHost.Catalog(context.Background()).Models
	if len(models) != 2 || models[0].Key.Model != "c" || models[1].Key.Model != "a" {
		t.Fatalf("catalog = %+v, want c then a", models)
	}

	adapter, err := buildAdapter(instanceConfig{
		ID: "work", Adapter: "workbuddy", BaseURL: server.URL,
		CredentialFile: "wb-auth.json", ModelIDs: []string{"c", "a"},
	}, dir, t.TempDir(), func(string) (string, bool) { return "", false }, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.Open(context.Background(), "work", "b", modelgw.TurnRequest{Model: modelgw.ModelKey{Instance: "work", Model: "b"}})
	if !errors.Is(err, modelgw.ErrModelNotFound) {
		t.Fatalf("open b err = %v, want ErrModelNotFound", err)
	}
	if upstreamRequests != 0 {
		t.Fatalf("disallowed model reached upstream %d times", upstreamRequests)
	}
}

// TestInstallDefaultWorkBuddyCredentialPath: without credential_file a
// WorkBuddy instance reads and writes its credentials under the cdx state
// directory; creating that file is enough to make the instance available.
func TestInstallDefaultWorkBuddyCredentialPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"models":[{"id":"wb-model","name":"WB Model","supportsToolCall":true,"maxInputTokens":64000}]}`)
	}))
	defer server.Close()

	dir := t.TempDir()
	stateDir := t.TempDir()
	configPath := filepath.Join(dir, "model-gateway-config.toml")
	config := fmt.Sprintf(`[[instances]]
id = "workbuddy"
adapter = "workbuddy"
display_name = "WorkBuddy"
base_url = %q
`, server.URL)
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	credentialPath := ResolveCredentialPath(stateDir, dir, "workbuddy", "workbuddy", "")
	if credentialPath != filepath.Join(stateDir, "modelgw", "credentials", "workbuddy.json") {
		t.Fatalf("credential path = %q", credentialPath)
	}
	gatewayHost := host.NewHost()
	if warnings := Install(gatewayHost, configPath, stateDir, nil, server.Client()); len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	if models := gatewayHost.Catalog(context.Background()).Models; len(models) != 0 {
		t.Fatalf("models before login = %+v, want none", models)
	}
	if err := os.MkdirAll(filepath.Dir(credentialPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credentialPath, []byte(`{"accessToken":"token","refreshToken":"refresh","uid":"user-1","expiresAt":4102444800}`), 0o600); err != nil {
		t.Fatal(err)
	}
	models := gatewayHost.Catalog(context.Background()).Models
	if len(models) != 1 || models[0].Key.Model != "wb-model" {
		t.Fatalf("models after login = %+v", models)
	}
}
