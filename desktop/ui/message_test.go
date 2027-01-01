package ui

import (
	"context"
	"os"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

func TestPlanItem(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "plan", Text: "1. 第一步\n2. 第二步"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasText(snap, "计划") || !hasTextContaining(snap, "第一步") {
		t.Fatal("plan item is not rendered")
	}
}

func TestToolItem(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "mcpToolCall", Server: "fs", Tool: "read_file", Status: "completed",
				Text: `{"path":"a.go"}`},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "fs · read_file") {
		t.Fatal("tool name is missing")
	}
	if !hasTextContaining(snap, `{"path":"a.go"}`) {
		t.Fatal("tool body is not shown when collapse is off")
	}
	clickHit(t, d, "复制")
	if got := d.Clipboard(); got != `{"path":"a.go"}` {
		t.Fatalf("clipboard = %q", got)
	}
}

func TestToolFoldsInsideOpenGroup(t *testing.T) {
	body := strings.Repeat("A", 200) + "TAIL-END"
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "mcpToolCall", Tool: "read_file", Status: "completed", Text: body},
		}},
	}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if hasTextContaining(snap, "read_file") {
		t.Fatal("collapsed process group must hide the tool row")
	}
	clickHit(t, d, "展开过程")
	snap = d.Snapshot()
	if hasTextContaining(snap, "TAIL-END") {
		t.Fatal("tool body must start folded inside the open group")
	}
	if !hasHit(snap, "展开工具") {
		t.Fatal("missing 展开工具 button")
	}
	clickHit(t, d, "展开工具")
	snap = d.Snapshot()
	// The body wraps across lines, so the tail word can be split between two
	// labels; joining what was painted is what proves the body opened.
	var painted strings.Builder
	for _, l := range snap.Labels {
		painted.WriteString(l.Value)
	}
	if !strings.Contains(painted.String(), "TAIL-END") || !hasHit(snap, "收起工具") {
		t.Fatal("tool body did not expand")
	}
}

func TestWebSearchItem(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "webSearch", Query: "golang viva", Summary: []string{"结果一", "结果二"}},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasText(snap, "联网搜索：golang viva") {
		t.Fatal("web search title missing")
	}
	if !hasText(snap, "2 条结果") {
		t.Fatal("web search result count missing")
	}
	if !hasTextContaining(snap, "结果一") {
		t.Fatal("search results should show when collapse is off")
	}
}

func TestSystemItems(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "systemError", Message: "出了点问题"},
			{ID: "i2", Type: "systemNote", Message: "这是一条备注"},
			{ID: "i3", Type: "contextCompaction"},
			{ID: "i4", Type: "contextCompaction", StartedAtMs: 10},
			{ID: "i5", Type: "mysteryEvent", Text: "神秘事件内容"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	for _, want := range []string{"出错了", "出了点问题", "这是一条备注", "上下文已压缩", "正在压缩上下文…"} {
		if !hasTextContaining(snap, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !hasTextContaining(snap, "mysteryEvent") || !hasTextContaining(snap, "神秘事件内容") {
		t.Fatal("unknown item type should fall back to its type and text")
	}
}

func TestImageViewMissingPath(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "i1", Type: "imageView"}}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "图片路径缺失") {
		t.Fatal("missing path should say 图片路径缺失")
	}
}

func TestImageViewPreview(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "i1", Type: "imageView", Text: "/tmp/pic.png"}}},
	}}
	m, f, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	var gotPath string
	f.ImageFn = func(_ context.Context, path string) ([]byte, error) {
		gotPath = path
		return []byte("PNGDATA"), nil
	}
	orig := chatImagePreview
	t.Cleanup(func() { chatImagePreview = orig })
	var gotTitle string
	var gotData []byte
	chatImagePreview = func(_ *Model, title string, data []byte) error {
		gotTitle, gotData = title, data
		return nil
	}
	clickHit(t, d, "查看图片")
	if gotPath != "/tmp/pic.png" {
		t.Fatalf("Image path = %q", gotPath)
	}
	if gotTitle != "pic.png" || string(gotData) != "PNGDATA" {
		t.Fatalf("preview = %q %q", gotTitle, gotData)
	}
}

func TestUserAttachmentPreview(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "userMessage", Text: "看图", Images: []string{"/tmp/shot.png"}},
		}},
	}}
	_, f, d := newChatModel(t, cur)
	if !hasTextContaining(d.Snapshot(), "shot.png") {
		t.Fatal("attachment name is missing")
	}
	f.ImageFn = func(_ context.Context, path string) ([]byte, error) {
		return []byte("IMG:" + path), nil
	}
	orig := chatImagePreview
	t.Cleanup(func() { chatImagePreview = orig })
	var gotTitle string
	chatImagePreview = func(_ *Model, title string, _ []byte) error {
		gotTitle = title
		return nil
	}
	clickHit(t, d, "查看图片")
	if gotTitle != "shot.png" {
		t.Fatalf("preview title = %q", gotTitle)
	}
}

