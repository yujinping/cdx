package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
)

// PendingRename is an auto-derived title waiting to be persisted.
type PendingRename struct {
	ThreadID string
	Name     string
}

// NewThread starts a fresh conversation. Any in-flight OpenThread response is
// discarded (resumeSeq bump), the queue and search state are cleared.
func (s *State) NewThread() {
	s.mu.Lock()
	s.resumeSeq++
	s.mu.Unlock()
	s.Current = nil
	s.CurrentID = ""
	s.AutoSend = nil
	s.SwitchingTo = ""
	s.Completion = Completion{}
	s.Search = SearchState{}
	s.ClearBanner()
	s.Panel.Diff = DiffState{}
	s.setUsageSnapshot(nil)
	s.refreshCounts()
}

// Title returns the window/header title of the open conversation.
func (s *State) CurrentTitle() string {
	if s.Current != nil && s.Current.Title != "" {
		return s.Current.Title
	}
	if t := s.CurrentThread(); t != nil {
		return ThreadLabel(*t)
	}
	return "新对话"
}

// RenameThread persists a manual rename; manual titles are never overwritten
// by auto-title.
func (s *State) RenameThread(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if id == "" || name == "" {
		return nil
	}
	_, err := s.Backend.ThreadAction(ctx, id, "rename", map[string]any{"threadId": id, "name": name})
	if err != nil {
		s.Toast("重命名失败：" + err.Error())
		return err
	}
	s.manualNames[id] = true
	if row := s.ThreadByID(id); row != nil {
		row.Name = name
	}
	if id == s.CurrentID && s.Current != nil {
		s.Current.Title = name
	}
	return nil
}

// ArchiveThread archives or unarchives a thread.
func (s *State) ArchiveThread(ctx context.Context, id string, archived bool) error {
	if id == "" {
		return nil
	}
	body := map[string]any{"threadId": id, "archived": archived}
	if _, err := s.Backend.ThreadAction(ctx, id, "archive", body); err != nil {
		s.Toast("归档失败：" + err.Error())
		return err
	}
	s.removeThread(id)
	if archived && id == s.CurrentID {
		s.NewThread()
	}
	if archived {
		s.Toast("已归档会话")
	} else {
		s.Toast("已取消归档")
	}
	return nil
}

// DeleteThread deletes a thread and resets the conversation when it was open.
func (s *State) DeleteThread(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	if _, err := s.Backend.ThreadAction(ctx, id, "delete", map[string]any{"threadId": id}); err != nil {
		s.Toast("删除失败：" + err.Error())
		return err
	}
	s.removeThread(id)
	if id == s.CurrentID {
		s.NewThread()
	}
	s.Toast("已删除会话")
	return nil
}

func (s *State) removeThread(id string) {
	out := s.Threads[:0]
	for _, t := range s.Threads {
		if t.ID != id {
			out = append(out, t)
		}
	}
	s.Threads = out
	s.refreshCounts()
}

