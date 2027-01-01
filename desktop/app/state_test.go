package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
)

// pairCatalog 是 A/B 两个 provider 的目录，`shared` 在两边各出现一次。
func pairCatalog() *api.Bootstrap {
	return &api.Bootstrap{
		OK: true, CWD: "/work", Provider: "A", DefaultModel: "shared",
		Models: []api.Model{
			{Value: "shared", Label: "shared", Provider: "A", ProviderLabel: "Provider A"},
			{Value: "only-a", Label: "only-a", Provider: "A", ProviderLabel: "Provider A"},
			{Value: "shared", Label: "shared", Provider: "B", ProviderLabel: "Provider B"},
			{Value: "only-b", Label: "only-b", Provider: "B", ProviderLabel: "Provider B"},
		},
	}
}

// sourceCatalog 是 base 与 wb2api 两个来源：provider 显示名「百炼」重复，
// shared 在两个来源里都出现，只能靠来源区分。
func sourceCatalog() *api.Bootstrap {
	return &api.Bootstrap{
		OK: true, CWD: "/work", Provider: "A", DefaultModel: "shared", DefaultSource: "base",
		Models: []api.Model{
			{Value: "shared", Label: "Shared", Provider: "A", ProviderLabel: "百炼", Source: "base", SourceLabel: "基础"},
			{Value: "only-base", Label: "Only Base", Provider: "A", ProviderLabel: "百炼", Source: "base", SourceLabel: "基础"},
			{Value: "shared", Label: "Shared", Provider: "A", ProviderLabel: "百炼", Source: "wb2api", SourceLabel: "wb2api"},
			{Value: "glm-5.3", Label: "GLM 5.3", Provider: "A", ProviderLabel: "百炼", Source: "wb2api", SourceLabel: "wb2api"},
		},
	}
}

func TestModelChoiceBootstrapDefaultPair(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.bootstrapFn = func(context.Context) (api.Bootstrap, error) { return *pairCatalog(), nil }
	if err := s.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if choice := s.ModelChoice(); choice.Source != "" || choice.Provider != "A" || choice.Model != "shared" {
		t.Fatalf("default choice = %+v, want (\"\", A, shared)", choice)
	}
	opt := s.ModelOption()
	if opt == nil || opt.Provider != "A" || opt.Value != "shared" {
		t.Fatalf("default option = %+v", opt)
	}

	// bootstrap 带 defaultSource 时默认选择就是该来源的三元组。
	sb := &fakeBackend{}
	ss := newTestState(t, sb)
	sb.bootstrapFn = func(context.Context) (api.Bootstrap, error) { return *sourceCatalog(), nil }
	if err := ss.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if choice := ss.ModelChoice(); choice.Source != "base" || choice.Provider != "A" || choice.Model != "shared" {
		t.Fatalf("sourced default choice = %+v, want (base, A, shared)", choice)
	}

	// 旧协议 bootstrap 没有 provider：保持空 provider，不猜测。
	lb := &fakeBackend{}
	ls := newTestState(t, lb)
	if err := ls.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if choice := ls.ModelChoice(); choice.Source != "" || choice.Provider != "" || choice.Model != "m1" {
		t.Fatalf("legacy choice = %+v, want (\"\", \"\", m1)", choice)
	}
}

func TestModelChoiceMatchesFullTriple(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = sourceCatalog()

	s.SetModelChoice(api.ModelSelection{Source: "base", Provider: "A", Model: "shared"})
	optBase := s.ModelOption()
	s.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "shared"})
	optProfile := s.ModelOption()
	if optBase == nil || optProfile == nil || optBase.Source != "base" || optProfile.Source != "wb2api" {
		t.Fatalf("same provider/model must resolve to two source options: base=%+v profile=%+v", optBase, optProfile)
	}
	if choice := s.ModelChoice(); choice.Source != "wb2api" || choice.Provider != "A" || choice.Model != "shared" {
		t.Fatalf("choice = %+v, want (wb2api, A, shared)", choice)
	}
	if len(s.models()) != 4 {
		t.Fatalf("catalog duplicated: %+v", s.models())
	}
}

func TestModelChoiceStoresProfileTriple(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.bootstrapFn = func(context.Context) (api.Bootstrap, error) { return *sourceCatalog(), nil }
	if err := s.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}

	s.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "glm-5.3"})
	if choice := s.ModelChoice(); choice.Source != "wb2api" || choice.Provider != "A" || choice.Model != "glm-5.3" {
		t.Fatalf("profile choice = %+v, want (wb2api, A, glm-5.3)", choice)
	}
	opt := s.ModelOption()
	if opt == nil || opt.Source != "wb2api" || opt.Provider != "A" || opt.Value != "glm-5.3" || opt.SourceLabel != "wb2api" {
		t.Fatalf("profile option = %+v", opt)
	}
}

