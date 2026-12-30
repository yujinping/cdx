package web

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
)

// updateContractGolden 让 TestAPIContract 重新生成 api/testdata/*.json。
//
//	go test ./internal/web -run TestAPIContract -update
var updateContractGolden = flag.Bool("update", false, "重写 api/testdata 下的 golden 文件")

const contractGoldenDir = "../../api/testdata"

// apiContractCase 描述一个 /api/* 端点的契约快照用例：
//   - path 准备夹具并返回要 GET 的地址；
//   - newDTO 返回对应的 api DTO（严格往返校验：真实响应必须能解进 DTO 并编码回同样的 JSON）；
//   - mask 抹掉随运行环境/时间变化的字段，剩下的部分必须与 api/testdata/<name>.json 完全一致。
type apiContractCase struct {
	name   string
	newDTO func() any
	path   func(t *testing.T) string
	mask   func(m map[string]any)
}

func TestAPIContract(t *testing.T) {
	for _, tc := range apiContractCases() {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			_, ts, _ := newServer(t)
			path := tc.path(t)

			res := request(t, ts, http.MethodGet, path, nil, nil)
			body, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatalf("GET %s: read body: %v", path, err)
			}
			if res.StatusCode != http.StatusOK {
				t.Fatalf("GET %s: status = %d, body = %s", path, res.StatusCode, body)
			}

			var raw any
			if err := json.Unmarshal(body, &raw); err != nil {
				t.Fatalf("GET %s: decode response: %v\n%s", path, err, body)
			}
			rawObj, ok := raw.(map[string]any)
			if !ok {
				t.Fatalf("GET %s: response is not a JSON object: %s", path, body)
			}

			// 1) 严格契约：字段少一个、多一个或改名，这里都会失败。
			dto := tc.newDTO()
			if err := json.Unmarshal(body, dto); err != nil {
				t.Fatalf("GET %s: decode into %T: %v\n%s", path, dto, err, body)
			}
			encoded, err := json.Marshal(dto)
			if err != nil {
				t.Fatalf("marshal %T: %v", dto, err)
			}
			var roundTripped any
			if err := json.Unmarshal(encoded, &roundTripped); err != nil {
				t.Fatalf("decode DTO output: %v", err)
			}
			assertContractJSONEqual(t, raw, roundTripped, "live response vs DTO round-trip")

			// 2) golden：抹掉不稳定字段后与 api/testdata/<name>.json 语义相等。
			if tc.mask != nil {
				tc.mask(rawObj)
			}
			goldenPath := filepath.Join(contractGoldenDir, tc.name+".json")
			if *updateContractGolden {
				writeContractGolden(t, goldenPath, rawObj)
				return
			}
			goldenBody, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v\n(重新生成：go test ./internal/web -run TestAPIContract -update)", goldenPath, err)
			}
			var golden any
			if err := json.Unmarshal(goldenBody, &golden); err != nil {
				t.Fatalf("decode golden %s: %v", goldenPath, err)
			}
			assertContractJSONEqual(t, golden, raw, "golden vs live response")
		})
	}
}

// TestAPIContractSkillsCachedFlag 覆盖 /api/skills 的 cached 可选字段：
// 第一次实时查询不带 cached，缓存命中后返回 "cached": true。
func TestAPIContractSkillsCachedFlag(t *testing.T) {
	_, ts, _ := newServer(t)
	dir := t.TempDir()
	path := api.PathSkills + "?cwd=" + url.QueryEscape(dir)
	for i := 0; i < 2; i++ {
		res := request(t, ts, http.MethodGet, path, nil, nil)
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		var got api.SkillsResponse
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("call %d: decode: %v\n%s", i+1, err, body)
		}
		if !got.OK {
			t.Fatalf("call %d: ok = false: %s", i+1, body)
		}
		wantCached := i > 0
		if got.Cached != wantCached {
			t.Fatalf("call %d: cached = %v, want %v\n%s", i+1, got.Cached, wantCached, body)
		}
	}
}

