package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
)

// ------------------------------------------------------------- permissions

// PermissionPreset folds sandbox + approval policy into one composer control
// (mirrors public/permissions.js).
type PermissionPreset struct {
	Value    string
	Label    string
	Desc     string
	Sandbox  string
	Approval string
	Danger   bool
}

// PermissionPresets are the three modes exposed in the composer.
var PermissionPresets = []PermissionPreset{
	{Value: "read-only", Label: "仅可查看", Desc: "只能读取、搜索和浏览，不能修改文件", Sandbox: "read-only", Approval: "on-request"},
	{Value: "workspace-write", Label: "工作区内修改", Desc: "可以修改当前工作区，敏感操作会先询问", Sandbox: "workspace-write", Approval: "on-request"},
	{Value: "full-access", Label: "完全权限", Desc: "不受工作区限制，可读写任意文件、访问网络，且不再询问", Sandbox: "danger-full-access", Approval: "never", Danger: true},
}

// DefaultPermission resolves settings.DefaultPermission with fallback.
func DefaultPermission(settings api.Settings) string {
	for _, p := range PermissionPresets {
		if p.Value == settings.DefaultPermission {
			return p.Value
		}
	}
	return "workspace-write"
}

// PermissionPresetOf resolves a value, falling back to workspace-write.
func PermissionPresetOf(value string) PermissionPreset {
	for _, p := range PermissionPresets {
		if p.Value == value {
			return p
		}
	}
	return PermissionPresets[1]
}

// SandboxPolicyFor returns the app-server sandboxPolicy object for a preset.
func SandboxPolicyFor(value string) map[string]any {
	switch PermissionPresetOf(value).Sandbox {
	case "danger-full-access":
		return map[string]any{"type": "dangerFullAccess"}
	case "read-only":
		return map[string]any{"type": "readOnly"}
	default:
		return map[string]any{"type": "workspaceWrite"}
	}
}

// PresetFromPolicy maps a persisted (sandbox, approval) pair back to a preset.
func PresetFromPolicy(sandbox, approval string) string {
	raw := strings.ToLower(strings.TrimSpace(sandbox))
	switch raw {
	case "danger-full-access", "dangerfullaccess":
		return "full-access"
	case "read-only", "readonly":
		return "read-only"
	case "workspace-write", "workspacewrite":
		return "workspace-write"
	}
	if strings.ToLower(approval) == "never" {
		return "full-access"
	}
	return "workspace-write"
}

// ------------------------------------------------------------- builtin slash

// BuiltinCommand is one entry of the leading "/" completion list.
type BuiltinCommand struct {
	Insert string
	Label  string
	Desc   string
}

// BuiltinCommands mirrors BUILTIN_COMMANDS in public/app.js.
var BuiltinCommands = []BuiltinCommand{
	{Insert: "/new ", Label: "/new", Desc: "开始新对话"},
	{Insert: "/stop ", Label: "/stop", Desc: "停止当前回合"},
	{Insert: "/compact ", Label: "/compact", Desc: "压缩上下文"},
	{Insert: "/model ", Label: "/model", Desc: "查看或切换模型（可跟名称）"},
	{Insert: "/status ", Label: "/status", Desc: "查看当前状态"},
	{Insert: "/export ", Label: "/export", Desc: "导出为 Markdown"},
	{Insert: "/help ", Label: "/help", Desc: "查看内置命令"},
}

var slashNames = map[string]bool{
	"/new": true, "/stop": true, "/compact": true, "/model": true,
	"/status": true, "/export": true, "/help": true,
}

// ------------------------------------------------------------- skills

var skillMentionRe = regexp.MustCompile(`(^|[\s\p{P}])([$/])([A-Za-z0-9_/-]+)`)