// ForkThread forks a thread at lastTurnID ("" forks the whole thread). It
// returns the new thread id after inserting the row and refreshing the list.
func (s *State) ForkThread(ctx context.Context, id, lastTurnID string) (string, error) {
	if id == "" {
		return "", nil
	}
	body := map[string]any{"threadId": id}
	if lastTurnID != "" {
		body["lastTurnId"] = lastTurnID
	} else {
		body["lastTurnId"] = nil
	}
	raw, err := s.Backend.ThreadAction(ctx, id, "fork", body)
	if err != nil {
		s.Toast("分叉失败：" + err.Error())
		return "", err
	}
	var res struct {
		Thread struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"thread"`
	}
	_ = json.Unmarshal(raw, &res)
	newID := res.Thread.ID
	if newID != "" {
		row := ThreadRow{ID: newID, Name: res.Thread.Name, Cwd: s.CurrentCwd()}
		if existing := s.ThreadByID(newID); existing != nil {
			row = *existing
		}
		now := s.now().UnixMilli()
		if row.CreatedAt == 0 {
			row.CreatedAt = now
		}
		if row.UpdatedAt == 0 {
			row.UpdatedAt = now
		}
		s.UpsertThread(row)
		s.manualNames[newID] = true
	}
	return newID, nil
}

// CompactThread asks the daemon to compact a thread's context.
func (s *State) CompactThread(ctx context.Context, id string) error {
	if id == "" {
		s.Toast("还没有会话可以压缩")
		return nil
	}
	if _, err := s.Backend.ThreadAction(ctx, id, "compact", map[string]any{"threadId": id}); err != nil {
		s.Toast("压缩失败：" + err.Error())
		return err
	}
	s.Toast("正在压缩上下文…")
	return nil
}

// ExportThread renders the full history as Markdown, mirroring the Web UI's
// exportThread(): metadata header, then per-turn 你 / Codex / 思考 / 命令 /
// 文件改动 / 上下文压缩 sections.
func (s *State) ExportThread(ctx context.Context, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	raw, err := s.Backend.RPC(ctx, "thread/read", map[string]any{"threadId": id}, 0)
	if err != nil {
		return "", err
	}
	var res struct {
		Thread struct {
			Name string `json:"name"`
			Cwd  string `json:"cwd"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", err
	}
	turns, err := s.fetchAllTurns(ctx, id)
	if err != nil {
		if id == s.CurrentID && s.Current != nil {
			turns = s.Current.Turns
		} else {
			turns = nil
		}
	}
	name := firstNonEmpty(res.Thread.Name, "")
	if name == "" && id == s.CurrentID {
		name = s.CurrentTitle()
	}
	if name == "" {
		name = "Codex 会话"
	}
	lines := []string{
		"# " + name, "",
		"- 目录：" + res.Thread.Cwd,
		"- 会话：" + id,
		"- 导出：" + s.now().Format("2006/1/2 15:04:05"), "",
	}
	for _, turn := range turns {
		for _, it := range turn.Items {
			switch it.Type {
			case "userMessage":
				text := firstNonEmpty(it.UserText, it.Text)
				lines = append(lines, "## 你", "", text, "")
			case "agentMessage":
				lines = append(lines, "## Codex", "", it.Text, "")
			case "reasoning":
				var parts []string
				if summary := firstNonEmpty(it.SummaryText, strings.Join(it.Summary, "\n")); summary != "" {
					parts = append(parts, summary)
				}
				if content := firstNonEmpty(it.ContentText, strings.Join(it.Content, "\n")); content != "" {
					parts = append(parts, content)
				}
				if text := strings.Join(parts, "\n"); text != "" {
					lines = append(lines, "<details><summary>思考过程</summary>", "", text, "", "</details>", "")
				}
			case "commandExecution":
				lines = append(lines, "### 命令", "", "```bash", strings.Join(it.Command, " "), "```", "")
				if it.AggregatedOutput != "" {
					lines = append(lines, "```text", it.AggregatedOutput, "```", "")
				}
			case "fileChange":
				for _, c := range it.Changes {
					lines = append(lines, "### 文件："+c.Path, "", "```diff", c.Diff, "```", "")
				}
			case "contextCompaction":
				lines = append(lines, "> 上下文已压缩", "")
			}
		}
	}
	return strings.Join(lines, "\n"), nil
}

// ExportThreadJSON renders the conversation as the JSON file the Web UI
// writes: the open thread carries its title, cwd and flattened items; any
// other thread exports just its id and an empty item list.
func (s *State) ExportThreadJSON(ctx context.Context, id string) ([]byte, error) {
	if id == "" {
		return nil, nil
	}
	out := map[string]any{
		"id":         id,
		"exportedAt": s.now().UTC().Format(time.RFC3339),
	}
	items := []Item{}
	if id == s.CurrentID {
		if turns, err := s.fetchAllTurns(ctx, id); err == nil {
			for _, t := range turns {
				items = append(items, t.Items...)
			}
		} else if s.Current != nil {
			for _, t := range s.Current.Turns {
				items = append(items, t.Items...)
			}
		}
		out["name"] = s.CurrentTitle()
		out["cwd"] = s.CurrentCwd()
	}
	out["items"] = items
	return json.MarshalIndent(out, "", "  ")
}