func TestCommandCopyJoinsCommandAndOutput(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "commandExecution", Status: "completed",
				Command: []string{"go", "test", "./..."}, AggregatedOutput: "PASS\n"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "复制")
	if got := d.Clipboard(); got != "go test ./...\nPASS\n" {
		t.Fatalf("clipboard = %q", got)
	}
}

func TestSearchTargetInsideCollapsedGroup(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "q1", Type: "userMessage", Text: "跑测试"},
			{ID: "c1", Type: "commandExecution", Status: "completed", Command: []string{"go", "test"}},
			{ID: "a1", Type: "agentMessage", Text: "测试通过"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if hasTextContaining(snap, "运行测试") {
		t.Fatal("command should start folded inside the process group")
	}
	m.S.Search.Target = &app.JumpTarget{ThreadID: "t1", TurnID: "turn1", ItemID: "c1", Highlight: true}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	if !hasTextContaining(snap, "运行测试") {
		t.Fatal("search target should expand its process group")
	}
	if !hasHit(snap, highlightHitLabel) {
		t.Fatal("search target item is not highlighted")
	}
}

func TestSplitThink(t *testing.T) {
	cases := []struct {
		name, in, thinking, answer string
		has                        bool
	}{
		{"plain", "hello", "", "hello", false},
		{"closed", "<think>想</think>答", "想", "答", true},
		{"unclosed", "答<think>还在想", "还在想", "答", true},
		{"stray-close", "答</think>", "", "答", false},
		{"two-blocks", "<think>一</think>中<think>二</think>尾", "一\n\n二", "中尾", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitThink(tc.in)
			if got.Thinking != tc.thinking || got.Answer != tc.answer || got.HasThink != tc.has {
				t.Fatalf("splitThink(%q) = %+v", tc.in, got)
			}
		})
	}
}

func TestActivitySummaryAndLiveText(t *testing.T) {
	exit := 1
	dur := int64(2000)
	ok := false
	items := []app.Item{
		{Type: "reasoning", ContentText: "想"},
		{Type: "commandExecution", Status: "failed", Command: []string{"go", "test"}, ExitCode: &exit, DurationMs: &dur},
		{Type: "fileChange", Status: "completed", Changes: []app.FileChange{{Path: "a.go"}, {Path: "b.go"}}},
		{Type: "mcpToolCall", Status: "completed", Tool: "read", Success: &ok},
	}
	running, failed, total := activitySummary(items)
	if running {
		t.Fatal("finished items must not be reported as running")
	}
	if failed != 1 {
		t.Fatalf("failed = %d, want 1", failed)
	}
	if total != 2000 {
		t.Fatalf("total = %d, want 2000", total)
	}

	cmd := &app.Item{Type: "commandExecution", Command: []string{"go", "test"}}
	if got := activityLiveText(true, cmd, 12000, false); got != "已运行 0:12 · 暂无输出" {
		t.Fatalf("live text = %q", got)
	}
	if got := activityLiveText(true, cmd, 5000, true); got != "运行中：运行测试 · 0:05" {
		t.Fatalf("live text = %q", got)
	}
	if got := activityLiveText(false, cmd, 5000, true); got != "" {
		t.Fatalf("stopped live text = %q", got)
	}
}

// activityWorkText is the fold header's one line: how long the group worked,
// never what it worked on.
func TestActivityWorkText(t *testing.T) {
	cases := []struct {
		name    string
		running bool
		ms      int64
		want    string
	}{
		{"seconds", false, 40000, "工作了 40 秒"},
		{"minutes", false, 125000, "工作了 2 分 5 秒"},
		{"whole minutes", false, 120000, "工作了 2 分"},
		{"hours", false, 4800000, "工作了 1 小时 20 分"},
		{"unknown duration", false, 0, "完成了工作"},
		{"under one second", false, 600, "完成了工作"},
		{"running", true, 12000, "正在工作 12 秒"},
		{"running under one second", true, 600, "正在工作"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := activityWorkText(tc.running, tc.ms); got != tc.want {
				t.Fatalf("activityWorkText(%v, %d) = %q, want %q", tc.running, tc.ms, got, tc.want)
			}
		})
	}
}