// ResolveSkillMentions rewrites in-sentence /skill to $skill and returns the
// referenced skill items to send with the turn (mirrors app.js).
func ResolveSkillMentions(text string, skills []api.Skill) (string, []api.Skill) {
	if len(skills) == 0 {
		return text, nil
	}
	byName := make(map[string]api.Skill, len(skills))
	for _, s := range skills {
		if s.Name != "" {
			byName[s.Name] = s
		}
	}
	if len(byName) == 0 {
		return text, nil
	}
	matches := skillMentionRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text, nil
	}
	var found []api.Skill
	var b strings.Builder
	last := 0
	for _, m := range matches {
		pre := text[m[2]:m[3]]
		sigil := text[m[4]:m[5]]
		name := text[m[6]:m[7]]
		if sigil == "/" && strings.ContainsAny(pre, ":/\\") {
			continue
		}
		if strings.Contains(name, "/") {
			continue
		}
		skill, ok := byName[name]
		if !ok {
			continue
		}
		dup := false
		for _, x := range found {
			if x.Name == skill.Name {
				dup = true
				break
			}
		}
		if !dup {
			found = append(found, skill)
		}
		if sigil == "/" {
			b.WriteString(text[last:m[4]])
			b.WriteByte('$')
			b.WriteString(name)
			last = m[7]
		}
	}
	if last == 0 {
		return text, found
	}
	b.WriteString(text[last:])
	return b.String(), found
}

// CompletionItem is one row of the / $ @ popup.
type CompletionItem struct {
	Insert string
	Label  string
	Desc   string
	Kind   string // 命令 | 技能 | 文件
	Name   string
	Path   string
}

// Completion is the completion popup state for the composer.
type Completion struct {
	Open    bool
	Kind    string // "skill" | "file"
	Trigger string // "/" | "$" | "@"
	Query   string
	Start   int
	End     int
	AtStart bool
	Items   []CompletionItem
	Index   int
}

var (
	skillTokenRe = regexp.MustCompile(`(^|[\s\p{P}])([/$])([^\s/$]*)$`)
	fileTokenRe  = regexp.MustCompile(`(^|[\s(])@([^\s@]*)$`)
)

// SkillToken detects a / or $ mention at caret. ok=false when none.
func SkillToken(text string, caret int) (trigger, query string, start, end int, atStart, ok bool) {
	if caret < 0 || caret > len(text) {
		caret = len(text)
	}
	head := text[:caret]
	m := skillTokenRe.FindStringSubmatchIndex(head)
	if m == nil {
		return "", "", 0, 0, false, false
	}
	pre := head[m[2]:m[3]]
	if strings.ContainsAny(pre, ":/\\$") {
		return "", "", 0, 0, false, false
	}
	trigger = head[m[4]:m[5]]
	query = head[m[6]:m[7]]
	start = caret - len(query) - 1
	end = caret
	atStart = strings.TrimSpace(text[:start]) == ""
	return trigger, query, start, end, atStart, true
}

// FileToken detects an @ mention at caret.
func FileToken(text string, caret int) (query string, start, end int, ok bool) {
	if caret < 0 || caret > len(text) {
		caret = len(text)
	}
	head := text[:caret]
	m := fileTokenRe.FindStringSubmatchIndex(head)
	if m == nil {
		return "", 0, 0, false
	}
	query = head[m[4]:m[5]]
	start = caret - len(query) - 1
	end = caret
	return query, start, end, true
}

// SkillCompletionItems builds the slash-command and skill list for a query.
func SkillCompletionItems(query, trigger string, atStart bool, skills []api.Skill) []CompletionItem {
	q := strings.ToLower(query)
	items := make([]CompletionItem, 0, 18)
	if trigger == "/" && atStart {
		for _, c := range BuiltinCommands {
			if q == "" || strings.Contains(strings.ToLower(c.Label), q) || strings.Contains(c.Desc, q) {
				items = append(items, CompletionItem{Insert: c.Insert, Label: c.Label, Desc: c.Desc, Kind: "命令"})
			}
		}
	}
	sigil := "/"
	if trigger != "/" {
		sigil = "$"
	}
	for _, s := range skills {
		name := strings.ToLower(s.Name)
		desc := strings.ToLower(firstNonEmpty(s.ShortDescription, s.Description, s.Path))
		if q != "" && !strings.Contains(name, q) && !strings.Contains(desc, q) {
			continue
		}
		items = append(items, CompletionItem{
			Insert: sigil + s.Name + " ",
			Label:  sigil + s.Name,
			Desc:   firstNonEmpty(s.ShortDescription, s.Description, s.Path),
			Kind:   "技能",
			Name:   s.Name,
			Path:   s.Path,
		})
	}
	if len(items) > 18 {
		items = items[:18]
	}
	return items
}