func apiContractCases() []apiContractCase {
	return []apiContractCase{
		{
			name:   "health",
			newDTO: func() any { return &api.Health{} },
			path:   func(*testing.T) string { return api.PathHealth },
			mask: func(m map[string]any) {
				// uptimeSec 从服务启动起累计，每次运行都不同。
				m["uptimeSec"] = 0
			},
		},
		{
			name:   "bootstrap",
			newDTO: func() any { return &api.Bootstrap{} },
			path:   func(*testing.T) string { return api.PathBootstrap },
			mask: func(m map[string]any) {
				// 这些字段取决于运行机器的 Go 版本、OS、环境变量和已安装应用。
				m["node"] = "$MASKED"
				m["platform"] = "$MASKED"
				m["home"] = "$HOME"
				m["cwd"] = "$CWD"
				m["keyPresent"] = false
				m["openers"] = []any{}
				m["defaultOpener"] = ""
				if pricing := contractSubMap(m, "pricing"); pricing != nil {
					pricing["file"] = "$STATE/pricing.json"
				}
			},
		},
		{
			name:   "threads",
			newDTO: func() any { return &api.ThreadsResponse{} },
			path:   func(*testing.T) string { return api.PathThreads },
		},
		{
			name:   "thread-search",
			newDTO: func() any { return &api.ThreadSearchResponse{} },
			path: func(t *testing.T) string {
				home := t.TempDir()
				t.Setenv("CODEX_HOME", home)
				writeContractRollout(t, home, "thread-search-1", []string{
					`{"timestamp":"2026-12-29T01:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"turn-1"}}`,
					`{"timestamp":"2026-12-29T01:00:01Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"UserMessage","id":"user-1","content":[{"type":"text","text":"please find needle in this message"}]}}}`,
					`{"timestamp":"2026-12-29T01:00:02Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"AgentMessage","id":"agent-1","content":[{"type":"text","text":"needle found here"}]}}}`,
				})
				return api.PathThreadSearch + "?threadId=thread-search-1&q=needle"
			},
		},
		{
			name:   "thread-changes",
			newDTO: func() any { return &api.ThreadChangesResponse{} },
			path:   func(*testing.T) string { return api.PathThreadChanges + "?threadId=t1" },
		},
		{
			name:   "pending",
			newDTO: func() any { return &api.PendingResponse{} },
			path:   func(*testing.T) string { return api.PathPending },
		},
		{
			name:   "git-status",
			newDTO: func() any { return &api.GitStatusResponse{} },
			path: func(t *testing.T) string {
				return api.PathGitStatus + "?cwd=" + url.QueryEscape(contractGitRepo(t))
			},
			mask: func(m map[string]any) {
				m["cwd"] = "$REPO"
				m["root"] = "$REPO"
			},
		},
		{
			name:   "git-diff",
			newDTO: func() any { return &api.GitDiffResponse{} },
			path: func(t *testing.T) string {
				return api.PathGitDiff + "?cwd=" + url.QueryEscape(contractGitRepo(t)) + "&path=a.txt"
			},
		},
		{
			name:   "git-branches",
			newDTO: func() any { return &api.GitBranchesResponse{} },
			path: func(t *testing.T) string {
				return api.PathGitBranches + "?cwd=" + url.QueryEscape(contractGitRepo(t))
			},
			mask: func(m map[string]any) {
				m["cwd"] = "$REPO"
				m["root"] = "$REPO"
			},
		},
		{
			name:   "files",
			newDTO: func() any { return &api.FilesResponse{} },
			path: func(t *testing.T) string {
				dir := t.TempDir()
				contractWriteFile(t, filepath.Join(dir, "alpha.txt"), "alpha\nbeta\n")
				contractWriteFile(t, filepath.Join(dir, "docs", "beta.md"), "# beta\n")
				return api.PathFiles + "?cwd=" + url.QueryEscape(dir)
			},
			mask: func(m map[string]any) { m["cwd"] = "$DIR" },
		},
		{
			name:   "files-search",
			newDTO: func() any { return &api.FileSearchResponse{} },
			path: func(t *testing.T) string {
				dir := t.TempDir()
				contractWriteFile(t, filepath.Join(dir, "alpha.txt"), "alpha\n")
				contractWriteFile(t, filepath.Join(dir, "docs", "beta.md"), "# beta\n")
				return api.PathFileSearch + "?cwd=" + url.QueryEscape(dir) + "&q=beta"
			},
			mask: func(m map[string]any) { m["cwd"] = "$DIR" },
		},
		{
			name:   "file",
			newDTO: func() any { return &api.FileViewResponse{} },
			path: func(t *testing.T) string {
				dir := t.TempDir()
				contractWriteFile(t, filepath.Join(dir, "hello.txt"), "hello world\n")
				return api.PathFile + "?cwd=" + url.QueryEscape(dir) + "&path=hello.txt"
			},
		},
		{
			name:   "fs",
			newDTO: func() any { return &api.FSResponse{} },
			path: func(t *testing.T) string {
				dir := t.TempDir()
				contractWriteFile(t, filepath.Join(dir, "alpha.txt"), "a\n")
				if err := os.Mkdir(filepath.Join(dir, "docs"), 0o755); err != nil {
					t.Fatal(err)
				}
				return api.PathFS + "?path=" + url.QueryEscape(dir) + "&files=1"
			},
			mask: func(m map[string]any) {
				m["path"] = "$DIR"
				m["parent"] = "$DIR/.."
				m["home"] = "$HOME"
				for _, key := range []string{"entries", "dirs"} {
					list, _ := m[key].([]any)
					for _, item := range list {
						entry, ok := item.(map[string]any)
						if !ok {
							continue
						}
						entry["path"] = "$DIR/" + fmt.Sprint(entry["name"])
					}
				}
			},
		},
		{
			name:   "state",
			newDTO: func() any { return &api.StateResponse{} },
			path:   func(*testing.T) string { return api.PathState },
			mask: func(m map[string]any) {
				// updated_at 是生成响应时的当前毫秒时间戳。
				m["updated_at"] = 0
			},
		},
		{
			name:   "settings",
			newDTO: func() any { return &api.SettingsResponse{} },
			path:   func(*testing.T) string { return api.PathSettings },
		},
		{
			name:   "workspaces",
			newDTO: func() any { return &api.WorkspacesResponse{} },
			path:   func(*testing.T) string { return api.PathWorkspaces },
		},
		{
			name:   "cost",
			newDTO: func() any { return &api.CostResponse{} },
			path:   func(*testing.T) string { return api.PathCost },
			mask: func(m map[string]any) {
				m["backupsDir"] = "$STATE/backups"
				if pricing := contractSubMap(m, "pricing"); pricing != nil {
					pricing["file"] = "$STATE/pricing.json"
				}
			},
		},
		{
			name:   "thread-usage",
			newDTO: func() any { return &api.ThreadUsageResponse{} },
			path: func(t *testing.T) string {
				home := t.TempDir()
				t.Setenv("CODEX_HOME", home)
				writeContractRollout(t, home, "thread-usage-1", []string{
					`{"type":"session_meta","payload":{"id":"thread-usage-1"}}`,
					`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1800,"cached_input_tokens":1600,"output_tokens":200,"total_tokens":2000},"last_token_usage":{"input_tokens":900,"cached_input_tokens":800,"output_tokens":100,"total_tokens":1000},"model_context_window":950000}}}`,
				})
				return api.PathThreadUsage + "?threadId=thread-usage-1"
			},
		},
		{
			name:   "skills",
			newDTO: func() any { return &api.SkillsResponse{} },
			path: func(t *testing.T) string {
				dir := t.TempDir()
				return api.PathSkills + "?cwd=" + url.QueryEscape(dir)
			},
			mask: func(m map[string]any) { m["cwd"] = "$CWD" },
		},
		{
			name:   "diag",
			newDTO: func() any { return &api.DiagResponse{} },
			path:   func(*testing.T) string { return api.PathDiag },
			mask: func(m map[string]any) {
				// 内存、goroutine 数、运行时长和 app-server 进程号都随运行变化。
				m["cdxRssBytes"] = 0
				m["goroutines"] = 0
				m["uptimeMs"] = 0
				if app := contractSubMap(m, "appServer"); app != nil {
					app["pid"] = 0
					app["rssBytes"] = nil
				}
			},
		},
		{
			name:   "codex-version",
			newDTO: func() any { return &api.CodexVersionResponse{} },
			path: func(t *testing.T) string {
				bin := filepath.Join(t.TempDir(), "codex-version")
				script := "#!/bin/sh\necho 'codex-cli 0.6.0'\n"
				if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("CODEX_BIN", bin)
				return api.PathCodexVersion
			},
		},
	}
}

