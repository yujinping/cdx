package ui

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/yujinping/cdx/api"
)

func TestApprovalCardAmendmentAndDecline(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	raw, _ := json.Marshal(map[string]any{
		"command":                     []string{"ls", "-la"},
		"proposedExecpolicyAmendment": []string{"ls", "-la"},
	})
	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`41`), ThreadID: "t-1",
		Method: "item/commandExecution/requestApproval", Params: raw,
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "始终允许此命令")
	if len(f.RespondCalls) != 1 {
		t.Fatalf("Respond calls = %d, want 1", len(f.RespondCalls))
	}
	decision := f.RespondCalls[0].Result.(map[string]any)["decision"].(map[string]any)
	amendment := decision["acceptWithExecpolicyAmendment"].(map[string]any)
	if !reflect.DeepEqual(amendment["execpolicy_amendment"], []any{"ls", "-la"}) {
		t.Fatalf("amendment = %v", amendment)
	}

	m.S.AddPending(commandApproval(`42`, "touch /tmp/a"))
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "拒绝")
	if got := f.RespondCalls[1].Result.(map[string]any)["decision"]; got != "decline" {
		t.Fatalf("decline decision = %v", got)
	}
}

func TestApprovalCardPermissionTurnAndDeny(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)
	pending := api.PendingRequest{
		ID: json.RawMessage(`51`), ThreadID: "t-1",
		Method: "item/permissions/requestApproval",
		Params: json.RawMessage(`{"permissions":{"fileSystem":{"read":["/tmp"]}}}`),
	}
	m.S.AddPending(pending)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "仅本回合允许")
	if got := f.RespondCalls[0].Result.(map[string]any)["scope"]; got != "turn" {
		t.Fatalf("scope = %v, want turn", got)
	}

	m.S.AddPending(pending)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "拒绝")
	res := f.RespondCalls[1].Result.(map[string]any)
	if got := res["scope"]; got != "turn" {
		t.Fatalf("deny scope = %v, want turn", got)
	}
	if perms, ok := res["permissions"].(map[string]any); !ok || len(perms) != 0 {
		t.Fatalf("deny permissions = %v, want empty", res["permissions"])
	}
}

func TestApprovalCardElicitationAndUnknown(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)
	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`61`), ThreadID: "t-1",
		Method: "mcpServer/elicitation/request",
		Params: json.RawMessage(`{"serverName":"mcp-a","message":"确认授权"}`),
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "MCP 服务器请求：mcp-a") {
		t.Fatal("elicitation title is missing")
	}
	clickHit(t, d, "拒绝")
	if got := f.RespondCalls[0].Result.(map[string]any)["action"]; got != "decline" {
		t.Fatalf("elicitation action = %v, want decline", got)
	}

	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`62`), ThreadID: "t-1", Method: "custom/unknown",
		Params: json.RawMessage(`{}`),
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "拒绝")
	if f.RespondCalls[1].Err == nil {
		t.Fatal("unknown request was not rejected with a JSON-RPC error")
	}
}

func TestApprovalCardUserInputOtherAnswer(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)
	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`71`), ThreadID: "t-1",
		Method: "item/tool/requestUserInput",
		Params: json.RawMessage(`{"questions":[{"id":"q1","question":"名称？","isOther":true}]}`),
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "其他回答")
	if err := d.Type("自定义"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "提交")
	result := f.RespondCalls[0].Result.(map[string]any)
	answers := result["answers"].(map[string]any)
	q := answers["q1"].(map[string]any)
	if !reflect.DeepEqual(q["answers"], []string{"自定义"}) {
		t.Fatalf("answers = %v, want 自定义", q["answers"])
	}
}

func TestSettingsServerFailureRestoresDraft(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	f.SaveSetFn = func(context.Context, map[string]any) (api.SettingsResponse, error) {
		return api.SettingsResponse{}, errors.New("disk full")
	}
	d := openDriver(t, m)
	clickHit(t, d, "设置")
	clickHit(t, d, "隐藏 .gitignore 忽略的文件")
	if !m.settings.gitIgnoreFilter || !m.S.Settings.GitIgnoreFilter {
		t.Fatal("failed save did not restore the server-backed draft")
	}
	if v, _ := savedField(f.SaveSetCalls, "gitIgnoreFilter"); v != false {
		t.Fatalf("requested value = %v, want false", v)
	}
}