// UpdateSkillCompletion recomputes the skill completion popup for the current
// draft at caret. It returns false when there is no token to complete.
func (s *State) UpdateSkillCompletion(caret int) bool {
	text := s.Draft()
	trigger, query, start, end, atStart, ok := SkillToken(text, caret)
	if !ok {
		s.Completion = Completion{}
		return false
	}
	prev := s.Completion
	index := 0
	if prev.Open && prev.Kind == "skill" && prev.Query == query && prev.Trigger == trigger {
		index = prev.Index
	}
	items := SkillCompletionItems(query, trigger, atStart, s.Skills)
	if len(items) == 0 && !atStart {
		// A mention in the middle of a message that matches nothing (/usr, $HOME)
		// closes the popup, as the Web UI does, so the keys stay with the text.
		s.Completion = Completion{}
		return false
	}
	s.Completion = Completion{
		Open:    true,
		Kind:    "skill",
		Trigger: trigger,
		Query:   query,
		Start:   start,
		End:     end,
		AtStart: atStart,
		Items:   items,
		Index:   index,
	}
	if len(items) == 0 {
		s.Completion.Index = 0
	}
	return true
}

// UpdateFileCompletion computes the @ completion popup from the given files.
func (s *State) UpdateFileCompletion(caret int, files []string) bool {
	text := s.Draft()
	query, start, end, ok := FileToken(text, caret)
	if !ok {
		s.Completion = Completion{}
		return false
	}
	items := make([]CompletionItem, 0, len(files))
	for _, f := range files {
		items = append(items, CompletionItem{Insert: "@" + f + " ", Label: f, Desc: f, Kind: "文件", Path: f})
	}
	s.Completion = Completion{
		Open:    true,
		Kind:    "file",
		Trigger: "@",
		Query:   query,
		Start:   start,
		End:     end,
		Items:   items,
	}
	return len(items) > 0
}

// CloseCompletion hides the popup.
func (s *State) CloseCompletion() { s.Completion = Completion{} }

// MoveCompletion moves the selection by delta (wraps).
func (s *State) MoveCompletion(delta int) {
	c := &s.Completion
	n := len(c.Items)
	if n == 0 {
		return
	}
	c.Index = (c.Index + delta + n) % n
}

// AcceptCompletion inserts the selected completion into the draft and returns
// the new caret position.
func (s *State) AcceptCompletion() int {
	c := s.Completion
	if !c.Open || c.Index < 0 || c.Index >= len(c.Items) {
		return -1
	}
	text := s.Draft()
	if c.Start < 0 || c.End < c.Start || c.End > len(text) {
		s.CloseCompletion()
		return -1
	}
	insert := c.Items[c.Index].Insert
	next := text[:c.Start] + insert + text[c.End:]
	s.SetDraft(next)
	caret := c.Start + len(insert)
	s.CloseCompletion()
	return caret
}

// HandleCompletionKey processes ↑↓/Enter/Tab/Esc while the popup is open.
// handled=true means the key was consumed.
func (s *State) HandleCompletionKey(key string) bool {
	if !s.Completion.Open {
		return false
	}
	switch key {
	case "ArrowDown":
		s.MoveCompletion(1)
		return true
	case "ArrowUp":
		s.MoveCompletion(-1)
		return true
	case "Enter", "Tab":
		if len(s.Completion.Items) == 0 {
			return false
		}
		s.AcceptCompletion()
		return true
	case "Escape":
		s.CloseCompletion()
		return true
	}
	return false
}

// LoadFileCompletions fetches @ file candidates from /api/files.
func (s *State) LoadFileCompletions(ctx context.Context, query string) ([]string, error) {
	resp, err := s.Backend.Files(ctx, s.CurrentCwd(), query)
	if err != nil {
		return nil, err
	}
	return resp.Files, nil
}

// EnsureSkills returns the skill list for the current workspace, cached for
// 60 seconds. skills/changed clears the cache.
func (s *State) EnsureSkills(ctx context.Context) ([]api.Skill, error) {
	cwd := s.CurrentCwd()
	if s.skillsCWD == cwd && !s.skillsAt.IsZero() && s.now().Sub(s.skillsAt) < 60*time.Second {
		return s.Skills, nil
	}
	resp, err := s.Backend.Skills(ctx, cwd)
	if err != nil {
		return nil, err
	}
	s.Skills = resp.Skills
	s.skillsCWD = cwd
	s.skillsAt = s.now()
	return s.Skills, nil
}

