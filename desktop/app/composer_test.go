package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

func TestPermissionPresets(t *testing.T) {
	if got := DefaultPermission(api.Settings{}); got != "workspace-write" {
		t.Fatalf("default permission = %q", got)
	}
	if got := DefaultPermission(api.Settings{DefaultPermission: "read-only"}); got != "read-only" {
		t.Fatalf("settings permission = %q", got)
	}
	if got := PresetFromPolicy("danger-full-access", ""); got != "full-access" {
		t.Fatalf("sandbox full = %q", got)
	}
	if got := PresetFromPolicy("", "never"); got != "full-access" {
		t.Fatalf("approval never = %q", got)
	}
	if got := PresetFromPolicy("readOnly", "on-request"); got != "read-only" {
		t.Fatalf("readOnly = %q", got)
	}
	if got := PresetFromPolicy("weird", "on-request"); got != "workspace-write" {
		t.Fatalf("unknown = %q", got)
	}
	if SandboxPolicyFor("full-access")["type"] != "dangerFullAccess" {
		t.Fatalf("full policy = %+v", SandboxPolicyFor("full-access"))
	}
	if SandboxPolicyFor("read-only")["type"] != "readOnly" {
		t.Fatalf("read-only policy = %+v", SandboxPolicyFor("read-only"))
	}
	if SandboxPolicyFor("workspace-write")["type"] != "workspaceWrite" {
		t.Fatalf("workspace-write policy = %+v", SandboxPolicyFor("workspace-write"))
	}

	s, _ := testState()
	s.SetPermission("nope")
	if s.Permission != "workspace-write" {
		t.Fatalf("invalid permission accepted: %q", s.Permission)
	}
	s.SetPermission("full-access")
	if !s.FullAccess() {
		t.Fatal("full access not set")
	}
}

func TestDraftIsolationAndImages(t *testing.T) {
	s, _ := testState()
	s.CurrentID = ""
	s.Current = nil
	s.WorkDir = "/work"
	s.SetDraft("新会话草稿")
	s.SetDraftImages([]string{"/img/a.png"})
	if got := s.Draft(); got != "新会话草稿" {
		t.Fatalf("new draft = %q", got)
	}
	if got := s.DraftImages(); len(got) != 1 || got[0] != "/img/a.png" {
		t.Fatalf("new images = %v", got)
	}

	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	if got := s.Draft(); got != "" {
		t.Fatalf("t1 should have its own empty draft, got %q", got)
	}
	s.SetDraft("t1 草稿")
	s.CurrentID = "t2"
	if got := s.Draft(); got != "" {
		t.Fatalf("t2 draft = %q", got)
	}
	s.CurrentID = "t1"
	if got := s.Draft(); got != "t1 草稿" {
		t.Fatalf("t1 draft lost = %q", got)
	}

	// Dedupe and limit to 6 images.
	s.SetDraftImages(nil)
	if !s.AddDraftImage("/a.png") {
		t.Fatal("first add failed")
	}
	if s.AddDraftImage("/a.png") {
		t.Fatal("duplicate should be rejected")
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "相同图片") {
		t.Fatalf("duplicate toast = %+v", s.Toasts)
	}
	for i := 0; i < 5; i++ {
		if !s.AddDraftImage("/img-" + itoa(i) + ".png") {
			t.Fatalf("add %d failed", i)
		}
	}
	if s.AddDraftImage("/extra.png") {
		t.Fatal("7th image should be rejected")
	}
	if got := s.DraftImages(); len(got) != 6 {
		t.Fatalf("images = %v", got)
	}
	s.RemoveDraftImage("/a.png")
	if got := s.DraftImages(); len(got) != 5 {
		t.Fatalf("after remove = %v", got)
	}

	// UploadAndAttach handles empty paths and backend errors.
	b := &fakeBackend{}
	s.Backend = b
	b.uploadFn = func(context.Context, string, []byte) (UploadResponse, error) {
		return UploadResponse{OK: true}, nil
	}
	if _, err := s.UploadAndAttach(context.Background(), "x.png", []byte("x")); err == nil {
		t.Fatal("expected missing-path error")
	}
	b.uploadFn = func(context.Context, string, []byte) (UploadResponse, error) { return UploadResponse{}, errTest }
	if _, err := s.UploadAndAttach(context.Background(), "x.png", []byte("x")); err == nil {
		t.Fatal("expected upload error")
	}
	b.uploadFn = func(context.Context, string, []byte) (UploadResponse, error) {
		return UploadResponse{OK: true, Path: "/uploads/ok.png"}, nil
	}
	path, err := s.UploadAndAttach(context.Background(), "x.png", []byte("x"))
	if err != nil || path != "/uploads/ok.png" {
		t.Fatalf("upload = %q err=%v", path, err)
	}
	if got := s.DraftImages(); len(got) != 6 {
		// Already 6 images, so the successful upload is not attached.
		t.Fatalf("images after full upload = %v", got)
	}
}

