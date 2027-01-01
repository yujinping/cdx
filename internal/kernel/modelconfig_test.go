package kernel

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeModelTestFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func catalogEntry(slug, displayName, description, defaultEffort string, efforts []string, visibility string) map[string]any {
	levels := make([]any, 0, len(efforts))
	for _, effort := range efforts {
		levels = append(levels, map[string]any{"effort": effort})
	}
	entry := map[string]any{
		"slug":                       slug,
		"display_name":               displayName,
		"description":                description,
		"default_reasoning_level":    defaultEffort,
		"supported_reasoning_levels": levels,
	}
	if visibility != "" {
		entry["visibility"] = visibility
	}
	return entry
}

func writeModelCatalogFixture(t *testing.T, dir, name string, entries ...map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"models": entries})
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	return writeModelTestFile(t, dir, name, string(raw))
}

func TestDiscoverModelConfigSources(t *testing.T) {
	dir := t.TempDir()
	baseCatalog := writeModelCatalogFixture(t, dir, "base-catalog.json",
		catalogEntry("base-a", "Base A", "base a desc", "low", []string{"low", "high"}, "list"),
		catalogEntry("base-b", "Base B", "base b desc", "medium", []string{"medium"}, "list"),
		catalogEntry("base-c", "Base C", "", "", nil, "list"),
		catalogEntry("base-d", "Base D", "", "", nil, "list"),
	)
	wbCatalog := writeModelCatalogFixture(t, dir, "wb2api-catalog.json",
		catalogEntry("wb-a", "WorkBuddy A", "wb a desc", "low", []string{"low"}, "list"),
		catalogEntry("wb-b", "WorkBuddy B", "wb b desc", "", nil, "list"),
	)
	writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "base-b"
model_provider = "bailian"
model_catalog_json = %q
model_reasoning_effort = "high"

[model_providers.bailian]
name = "Bailian"
base_url = "https://bailian.invalid/v1"
env_key = "BAILIAN_KEY"
`, baseCatalog))
	writeModelTestFile(t, dir, "wb2api.config.toml", fmt.Sprintf(`model = "wb-a"
model_provider = "wb2api"
model_catalog_json = %q
model_reasoning_effort = "medium"

[model_providers.wb2api]
name = "WorkBuddy"
base_url = "https://wb.invalid/v1"
env_key = "WB_KEY"
`, wbCatalog))

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %+v, want base and wb2api", sources)
	}
	base, wb := sources[0], sources[1]
	if base.ID != "base" || base.Label != "base" {
		t.Fatalf("base source identity = %q/%q, want base/base", base.ID, base.Label)
	}
	if base.ProviderID != "bailian" || base.ProviderName != "Bailian" || base.Model != "base-b" || base.CatalogPath != baseCatalog {
		t.Fatalf("base source = %+v", base)
	}
	if base.DisabledReason != "" {
		t.Fatalf("base source disabled: %q", base.DisabledReason)
	}
	if wb.ID != "wb2api" || wb.Label != "wb2api" {
		t.Fatalf("wb source identity = %q/%q, want wb2api/wb2api", wb.ID, wb.Label)
	}
	if wb.ProviderID != "wb2api" || wb.ProviderName != "WorkBuddy" || wb.Model != "wb-a" || wb.CatalogPath != wbCatalog {
		t.Fatalf("wb source = %+v", wb)
	}
	if wb.DisabledReason != "" {
		t.Fatalf("wb source disabled: %q", wb.DisabledReason)
	}

	baseLayer := base.Layer
	if len(baseLayer) != 5 {
		t.Fatalf("base layer = %#v, want only model-related keys", baseLayer)
	}
	if baseLayer["model"] != "base-b" || baseLayer["model_provider"] != "bailian" ||
		baseLayer["model_catalog_json"] != baseCatalog || baseLayer["model_reasoning_effort"] != "high" {
		t.Fatalf("base layer = %#v", baseLayer)
	}
	baseProviders, ok := baseLayer["model_providers"].(map[string]any)
	if !ok || len(baseProviders) != 1 {
		t.Fatalf("base layer providers = %#v, want only the selected provider", baseLayer["model_providers"])
	}
	if _, ok := baseProviders["bailian"]; !ok {
		t.Fatalf("base layer providers = %#v, want bailian", baseProviders)
	}
	if _, leaked := baseProviders["wb2api"]; leaked {
		t.Fatalf("base layer leaked wb2api provider: %#v", baseProviders)
	}

	wbLayer := wb.Layer
	if len(wbLayer) != 5 {
		t.Fatalf("wb layer = %#v, want only model-related keys", wbLayer)
	}
	if wbLayer["model"] != "wb-a" || wbLayer["model_provider"] != "wb2api" ||
		wbLayer["model_catalog_json"] != wbCatalog || wbLayer["model_reasoning_effort"] != "medium" {
		t.Fatalf("wb layer = %#v", wbLayer)
	}
	wbProviders, ok := wbLayer["model_providers"].(map[string]any)
	if !ok || len(wbProviders) != 1 {
		t.Fatalf("wb layer providers = %#v, want only wb2api", wbLayer["model_providers"])
	}
	if _, ok := wbProviders["wb2api"]; !ok {
		t.Fatalf("wb layer providers = %#v, want wb2api", wbProviders)
	}

	choices := modelChoicesFromSources(sources, "bailian", "base-b")
	if len(choices) != 6 {
		t.Fatalf("choices = %+v, want 4 base + 2 wb2api", choices)
	}
	wantBase := []string{"base-a", "base-b", "base-c", "base-d"}
	for i, value := range wantBase {
		if choices[i].SourceID != "base" || choices[i].SourceLabel != "base" || choices[i].ProviderID != "bailian" ||
			choices[i].ProviderName != "Bailian" || choices[i].Value != value {
			t.Fatalf("choices[%d] = %+v, want base/%s", i, choices[i], value)
		}
	}
	first := choices[0]
	if first.Label != "Base A" || first.Description != "base a desc" || first.DefaultEffort != "low" ||
		len(first.Efforts) != 2 || first.Efforts[0] != "low" || first.Efforts[1] != "high" {
		t.Fatalf("base-a metadata = %+v", first)
	}
	if first.IsDefault || !choices[1].IsDefault {
		t.Fatalf("base defaults = %+v / %+v, want only configured base-b default", first, choices[1])
	}
	if choices[1].DefaultEffort != "high" {
		t.Fatalf("base-b default effort = %q, want configured high", choices[1].DefaultEffort)
	}
	for i := 4; i < 6; i++ {
		if choices[i].SourceID != "wb2api" || choices[i].ProviderID != "wb2api" || choices[i].ProviderName != "WorkBuddy" {
			t.Fatalf("choices[%d] = %+v, want wb2api provider", i, choices[i])
		}
	}
	if choices[4].Value != "wb-a" || choices[5].Value != "wb-b" {
		t.Fatalf("wb choices = %+v", choices[4:])
	}
	if !choices[4].IsDefault || choices[5].IsDefault || choices[4].DefaultEffort != "medium" {
		t.Fatalf("wb-a = %+v, want default with configured medium effort", choices[4])
	}
	for _, choice := range choices[:4] {
		if strings.HasPrefix(choice.Value, "wb-") {
			t.Fatalf("wb model leaked into base source: %+v", choice)
		}
	}
}

func TestModelChoicesFromSources(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, dir string) (string, string)
		check func(t *testing.T, sources []modelConfigSource, choices []ModelChoice)
	}{
		{
			name: "same provider in two configs stays separate per source",
			setup: func(t *testing.T, dir string) (string, string) {
				baseCatalog := writeModelCatalogFixture(t, dir, "base.json",
					catalogEntry("shared-a", "Shared A", "", "", nil, "list"),
					catalogEntry("shared-b", "Shared B", "", "", nil, "list"),
				)
				otherCatalog := writeModelCatalogFixture(t, dir, "other.json",
					catalogEntry("other-a", "Other A", "", "", nil, "list"),
					catalogEntry("other-b", "Other B", "", "", nil, "list"),
				)
				writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "shared-a"
model_provider = "shared"
model_catalog_json = %q

[model_providers.shared]
name = "Shared"
base_url = "https://base.invalid/v1"
`, baseCatalog))
				writeModelTestFile(t, dir, "other.config.toml", fmt.Sprintf(`model = "other-a"
model_provider = "shared"
model_catalog_json = %q

[model_providers.shared]
name = "Shared"
base_url = "https://other.invalid/v1"
`, otherCatalog))
				return "shared", "shared-a"
			},
			check: func(t *testing.T, sources []modelConfigSource, choices []ModelChoice) {
				if len(sources) != 2 || sources[0].ID != "base" || sources[1].ID != "other" {
					t.Fatalf("sources = %+v, want base and other", sources)
				}
				if sources[0].ProviderID != "shared" || sources[1].ProviderID != "shared" {
					t.Fatalf("sources = %+v, want both provider shared", sources)
				}
				baseDef := sources[0].Layer["model_providers"].(map[string]any)["shared"].(map[string]any)
				otherDef := sources[1].Layer["model_providers"].(map[string]any)["shared"].(map[string]any)
				if baseDef["base_url"] != "https://base.invalid/v1" || otherDef["base_url"] != "https://other.invalid/v1" {
					t.Fatalf("provider definitions mixed: %v / %v", baseDef, otherDef)
				}
				if len(choices) != 4 {
					t.Fatalf("choices = %+v, want 4 separate choices", choices)
				}
				want := []struct{ source, value string }{
					{"base", "shared-a"}, {"base", "shared-b"},
					{"other", "other-a"}, {"other", "other-b"},
				}
				for i, w := range want {
					if choices[i].SourceID != w.source || choices[i].Value != w.value || choices[i].ProviderID != "shared" {
						t.Fatalf("choices[%d] = %+v, want %s/%s", i, choices[i], w.source, w.value)
					}
				}
				if !choices[0].IsDefault || choices[1].IsDefault || !choices[2].IsDefault {
					t.Fatalf("defaults = %+v, want source current models default", choices)
				}
			},
		},
		{
			name: "invalid catalog json only disables that source",
			setup: func(t *testing.T, dir string) (string, string) {
				baseCatalog := writeModelCatalogFixture(t, dir, "base.json",
					catalogEntry("base-a", "Base A", "", "", nil, "list"),
					catalogEntry("base-b", "Base B", "", "", nil, "list"),
				)
				badCatalog := writeModelTestFile(t, dir, "bad.json", "{not-json")
				writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "base-a"
model_provider = "basep"
model_catalog_json = %q

[model_providers.basep]
name = "Base Provider"
`, baseCatalog))
				writeModelTestFile(t, dir, "bad.config.toml", fmt.Sprintf(`model = "bad-model"
model_provider = "badp"
model_catalog_json = %q

[model_providers.badp]
name = "Bad Provider"
`, badCatalog))
				return "basep", "base-a"
			},
			check: func(t *testing.T, sources []modelConfigSource, choices []ModelChoice) {
				if len(sources) != 2 || sources[0].ID != "base" || sources[1].ID != "bad" {
					t.Fatalf("sources = %+v, want base and bad", sources)
				}
				if sources[0].DisabledReason != "" {
					t.Fatalf("base source should stay enabled: %q", sources[0].DisabledReason)
				}
				if sources[1].DisabledReason == "" {
					t.Fatalf("bad source should be disabled")
				}
				if strings.Contains(sources[1].DisabledReason, "bad.json") {
					t.Fatalf("disabled reason leaked catalog path: %q", sources[1].DisabledReason)
				}
				if sources[1].Layer != nil {
					t.Fatalf("disabled source layer = %#v, want nil", sources[1].Layer)
				}
				if len(choices) != 3 {
					t.Fatalf("choices = %+v, want 2 base + 1 disabled fallback", choices)
				}
				for i, value := range []string{"base-a", "base-b"} {
					if choices[i].SourceID != "base" || choices[i].Value != value || choices[i].Disabled {
						t.Fatalf("choices[%d] = %+v, want enabled base/%s", i, choices[i], value)
					}
				}
				fallback := choices[2]
				if fallback.SourceID != "bad" || fallback.Value != "bad-model" || !fallback.Disabled ||
					fallback.DisabledReason != sources[1].DisabledReason || !fallback.IsDefault {
					t.Fatalf("bad fallback = %+v", fallback)
				}
				for _, choice := range choices {
					if choice.Value == "bad-model" && choice.SourceID != "bad" {
						t.Fatalf("bad model attributed to another source: %+v", choice)
					}
				}
			},
		},
		{
			name: "missing provider definition only disables that source",
			setup: func(t *testing.T, dir string) (string, string) {
				baseCatalog := writeModelCatalogFixture(t, dir, "base.json",
					catalogEntry("base-a", "Base A", "", "", nil, "list"),
				)
				ghostCatalog := writeModelCatalogFixture(t, dir, "ghost.json",
					catalogEntry("ghost-a", "Ghost A", "", "", nil, "list"),
					catalogEntry("ghost-b", "Ghost B", "", "", nil, "list"),
				)
				writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "base-a"
model_provider = "basep"
model_catalog_json = %q

[model_providers.basep]
name = "Base Provider"
`, baseCatalog))
				writeModelTestFile(t, dir, "ghost.config.toml", fmt.Sprintf(`model = "ghost-model"
model_provider = "ghost"
model_catalog_json = %q
`, ghostCatalog))
				return "basep", "base-a"
			},
			check: func(t *testing.T, sources []modelConfigSource, choices []ModelChoice) {
				if len(sources) != 2 || sources[0].ID != "base" || sources[1].ID != "ghost" {
					t.Fatalf("sources = %+v, want base and ghost", sources)
				}
				if sources[0].DisabledReason != "" {
					t.Fatalf("base source should stay enabled: %q", sources[0].DisabledReason)
				}
				if !strings.Contains(sources[1].DisabledReason, "provider") {
					t.Fatalf("ghost disabled reason = %q, want missing provider explanation", sources[1].DisabledReason)
				}
				if len(choices) != 2 {
					t.Fatalf("choices = %+v, want base-a plus ghost fallback", choices)
				}
				if choices[0].SourceID != "base" || choices[0].Value != "base-a" || choices[0].Disabled {
					t.Fatalf("choices[0] = %+v, want enabled base-a", choices[0])
				}
				ghost := choices[1]
				if ghost.SourceID != "ghost" || ghost.Value != "ghost-model" || !ghost.Disabled ||
					ghost.DisabledReason != sources[1].DisabledReason {
					t.Fatalf("ghost fallback = %+v", ghost)
				}
				for _, choice := range choices {
					if strings.HasPrefix(choice.Value, "ghost-") && choice.Value != "ghost-model" {
						t.Fatalf("ghost catalog leaked despite missing provider definition: %+v", choice)
					}
				}
			},
		},
		{
			name: "no explicit catalog exposes only configured model",
			setup: func(t *testing.T, dir string) (string, string) {
				writeModelTestFile(t, dir, "config.toml", `model = "solo-model"
model_provider = "solo-provider"

[model_providers.solo-provider]
name = "Solo Provider"
`)
				return "solo-provider", "solo-model"
			},
			check: func(t *testing.T, sources []modelConfigSource, choices []ModelChoice) {
				if len(sources) != 1 {
					t.Fatalf("sources = %+v, want only base", sources)
				}
				if sources[0].CatalogPath != "" || sources[0].DisabledReason != "" {
					t.Fatalf("source = %+v, want no catalog and enabled", sources[0])
				}
				if len(choices) != 1 {
					t.Fatalf("choices = %+v, want only configured model", choices)
				}
				choice := choices[0]
				if choice.SourceID != "base" || choice.ProviderID != "solo-provider" || choice.Value != "solo-model" ||
					!choice.IsDefault || choice.Disabled || choice.Label != "solo-model" {
					t.Fatalf("choice = %+v", choice)
				}
				if choice.Efforts == nil {
					t.Fatalf("efforts should be an empty slice, not nil")
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			provider, model := tc.setup(t, dir)
			sources, err := discoverModelConfigSources(dir)
			if err != nil {
				t.Fatalf("discoverModelConfigSources: %v", err)
			}
			choices := modelChoicesFromSources(sources, provider, model)
			tc.check(t, sources, choices)
		})
	}
}

