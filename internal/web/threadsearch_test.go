package web

import (
	"encoding/json"
	"github.com/yujinping/cdx/internal/kernel"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeThreadRollout(t *testing.T, home, threadID string, lines []string) string {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "12", "19")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-12-19T10-00-00-"+threadID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestThreadSearchRolloutMatchesUserAndAgentMessages(t *testing.T) {
	home := t.TempDir()
	threadID := "0199aaaa-1111-2222-3333-444455556666"
	long := strings.Repeat("前", 45) + "MiXeD Needle" + strings.Repeat("后", 45)
	lines := []string{
		`{"timestamp":"2026-12-19T01:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"turn-1"}}`,
		`{"timestamp":"2026-12-19T01:00:01Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"UserMessage","id":"user-1","content":[{"type":"text","text":"请查找 世界 Alpha"}]}}}`,
		`{"timestamp":"2026-12-19T01:00:02Z","type":"response_item","payload":{"type":"message","role":"user","id":"msg-user-1","content":[{"type":"input_text","text":"请查找 世界 Alpha"}]}}`,
		`{"timestamp":"2026-12-19T01:00:03Z","type":"response_item","payload":{"type":"reasoning","summary":["SECRET REASONING"]}}`,
		`{"timestamp":"2026-12-19T01:00:04Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"Reasoning","id":"rs-1","raw_content":["MiXeD Needle 不应命中"]}}}`,
		`{"timestamp":"2026-12-19T01:00:05Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"AgentMessage","id":"agent-1","content":[{"type":"Text","text":` + quoteJSON(long) + `}]}}}`,
		`{"timestamp":"2026-12-19T01:00:06Z","type":"response_item","payload":{"type":"message","role":"assistant","id":"msg-agent-1","content":[{"type":"output_text","text":` + quoteJSON(long) + `}]}}`,
	}
	path := writeThreadRollout(t, home, threadID, lines)

	res, err := kernel.SearchRolloutFile(path, "mixed needle", 50, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.Available || res.Truncated {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Matches) != 1 {
		t.Fatalf("matches = %+v", res.Matches)
	}
	m := res.Matches[0]
	if m.TurnID != "turn-1" || m.ItemID != "agent-1" || m.Role != "assistant" {
		t.Fatalf("match metadata = %+v", m)
	}
	if !strings.Contains(m.Snippet, "MiXeD Needle") || strings.ContainsAny(m.Snippet, "\r\n\t") {
		t.Fatalf("snippet = %q", m.Snippet)
	}
	if len([]rune(m.Snippet)) > 100 {
		t.Fatalf("snippet too long: %d", len([]rune(m.Snippet)))
	}

	zh, err := kernel.SearchRolloutFile(path, "世界", 50, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(zh.Matches) != 1 || zh.Matches[0].Role != "user" || zh.Matches[0].ItemID != "user-1" {
		t.Fatalf("Chinese match = %+v", zh.Matches)
	}
	reasoning, err := kernel.SearchRolloutFile(path, "reasoning", 50, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(reasoning.Matches) != 0 {
		t.Fatalf("reasoning leaked into matches: %+v", reasoning.Matches)
	}
}

func TestThreadSearchLimitAndFileCapSetTruncated(t *testing.T) {
	home := t.TempDir()
	threadID := "0199aaaa-1111-2222-3333-444455556667"
	var lines []string
	for i := 0; i < 4; i++ {
		lines = append(lines, `{"type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-1","item":{"type":"UserMessage","id":"u`+string(rune('1'+i))+`","content":[{"type":"text","text":"needle needle"}]}}}`)
	}
	path := writeThreadRollout(t, home, threadID, lines)
	res, err := kernel.SearchRolloutFile(path, "needle", 2, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Matches) != 2 || !res.Truncated {
		t.Fatalf("limit result = %+v", res)
	}
	res, err = kernel.SearchRolloutFile(path, "needle", 50, 80)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Truncated {
		t.Fatalf("file cap did not truncate: %+v", res)
	}
}

func TestThreadSearchEndpointMissingUnsupportedAndAuth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	_, ts, _ := newServer(t)

	noAuth, err := http.Get(ts.URL + "/api/thread-search?threadId=missing&q=hello")
	if err != nil {
		t.Fatal(err)
	}
	noAuth.Body.Close()
	if noAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d", noAuth.StatusCode)
	}

	res := request(t, ts, "GET", "/api/thread-search?threadId=missing&q=hello", nil, nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("missing status = %d", res.StatusCode)
	}
	var body struct {
		OK        bool  `json:"ok"`
		Available bool  `json:"available"`
		Matches   []any `json:"matches"`
		Truncated bool  `json:"truncated"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !body.OK || body.Available || body.Truncated || len(body.Matches) != 0 {
		t.Fatalf("missing body = %+v", body)
	}

	threadID := "0199aaaa-1111-2222-3333-444455556668"
	path := writeThreadRollout(t, home, threadID, []string{"not json", "also not json"})
	if path == "" {
		t.Fatal("missing fixture path")
	}
	res = request(t, ts, "GET", "/api/thread-search?threadId="+threadID+"&q=hello", nil, nil)
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !body.OK || body.Available {
		t.Fatalf("unrecognized body = %+v", body)
	}
}

func TestThreadSearchEndpointFindsMatch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	threadID := "0199aaaa-1111-2222-3333-444455556669"
	writeThreadRollout(t, home, threadID, []string{
		`{"type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-9","item":{"type":"AgentMessage","id":"a-9","content":[{"type":"Text","text":"Deploy READY now"}]}}}`,
	})
	_, ts, _ := newServer(t)
	res := request(t, ts, "GET", "/api/thread-search?threadId="+threadID+"&q=ready&limit=10", nil, nil)
	defer res.Body.Close()
	var body struct {
		OK        bool                     `json:"ok"`
		Available bool                     `json:"available"`
		Matches   []kernel.ThreadSearchHit `json:"matches"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || !body.Available || len(body.Matches) != 1 || body.Matches[0].TurnID != "turn-9" {
		t.Fatalf("body = %+v", body)
	}
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestThreadSearchPrefersCanonicalEvenWhenFallbackCameFirst(t *testing.T) {
	home := t.TempDir()
	threadID := "0199aaaa-1111-2222-3333-444455556668"
	lines := []string{
		`{"timestamp":"2026-12-19T01:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"turn-9"}}`,
		`{"timestamp":"2026-12-19T01:00:01Z","type":"response_item","payload":{"type":"message","role":"user","id":"msg-1","content":[{"type":"input_text","text":"needle first"}]}}`,
		`{"timestamp":"2026-12-19T01:00:02Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"turn-9","item":{"type":"UserMessage","id":"msg-1","content":[{"type":"text","text":"needle first"}]}}}`,
	}
	path := writeThreadRollout(t, home, threadID, lines)
	res, err := kernel.SearchRolloutFile(path, "needle", 50, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Available || len(res.Matches) != 1 || res.Matches[0].TurnID != "turn-9" {
		t.Fatalf("matches = %+v", res.Matches)
	}
}