// The fold header is a borderless line of working time: no counts, no
// 展开/收起 wording, no active step name and no dashed box around it.
func TestProcessFoldHeaderSummary(t *testing.T) {
	dur := int64(40000)
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{
		ID: "turn1",
		Items: []app.Item{
			{ID: "r1", Type: "reasoning", ContentText: "先想一想"},
			{ID: "c1", Type: "commandExecution", Status: "completed", Command: []string{"go", "test"}, DurationMs: &dur},
			{ID: "a1", Type: "agentMessage", Text: "完成"},
		},
	}}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if !hasText(snap, "工作了 40 秒") {
		t.Fatalf("fold header summary = %v", labelValues(snap))
	}
	for _, gone := range []string{"过程 ·", "展开", "收起", "运行测试"} {
		if hasTextContaining(snap, gone) {
			t.Fatalf("fold header still shows %q: %v", gone, labelValues(snap))
		}
	}
	hit, ok := hitByLabel(snap, "展开过程")
	if !ok {
		t.Fatal("missing the process fold toggle")
	}
	// The line starts at the message column's left edge, not centred in the
	// fold button the way an ordinary button caption sits.
	summary, ok := paintedLabelContaining(snap, "工作了 40 秒")
	if !ok {
		t.Fatal("missing the working-time label")
	}
	if inset := summary.Bounds.X - hit.Bounds.X; inset < 0 || inset > 40 {
		t.Fatalf("working-time label inset = %.1f, want it left-aligned in the fold row", inset)
	}
	// No card or box may sit behind the header line (the page background and
	// the small activity dot are not boxes of the header).
	for _, p := range snap.Primitives {
		if p.Kind != vapp.RectanglePrimitive || p.Bounds.Width < hit.Bounds.Width/2 {
			continue
		}
		if p.Bounds.Y >= hit.Bounds.Y-1 && p.Bounds.Y+p.Bounds.Height <= hit.Bounds.Y+hit.Bounds.Height+1 {
			t.Fatalf("fold header painted a box behind its summary: %+v", p)
		}
	}
	if strings.Contains(groupViewSource(t), ".Dashed()") {
		t.Fatal("fold header must not paint a dashed border")
	}
}

// groupViewSource is the body of groupView in message.go, for the guard that
// keeps the fold header borderless.
func groupViewSource(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("message.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	start := strings.Index(s, "func (m *Model) groupView(")
	if start < 0 {
		t.Fatal("groupView not found in message.go")
	}
	rest := s[start:]
	end := strings.Index(rest, "\n}\n")
	if end < 0 {
		t.Fatal("groupView has no end")
	}
	return rest[:end+2]
}

func TestFileRefAt(t *testing.T) {
	text := "请看 main.go:12 与 pkg/a_test.go:3 的实现"
	for _, want := range []string{"main.go:12", "pkg/a_test.go:3"} {
		off := strings.Index(text, want) + 2
		if got := fileRefAt(text, off); got != want {
			t.Fatalf("fileRefAt(%q, %d) = %q, want %q", text, off, got, want)
		}
	}
	if got := fileRefAt(text, strings.Index(text, "请看")); got != "" {
		t.Fatalf("fileRefAt on plain word = %q", got)
	}
	if got := fileRefAt("a.go:12", 7); got != "a.go:12" {
		t.Fatalf("fileRefAt at end = %q", got)
	}
}

func TestLinkifySkipsCode(t *testing.T) {
	src := "`main.go:12` 与 ```\nmain.go:12\n``` 以及 main.go:12"
	got := linkifyText(src)
	if strings.Count(got, "[main.go:12](main.go:12)") != 1 {
		t.Fatalf("linkifyText = %q", got)
	}
	if !strings.Contains(got, "`main.go:12`") {
		t.Fatalf("inline code must be left alone: %q", got)
	}
}

func TestMdCodeClassJSONRoles(t *testing.T) {
	p := syntax.PaletteFor(true)
	if got := mdCodeClass(p, p.Property); got != components.CodeKey {
		t.Fatalf("property class = %v, want CodeKey", got)
	}
	if got := mdCodeClass(p, p.Atom); got != components.CodeNumber {
		t.Fatalf("atom class = %v, want CodeNumber", got)
	}
	if got := mdCodeClass(p, p.String); got != components.CodeString {
		t.Fatalf("string class = %v, want CodeString", got)
	}
}

func TestMdLookForUsesPropertyColor(t *testing.T) {
	p := syntax.PaletteFor(true)
	look := mdLookFor(webTheme(true), p)
	if look.Code[components.CodeKey] != p.Property {
		t.Fatalf("CodeKey color = %v, want %v", look.Code[components.CodeKey], p.Property)
	}
	if look.Code[components.CodeNumber] != p.Number {
		t.Fatalf("CodeNumber color = %v, want %v", look.Code[components.CodeNumber], p.Number)
	}
}
