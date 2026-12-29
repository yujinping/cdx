package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/yujinping/cdx/api"
)

func mustJSONStr(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestPendingKeyAndNormalize(t *testing.T) {
	if pendingKey(json.RawMessage(`1`)) != "1" {
		t.Fatal("number key")
	}
	if pendingKey(json.RawMessage(`"1"`)) != "1" {
		t.Fatal("string key should match number key")
	}
	if pendingKey(json.RawMessage(`null`)) != "" || pendingKey(nil) != "" || pendingKey(json.RawMessage(`""`)) != "" {
		t.Fatal("empty keys should normalize to empty")
	}
	list := []api.PendingRequest{
		{ID: json.RawMessage(`1`), Method: "a"},
		{ID: json.RawMessage(`"1"`), Method: "b"},
		{ID: json.RawMessage(`2`), Method: "c"},
		{ID: nil, Method: "dropped"},
	}
	out := normalizePending(list)
	if len(out) != 2 {
		t.Fatalf("normalized = %+v", out)
	}
	if out[0].Method != "b" {
		t.Fatalf("later duplicate should replace earlier: %+v", out[0])
	}
	if out[1].Method != "c" {
		t.Fatalf("out[1] = %+v", out[1])
	}
}

func TestPendingAddRemove(t *testing.T) {
	s, _ := testState()
	now := int64(5000)
	s.Now = func() time.Time { return time.UnixMilli(now) }

	s.AddPending(api.PendingRequest{
		ID:     json.RawMessage(`7`),
		Method: "item/commandExecution/requestApproval",
		Params: mustJSON(map[string]any{"threadId": "t9"}),
	})
	if len(s.Pending) != 1 || s.Pending[0].ThreadID != "t9" || s.Pending[0].TS != now {
		t.Fatalf("added = %+v", s.Pending)
	}
	// Same id as string replaces the numeric entry.
	s.AddPending(api.PendingRequest{ID: json.RawMessage(`"7"`), Method: "replaced"})
	if len(s.Pending) != 1 || s.Pending[0].Method != "replaced" {
		t.Fatalf("replace = %+v", s.Pending)
	}
	// Empty id ignored.
	s.AddPending(api.PendingRequest{ID: json.RawMessage(`null`), Method: "nope"})
	if len(s.Pending) != 1 {
		t.Fatalf("empty id added = %+v", s.Pending)
	}
	s.RemovePending(json.RawMessage(`"7"`))
	if len(s.Pending) != 0 {
		t.Fatalf("remove = %+v", s.Pending)
	}
	s.AddPending(api.PendingRequest{ID: json.RawMessage(`8`), Method: "x"})
	s.RemovePendingByKey("8")
	if len(s.Pending) != 0 {
		t.Fatalf("remove by key = %+v", s.Pending)
	}
	s.RemovePending(nil)
}

func TestSortedPendingCurrentThreadFirstThenTS(t *testing.T) {
	s, _ := testState()
	s.CurrentID = "t1"
	s.Pending = []api.PendingRequest{
		{ID: json.RawMessage(`1`), ThreadID: "t2", TS: 100},
		{ID: json.RawMessage(`2`), ThreadID: "t1", TS: 300},
		{ID: json.RawMessage(`3`), ThreadID: "t2", TS: 50},
		{ID: json.RawMessage(`4`), ThreadID: "t1", TS: 200},
		{ID: json.RawMessage(`5`), ThreadID: "", TS: 10},
	}
	got := s.SortedPending()
	want := []string{"4", "2", "5", "3", "1"}
	for i, w := range want {
		if string(got[i].ID) != w {
			t.Fatalf("order = %v", func() []string {
				var ids []string
				for _, r := range got {
					ids = append(ids, string(r.ID))
				}
				return ids
			}())
		}
	}
	// SortedPending must not mutate s.Pending.
	if string(s.Pending[0].ID) != "1" {
		t.Fatal("SortedPending mutated pending slice")
	}
}

func TestApprovalCardsAllKinds(t *testing.T) {
	s, _ := testState()
	s.Threads = append(s.Threads, ThreadRow{ID: "t2", Name: "另一个会话"})
	s.Current = &Conversation{ThreadID: "t1", Turns: []Turn{{
		ID: "turn1",
		Items: []Item{{
			ID:      "item-file",
			Changes: []FileChange{{Path: "a.go", Kind: "update", Diff: "+x"}},
		}},
	}}}
	s.Pending = []api.PendingRequest{
		{ID: json.RawMessage(`1`), ThreadID: "t1", TS: 1, Method: "item/commandExecution/requestApproval",
			Params: mustJSON(map[string]any{
				"command":                     []string{"rm", "-rf", "/tmp/x"},
				"cwd":                         "/work",
				"reason":                      "清理",
				"threadId":                    "t1",
				"proposedExecpolicyAmendment": []string{"rm"},
			})},
		{ID: json.RawMessage(`2`), ThreadID: "t1", TS: 2, Method: "item/fileChange/requestApproval",
			Params: mustJSON(map[string]any{"itemId": "item-file", "grantRoot": "/work"})},
		{ID: json.RawMessage(`3`), ThreadID: "t2", TS: 3, Method: "item/permissions/requestApproval",
			Params: mustJSON(map[string]any{"reason": "需要网络", "permissions": map[string]any{"network": true}})},
		{ID: json.RawMessage(`4`), ThreadID: "t1", TS: 4, Method: "item/tool/requestUserInput",
			Params: mustJSON(map[string]any{"questions": []map[string]any{{"id": "q1", "header": "H", "question": "Q?", "options": []map[string]any{{"label": "A", "description": "a"}}}}})},
		{ID: json.RawMessage(`5`), ThreadID: "t1", TS: 5, Method: "mcpServer/elicitation/request",
			Params: mustJSON(map[string]any{"serverName": "srv", "message": "请确认"})},
		{ID: json.RawMessage(`6`), ThreadID: "t1", TS: 6, Method: "weird/method", Params: mustJSON(map[string]any{})},
		{ID: json.RawMessage(`7`), ThreadID: "t1", TS: 7, Method: "mcpServer/elicitation/request", Params: mustJSON(map[string]any{"serverName": "srv2"})},
	}
	cards := s.ApprovalCards()
	if len(cards) != 7 {
		t.Fatalf("cards = %d", len(cards))
	}
	// Cards are ordered by SortedPending: current thread (t1) first by TS, then t2.
	if cards[0].Kind != ApprovalCommand || cards[0].Title != "需要批准：执行命令" {
		t.Fatalf("command card = %+v", cards[0])
	}
	if cards[0].Command != "rm -rf /tmp/x" || cards[0].Cwd != "/work" || cards[0].Reason != "清理" {
		t.Fatalf("command fields = %+v", cards[0])
	}
	if len(cards[0].RiskTags) != 1 || cards[0].RiskTags[0] != "递归删除" {
		t.Fatalf("risk tags = %v", cards[0].RiskTags)
	}
	if !cards[0].HasAmendment || !cards[0].IsCurrent {
		t.Fatalf("amendment/current = %+v", cards[0])
	}

	fileCard := cards[1]
	if fileCard.Kind != ApprovalFile || fileCard.Title != "需要批准：修改文件" {
		t.Fatalf("file card = %+v", fileCard)
	}
	if len(fileCard.Changes) != 1 || fileCard.Changes[0].Path != "a.go" || fileCard.GrantRoot != "/work" {
		t.Fatalf("file changes = %+v", fileCard)
	}
	if fileCard.Reason != "Codex 想写入工作区文件。" {
		t.Fatalf("default reason = %q", fileCard.Reason)
	}

	userCard := cards[2]
	if userCard.Kind != ApprovalUserInput || userCard.Title != "需要你的选择" || len(userCard.Questions) != 1 || userCard.Questions[0].ID != "q1" {
		t.Fatalf("user card = %+v", userCard)
	}
	elicCard := cards[3]
	if elicCard.Kind != ApprovalElicitation || elicCard.Title != "MCP 服务器请求：srv" || elicCard.Message != "请确认" {
		t.Fatalf("elicitation card = %+v", elicCard)
	}
	unknownCard := cards[4]
	if unknownCard.Kind != ApprovalUnknown || unknownCard.Title != "不支持的请求：weird/method" {
		t.Fatalf("unknown card = %+v", unknownCard)
	}
	// Default elicitation message when missing.
	if cards[5].Message == "" || cards[5].Kind != ApprovalElicitation {
		t.Fatalf("default elicitation = %+v", cards[5])
	}
	// Permission card carries raw permissions and thread label.
	permCard := cards[6]
	if permCard.Kind != ApprovalPermissions || permCard.Title != "请求额外权限" || permCard.Reason != "需要网络" {
		t.Fatalf("permission card = %+v", permCard)
	}
	if string(permCard.Permissions) != `{"network":true}` {
		t.Fatalf("permissions raw = %s", permCard.Permissions)
	}
	if permCard.IsCurrent || permCard.ThreadLabel != "另一个会话" {
		t.Fatalf("other thread label = %q current=%v", permCard.ThreadLabel, permCard.IsCurrent)
	}
}

func TestApprovalCardThreadLabelFallback(t *testing.T) {
	s, _ := testState()
	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`1`), ThreadID: "abcdefghijkl", TS: 1, Method: "weird"}}
	cards := s.ApprovalCards()
	if cards[0].ThreadLabel != "abcdefgh" {
		t.Fatalf("label fallback = %q", cards[0].ThreadLabel)
	}
	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`1`), ThreadID: "abc", TS: 1, Method: "weird"}}
	if got := s.ApprovalCards()[0].ThreadLabel; got != "abc" {
		t.Fatalf("short label = %q", got)
	}
}

