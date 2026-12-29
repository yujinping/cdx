package app

import (
	"context"
	"encoding/json"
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

func TestSendThreadNotFoundResumesOnce(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	attempts := 0
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "turn/start":
			attempts++
			if attempts == 1 {
				return nil, sentinelError("thread not found: t1")
			}
			return json.RawMessage(`{"turn":{"id":"turn-2"}}`), nil
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	})
	s.SetDraft("重试")
	if err := s.Send(context.Background()); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || b.rpcCount("thread/resume") != 1 {
		t.Fatalf("turn/start=%d resume=%d", attempts, b.rpcCount("thread/resume"))
	}
	if s.Current.TurnID != "turn-2" || s.Banner != nil {
		t.Fatalf("after resume: turn=%q banner=%+v", s.Current.TurnID, s.Banner)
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