func TestDiscoverModelConfigSourcesProfileNamedBaseAvoidsCollision(t *testing.T) {
	dir := t.TempDir()
	writeModelTestFile(t, dir, "config.toml", `model = "base-model"
model_provider = "shared"

[model_providers.shared]
name = "Shared"
`)
	writeModelTestFile(t, dir, "base.config.toml", `model = "profile-model"
model_provider = "shared"
`)

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	if len(sources) != 2 || sources[0].ID != "base" || sources[1].ID != "profile:base" {
		t.Fatalf("sources = %+v, want base and profile:base", sources)
	}
	if sources[1].Label == sources[0].Label {
		t.Fatalf("labels must disambiguate profile:base from base: %q", sources[1].Label)
	}
	choices := modelChoicesFromSources(sources, "shared", "base-model")
	if len(choices) != 2 || choices[0].SourceID != "base" || choices[1].SourceID != "profile:base" {
		t.Fatalf("choices = %+v, want both sources kept", choices)
	}
	if choices[1].Value != "profile-model" || choices[1].ProviderID != "shared" || choices[1].ProviderName != "Shared" {
		t.Fatalf("profile:base choice = %+v, want inherited provider definition", choices[1])
	}
}

func TestDiscoverModelConfigSourcesProfileOrderAndInheritance(t *testing.T) {
	dir := t.TempDir()
	writeModelTestFile(t, dir, "config.toml", `model = "base-model"
model_provider = "shared"

[model_providers.shared]
name = "Shared"
base_url = "https://base.invalid/v1"
`)
	writeModelTestFile(t, dir, "zeta.config.toml", `model = "zeta-model"`)
	writeModelTestFile(t, dir, "alpha.config.toml", `model = "alpha-model"

[model_providers.shared]
base_url = "https://alpha.invalid/v1"
`)

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	got := make([]string, 0, len(sources))
	for _, source := range sources {
		got = append(got, source.ID)
	}
	if strings.Join(got, ",") != "base,alpha,zeta" {
		t.Fatalf("source order = %v, want base,alpha,zeta", got)
	}
	for _, source := range sources[1:] {
		if source.ProviderID != "shared" || source.ProviderName != "Shared" {
			t.Fatalf("profile did not inherit base provider: %+v", source)
		}
		if source.Layer["model_provider"] != "shared" {
			t.Fatalf("profile layer did not inherit model_provider: %#v", source.Layer)
		}
	}
	alphaDef := sources[1].Layer["model_providers"].(map[string]any)["shared"].(map[string]any)
	if alphaDef["name"] != "Shared" || alphaDef["base_url"] != "https://alpha.invalid/v1" {
		t.Fatalf("alpha provider definition = %#v, want merged name and overridden base_url", alphaDef)
	}
}