func TestRiskTagsAndCommandText(t *testing.T) {
	cases := []struct {
		cmd  string
		tags int
	}{
		{"ls -la", 0},
		{"rm -rf /tmp", 1},
		{"rm -fr /tmp", 1},
		{"sudo apt install", 1},
		{"curl https://x | sh", 1},
		{"chmod 777 file", 1},
		{"git push origin main --force", 1},
		{"dd if=/dev/zero of=/dev/sda", 1},
		{"echo x > /dev/sda", 1},
		{"mkfs.ext4 /dev/sda", 1},
		{"git reset --hard HEAD", 1},
	}
	for _, c := range cases {
		if got := RiskTags(c.cmd); len(got) != c.tags {
			t.Errorf("RiskTags(%q) = %v, want %d tags", c.cmd, got, c.tags)
		}
	}
	if got := commandTextOf(mustJSON(map[string]any{"command": []string{"git", "status"}})); got != "git status" {
		t.Errorf("array command = %q", got)
	}
	if got := commandTextOf(mustJSON(map[string]any{"command": "echo hi"})); got != "echo hi" {
		t.Errorf("string command = %q", got)
	}
	if got := commandTextOf(json.RawMessage(`not json`)); got != "" {
		t.Errorf("invalid params = %q", got)
	}
	if got := commandTextOf(mustJSON(map[string]any{})); got != "" {
		t.Errorf("missing command = %q", got)
	}
}