// ------------------------------------------------------------- drafts

func (s *State) draftKey() string {
	if s.CurrentID != "" {
		return s.CurrentID
	}
	return "new:" + s.WorkDir
}

func (s *State) draftFor(key string) string { return s.drafts[key] }

func (s *State) imagesFor(key string) []string { return s.draftImages[key] }

// currentMatchesKey reports whether s.Current belongs to the active draft key;
// during a switch CurrentID and Current can briefly disagree, and a stale
// conversation must never leak its draft into the new thread.
func (s *State) currentMatchesKey() bool {
	if s.Current == nil {
		return false
	}
	return s.currentConversationID() == s.CurrentID
}

func (s *State) currentConversationID() string {
	if s.Current != nil && s.Current.ThreadID != "" {
		return s.Current.ThreadID
	}
	return s.CurrentID
}

// Draft returns the composer text for the current thread key.
func (s *State) Draft() string {
	key := s.draftKey()
	if v, ok := s.drafts[key]; ok {
		return v
	}
	if s.currentMatchesKey() {
		return s.Current.Draft
	}
	return ""
}

// SetDraft stores the composer text for the current thread key.
func (s *State) SetDraft(text string) {
	key := s.draftKey()
	if s.drafts == nil {
		s.drafts = map[string]string{}
	}
	s.drafts[key] = text
	if s.currentMatchesKey() {
		s.Current.Draft = text
	}
}

// DraftImages returns the pending attachments for the composer.
func (s *State) DraftImages() []string {
	key := s.draftKey()
	if v, ok := s.draftImages[key]; ok {
		return append([]string(nil), v...)
	}
	if s.currentMatchesKey() {
		return append([]string(nil), s.Current.DraftImages...)
	}
	return nil
}

// DraftImageName is the name an attachment was uploaded under, which the
// composer shows on its chip the way the Web UI shows File.name. Images that
// did not come through UploadAndAttach fall back to their stored file name.
func (s *State) DraftImageName(path string) string {
	if name := s.imageNames[path]; name != "" {
		return name
	}
	return filepath.Base(path)
}

// SetDraftImages replaces the pending attachments.
func (s *State) SetDraftImages(paths []string) {
	key := s.draftKey()
	if s.draftImages == nil {
		s.draftImages = map[string][]string{}
	}
	s.draftImages[key] = append([]string(nil), paths...)
	if s.currentMatchesKey() {
		s.Current.DraftImages = append([]string(nil), paths...)
	}
}

// AddDraftImage appends an uploaded image (dedupe by path, max 6).
func (s *State) AddDraftImage(path string) bool {
	if path == "" {
		return false
	}
	cur := s.DraftImages()
	for _, p := range cur {
		if p == path {
			s.Toast("相同图片已在附件中")
			return false
		}
	}
	if len(cur) >= 6 {
		s.Toast("最多添加 6 张图片")
		return false
	}
	cur = append(cur, path)
	s.SetDraftImages(cur)
	return true
}

// RemoveDraftImage removes one attachment.
func (s *State) RemoveDraftImage(path string) {
	cur := s.DraftImages()
	out := cur[:0]
	for _, p := range cur {
		if p != path {
			out = append(out, p)
		}
	}
	s.SetDraftImages(out)
}

// UploadAndAttach uploads image bytes and attaches the result.
func (s *State) UploadAndAttach(ctx context.Context, name string, data []byte) (string, error) {
	res, err := s.Backend.UploadImage(ctx, name, data)
	if err != nil {
		s.Toast("上传失败：" + err.Error())
		return "", err
	}
	if res.Path == "" {
		s.Toast("上传失败")
		return "", errNoUploadPath
	}
	if s.AddDraftImage(res.Path) {
		if s.imageNames == nil {
			s.imageNames = map[string]string{}
		}
		if name != "" {
			s.imageNames[res.Path] = name
		}
	}
	return res.Path, nil
}

// ------------------------------------------------------------- send / queue

// ProviderSwitchRequired is returned by Send/SendAuto when the open thread
// has history and the explicit model choice targets a different (or
// unconfirmed) provider. Nothing is sent, queued or cleared; the UI asks the
// user and only SendConfirmed performs the resume→turn.
type ProviderSwitchRequired struct {
	// Current and Target are the full (source, provider) triples: a source
	// change under the same provider still needs confirmation.
	Current api.ModelSelection
	Target  api.ModelSelection
	// CurrentLabel and TargetLabel are the Web UI's providerDisplayName values
	// (disambiguated with " · sourceLabel" when display names collide).
	CurrentLabel string
	TargetLabel  string
}