// 附件 chip 显示上传时的原始文件名，而不是服务端按内容哈希落盘的名字；
// 重复上传同一张图时保留第一张的名字。
func TestDraftImageNamePreservesOriginalName(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.uploadFn = func(context.Context, string, []byte) (UploadResponse, error) {
		return UploadResponse{OK: true, Path: "/uploads/64e855f.png"}, nil
	}
	if _, err := s.UploadAndAttach(context.Background(), "shot.png", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if got := s.DraftImageName("/uploads/64e855f.png"); got != "shot.png" {
		t.Fatalf("DraftImageName = %q, want shot.png", got)
	}
	if _, err := s.UploadAndAttach(context.Background(), "later.png", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if got := s.DraftImageName("/uploads/64e855f.png"); got != "shot.png" {
		t.Fatalf("duplicate changed name to %q, want shot.png", got)
	}
	if got := s.DraftImageName("/uploads/other.png"); got != "other.png" {
		t.Fatalf("fallback DraftImageName = %q, want other.png", got)
	}
}

func TestSendStartsNewThreadAndTurn(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	s.Model = "gpt-test"
	s.Effort = "high"
	s.SetPermission("full-access")
	s.Skills = []api.Skill{{Name: "review", Path: "/skills/review"}}
	s.skillsCWD = "/work"
	s.skillsAt = time.Now()

	var methods []string
	var startParams, turnParams map[string]any
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/start":
			startParams = params
			return json.RawMessage(`{"thread":{"id":"t-new","cwd":"/work"}}`), nil
		case "turn/start":
			turnParams = params
			return json.RawMessage(`{"turn":{"id":"turn-1"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	})

	s.SetDraft("帮我看 /review 这个")
	s.SetDraftImages([]string{"/uploads/a.png"})
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "thread/start,turn/start" {
		t.Fatalf("methods = %v", methods)
	}
	if startParams["cwd"] != "/work" || startParams["approvalPolicy"] != "never" || startParams["sandbox"] != "danger-full-access" || startParams["model"] != "gpt-test" {
		t.Fatalf("thread/start params = %+v", startParams)
	}
	if turnParams["threadId"] != "t-new" || turnParams["model"] != "gpt-test" || turnParams["effort"] != "high" {
		t.Fatalf("turn/start params = %+v", turnParams)
	}
	policy, _ := turnParams["sandboxPolicy"].(map[string]any)
	if policy["type"] != "dangerFullAccess" {
		t.Fatalf("sandboxPolicy = %+v", turnParams["sandboxPolicy"])
	}
	input, _ := turnParams["input"].([]map[string]any)
	if len(input) != 3 {
		t.Fatalf("input = %+v", input)
	}
	if input[0]["type"] != "text" || input[0]["text"] != "帮我看 $review 这个" {
		t.Fatalf("text input = %+v", input[0])
	}
	if input[1]["type"] != "skill" || input[1]["name"] != "review" {
		t.Fatalf("skill input = %+v", input[1])
	}
	if input[2]["type"] != "localImage" || input[2]["path"] != "/uploads/a.png" {
		t.Fatalf("image input = %+v", input[2])
	}

	if s.CurrentID != "t-new" || s.Current == nil || !s.Current.Running || s.Current.TurnID != "turn-1" {
		t.Fatalf("conversation after send = %+v id=%q", s.Current, s.CurrentID)
	}
	if s.Draft() != "" || len(s.DraftImages()) != 0 {
		t.Fatalf("draft not cleared: %q %v", s.Draft(), s.DraftImages())
	}
	row := s.ThreadByID("t-new")
	if row == nil || !row.Running || row.Name != "帮我看 $review 这个" || row.Cwd != "/work" {
		t.Fatalf("thread row = %+v", row)
	}
	if len(b.actionCalls) != 1 || b.actionCalls[0].Action != "rename" || b.actionCalls[0].ThreadID != "t-new" {
		t.Fatalf("rename call = %+v", b.actionCalls)
	}
}

func TestSendQueuesWhileRunning(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Running: true, TurnID: "turn-1"}
	s.SetDraft("排队消息")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Current.Queue) != 1 || s.Current.Queue[0].Text != "排队消息" {
		t.Fatalf("queue = %+v", s.Current.Queue)
	}
	if s.Draft() != "" {
		t.Fatal("draft should clear after queueing")
	}
	if b.rpcCount("turn/start") != 0 {
		t.Fatal("queued message must not start a turn")
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "队列") {
		t.Fatalf("queue toast = %+v", s.Toasts)
	}
	s.Current.Queue = append(s.Current.Queue, QueuedMessage{Text: "第二条"})
	s.RemoveQueued(0)
	if len(s.Current.Queue) != 1 || s.Current.Queue[0].Text != "第二条" {
		t.Fatalf("remove queue = %+v", s.Current.Queue)
	}
	s.RemoveQueued(9) // out of range no-op
}

func TestSendAutoAfterTurnCompleted(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Running: true, TurnID: "turn-1", Queue: []QueuedMessage{{Text: "下一条"}}}
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method == "turn/start" {
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	s.ApplyEvent(notification("turn/completed", "t1", map[string]any{
		"threadId": "t1",
		"turn":     map[string]any{"id": "turn-1", "status": "completed"},
	}))
	if s.AutoSend == nil || s.AutoSend.Text != "下一条" {
		t.Fatalf("AutoSend = %+v", s.AutoSend)
	}
	if len(s.Current.Queue) != 0 {
		t.Fatalf("queue should pop: %+v", s.Current.Queue)
	}
	if err := s.SendAuto(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.AutoSend != nil || s.Current.TurnID != "turn-2" {
		t.Fatalf("auto send: AutoSend=%+v turnId=%q", s.AutoSend, s.Current.TurnID)
	}
}

// app-server 重启后的重试完全归内核：桌面只把完整模型对放进 cdx 顶层信封，
// Codex params 里绝不出现 modelProvider/modelSelection，也不再自己先发
// threadId-only 的 thread/resume。
func TestRestartRetrySelectionStaysOutOfParams(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = pairCatalog()
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", ModelProvider: "A"}
	s.SetModelChoice(api.ModelSelection{Provider: "A", Model: "shared"})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method == "turn/start" {
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("重试")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.rpcCount("thread/resume") != 0 {
		t.Fatalf("desktop must not resume for restart retry: %d", b.rpcCount("thread/resume"))
	}
	call, ok := b.lastRPC("turn/start")
	if !ok {
		t.Fatal("turn/start not called")
	}
	if call.ModelSelection == nil || call.ModelSelection.Provider != "A" || call.ModelSelection.Model != "shared" {
		t.Fatalf("envelope selection = %+v", call.ModelSelection)
	}
	params, _ := call.Params.(map[string]any)
	if _, has := params["modelProvider"]; has {
		t.Fatalf("modelProvider leaked into params: %+v", params)
	}
	if _, has := params["modelSelection"]; has {
		t.Fatalf("modelSelection leaked into params: %+v", params)
	}
	if s.Current.TurnID != "turn-2" || s.Banner != nil {
		t.Fatalf("after send: turn=%q banner=%+v", s.Current.TurnID, s.Banner)
	}

	// 内核重试失败（thread not found 原样返回）：桌面不补救，草稿回填。
	fail := &fakeBackend{}
	fs := newTestState(t, fail)
	fs.Boot = pairCatalog()
	fs.CurrentID = "t1"
	fs.Current = &Conversation{ThreadID: "t1", ModelProvider: "A"}
	fs.SetModelChoice(api.ModelSelection{Provider: "A", Model: "shared"})
	fail.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method == "turn/start" {
			return nil, sentinelError("thread not found: t1")
		}
		return nil, errTest
	})
	fs.SetDraft("失败重试")
	if err := fs.Send(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if fail.rpcCount("thread/resume") != 0 {
		t.Fatalf("desktop resumed after kernel failure: %d", fail.rpcCount("thread/resume"))
	}
	if fs.Draft() != "失败重试" || fs.Banner == nil {
		t.Fatalf("failure state: draft=%q banner=%+v", fs.Draft(), fs.Banner)
	}

	// 不完整模型对（旧协议）不带信封。
	lb := &fakeBackend{}
	ls := newTestState(t, lb)
	ls.CurrentID = "t1"
	ls.Current = &Conversation{ThreadID: "t1"}
	ls.Model = "m1"
	lb.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		return json.RawMessage(`{"turn":{"id":"turn-l"}}`), nil
	})
	ls.SetDraft("旧协议")
	if err := ls.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if call, ok := lb.lastRPC("turn/start"); !ok || call.ModelSelection != nil {
		t.Fatalf("legacy envelope = %+v", call.ModelSelection)
	}
}

// switchState 准备一个已有历史、provider 已确认为 A 的线程，用户显式选了 B。
func switchState(t *testing.T) (*State, *fakeBackend) {
	t.Helper()
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = pairCatalog()
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", ModelProvider: "A", Turns: []Turn{{ID: "turn1"}}}
	s.Threads = []ThreadRow{{ID: "t1", Cwd: "/work"}}
	s.WorkDir = "/work"
	s.SetModelChoice(api.ModelSelection{Provider: "B", Model: "shared"})
	return s, b
}

func TestProviderSwitchSendNeedsConfirmation(t *testing.T) {
	s, b := switchState(t)
	s.Current.Running = true
	s.Current.TurnID = "turn-1"
	s.SetDraft("换 provider")
	err := s.Send(context.Background())
	req, ok := err.(*ProviderSwitchRequired)
	if !ok || req == nil {
		t.Fatalf("Send error = %v, want *ProviderSwitchRequired", err)
	}
	if req.Current.Provider != "A" || req.Target.Provider != "B" {
		t.Fatalf("req = %+v, want {A B}", req)
	}
	if s.Draft() != "换 provider" {
		t.Fatalf("draft cleared on confirmation: %q", s.Draft())
	}
	if len(s.Current.Queue) != 0 {
		t.Fatalf("message queued before confirmation: %+v", s.Current.Queue)
	}
	if s.CurrentID != "t1" || s.Current.ModelProvider != "A" {
		t.Fatalf("thread changed before confirmation: %q %+v", s.CurrentID, s.Current)
	}
	// 取消路径：不调用 SendConfirmed，就没有任何 RPC。
	if len(b.rpcCalls) != 0 {
		t.Fatalf("cancel path made RPCs: %+v", b.rpcCalls)
	}
}

func TestProviderSwitchConfirmedResumesThenTurns(t *testing.T) {
	s, b := switchState(t)
	s.SetDraft("换 provider")
	if err := s.Send(context.Background()); err == nil {
		t.Fatal("expected confirmation error")
	}
	var methods []string
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/resume":
			if len(params) != 3 || params["threadId"] != "t1" || params["model"] != "shared" || params["modelProvider"] != "B" {
				t.Fatalf("resume params = %+v", params)
			}
			return json.RawMessage(`{"thread":{"id":"t1"},"model":"old-model","modelProvider":"B"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	if err := s.SendConfirmed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "thread/resume,turn/start" {
		t.Fatalf("methods = %v", methods)
	}
	call, _ := b.lastRPC("turn/start")
	if call.ModelSelection == nil || call.ModelSelection.Provider != "B" || call.ModelSelection.Model != "shared" {
		t.Fatalf("turn envelope = %+v", call.ModelSelection)
	}
	params, _ := call.Params.(map[string]any)
	if params["model"] != "shared" {
		t.Fatalf("turn model = %+v", params)
	}
	if _, has := params["modelProvider"]; has {
		t.Fatalf("modelProvider leaked into turn params: %+v", params)
	}
	if s.Current.ModelProvider != "B" {
		t.Fatalf("thread provider after confirm = %q", s.Current.ModelProvider)
	}
	if choice := s.ModelChoice(); choice.Provider != "B" || choice.Model != "shared" {
		t.Fatalf("resume 的旧模型改回了选择: %+v", choice)
	}
	if s.Draft() != "" || s.Current.TurnID != "turn-2" {
		t.Fatalf("after confirm: draft=%q turn=%q", s.Draft(), s.Current.TurnID)
	}
}

func TestProviderSwitchLegacyThreadExplicitChoiceConfirms(t *testing.T) {
	s, b := switchState(t)
	s.Current.ModelProvider = ""
	s.SetModelChoice(api.ModelSelection{Provider: "A", Model: "shared"}) // 与配置基线相同，但这是显式选择
	s.SetDraft("旧线程")
	err := s.Send(context.Background())
	req, ok := err.(*ProviderSwitchRequired)
	if !ok || req.Current.Provider != "" || req.Target.Provider != "A" {
		t.Fatalf("legacy req = %v (%+v)", err, req)
	}
	var methods []string
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/resume":
			if params["modelProvider"] != "A" || params["model"] != "shared" || params["threadId"] != "t1" {
				t.Fatalf("resume params = %+v", params)
			}
			return json.RawMessage(`{"thread":{"id":"t1"},"modelProvider":"A"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	if err := s.SendConfirmed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "thread/resume,turn/start" {
		t.Fatalf("methods = %v", methods)
	}
	if s.Current.ModelProvider != "A" {
		t.Fatalf("provider after confirm = %q", s.Current.ModelProvider)
	}
}

func TestProviderSwitchResumeMismatchStopsTurn(t *testing.T) {
	for _, response := range []string{
		`{"thread":{"id":"t1"},"modelProvider":"A"}`,
		`{"thread":{"id":"t1"}}`,
	} {
		s, b := switchState(t)
		s.SetDraft("换 provider")
		if err := s.Send(context.Background()); err == nil {
			t.Fatal("expected confirmation error")
		}
		b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
			if method == "thread/resume" {
				return json.RawMessage(response), nil
			}
			return nil, errTest
		})
		if err := s.SendConfirmed(context.Background()); err == nil {
			t.Fatalf("response %s: expected mismatch error", response)
		}
		if b.rpcCount("turn/start") != 0 {
			t.Fatalf("response %s: turn started despite mismatch", response)
		}
		if s.Draft() != "换 provider" {
			t.Fatalf("response %s: draft lost: %q", response, s.Draft())
		}
		if s.Current.ModelProvider != "A" || s.CurrentID != "t1" {
			t.Fatalf("response %s: thread state overwritten: %q %+v", response, s.CurrentID, s.Current)
		}
		if choice := s.ModelChoice(); choice.Provider != "B" || choice.Model != "shared" {
			t.Fatalf("response %s: user choice overwritten: %+v", response, choice)
		}
		if s.Banner == nil {
			t.Fatalf("response %s: no error banner", response)
		}
	}
}

func TestProviderSwitchSameProviderSkipsResume(t *testing.T) {
	s, b := switchState(t)
	s.SetModelChoice(api.ModelSelection{Provider: "A", Model: "only-a"})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method == "turn/start" {
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("同 provider 换模型")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.rpcCount("thread/resume") != 0 {
		t.Fatalf("same-provider model change resumed: %d", b.rpcCount("thread/resume"))
	}
	call, _ := b.lastRPC("turn/start")
	if call.ModelSelection == nil || call.ModelSelection.Provider != "A" || call.ModelSelection.Model != "only-a" {
		t.Fatalf("envelope = %+v", call.ModelSelection)
	}
}

func TestProviderSwitchNewThreadCarriesProvider(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = pairCatalog()
	s.WorkDir = "/work"
	s.SetModelChoice(api.ModelSelection{Provider: "B", Model: "shared"})
	var startParams map[string]any
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			startParams = params
			return json.RawMessage(`{"thread":{"id":"t-new","cwd":"/work","modelProvider":"B"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-1"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("新线程")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if startParams["model"] != "shared" || startParams["modelProvider"] != "B" {
		t.Fatalf("thread/start params = %+v", startParams)
	}
	call, _ := b.lastRPC("turn/start")
	params, _ := call.Params.(map[string]any)
	if _, has := params["modelProvider"]; has {
		t.Fatalf("modelProvider leaked into turn params: %+v", params)
	}
	if call.ModelSelection == nil || call.ModelSelection.Provider != "B" || call.ModelSelection.Model != "shared" {
		t.Fatalf("turn envelope = %+v", call.ModelSelection)
	}
	if s.Current.ModelProvider != "B" {
		t.Fatalf("new thread provider = %q", s.Current.ModelProvider)
	}

	// 响应缺 provider 时按请求值记录（线程按该 provider 创建即视为确认）。
	fb := &fakeBackend{}
	fs := newTestState(t, fb)
	fs.Boot = pairCatalog()
	fs.WorkDir = "/work"
	fs.SetModelChoice(api.ModelSelection{Provider: "B", Model: "shared"})
	fb.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			return json.RawMessage(`{"thread":{"id":"t2"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-1"}}`), nil
		}
		return nil, errTest
	})
	fs.SetDraft("新线程 2")
	if err := fs.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fs.Current.ModelProvider != "B" {
		t.Fatalf("provider fallback = %q, want B", fs.Current.ModelProvider)
	}
}

func TestProviderSwitchWithoutHistoryResumesDirectly(t *testing.T) {
	s, b := switchState(t)
	s.Current.Turns = nil
	var methods []string
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1"},"modelProvider":"B"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("空线程")
	if err := s.Send(context.Background()); err != nil {
		t.Fatalf("empty thread should not need confirmation: %v", err)
	}
	if strings.Join(methods, ",") != "thread/resume,turn/start" {
		t.Fatalf("methods = %v", methods)
	}
	if s.Current.ModelProvider != "B" {
		t.Fatalf("provider after switch = %q", s.Current.ModelProvider)
	}
}

func TestProviderSwitchAutoSendKeepsMessageUntilConfirmed(t *testing.T) {
	s, b := switchState(t)
	s.AutoSend = &QueuedMessage{Text: "自动发送"}
	err := s.SendAuto(context.Background())
	req, ok := err.(*ProviderSwitchRequired)
	if !ok || req.Target.Provider != "B" {
		t.Fatalf("SendAuto error = %v, want *ProviderSwitchRequired", err)
	}
	if s.AutoSend == nil || s.AutoSend.Text != "自动发送" {
		t.Fatalf("AutoSend lost before confirmation: %+v", s.AutoSend)
	}
	if len(b.rpcCalls) != 0 {
		t.Fatalf("auto-send made RPCs before confirmation: %+v", b.rpcCalls)
	}
	var methods []string
	var turnInput []map[string]any
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1"},"modelProvider":"B"}`), nil
		case "turn/start":
			turnInput, _ = params["input"].([]map[string]any)
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	if err := s.SendConfirmed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "thread/resume,turn/start" {
		t.Fatalf("methods = %v", methods)
	}
	if s.AutoSend != nil {
		t.Fatalf("AutoSend not consumed: %+v", s.AutoSend)
	}
	if len(turnInput) == 0 || turnInput[0]["text"] != "自动发送" {
		t.Fatalf("turn input = %+v", turnInput)
	}
}

// 确认落地时回合仍在运行：返回可识别的忙碌错误，零 RPC，草稿、队列、
// 选择、线程 provider 与运行中的 TurnID 全部原样；AutoSend 也不丢。
func TestProviderSwitchConfirmedWhileRunningIsBusy(t *testing.T) {
	s, b := switchState(t)
	s.Current.Running = true
	s.Current.TurnID = "turn-live"
	s.Current.Queue = []QueuedMessage{{Text: "排队中"}}
	s.SetDraft("换 provider")
	if err := s.Send(context.Background()); err == nil {
		t.Fatal("expected confirmation error")
	}
	err := s.SendConfirmed(context.Background())
	if !errors.Is(err, ErrTurnRunning) {
		t.Fatalf("SendConfirmed while running = %v, want ErrTurnRunning", err)
	}
	if len(b.rpcCalls) != 0 {
		t.Fatalf("busy confirm made RPCs: %+v", b.rpcCalls)
	}
	if s.Draft() != "换 provider" {
		t.Fatalf("draft cleared on busy confirm: %q", s.Draft())
	}
	if len(s.Current.Queue) != 1 || s.Current.Queue[0].Text != "排队中" {
		t.Fatalf("queue changed on busy confirm: %+v", s.Current.Queue)
	}
	if choice := s.ModelChoice(); choice.Provider != "B" || choice.Model != "shared" {
		t.Fatalf("choice changed on busy confirm: %+v", choice)
	}
	if s.Current.ModelProvider != "A" || s.CurrentID != "t1" {
		t.Fatalf("thread changed on busy confirm: %q %+v", s.CurrentID, s.Current)
	}
	if !s.Current.Running || s.Current.TurnID != "turn-live" {
		t.Fatalf("live turn overwritten: running=%v turn=%q", s.Current.Running, s.Current.TurnID)
	}

	// auto-send 路径同样被挡，消息保留；回合结束后可重新确认。
	s.AutoSend = &QueuedMessage{Text: "自动发送"}
	if err := s.SendConfirmed(context.Background()); !errors.Is(err, ErrTurnRunning) {
		t.Fatalf("auto-send busy confirm = %v", err)
	}
	if s.AutoSend == nil || s.AutoSend.Text != "自动发送" || len(b.rpcCalls) != 0 {
		t.Fatalf("AutoSend lost on busy confirm: %+v rpcs=%+v", s.AutoSend, b.rpcCalls)
	}
	s.Current.Running = false
	s.Current.TurnID = ""
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1"},"modelProvider":"B"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	if err := s.SendConfirmed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.AutoSend != nil || s.Current.ModelProvider != "B" || s.Current.TurnID != "turn-2" {
		t.Fatalf("after turn end: auto=%+v provider=%q turn=%q", s.AutoSend, s.Current.ModelProvider, s.Current.TurnID)
	}
}

func TestSendFailureRestoresDraftAndBannerRetry(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	s.Current = &Conversation{ThreadID: ""}
	fail := true
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if fail {
			return nil, sentinelError("boom")
		}
		if method == "thread/start" {
			return json.RawMessage(`{"thread":{"id":"t-ok"}}`), nil
		}
		return json.RawMessage(`{"turn":{"id":"turn-9"}}`), nil
	})
	s.SetDraft("失败的消息")
	s.SetDraftImages([]string{"/uploads/x.png"})
	if err := s.Send(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if s.Draft() != "失败的消息" {
		t.Fatalf("draft not restored: %q", s.Draft())
	}
	if got := s.DraftImages(); len(got) != 1 || got[0] != "/uploads/x.png" {
		t.Fatalf("images not restored: %v", got)
	}
	if s.Banner == nil || s.Banner.Retry == nil || !strings.Contains(s.Banner.Message, "boom") {
		t.Fatalf("banner = %+v", s.Banner)
	}
	if s.Current.Running {
		t.Fatal("running should reset on failure")
	}
	fail = false
	if err := s.RetryBanner(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Banner != nil || s.CurrentID != "t-ok" || s.Draft() != "" {
		t.Fatalf("retry state: banner=%+v id=%q draft=%q", s.Banner, s.CurrentID, s.Draft())
	}
}

func TestResolveSkillMentions(t *testing.T) {
	skills := []api.Skill{{Name: "review", Path: "/s/review"}, {Name: "deploy", Path: "/s/deploy"}}
	text, used := ResolveSkillMentions("用 /review 看看，然后 $deploy", skills)
	if text != "用 $review 看看，然后 $deploy" {
		t.Fatalf("text = %q", text)
	}
	if len(used) != 2 {
		t.Fatalf("used = %+v", used)
	}
	if got, used := ResolveSkillMentions("看 https://x/review 和 /review", skills); got != "看 https://x/review 和 $review" || len(used) != 1 {
		t.Fatalf("url handling: %q %+v", got, used)
	}
	if got, used := ResolveSkillMentions("/unknown", skills); got != "/unknown" || len(used) != 0 {
		t.Fatalf("unknown: %q %+v", got, used)
	}
	if got, used := ResolveSkillMentions("/review /review", skills); got != "$review $review" || len(used) != 1 {
		t.Fatalf("dedupe: %q %+v", got, used)
	}
}

func TestSkillAndFileCompletion(t *testing.T) {
	s, _ := testState()
	s.WorkDir = "/work"
	s.Skills = []api.Skill{{Name: "review", Description: "代码审查", Path: "/s/review"}}

	s.SetDraft("/re")
	if !s.UpdateSkillCompletion(len("/re")) {
		t.Fatal("no completion for /re")
	}
	if !s.Completion.Open || s.Completion.Kind != "skill" || len(s.Completion.Items) != 1 {
		t.Fatalf("completion = %+v", s.Completion)
	}
	if s.Completion.Items[0].Insert != "/review " {
		t.Fatalf("insert = %q", s.Completion.Items[0].Insert)
	}
	caret := s.AcceptCompletion()
	if got := s.Draft(); got != "/review " {
		t.Fatalf("draft = %q", got)
	}
	if caret != len("/review ") {
		t.Fatalf("caret = %d", caret)
	}
	if s.Completion.Open {
		t.Fatal("completion should close after accept")
	}

	// Mid-sentence / only lists skills, $ lists skills with $ insert.
	s.SetDraft("看看 /re")
	s.UpdateSkillCompletion(len("看看 /re"))
	if got := s.Completion.Items[0].Insert; got != "/review " {
		t.Fatalf("mid slash insert = %q", got)
	}
	s.SetDraft("看看 $re")
	s.UpdateSkillCompletion(len("看看 $re"))
	if got := s.Completion.Items[0].Insert; got != "$review " {
		t.Fatalf("dollar insert = %q", got)
	}

	// Builtin commands only at the start.
	s.SetDraft("/co")
	s.UpdateSkillCompletion(len("/co"))
	foundCompact := false
	for _, it := range s.Completion.Items {
		if it.Label == "/compact" {
			foundCompact = true
		}
	}
	if !foundCompact {
		t.Fatalf("builtin compact missing: %+v", s.Completion.Items)
	}
	s.SetDraft("请 /co")
	s.UpdateSkillCompletion(len("请 /co"))
	for _, it := range s.Completion.Items {
		if it.Kind == "命令" {
			t.Fatalf("builtin command offered mid-sentence: %+v", it)
		}
	}

	// Navigation wraps and Escape closes.
	s.SetDraft("/")
	s.UpdateSkillCompletion(1)
	if len(s.Completion.Items) < 2 {
		t.Fatalf("items = %+v", s.Completion.Items)
	}
	s.MoveCompletion(-1)
	if s.Completion.Index != len(s.Completion.Items)-1 {
		t.Fatalf("wrap index = %d", s.Completion.Index)
	}
	if !s.HandleCompletionKey("Escape") || s.Completion.Open {
		t.Fatal("escape should close")
	}
	if s.HandleCompletionKey("Escape") {
		t.Fatal("escape with closed popup should not be handled")
	}
	s.UpdateSkillCompletion(1)
	if !s.HandleCompletionKey("ArrowDown") || s.Completion.Index != 1 {
		t.Fatalf("arrow down index = %d", s.Completion.Index)
	}
	if !s.HandleCompletionKey("Enter") {
		t.Fatal("enter should accept")
	}

	// @ file completion.
	s.SetDraft("看 @mai")
	if !s.UpdateFileCompletion(len("看 @mai"), []string{"main.go", "Makefile"}) {
		t.Fatal("file completion failed")
	}
	if s.Completion.Kind != "file" || s.Completion.Trigger != "@" || len(s.Completion.Items) != 2 {
		t.Fatalf("file completion = %+v", s.Completion)
	}
	if s.Completion.Items[0].Insert != "@main.go " {
		t.Fatalf("file insert = %q", s.Completion.Items[0].Insert)
	}
	s.AcceptCompletion()
	if got := s.Draft(); got != "看 @main.go " {
		t.Fatalf("draft after @ accept = %q", got)
	}
	if s.UpdateFileCompletion(len("看 @main.go "), nil) {
		t.Fatal("no token should not open completion")
	}
}

// 句中无匹配的 / 或 $ mention 直接收起；开头的无匹配仍保留空态弹层。
func TestSkillCompletionDropsMidSentenceWithoutMatches(t *testing.T) {
	s, _ := testState()
	s.WorkDir = "/work"
	s.Skills = []api.Skill{{Name: "review", ShortDescription: "代码审查", Path: "/s/review"}}
	for _, text := range []string{"foo /zzz", "foo $zzz"} {
		s.SetDraft(text)
		if s.UpdateSkillCompletion(len(text)) {
			t.Fatalf("%q 不应打开展开补全", text)
		}
		if c := s.Completion; c.Open || c.Kind != "" || len(c.Items) != 0 {
			t.Fatalf("%q completion = %+v, want cleared", text, c)
		}
	}
	s.SetDraft("/zzz")
	if !s.UpdateSkillCompletion(len("/zzz")) {
		t.Fatal("/zzz at start should keep the empty-state popup")
	}
	if c := s.Completion; !c.Open || c.Kind != "skill" || !c.AtStart || len(c.Items) != 0 {
		t.Fatalf("/zzz completion = %+v", c)
	}
	if s.Completion.Index != 0 {
		t.Fatalf("empty-state index = %d, want 0", s.Completion.Index)
	}
}

func TestLoadFileCompletionsAndSkillsCache(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.filesFn = func(_ context.Context, cwd, query string) (api.FilesResponse, error) {
		if cwd != "/work" || query != "mai" {
			t.Fatalf("files args = %q %q", cwd, query)
		}
		return api.FilesResponse{OK: true, Files: []string{"main.go"}}, nil
	}
	files, err := s.LoadFileCompletions(context.Background(), "mai")
	if err != nil || len(files) != 1 || files[0] != "main.go" {
		t.Fatalf("files = %v err=%v", files, err)
	}

	now := time.Unix(1000, 0)
	s.Now = func() time.Time { return now }
	b.skillsFn = func(context.Context, string) (api.SkillsResponse, error) {
		return api.SkillsResponse{OK: true, Skills: []api.Skill{{Name: "review", Path: "/s/review"}}}, nil
	}
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.skillCalls != 1 {
		t.Fatalf("skills cache missed: %d calls", b.skillCalls)
	}
	// After 60s it refetches.
	now = now.Add(61 * time.Second)
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.skillCalls != 2 {
		t.Fatalf("skills cache did not expire: %d calls", b.skillCalls)
	}
	// skills/changed invalidates the cache immediately.
	now = now.Add(time.Second)
	s.ApplyEvent(notification("skills/changed", "", map[string]any{}))
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.skillCalls != 3 {
		t.Fatalf("skills/changed did not invalidate: %d calls", b.skillCalls)
	}
}

func TestHandleSlashCommands(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = &api.Bootstrap{Models: []api.Model{{Value: "m1", Label: "模型一"}, {Value: "m2", Label: "模型二"}}}
	s.Model = "m1"
	s.WorkDir = "/work"

	// /new resets the conversation.
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	handled, err := s.HandleSlash(context.Background(), "/new")
	if !handled || err != nil || s.CurrentID != "" || s.Current != nil {
		t.Fatalf("/new: handled=%v err=%v current=%q", handled, err, s.CurrentID)
	}

	// /compact calls the thread action.
	s.CurrentID = "t2"
	s.Current = &Conversation{ThreadID: "t2"}
	handled, err = s.HandleSlash(context.Background(), "/compact")
	if !handled || err != nil || len(b.actionCalls) != 1 || b.actionCalls[0].Action != "compact" {
		t.Fatalf("/compact: handled=%v err=%v calls=%+v", handled, err, b.actionCalls)
	}

	// /model picks by label substring.
	handled, _ = s.HandleSlash(context.Background(), "/model 模型二")
	if !handled || s.Model != "m2" {
		t.Fatalf("/model: %q", s.Model)
	}
	s.Toasts = nil
	handled, _ = s.HandleSlash(context.Background(), "/model")
	if !handled || len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "当前模型") {
		t.Fatalf("/model status: %+v", s.Toasts)
	}
	s.Toasts = nil
	handled, _ = s.HandleSlash(context.Background(), "/model nope")
	if !handled || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "没找到模型") {
		t.Fatalf("/model unknown: %+v", s.Toasts)
	}

	// /status and /help append notes; /export raises the save request.
	s.Current.Turns = nil
	handled, _ = s.HandleSlash(context.Background(), "/status")
	if !handled || len(s.Current.Turns) != 1 || s.Current.Turns[0].Items[0].Type != "systemNote" {
		t.Fatalf("/status: %+v", s.Current)
	}
	handled, _ = s.HandleSlash(context.Background(), "/help")
	if !handled {
		t.Fatal("/help not handled")
	}
	handled, _ = s.HandleSlash(context.Background(), "/export")
	if !handled || !s.ExportRequested {
		t.Fatal("/export did not set ExportRequested")
	}
	s.ExportRequested = false
	s.CurrentID = ""
	handled, _ = s.HandleSlash(context.Background(), "/export")
	if !handled || s.ExportRequested {
		t.Fatal("/export without thread should toast only")
	}

	// /stop with no turn just toasts.
	handled, err = s.HandleSlash(context.Background(), "/stop")
	if !handled || err != nil {
		t.Fatalf("/stop: %v %v", handled, err)
	}

	// Unknown commands are not handled.
	if handled, _ := s.HandleSlash(context.Background(), "/unknown"); handled {
		t.Fatal("unknown slash should not be handled")
	}
}