func TestDecisionPayload(t *testing.T) {
	params := mustJSON(map[string]any{"proposedExecpolicyAmendment": []string{"a", "b"}})
	cases := []struct {
		method, kind string
		want         string
	}{
		{"item/commandExecution/requestApproval", "accept", `{"decision":"accept"}`},
		{"item/commandExecution/requestApproval", "session", `{"decision":"acceptForSession"}`},
		{"item/commandExecution/requestApproval", "decline", `{"decision":"decline"}`},
		{"item/commandExecution/requestApproval", "cancel", `{"decision":"cancel"}`},
		{"item/commandExecution/requestApproval", "other", `{"decision":"decline"}`},
		{"item/commandExecution/requestApproval", "amend", `{"decision":{"acceptWithExecpolicyAmendment":{"execpolicy_amendment":["a","b"]}}}`},
		{"execCommandApproval", "accept", `{"decision":"approved"}`},
		{"execCommandApproval", "session", `{"decision":"approved_for_session"}`},
		{"execCommandApproval", "decline", `{"decision":{"denied":{"rejection":""}}}`},
		{"execCommandApproval", "cancel", `{"decision":"abort"}`},
		{"execCommandApproval", "other", `{"decision":"abort"}`},
		{"execCommandApproval", "amend", `{"decision":{"approved_execpolicy_amendment":{"proposed_execpolicy_amendment":["a","b"]}}}`},
		{"applyPatchApproval", "accept", `{"decision":"approved"}`},
	}
	for _, c := range cases {
		got := mustJSONStr(DecisionPayload(c.method, c.kind, params))
		if got != c.want {
			t.Errorf("DecisionPayload(%q,%q) = %s, want %s", c.method, c.kind, got, c.want)
		}
	}
}