func (e *ProviderSwitchRequired) Error() string {
	target := firstNonEmpty(e.TargetLabel, e.Target.Provider)
	return "切换模型服务方需要确认：当前会话上下文将发送给 " + target + "，不能只发送新消息。"
}

// ErrTurnRunning is returned by SendConfirmed when a turn is still running:
// the confirmation must not resume or start a turn mid-flight. Nothing is
// cleared; the UI asks again after the turn ends.
const ErrTurnRunning sentinelError = "当前回合仍在运行，请等本轮结束后再确认切换"

// modelSwitchTarget reports the explicit target triple when the open thread's
// confirmed source or provider differs from the choice. A source change under
// the same provider still resumes; an empty source or provider on a legacy
// thread is unverified, so an explicit choice must resume. Same source and
// provider only changes the model and never resumes.
func (s *State) modelSwitchTarget() (api.ModelSelection, bool) {
	if s.CurrentID == "" || !s.modelExplicit || s.Current == nil {
		return api.ModelSelection{}, false
	}
	choice := s.ModelChoice()
	if choice.Provider == "" || choice.Model == "" {
		return api.ModelSelection{}, false
	}
	if s.Current.ModelSource == choice.Source && s.Current.ModelProvider == choice.Provider {
		return api.ModelSelection{}, false
	}
	return choice, true
}

// providerSwitchRequired gates sends on threads with history; an empty thread
// switches via resume without a confirmation round trip.
func (s *State) providerSwitchRequired() *ProviderSwitchRequired {
	target, ok := s.modelSwitchTarget()
	if !ok {
		return nil
	}
	if len(s.Current.Turns) == 0 && !s.Current.HasEarlier {
		return nil
	}
	current := api.ModelSelection{Source: s.Current.ModelSource, Provider: s.Current.ModelProvider}
	return &ProviderSwitchRequired{
		Current:      current,
		Target:       target,
		CurrentLabel: s.ProviderDisplayName(current),
		TargetLabel:  s.ProviderDisplayName(target),
	}
}

// Send submits the composer: slash commands first, then skill mentions, then
// queue-or-start depending on whether a turn is running.
func (s *State) Send(ctx context.Context) error {
	text := strings.TrimSpace(s.Draft())
	images := s.DraftImages()
	if text == "" && len(images) == 0 {
		return nil
	}
	if strings.HasPrefix(text, "/") {
		handled, err := s.HandleSlash(ctx, text)
		if handled {
			s.SetDraft("")
			s.SetDraftImages(nil)
			return err
		}
	}
	if req := s.providerSwitchRequired(); req != nil {
		return req
	}
	var used []api.Skill
	if strings.ContainsAny(text, "$/") {
		if skills, err := s.EnsureSkills(ctx); err == nil {
			text, used = ResolveSkillMentions(text, skills)
		}
	}
	if s.Current != nil && s.Current.Running {
		s.Current.Queue = append(s.Current.Queue, QueuedMessage{Text: text, Images: images, Skills: used})
		s.SetDraft("")
		s.SetDraftImages(nil)
		s.Toast("已加入队列，本轮结束后自动发送")
		return nil
	}
	s.SetDraft("")
	s.SetDraftImages(nil)
	return s.startTurn(ctx, QueuedMessage{Text: text, Images: images, Skills: used})
}

// SendConfirmed runs the send the user confirmed after ProviderSwitchRequired:
// it resumes the thread onto the target provider (verifying the backend's
// answer) and only then starts the turn. A pending auto-send message wins
// over the composer draft, mirroring the two send entry points.
func (s *State) SendConfirmed(ctx context.Context) error {
	if s.Current != nil && s.Current.Running {
		return ErrTurnRunning
	}
	if s.AutoSend != nil {
		msg := *s.AutoSend
		s.AutoSend = nil
		return s.startTurn(ctx, msg)
	}
	text := strings.TrimSpace(s.Draft())
	images := s.DraftImages()
	if text == "" && len(images) == 0 {
		return nil
	}
	var used []api.Skill
	if strings.ContainsAny(text, "$/") {
		if skills, err := s.EnsureSkills(ctx); err == nil {
			text, used = ResolveSkillMentions(text, skills)
		}
	}
	s.SetDraft("")
	s.SetDraftImages(nil)
	return s.startTurn(ctx, QueuedMessage{Text: text, Images: images, Skills: used})
}