func TestSendWithSlashClearsDraft(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	s.SetDraft("/help")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Draft() != "" {
		t.Fatalf("draft after slash = %q", s.Draft())
	}
	if len(s.Current.Turns) != 1 || s.Current.Turns[0].Items[0].Type != "systemNote" {
		t.Fatalf("help note not appended: %+v", s.Current.Turns)
	}
	if b.rpcCount("turn/start") != 0 {
		t.Fatal("slash command must not start a turn")
	}
}

func TestSteerQueued(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", TurnID: "turn-1", Running: true, Queue: []QueuedMessage{{Text: "插队这条", Images: []string{"/a.png"}}}}
	var params map[string]any
	b.routeRPC(func(method string, params2 map[string]any) (json.RawMessage, error) {
		if method != "turn/steer" {
			return nil, errTest
		}
		params = params2
		return json.RawMessage(`{}`), nil
	})
	if err := s.SteerQueued(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if params["threadId"] != "t1" || params["expectedTurnId"] != "turn-1" {
		t.Fatalf("steer params = %+v", params)
	}
	input, _ := params["input"].([]map[string]any)
	if len(input) != 2 || input[0]["text"] != "插队这条" || input[1]["type"] != "localImage" {
		t.Fatalf("steer input = %+v", input)
	}
	if len(s.Current.Queue) != 0 {
		t.Fatalf("queue = %+v", s.Current.Queue)
	}
	// No running turn -> toast, no RPC.
	s.Current.TurnID = ""
	s.Current.Queue = []QueuedMessage{{Text: "x"}}
	s.Toasts = nil
	if err := s.SteerQueued(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if len(s.Current.Queue) != 1 || len(s.Toasts) == 0 {
		t.Fatalf("steer without turn: queue=%d toasts=%d", len(s.Current.Queue), len(s.Toasts))
	}
}

func TestBuildInput(t *testing.T) {
	skills := []api.Skill{{Name: "review", Path: "/s/review"}, {Name: "", Path: "/x"}}
	images := []string{"/a.png", "", "/b.png"}
	in := BuildInput("hello", images, skills)
	if len(in) != 4 {
		t.Fatalf("input = %+v", in)
	}
	if in[0]["text"] != "hello" || in[1]["type"] != "skill" || in[2]["type"] != "localImage" || in[3]["path"] != "/b.png" {
		t.Fatalf("input order = %+v", in)
	}
	if got := BuildInput("", nil, nil); len(got) != 0 {
		t.Fatalf("empty input = %+v", got)
	}
}

func TestFileTokenAndSkillTokenEdges(t *testing.T) {
	if _, _, _, _, _, ok := SkillToken("https:/foo", 10); ok {
		t.Fatal("url slash should not complete")
	}
	if trig, _, _, _, atStart, ok := SkillToken("/re", 3); !ok || trig != "/" || !atStart {
		t.Fatalf("/re token: ok=%v trigger=%q atStart=%v", ok, trig, atStart)
	}
	if trig, _, _, _, atStart, ok := SkillToken("看 /re", len("看 /re")); !ok || trig != "/" || atStart {
		t.Fatalf("mid token: ok=%v trigger=%q atStart=%v", ok, trig, atStart)
	}
	if _, _, _, ok := FileToken("mail@x", 7); ok {
		t.Fatal("email @ should not trigger file completion")
	}
	if q, start, end, ok := FileToken("看 @main", len("看 @main")); !ok || q != "main" || start != len("看 ") || end != len("看 @main") {
		t.Fatalf("file token = %q %d %d %v", q, start, end, ok)
	}
}

func TestSettingsCapsuleDefaults(t *testing.T) {
	if p := PermissionPresetOf("nope"); p.Value != "workspace-write" {
		t.Fatalf("fallback preset = %+v", p)
	}
	cfg := platform.DefaultLocalConfig()
	if cfg.SidebarWidth != platform.DefaultSidebarWidth || cfg.RightPanelWidth != platform.DefaultRightPanelWidth {
		t.Fatalf("default widths = %+v", cfg)
	}
	_ = json.RawMessage{}
}

// sourceSwitchState 准备一个已确认在 (base, A) 的线程，用户显式选了同
// provider 的 profile 来源 (wb2api, A, shared)：来源不同也算切换。
func sourceSwitchState(t *testing.T) (*State, *fakeBackend) {
	t.Helper()
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = sourceCatalog()
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", ModelProvider: "A", ModelSource: "base", Turns: []Turn{{ID: "turn1"}}}
	s.Threads = []ThreadRow{{ID: "t1", Cwd: "/work"}}
	s.WorkDir = "/work"
	s.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "shared"})
	return s, b
}