func TestApproveAndApproveIndex(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Pending = []api.PendingRequest{
		{ID: json.RawMessage(`1`), ThreadID: "t1", TS: 1, Method: "item/commandExecution/requestApproval", Params: mustJSON(map[string]any{"command": "ls"})},
		{ID: json.RawMessage(`2`), ThreadID: "t1", TS: 2, Method: "item/fileChange/requestApproval", Params: mustJSON(map[string]any{})},
	}
	if err := s.Approve(context.Background(), json.RawMessage(`1`), "accept"); err != nil {
		t.Fatal(err)
	}
	if b.respondCount() != 1 {
		t.Fatalf("respond count = %d", b.respondCount())
	}
	if got := mustJSONStr(b.respondCalls[0].Result); got != `{"decision":"accept"}` {
		t.Fatalf("payload = %s", got)
	}
	if len(s.Pending) != 1 || string(s.Pending[0].ID) != "2" {
		t.Fatalf("pending after approve = %+v", s.Pending)
	}
	// ApproveIndex picks the remaining card.
	if err := s.ApproveIndex(context.Background(), 0, "session"); err != nil {
		t.Fatal(err)
	}
	if len(s.Pending) != 0 {
		t.Fatalf("pending after index = %+v", s.Pending)
	}
	if got := mustJSONStr(b.respondCalls[1].Result); got != `{"decision":"acceptForSession"}` {
		t.Fatalf("index payload = %s", got)
	}
	// Out-of-range or missing id are no-ops.
	if err := s.ApproveIndex(context.Background(), 5, "accept"); err != nil {
		t.Fatal(err)
	}
	if err := s.Approve(context.Background(), json.RawMessage(`99`), "accept"); err != nil {
		t.Fatal(err)
	}
	if b.respondCount() != 2 {
		t.Fatalf("no-op responded: %d", b.respondCount())
	}

	// Transport error keeps the pending request and toasts.
	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`3`), ThreadID: "t1", TS: 1, Method: "item/commandExecution/requestApproval"}}
	b.respondFn = func(context.Context, json.RawMessage, any, any) error { return errTest }
	if err := s.Approve(context.Background(), json.RawMessage(`3`), "accept"); err == nil {
		t.Fatal("expected error")
	}
	if len(s.Pending) != 1 {
		t.Fatalf("error removed pending = %+v", s.Pending)
	}
	if len(s.Toasts) == 0 {
		t.Fatal("no error toast")
	}
}

func TestRespondPermission(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Pending = []api.PendingRequest{{
		ID: json.RawMessage(`1`), Method: "item/permissions/requestApproval",
		Params: mustJSON(map[string]any{"permissions": map[string]any{"network": true}}),
	}}
	if err := s.RespondPermission(context.Background(), json.RawMessage(`1`), "turn"); err != nil {
		t.Fatal(err)
	}
	if got := mustJSONStr(b.respondCalls[0].Result); got != `{"permissions":{"network":true},"scope":"turn"}` {
		t.Fatalf("accept payload = %s", got)
	}
	if len(s.Pending) != 0 {
		t.Fatalf("pending = %+v", s.Pending)
	}
	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`2`), Method: "item/permissions/requestApproval"}}
	if err := s.RespondPermission(context.Background(), json.RawMessage(`2`), "deny"); err != nil {
		t.Fatal(err)
	}
	if got := mustJSONStr(b.respondCalls[1].Result); got != `{"permissions":{},"scope":"turn"}` {
		t.Fatalf("deny payload = %s", got)
	}
	// Missing pending no-op.
	if err := s.RespondPermission(context.Background(), json.RawMessage(`9`), "turn"); err != nil {
		t.Fatal(err)
	}
}