func contractSubMap(m map[string]any, key string) map[string]any {
	sub, _ := m[key].(map[string]any)
	return sub
}

func contractWriteFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeContractRollout(t *testing.T, home, threadID string, lines []string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "12", "29")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "rollout-2026-12-29T01-00-00-" + threadID + ".jsonl"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// contractGitRepo 构造一个固定内容的临时仓库：main + feature 两个分支，
// 一个未暂存修改（a.txt）、一个已暂存修改（sub/b.txt）、一个未跟踪文件（fresh.txt）。
func contractGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	// 隔离用户/系统 git 配置，让 golden 在不同机器上输出一致。
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)

	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=cdx", "GIT_AUTHOR_EMAIL=cdx@example.com",
			"GIT_COMMITTER_NAME=cdx", "GIT_COMMITTER_EMAIL=cdx@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("symbolic-ref", "HEAD", "refs/heads/main")
	contractWriteFile(t, filepath.Join(dir, "a.txt"), "one\ntwo\n")
	contractWriteFile(t, filepath.Join(dir, "sub", "b.txt"), "hello\n")
	run("add", ".")
	run("commit", "-q", "-m", "init")
	run("branch", "feature")
	contractWriteFile(t, filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n")
	contractWriteFile(t, filepath.Join(dir, "sub", "b.txt"), "hello\nworld\n")
	run("add", "sub/b.txt")
	contractWriteFile(t, filepath.Join(dir, "fresh.txt"), "new\n")
	return dir
}

func writeContractGolden(t *testing.T, path string, obj any) {
	t.Helper()
	body, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	body = append(body, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("updated golden %s", path)
}

// assertContractJSONEqual 按 JSON 语义（键序无关、数字统一为 float64）比较两个值。
func assertContractJSONEqual(t *testing.T, want, got any, label string) {
	t.Helper()
	normalize := func(v any) (any, []byte) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: marshal: %v", label, err)
		}
		var out any
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("%s: unmarshal: %v", label, err)
		}
		return out, b
	}
	w, wb := normalize(want)
	g, gb := normalize(got)
	if reflect.DeepEqual(w, g) {
		return
	}
	t.Errorf("%s mismatch\n--- want ---\n%s\n--- got ---\n%s", label, indentContractJSON(wb), indentContractJSON(gb))
}

func indentContractJSON(b []byte) string {
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		return string(b)
	}
	return out.String()
}