// 新线程创建把完整三元组放进 thread/start 与 turn/start 的顶层信封，响应
// 确认 provider 后把来源记入 Conversation.ModelSource。
func TestModelSwitchNewThreadCarriesSource(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = sourceCatalog()
	s.WorkDir = "/work"
	s.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "glm-5.3"})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			if _, has := params["source"]; has {
				t.Fatalf("source leaked into thread/start params: %+v", params)
			}
			return json.RawMessage(`{"thread":{"id":"t-new","cwd":"/work","modelProvider":"A"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-1"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("新线程")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	start, ok := b.lastRPC("thread/start")
	if !ok {
		t.Fatal("thread/start not called")
	}
	if start.ModelSelection == nil || start.ModelSelection.Source != "wb2api" ||
		start.ModelSelection.Provider != "A" || start.ModelSelection.Model != "glm-5.3" {
		t.Fatalf("thread/start envelope = %+v", start.ModelSelection)
	}
	turn, _ := b.lastRPC("turn/start")
	if turn.ModelSelection == nil || turn.ModelSelection.Source != "wb2api" ||
		turn.ModelSelection.Provider != "A" || turn.ModelSelection.Model != "glm-5.3" {
		t.Fatalf("turn/start envelope = %+v", turn.ModelSelection)
	}
	if s.Current.ModelProvider != "A" || s.Current.ModelSource != "wb2api" {
		t.Fatalf("confirmed thread = (%q, %q), want (A, wb2api)", s.Current.ModelProvider, s.Current.ModelSource)
	}
}

// 响应 provider 与请求不一致时不能把来源记成已确认（也不能伪造运行中的
// 端点）。
func TestModelSwitchNewThreadSourceRequiresMatchingProvider(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = sourceCatalog()
	s.WorkDir = "/work"
	s.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "glm-5.3"})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			return json.RawMessage(`{"thread":{"id":"t-new","modelProvider":"B"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-1"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("新线程")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Current.ModelProvider != "B" || s.Current.ModelSource != "" {
		t.Fatalf("mismatched provider recorded source: (%q, %q)", s.Current.ModelProvider, s.Current.ModelSource)
	}
}

// 跨来源同 provider 触发确认；取消无 RPC；确认后 resume 顶层带完整三元组，
// 成功后才把来源记入线程。
func TestModelSwitchCrossSourceSameProviderConfirmsAndResumes(t *testing.T) {
	s, b := sourceSwitchState(t)
	s.SetDraft("跨来源")
	err := s.Send(context.Background())
	req, ok := err.(*ProviderSwitchRequired)
	if !ok || req == nil {
		t.Fatalf("Send error = %v, want *ProviderSwitchRequired", err)
	}
	if req.Current.Source != "base" || req.Current.Provider != "A" {
		t.Fatalf("req.Current = %+v, want (base, A)", req.Current)
	}
	if req.Target.Source != "wb2api" || req.Target.Provider != "A" || req.Target.Model != "shared" {
		t.Fatalf("req.Target = %+v, want (wb2api, A, shared)", req.Target)
	}
	if req.CurrentLabel != "百炼 · 基础" || req.TargetLabel != "百炼 · wb2api" {
		t.Fatalf("labels = %q -> %q, want 百炼 · 基础 -> 百炼 · wb2api", req.CurrentLabel, req.TargetLabel)
	}
	if len(b.rpcCalls) != 0 {
		t.Fatalf("confirmation path made RPCs: %+v", b.rpcCalls)
	}
	if s.Draft() != "跨来源" {
		t.Fatalf("draft cleared on confirmation: %q", s.Draft())
	}

	var methods []string
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/resume":
			if len(params) != 3 || params["threadId"] != "t1" || params["model"] != "shared" || params["modelProvider"] != "A" {
				t.Fatalf("resume params = %+v", params)
			}
			return json.RawMessage(`{"thread":{"id":"t1"},"modelProvider":"A"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	if err := s.SendConfirmed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "thread/resume,turn/start" {
		t.Fatalf("methods = %v", methods)
	}
	resume, _ := b.lastRPC("thread/resume")
	if resume.ModelSelection == nil || resume.ModelSelection.Source != "wb2api" ||
		resume.ModelSelection.Provider != "A" || resume.ModelSelection.Model != "shared" {
		t.Fatalf("resume envelope = %+v", resume.ModelSelection)
	}
	turn, _ := b.lastRPC("turn/start")
	if turn.ModelSelection == nil || turn.ModelSelection.Source != "wb2api" {
		t.Fatalf("turn envelope = %+v", turn.ModelSelection)
	}
	if s.Current.ModelProvider != "A" || s.Current.ModelSource != "wb2api" {
		t.Fatalf("confirmed thread = (%q, %q), want (A, wb2api)", s.Current.ModelProvider, s.Current.ModelSource)
	}
}

// 恢复响应 provider 不同或缺失时不发送 turn，已确认来源保持原值。
func TestModelSwitchCrossSourceResumeMismatchStopsTurn(t *testing.T) {
	for _, response := range []string{
		`{"thread":{"id":"t1"},"modelProvider":"B"}`,
		`{"thread":{"id":"t1"}}`,
	} {
		s, b := sourceSwitchState(t)
		s.SetDraft("跨来源")
		if err := s.Send(context.Background()); err == nil {
			t.Fatal("expected confirmation error")
		}
		b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
			if method == "thread/resume" {
				return json.RawMessage(response), nil
			}
			return nil, errTest
		})
		if err := s.SendConfirmed(context.Background()); err == nil {
			t.Fatalf("response %s: expected mismatch error", response)
		}
		if b.rpcCount("turn/start") != 0 {
			t.Fatalf("response %s: turn started despite mismatch", response)
		}
		if s.Current.ModelProvider != "A" || s.Current.ModelSource != "base" || s.CurrentID != "t1" {
			t.Fatalf("response %s: confirmed source overwritten: %+v", response, s.Current)
		}
		if s.Draft() != "跨来源" {
			t.Fatalf("response %s: draft lost: %q", response, s.Draft())
		}
		if s.Banner == nil {
			t.Fatalf("response %s: no error banner", response)
		}
	}
}

// resume RPC 失败：不发 turn，已确认来源不变。
func TestModelSwitchResumeFailureKeepsConfirmedSource(t *testing.T) {
	s, b := sourceSwitchState(t)
	s.SetDraft("跨来源")
	if err := s.Send(context.Background()); err == nil {
		t.Fatal("expected confirmation error")
	}
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		return nil, errTest
	})
	if err := s.SendConfirmed(context.Background()); err == nil {
		t.Fatal("expected resume error")
	}
	if b.rpcCount("turn/start") != 0 {
		t.Fatalf("turn started after resume failure")
	}
	if s.Current.ModelProvider != "A" || s.Current.ModelSource != "base" {
		t.Fatalf("source after failed resume = (%q, %q), want (A, base)", s.Current.ModelProvider, s.Current.ModelSource)
	}
}

// 同来源同 provider 只换模型：不确认、不 resume，turn/start 顶层信封仍带来源。
func TestModelSwitchSameSourceModelOnlySkipsResume(t *testing.T) {
	s, b := sourceSwitchState(t)
	s.SetModelChoice(api.ModelSelection{Source: "base", Provider: "A", Model: "only-base"})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method == "turn/start" {
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("同来源换模型")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.rpcCount("thread/resume") != 0 {
		t.Fatalf("same source/provider model change resumed: %d", b.rpcCount("thread/resume"))
	}
	call, _ := b.lastRPC("turn/start")
	if call.ModelSelection == nil || call.ModelSelection.Source != "base" ||
		call.ModelSelection.Provider != "A" || call.ModelSelection.Model != "only-base" {
		t.Fatalf("turn envelope = %+v", call.ModelSelection)
	}
	if s.Current.ModelSource != "base" {
		t.Fatalf("current source = %q, want base", s.Current.ModelSource)
	}
}

// 重启重试保留 source：同来源同 provider 的 turn/start 顶层信封仍带来源，
// Codex params 里不出现 source/modelSelection。
func TestRestartRetrySelectionKeepsSource(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = sourceCatalog()
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", ModelProvider: "A", ModelSource: "base"}
	s.SetModelChoice(api.ModelSelection{Source: "base", Provider: "A", Model: "shared"})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method == "turn/start" {
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		}
		return nil, errTest
	})
	s.SetDraft("重试")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.rpcCount("thread/resume") != 0 {
		t.Fatalf("desktop must not resume for restart retry: %d", b.rpcCount("thread/resume"))
	}
	call, ok := b.lastRPC("turn/start")
	if !ok || call.ModelSelection == nil || call.ModelSelection.Source != "base" {
		t.Fatalf("turn envelope = %+v", call.ModelSelection)
	}
	params, _ := call.Params.(map[string]any)
	if _, has := params["source"]; has {
		t.Fatalf("source leaked into turn params: %+v", params)
	}
	if _, has := params["modelSelection"]; has {
		t.Fatalf("modelSelection leaked into turn params: %+v", params)
	}
}