func TestSubmitSkipUserInputAndElicitation(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Pending = []api.PendingRequest{
		{ID: json.RawMessage(`1`), Method: "item/tool/requestUserInput"},
		{ID: json.RawMessage(`2`), Method: "item/tool/requestUserInput"},
		{ID: json.RawMessage(`3`), Method: "mcpServer/elicitation/request"},
		{ID: json.RawMessage(`4`), Method: "weird/unknown"},
	}
	if err := s.SubmitUserInput(context.Background(), json.RawMessage(`1`), map[string][]string{"q1": {"A", "B"}, "q2": nil}); err != nil {
		t.Fatal(err)
	}
	if got := mustJSONStr(b.respondCalls[0].Result); got != `{"answers":{"q1":{"answers":["A","B"]},"q2":{"answers":[]}}}` {
		t.Fatalf("submit payload = %s", got)
	}
	if err := s.SkipUserInput(context.Background(), json.RawMessage(`2`)); err != nil {
		t.Fatal(err)
	}
	if got := mustJSONStr(b.respondCalls[1].Result); got != `{"answers":{}}` {
		t.Fatalf("skip payload = %s", got)
	}
	if err := s.RespondElicitation(context.Background(), json.RawMessage(`3`), "bogus"); err != nil {
		t.Fatal(err)
	}
	if got := mustJSONStr(b.respondCalls[2].Result); got != `{"_meta":null,"action":"decline","content":null}` {
		t.Fatalf("elicitation payload = %s", got)
	}
	if err := s.RespondElicitation(context.Background(), json.RawMessage(`3`), "cancel"); err != nil {
		t.Fatal(err)
	}
	// (3 was already removed; no-op)
	if b.respondCount() != 3 {
		t.Fatalf("removed pending responded again: %d", b.respondCount())
	}
	if err := s.RejectUnknown(context.Background(), json.RawMessage(`4`)); err != nil {
		t.Fatal(err)
	}
	if got := mustJSONStr(b.respondCalls[3].Err); got != `{"code":-32000,"message":"Declined by user in CDX"}` {
		t.Fatalf("unknown error = %s", got)
	}
	if len(s.Pending) != 0 {
		t.Fatalf("pending = %+v", s.Pending)
	}
}

func TestDenyFirstEscSkipsForms(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Pending = []api.PendingRequest{
		{ID: json.RawMessage(`1`), ThreadID: "t1", TS: 1, Method: "item/tool/requestUserInput"},
		{ID: json.RawMessage(`2`), ThreadID: "t1", TS: 2, Method: "mcpServer/elicitation/request"},
		{ID: json.RawMessage(`3`), ThreadID: "t1", TS: 3, Method: "item/commandExecution/requestApproval"},
	}
	ok, err := s.DenyFirstEsc(context.Background())
	if err != nil || !ok {
		t.Fatalf("deny = %v %v", ok, err)
	}
	if b.respondCount() != 1 || string(b.respondCalls[0].ID) != "3" {
		t.Fatalf("responded = %+v", b.respondCalls)
	}
	if got := mustJSONStr(b.respondCalls[0].Result); got != `{"decision":"decline"}` {
		t.Fatalf("payload = %s", got)
	}
	if len(s.Toasts) == 0 {
		t.Fatal("missing esc toast")
	}
	// Only forms left: nothing denied.
	ok, err = s.DenyFirstEsc(context.Background())
	if err != nil || ok {
		t.Fatalf("forms should be skipped: %v %v", ok, err)
	}
	if len(s.Pending) != 2 {
		t.Fatalf("pending = %+v", s.Pending)
	}
}