// HandleSlash runs a builtin slash command. handled=false means the text is
// not a builtin command (and may still be a skill mention).
func (s *State) HandleSlash(ctx context.Context, text string) (bool, error) {
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return false, nil
	}
	cmd := parts[0]
	if !slashNames[cmd] {
		return false, nil
	}
	arg := strings.Join(parts[1:], " ")
	switch cmd {
	case "/new":
		s.NewThread()
		return true, nil
	case "/stop":
		return true, s.Stop(ctx)
	case "/compact":
		if s.CurrentID == "" {
			s.Toast("还没有会话可以压缩")
			return true, nil
		}
		_, err := s.Backend.ThreadAction(ctx, s.CurrentID, "compact", map[string]any{"threadId": s.CurrentID})
		if err != nil {
			s.Toast("压缩失败：" + err.Error())
			return true, err
		}
		s.Toast("正在压缩上下文…")
		return true, nil
	case "/model":
		if arg == "" {
			label := s.Model
			if m := s.ModelOption(); m != nil && m.Label != "" {
				label = m.Label
			}
			if label == "" {
				label = "(跟随 config)"
			}
			s.Toast("当前模型：" + label)
			return true, nil
		}
		var hits []api.Model
		for _, m := range s.models() {
			if modelQueryMatch(m, arg) {
				hits = append(hits, m)
			}
		}
		if len(hits) == 0 {
			s.Toast("没找到模型：" + arg)
			return true, nil
		}
		if len(hits) > 1 {
			names := make([]string, 0, len(hits))
			for _, m := range hits {
				provider := s.ProviderDisplayName(api.ModelSelection{Source: m.Source, Provider: m.Provider})
				names = append(names, provider+" · "+firstNonEmpty(m.Label, m.Value))
			}
			s.Toast("匹配到多个模型，请带上 provider：" + strings.Join(names, "、"))
			return true, nil
		}
		found := hits[0]
		s.SetModelChoice(api.ModelSelection{Source: found.Source, Provider: found.Provider, Model: found.Value})
		s.Toast("下一条消息使用 " + firstNonEmpty(found.Label, found.Value))
		return true, nil
	case "/status":
		model := s.Model
		if m := s.ModelOption(); m != nil && m.Label != "" {
			model = m.Label
		}
		if model == "" {
			model = "(跟随 config)"
		}
		state := "空闲"
		if s.Current != nil && s.Current.Running {
			state = "运行中"
		}
		tokens := "暂无用量数据"
		if s.Usage.Snapshot != nil {
			tokens = "累计 " + itoa64(s.Usage.Snapshot.Total.TotalTokens) + " tokens"
		}
		s.AppendSystemNote(model + " · " + state + " · " + tokens)
		return true, nil
	case "/export":
		if s.CurrentID == "" {
			s.Toast("还没有会话可以导出")
			return true, nil
		}
		s.ExportRequested = true
		return true, nil
	case "/help":
		s.AppendSystemNote("可用命令：/new 新对话 · /stop 停止 · /compact 压缩上下文 · /model [名称] 切换模型 · /status 状态 · /export 导出 Markdown · / 或 $ 触发技能")
		return true, nil
	}
	return false, nil
}