// fetchAllTurns pages through thread/turns/list (up to 30 pages of 100),
// matching fetchAllThreadTurns() in the Web UI.
func (s *State) fetchAllTurns(ctx context.Context, threadID string) ([]Turn, error) {
	var out []Turn
	cursor := ""
	for page := 0; page < 30; page++ {
		params := map[string]any{
			"threadId":      threadID,
			"limit":         100,
			"sortDirection": "asc",
			"itemsView":     "full",
		}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.Backend.RPC(ctx, "thread/turns/list", params, 0)
		if err != nil {
			return nil, err
		}
		var res struct {
			Data       []json.RawMessage `json:"data"`
			NextCursor json.RawMessage   `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, err
		}
		for _, tr := range res.Data {
			out = append(out, decodeTurn(tr))
		}
		cursor = cursorString(res.NextCursor)
		if cursor == "" {
			break
		}
	}
	return out, nil
}

// EditAndResend forks at the previous turn (or starts a new thread for the
// first message), puts the original text/images back into the composer and
// sends it.
func (s *State) EditAndResend(ctx context.Context, turnID string) error {
	if s.Current == nil || s.CurrentID == "" {
		return nil
	}
	if s.Current.Running {
		s.Toast("等当前回合结束再编辑")
		return nil
	}
	idx := s.findTurnIndex(turnID)
	if idx < 0 {
		s.Toast("找不到这条消息对应的回合")
		return nil
	}
	var text string
	var images []string
	for _, it := range s.Current.Turns[idx].Items {
		if it.Type == "userMessage" {
			text = firstNonEmpty(it.UserText, it.Text)
			images = append(images, it.Images...)
			break
		}
	}
	if strings.TrimSpace(text) == "" {
		s.Toast("这条消息没有可编辑的文本")
		return nil
	}
	prevTurnID := ""
	if idx > 0 {
		prevTurnID = s.Current.Turns[idx-1].ID
	}
	if prevTurnID != "" {
		newID, err := s.ForkThread(ctx, s.CurrentID, prevTurnID)
		if err != nil {
			return err
		}
		if newID == "" {
			s.Toast("分叉失败：没有返回新会话")
			return nil
		}
		if err := s.OpenThread(ctx, newID); err != nil {
			return err
		}
	} else {
		s.NewThread()
	}
	s.SetDraft(text)
	s.SetDraftImages(images)
	if err := s.Send(ctx); err != nil {
		return err
	}
	s.Toast("已回到这条消息之前，正在重新发送")
	return nil
}

// MoveThread opens the neighbouring thread (Alt+↑/↓).
func (s *State) MoveThread(ctx context.Context, delta int) error {
	list := s.VisibleThreads()
	next := NextThreadID(list, s.CurrentID, delta)
	if next == "" {
		return nil
	}
	return s.OpenThread(ctx, next)
}

// maybeAutoTitle updates the title from the first user message unless the
// user renamed the thread or the message is a short instruction.
func (s *State) maybeAutoTitle(item Item) {
	id := s.CurrentID
	if id == "" || s.manualNames[id] {
		return
	}
	text := firstNonEmpty(item.UserText, item.Text)
	hasAttachments := len(item.Images) > 0
	if ShouldKeepTitle(text, s.Settings.KeepTitleOnShortCommand, hasAttachments) {
		return
	}
	title := TitleFromQuestion(text)
	if title == "" {
		return
	}
	if s.Current != nil && title == s.Current.Title {
		return
	}
	if s.Current != nil {
		s.Current.Title = title
	}
	if row := s.ThreadByID(id); row != nil {
		row.Name = title
	}
	for i := range s.pendingRenames {
		if s.pendingRenames[i].ThreadID == id {
			s.pendingRenames[i].Name = title
			return
		}
	}
	s.pendingRenames = append(s.pendingRenames, PendingRename{ThreadID: id, Name: title})
}

// FlushRenames persists auto-derived titles. Call it after ApplyEvent.
func (s *State) FlushRenames(ctx context.Context) error {
	pending := s.pendingRenames
	s.pendingRenames = nil
	var firstErr error
	for _, p := range pending {
		if _, err := s.Backend.ThreadAction(ctx, p.ThreadID, "rename", map[string]any{"threadId": p.ThreadID, "name": p.Name}); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ------------------------------------------------------------- workspaces

func (s *State) applyWorkspaces(res api.WorkspacesResponse) {
	s.Workspaces = res.Workspaces
	s.Hidden = res.Hidden
}

// AddWorkspace adds a directory to the sidebar.
func (s *State) AddWorkspace(ctx context.Context, path string) error {
	res, err := s.Backend.WorkspaceOp(ctx, "add", path)
	if err != nil {
		s.Toast("添加工作区失败：" + err.Error())
		return err
	}
	s.applyWorkspaces(res)
	return nil
}

// RemoveWorkspace removes a workspace from the sidebar (it stays hidden).
func (s *State) RemoveWorkspace(ctx context.Context, path string) error {
	res, err := s.Backend.WorkspaceOp(ctx, "remove", path)
	if err != nil {
		s.Toast("移除工作区失败：" + err.Error())
		return err
	}
	s.applyWorkspaces(res)
	if path == s.WorkDir {
		// The Web UI's removeWorkspace: the next saved workspace, then home.
		next := ""
		for _, w := range s.Workspaces {
			if w.Path != "" && w.Path != path {
				next = w.Path
				break
			}
		}
		if next == "" && s.Boot != nil {
			next = s.Boot.Home
		}
		if next == "" {
			next = "/"
		}
		s.setCwd(next)
	}
	return nil
}

// PinWorkspace pins or unpins a workspace.
func (s *State) PinWorkspace(ctx context.Context, path string, pinned bool) error {
	op := "unpin"
	if pinned {
		op = "pin"
	}
	res, err := s.Backend.WorkspaceOp(ctx, op, path)
	if err != nil {
		s.Toast("置顶工作区失败：" + err.Error())
		return err
	}
	s.applyWorkspaces(res)
	return nil
}