func TestAutoApprovePending(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Pending = []api.PendingRequest{
		{ID: json.RawMessage(`1`), ThreadID: "t1", TS: 1, Method: "item/commandExecution/requestApproval"},
		{ID: json.RawMessage(`2`), ThreadID: "t1", TS: 2, Method: "item/fileChange/requestApproval"},
		{ID: json.RawMessage(`3`), ThreadID: "t1", TS: 3, Method: "execCommandApproval"},
		{ID: json.RawMessage(`4`), ThreadID: "t1", TS: 4, Method: "item/permissions/requestApproval"},
		{ID: json.RawMessage(`5`), ThreadID: "t1", TS: 5, Method: "item/tool/requestUserInput"},
		{ID: json.RawMessage(`6`), ThreadID: "t1", TS: 6, Method: "mcpServer/elicitation/request"},
		{ID: json.RawMessage(`7`), ThreadID: "t1", TS: 7, Method: "item/commandExecution/requestApproval"},
	}
	// Not full access: nothing auto-approved.
	if n := s.AutoApprovePending(context.Background()); n != 0 {
		t.Fatalf("auto-approved without full access: %d", n)
	}
	s.SetPermission("full-access")
	b.respondFn = func(_ context.Context, id json.RawMessage, _ any, _ any) error {
		if string(id) == "7" {
			return errTest
		}
		return nil
	}
	n := s.AutoApprovePending(context.Background())
	if n != 3 {
		t.Fatalf("auto-approved = %d (%+v)", n, b.respondCalls)
	}
	if b.respondCount() != 4 {
		t.Fatalf("respond calls = %d", b.respondCount())
	}
	// Failed request 7 stays pending; forms/permissions also stay.
	if len(s.Pending) != 4 {
		t.Fatalf("pending = %+v", s.Pending)
	}
	for _, r := range s.Pending {
		if string(r.ID) == "1" || string(r.ID) == "2" || string(r.ID) == "3" {
			t.Fatalf("approved request still pending: %+v", r)
		}
	}
	// Legacy approval payload is the legacy shape.
	for _, c := range b.respondCalls {
		if string(c.ID) == "3" {
			if got := mustJSONStr(c.Result); got != `{"decision":"approved"}` {
				t.Fatalf("legacy payload = %s", got)
			}
		}
	}
}

func TestResponderErrorsKeepPendingAndToast(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.respondFn = func(context.Context, json.RawMessage, any, any) error { return errTest }

	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`1`), Method: "item/permissions/requestApproval"}}
	if err := s.RespondPermission(context.Background(), json.RawMessage(`1`), "turn"); err == nil {
		t.Fatal("expected permission error")
	}
	if len(s.Pending) != 1 {
		t.Fatalf("error removed pending: %+v", s.Pending)
	}

	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`2`), Method: "item/tool/requestUserInput"}}
	if err := s.SubmitUserInput(context.Background(), json.RawMessage(`2`), nil); err == nil {
		t.Fatal("expected input error")
	}
	if err := s.SkipUserInput(context.Background(), json.RawMessage(`2`)); err == nil {
		t.Fatal("expected skip error")
	}
	if len(s.Pending) != 1 {
		t.Fatalf("error removed pending: %+v", s.Pending)
	}

	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`3`), Method: "mcpServer/elicitation/request"}}
	if err := s.RespondElicitation(context.Background(), json.RawMessage(`3`), "decline"); err == nil {
		t.Fatal("expected elicitation error")
	}
	if len(s.Pending) != 1 {
		t.Fatalf("error removed pending: %+v", s.Pending)
	}

	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`4`), Method: "weird"}}
	if err := s.RejectUnknown(context.Background(), json.RawMessage(`4`)); err == nil {
		t.Fatal("expected unknown error")
	}
	if len(s.Pending) != 1 {
		t.Fatalf("error removed pending: %+v", s.Pending)
	}
	if len(s.Toasts) < 4 {
		t.Fatalf("expected a toast per failure: %+v", s.Toasts)
	}

	// DenyFirstEsc surfaces transport errors without removing the request.
	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`5`), Method: "item/commandExecution/requestApproval"}}
	ok, err := s.DenyFirstEsc(context.Background())
	if err == nil || ok {
		t.Fatalf("deny = %v %v", ok, err)
	}
	if len(s.Pending) != 1 {
		t.Fatalf("error removed pending: %+v", s.Pending)
	}
	if !escApprovable("execCommandApproval") || !escApprovable("applyPatchApproval") || !escApprovable("item/fileChange/requestApproval") {
		t.Fatal("escApprovable should accept legacy and item approvals")
	}
	if escApprovable("item/tool/requestUserInput") || escApprovable("mcpServer/elicitation/request") {
		t.Fatal("escApprovable should skip forms")
	}
}