func TestModelChoiceSlashQueryUsesPairs(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = pairCatalog()
	s.SetModelChoice(api.ModelSelection{Provider: "A", Model: "shared"})

	// 同名模型命中两个 provider：只列候选，不改选择。
	s.Toasts = nil
	handled, _ := s.HandleSlash(context.Background(), "/model shared")
	if !handled {
		t.Fatal("/model shared not handled")
	}
	if choice := s.ModelChoice(); choice.Provider != "A" || choice.Model != "shared" {
		t.Fatalf("ambiguous query changed choice to %+v", choice)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "B") {
		t.Fatalf("candidates toast = %+v", s.Toasts)
	}

	// 带 provider 的查询唯一命中才切换，并写入命中项的来源。
	handled, _ = s.HandleSlash(context.Background(), "/model B shared")
	if !handled {
		t.Fatal("/model B shared not handled")
	}
	if choice := s.ModelChoice(); choice.Provider != "B" || choice.Model != "shared" {
		t.Fatalf("unique query choice = %+v, want (\"\", B, shared)", choice)
	}
}

func TestModelChoiceSlashQueryKeepsSource(t *testing.T) {
	s := newTestState(t, &fakeBackend{})
	s.Boot = sourceCatalog()
	s.SetModelChoice(api.ModelSelection{Source: "base", Provider: "A", Model: "shared"})

	// source 也能作为查询词，唯一切到 profile 来源并保存三元组。
	handled, _ := s.HandleSlash(context.Background(), "/model wb2api glm-5.3")
	if !handled {
		t.Fatal("/model wb2api glm-5.3 not handled")
	}
	if choice := s.ModelChoice(); choice.Source != "wb2api" || choice.Provider != "A" || choice.Model != "glm-5.3" {
		t.Fatalf("sourced query choice = %+v, want (wb2api, A, glm-5.3)", choice)
	}
}

// 菜单按 (source, provider) 分组；provider 显示名重复时用 sourceLabel 消歧；
// 当前项按完整三元组标记，同名模型在两个来源分别有叶子。
func TestModelMenuGroupsBySourceAndMarksTriple(t *testing.T) {
	s := newTestState(t, &fakeBackend{})
	s.Boot = sourceCatalog()
	s.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "shared"})

	groups := s.ModelMenu()
	if len(groups) != 2 {
		t.Fatalf("menu groups = %+v, want 2 (base, wb2api)", groups)
	}
	if groups[0].Source != "base" || groups[1].Source != "wb2api" {
		t.Fatalf("group order = %q, %q", groups[0].Source, groups[1].Source)
	}
	if groups[0].Label != "百炼（基础）" || groups[1].Label != "百炼（wb2api）" {
		t.Fatalf("group labels = %q, %q, want 百炼（基础）/百炼（wb2api）", groups[0].Label, groups[1].Label)
	}
	if len(groups[0].Options) != 2 || len(groups[1].Options) != 2 {
		t.Fatalf("group options = %d / %d, want 2 / 2", len(groups[0].Options), len(groups[1].Options))
	}
	if groups[0].Options[0].Label != "百炼 · 基础 · Shared" || groups[1].Options[0].Label != "百炼 · wb2api · Shared" {
		t.Fatalf("leaf labels = %q, %q", groups[0].Options[0].Label, groups[1].Options[0].Label)
	}
	// 同名同 provider 的模型按来源分别存在：base/shared 不是当前项，wb2api/shared 是。
	if groups[0].Options[0].Selected {
		t.Fatalf("base shared must not be selected: %+v", groups[0].Options[0])
	}
	if !groups[1].Options[0].Selected {
		t.Fatalf("wb2api shared must be selected: %+v", groups[1].Options[0])
	}
	if groups[1].Options[1].Selected {
		t.Fatalf("wb2api glm-5.3 must not be selected: %+v", groups[1].Options[1])
	}
}

// 没有同名 provider 时分组标签保持 provider 名，叶子保持旧的「provider · 模型」。
func TestModelMenuKeepsPlainLabelsWithoutSourceCollision(t *testing.T) {
	s := newTestState(t, &fakeBackend{})
	s.Boot = pairCatalog()
	s.SetModelChoice(api.ModelSelection{Provider: "A", Model: "shared"})

	groups := s.ModelMenu()
	if len(groups) != 2 || groups[0].Label != "Provider A" || groups[1].Label != "Provider B" {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Options[0].Label != "Provider A · shared" || !groups[0].Options[0].Selected {
		t.Fatalf("leaf = %+v", groups[0].Options[0])
	}
}

// 确认文案的 provider 展示名与 Web 的 providerDisplayName 一致：重名时追加
// 「· sourceLabel」，不重名时保持「显示名（provider ID）」。
func TestProviderDisplayNameDisambiguatesSources(t *testing.T) {
	s := newTestState(t, &fakeBackend{})
	s.Boot = sourceCatalog()

	if got := s.ProviderDisplayName(api.ModelSelection{Source: "base", Provider: "A"}); got != "百炼 · 基础" {
		t.Fatalf("base display = %q, want 百炼 · 基础", got)
	}
	if got := s.ProviderDisplayName(api.ModelSelection{Source: "wb2api", Provider: "A"}); got != "百炼 · wb2api" {
		t.Fatalf("profile display = %q, want 百炼 · wb2api", got)
	}

	p := newTestState(t, &fakeBackend{})
	p.Boot = pairCatalog()
	if got := p.ProviderDisplayName(api.ModelSelection{Provider: "A"}); got != "Provider A（A）" {
		t.Fatalf("unique display = %q, want Provider A（A）", got)
	}
	if got := p.ProviderDisplayName(api.ModelSelection{}); got != "provider 未确认" {
		t.Fatalf("unconfirmed display = %q", got)
	}
}
