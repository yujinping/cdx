package api_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
)

// goldenDTOs 把 api/testdata/<name>.json 映射到对应的 wire DTO。
// 文件名与 internal/web/contract_test.go 里的用例名保持一致；
// golden 文件由 `go test ./internal/web -run TestAPIContract -update` 生成。
func goldenDTOs() map[string]func() any {
	return map[string]func() any{
		"health":        func() any { return &api.Health{} },
		"bootstrap":     func() any { return &api.Bootstrap{} },
		"threads":       func() any { return &api.ThreadsResponse{} },
		"thread-search": func() any { return &api.ThreadSearchResponse{} },
		"thread-changes": func() any {
			return &api.ThreadChangesResponse{}
		},
		"pending":       func() any { return &api.PendingResponse{} },
		"git-status":    func() any { return &api.GitStatusResponse{} },
		"git-diff":      func() any { return &api.GitDiffResponse{} },
		"git-branches":  func() any { return &api.GitBranchesResponse{} },
		"files":         func() any { return &api.FilesResponse{} },
		"files-search":  func() any { return &api.FileSearchResponse{} },
		"file":          func() any { return &api.FileViewResponse{} },
		"fs":            func() any { return &api.FSResponse{} },
		"state":         func() any { return &api.StateResponse{} },
		"settings":      func() any { return &api.SettingsResponse{} },
		"workspaces":    func() any { return &api.WorkspacesResponse{} },
		"cost":          func() any { return &api.CostResponse{} },
		"thread-usage":  func() any { return &api.ThreadUsageResponse{} },
		"skills":        func() any { return &api.SkillsResponse{} },
		"diag":          func() any { return &api.DiagResponse{} },
		"codex-version": func() any { return &api.CodexVersionResponse{} },
	}
}

// TestGoldenRoundTrip 断言每个 golden 文件能解进对应的 DTO，再编码回语义相同的 JSON。
// 任何字段的删改、改名或类型变化都会在这里暴露。
func TestGoldenRoundTrip(t *testing.T) {
	for name, newDTO := range goldenDTOs() {
		name, newDTO := name, newDTO
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("testdata", name+".json")
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			var want any
			if err := json.Unmarshal(body, &want); err != nil {
				t.Fatalf("golden %s is not valid JSON: %v", path, err)
			}
			if _, ok := want.(map[string]any); !ok {
				t.Fatalf("golden %s is not a JSON object", path)
			}

			dto := newDTO()
			if err := json.Unmarshal(body, dto); err != nil {
				t.Fatalf("golden %s does not decode into %T: %v", path, dto, err)
			}
			encoded, err := json.Marshal(dto)
			if err != nil {
				t.Fatalf("marshal %T: %v", dto, err)
			}
			var got any
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatalf("decode DTO output: %v", err)
			}
			if !reflect.DeepEqual(want, got) {
				wantJSON, _ := json.Marshal(want)
				gotJSON, _ := json.Marshal(got)
				t.Errorf("golden round-trip mismatch\nwant: %s\ngot:  %s", wantJSON, gotJSON)
			}
		})
	}
}

// TestGoldenFilesCovered 保证 testdata 下没有多余或遗漏的 golden。
func TestGoldenFilesCovered(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	known := goldenDTOs()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		key := strings.TrimSuffix(name, ".json")
		if _, ok := known[key]; !ok {
			t.Errorf("testdata/%s has no DTO case in goldenDTOs", name)
		}
	}
	for key := range known {
		if _, err := os.Stat(filepath.Join("testdata", key+".json")); err != nil {
			t.Errorf("missing golden for %q: %v", key, err)
		}
	}
}