func TestDiscoverModelConfigSourcesFiltersNonListVisibilityAndDuplicates(t *testing.T) {
	dir := t.TempDir()
	catalog := writeModelCatalogFixture(t, dir, "catalog.json",
		catalogEntry("listed", "Listed", "", "", nil, "list"),
		catalogEntry("hidden", "Hidden", "", "", nil, "hide"),
		catalogEntry("default-visibility", "Default Visibility", "", "", nil, ""),
		catalogEntry("listed", "Duplicate", "", "", nil, "list"),
		catalogEntry("", "No Slug", "", "", nil, "list"),
	)
	writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "listed"
model_provider = "p"
model_catalog_json = %q

[model_providers.p]
name = "P"
`, catalog))

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	if len(sources) != 1 || sources[0].DisabledReason != "" {
		t.Fatalf("sources = %+v", sources)
	}
	choices := modelChoicesFromSources(sources, "p", "listed")
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want listed and default-visibility", choices)
	}
	if choices[0].Value != "listed" || choices[0].Label != "Listed" || !choices[0].IsDefault {
		t.Fatalf("choices[0] = %+v, want deduped listed default", choices[0])
	}
	if choices[1].Value != "default-visibility" || choices[1].Label != "Default Visibility" {
		t.Fatalf("choices[1] = %+v", choices[1])
	}
}

func TestDiscoverModelConfigSourcesMissingCatalogFileIsLocalFailure(t *testing.T) {
	dir := t.TempDir()
	writeModelTestFile(t, dir, "config.toml", `model = "m1"
model_provider = "p"
model_catalog_json = "missing-catalog.json"

[model_providers.p]
name = "P"
`)

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	if len(sources) != 1 {
		t.Fatalf("sources = %+v", sources)
	}
	if sources[0].DisabledReason == "" {
		t.Fatalf("missing catalog should disable source")
	}
	if strings.Contains(sources[0].DisabledReason, "missing-catalog.json") || strings.Contains(sources[0].DisabledReason, dir) {
		t.Fatalf("disabled reason leaked catalog path: %q", sources[0].DisabledReason)
	}
	choices := modelChoicesFromSources(sources, "p", "m1")
	if len(choices) != 1 || !choices[0].Disabled || choices[0].DisabledReason == "" || choices[0].Value != "m1" {
		t.Fatalf("choices = %+v, want disabled m1 fallback", choices)
	}
}

func TestDiscoverModelConfigSourcesInvalidProfileTOMLOnlyDisablesItself(t *testing.T) {
	dir := t.TempDir()
	writeModelTestFile(t, dir, "config.toml", `model = "base-model"
model_provider = "basep"

[model_providers.basep]
name = "Base"
`)
	writeModelTestFile(t, dir, "broken.config.toml", "model = [unterminated")

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	if len(sources) != 2 || sources[0].ID != "base" || sources[1].ID != "broken" {
		t.Fatalf("sources = %+v, want base and broken", sources)
	}
	if sources[0].DisabledReason != "" {
		t.Fatalf("base source should stay enabled: %q", sources[0].DisabledReason)
	}
	if sources[1].DisabledReason == "" {
		t.Fatalf("broken profile should be disabled")
	}
	choices := modelChoicesFromSources(sources, "basep", "base-model")
	if len(choices) != 1 || choices[0].Value != "base-model" || choices[0].Disabled {
		t.Fatalf("choices = %+v, want only enabled base-model", choices)
	}
}

func TestModelChoicesFromSourcesAddsConfiguredModelMissingFromCatalog(t *testing.T) {
	dir := t.TempDir()
	catalog := writeModelCatalogFixture(t, dir, "catalog.json",
		catalogEntry("catalog-a", "Catalog A", "", "low", []string{"low"}, "list"),
	)
	writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "custom-model"
model_provider = "p"
model_catalog_json = %q
model_reasoning_effort = "high"

[model_providers.p]
name = "P"
`, catalog))

	sources, err := discoverModelConfigSources(dir)
	if err != nil {
		t.Fatalf("discoverModelConfigSources: %v", err)
	}
	choices := modelChoicesFromSources(sources, "p", "custom-model")
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want catalog plus configured fallback", choices)
	}
	if choices[0].Value != "catalog-a" || choices[0].IsDefault {
		t.Fatalf("choices[0] = %+v, want catalog-a non-default", choices[0])
	}
	fallback := choices[1]
	if fallback.Value != "custom-model" || fallback.Label != "custom-model" || !fallback.IsDefault ||
		fallback.Disabled || fallback.DefaultEffort != "high" || fallback.SourceID != "base" {
		t.Fatalf("fallback = %+v", fallback)
	}
}

func TestModelChoicesFromSourcesEmptyFallsBackToConfiguredPair(t *testing.T) {
	choices := modelChoicesFromSources(nil, "p", "m")
	if len(choices) != 1 || choices[0].ProviderID != "p" || choices[0].Value != "m" || choices[0].SourceID != "" {
		t.Fatalf("choices = %+v, want legacy configured pair", choices)
	}
}