// startTurn creates a thread if needed and starts a turn.
func (s *State) startTurn(ctx context.Context, msg QueuedMessage) error {
	if s.Current == nil {
		s.Current = &Conversation{ThreadID: s.CurrentID}
	}
	conv := s.Current
	perm := PermissionPresetOf(s.permissionValue())
	cwd := s.CurrentCwd()

	conv.Running = true
	conv.Awaiting = false
	conv.TurnStartedAt = s.now()

	created := s.CurrentID == ""
	if created {
		params := map[string]any{
			"cwd":            cwd,
			"approvalPolicy": perm.Approval,
			"sandbox":        perm.Sandbox,
		}
		if s.Model != "" {
			params["model"] = s.Model
		}
		if s.ModelProvider != "" {
			params["modelProvider"] = s.ModelProvider
		}
		selection := s.selectionForRPC()
		raw, err := s.Backend.RPCWithModelSelection(ctx, "thread/start", params, 0, selection)
		if err != nil {
			return s.failTurn(msg, "启动会话失败："+err.Error(), err)
		}
		var res struct {
			Thread json.RawMessage `json:"thread"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return s.failTurn(msg, "启动会话失败："+err.Error(), err)
		}
		row, ok := decodeThreadRow(res.Thread)
		if !ok || row.ID == "" {
			return s.failTurn(msg, "thread/start 没有返回会话 ID", errNoThreadID)
		}
		s.CurrentID = row.ID
		conv.ThreadID = row.ID
		var meta struct {
			ModelProvider string `json:"modelProvider"`
		}
		_ = json.Unmarshal(res.Thread, &meta)
		confirmed := firstNonEmpty(meta.ModelProvider, s.ModelProvider)
		conv.ModelProvider = confirmed
		if selection != nil && confirmed == selection.Provider {
			conv.ModelSource = selection.Source
		} else {
			conv.ModelSource = ""
		}
		conv.Title = firstNonEmpty(row.Name, TitleFromQuestion(msg.Text), "新对话")
		conv.Cwd = firstNonEmpty(row.Cwd, cwd)
		row.Name = conv.Title
		row.Preview = firstNonEmpty(row.Preview, truncateRunes(msg.Text, 80))
		row.Cwd = conv.Cwd
		nowMs := s.now().UnixMilli()
		if row.CreatedAt == 0 {
			row.CreatedAt = nowMs
		}
		if row.UpdatedAt == 0 {
			row.UpdatedAt = nowMs
		}
		row.Running = true
		s.UpsertThread(row)
		// Persist the derived title; failures are not fatal.
		_, _ = s.Backend.ThreadAction(ctx, row.ID, "rename", map[string]any{"threadId": row.ID, "name": conv.Title})
	}
	conv.ThreadID = s.CurrentID
	if conv.Cwd == "" {
		conv.Cwd = cwd
	}
	if target, ok := s.modelSwitchTarget(); ok && !created {
		raw, err := s.Backend.RPCWithModelSelection(ctx, "thread/resume", map[string]any{
			"threadId":      s.CurrentID,
			"model":         target.Model,
			"modelProvider": target.Provider,
		}, 0, &target)
		if err != nil {
			return s.failTurn(msg, "恢复会话失败："+err.Error(), err)
		}
		var res struct {
			ModelProvider string `json:"modelProvider"`
		}
		_ = json.Unmarshal(raw, &res)
		if res.ModelProvider != target.Provider {
			err := fmt.Errorf("thread/resume 未确认目标 provider：请求 %q，响应 %q", target.Provider, res.ModelProvider)
			return s.failTurn(msg, err.Error(), err)
		}
		conv.ModelProvider = target.Provider
		conv.ModelSource = target.Source
	}
	turnParams := map[string]any{
		"threadId":       s.CurrentID,
		"input":          BuildInput(msg.Text, msg.Images, msg.Skills),
		"cwd":            cwd,
		"approvalPolicy": perm.Approval,
		"sandboxPolicy":  SandboxPolicyFor(perm.Value),
	}
	if s.Model != "" {
		turnParams["model"] = s.Model
	}
	if s.Effort != "" {
		turnParams["effort"] = s.Effort
	}
	raw, err := s.Backend.RPCWithModelSelection(ctx, "turn/start", turnParams, 0, s.selectionForRPC())
	if err != nil {
		return s.failTurn(msg, err.Error(), err)
	}
	var res struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	_ = json.Unmarshal(raw, &res)
	if res.Turn.ID != "" {
		conv.TurnID = res.Turn.ID
	}
	if t := s.ThreadByID(s.CurrentID); t != nil {
		t.Running = true
	}
	s.Banner = nil
	return nil
}

// selectionForRPC builds the top-level modelSelection envelope for
// thread/start, thread/resume and turn/start: the full triple when both
// provider and model are known, nil for a legacy protocol without a provider
// (the desktop must never invent an endpoint).
func (s *State) selectionForRPC() *api.ModelSelection {
	if s.ModelProvider == "" || s.Model == "" {
		return nil
	}
	return &api.ModelSelection{Source: s.ModelSource, Provider: s.ModelProvider, Model: s.Model}
}

// failTurn restores the failed message into the composer and raises a banner
// whose retry replays the same turn.
func (s *State) failTurn(msg QueuedMessage, message string, err error) error {
	if s.Current != nil {
		s.Current.Running = false
		s.Current.TurnStartedAt = time.Time{}
	}
	if t := s.ThreadByID(s.CurrentID); t != nil {
		t.Running = false
		t.Awaiting = false
	}
	if s.Draft() == "" && msg.Text != "" {
		s.SetDraft(msg.Text)
	}
	if len(msg.Images) > 0 {
		cur := s.DraftImages()
		for _, img := range msg.Images {
			dup := false
			for _, p := range cur {
				if p == img {
					dup = true
					break
				}
			}
			if !dup && len(cur) < 6 {
				cur = append(cur, img)
			}
		}
		s.SetDraftImages(cur)
	}
	replay := msg
	retry := func(ctx context.Context) error {
		if s.Draft() == replay.Text {
			s.SetDraft("")
		}
		if len(replay.Images) > 0 {
			cur := s.DraftImages()
			out := cur[:0]
			for _, p := range cur {
				keep := true
				for _, img := range replay.Images {
					if p == img {
						keep = false
						break
					}
				}
				if keep {
					out = append(out, p)
				}
			}
			s.SetDraftImages(out)
		}
		return s.startTurn(ctx, replay)
	}
	s.PushBanner(message, retry)
	return err
}

// SendAuto sends the message popped by turn/completed, if any.
func (s *State) SendAuto(ctx context.Context) error {
	if s.AutoSend == nil {
		return nil
	}
	if req := s.providerSwitchRequired(); req != nil {
		return req
	}
	msg := *s.AutoSend
	s.AutoSend = nil
	return s.startTurn(ctx, msg)
}

// SteerQueued sends a queued message into the running turn (turn/steer).
func (s *State) SteerQueued(ctx context.Context, index int) error {
	if s.Current == nil || index < 0 || index >= len(s.Current.Queue) {
		return nil
	}
	if s.Current.TurnID == "" {
		s.Toast("当前没有运行中的回合，无法插队")
		return nil
	}
	q := s.Current.Queue[index]
	_, err := s.Backend.RPC(ctx, "turn/steer", map[string]any{
		"threadId":       s.CurrentID,
		"expectedTurnId": s.Current.TurnID,
		"input":          BuildInput(q.Text, q.Images, q.Skills),
	}, 0)
	if err != nil {
		s.Toast(err.Error())
		return err
	}
	s.Current.Queue = append(s.Current.Queue[:index], s.Current.Queue[index+1:]...)
	s.Toast("已插队到当前回合")
	return nil
}

// RemoveQueued removes one queued message.
func (s *State) RemoveQueued(index int) {
	if s.Current == nil || index < 0 || index >= len(s.Current.Queue) {
		return
	}
	s.Current.Queue = append(s.Current.Queue[:index], s.Current.Queue[index+1:]...)
}

// BuildInput builds the app-server input array for a turn.
func BuildInput(text string, images []string, skills []api.Skill) []map[string]any {
	input := make([]map[string]any, 0, 1+len(skills)+len(images))
	if text != "" {
		input = append(input, map[string]any{"type": "text", "text": text, "text_elements": []any{}})
	}
	for _, sk := range skills {
		if sk.Name != "" && sk.Path != "" {
			input = append(input, map[string]any{"type": "skill", "name": sk.Name, "path": sk.Path})
		}
	}
	for _, img := range images {
		if img != "" {
			input = append(input, map[string]any{"type": "localImage", "path": img})
		}
	}
	return input
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// modelQueryMatch reports whether every word of the query hits the provider
// ID/label or the model ID/label (case-insensitive substring), mirroring the
// Web UI's CdxModelPair.matches.
func modelQueryMatch(m api.Model, query string) bool {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return false
	}
	fields := []string{
		strings.ToLower(m.Value), strings.ToLower(m.Label),
		strings.ToLower(m.Provider), strings.ToLower(m.ProviderLabel),
		strings.ToLower(m.Source), strings.ToLower(m.SourceLabel),
	}
	for _, word := range words {
		hit := false
		for _, f := range fields {
			if f != "" && strings.Contains(f, word) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}
