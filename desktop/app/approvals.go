package app

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/yujinping/cdx/api"
)

// pendingKey normalizes a JSON-RPC id (number or string) into a map key so
// request and request/resolved always agree.
func pendingKey(id json.RawMessage) string {
	trimmed := strings.TrimSpace(string(id))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(id, &s) == nil {
		return s
	}
	return trimmed
}

func normalizePending(list []api.PendingRequest) []api.PendingRequest {
	out := make([]api.PendingRequest, 0, len(list))
	seen := make(map[string]int, len(list))
	for _, r := range list {
		key := pendingKey(r.ID)
		if key == "" {
			continue
		}
		if i, ok := seen[key]; ok {
			out[i] = r
			continue
		}
		seen[key] = len(out)
		out = append(out, r)
	}
	return out
}

// AddPending inserts or replaces a pending request (keyed by its id).
func (s *State) AddPending(r api.PendingRequest) {
	key := pendingKey(r.ID)
	if key == "" {
		return
	}
	if r.ThreadID == "" {
		r.ThreadID = stringField(r.Params, "threadId", "conversationId")
	}
	if r.TS == 0 {
		r.TS = s.now().UnixMilli()
	}
	for i := range s.Pending {
		if pendingKey(s.Pending[i].ID) == key {
			s.Pending[i] = r
			return
		}
	}
	s.Pending = append(s.Pending, r)
}

// RemovePending drops a pending request by id.
func (s *State) RemovePending(id json.RawMessage) {
	key := pendingKey(id)
	if key == "" {
		return
	}
	for i := range s.Pending {
		if pendingKey(s.Pending[i].ID) == key {
			s.Pending = append(s.Pending[:i], s.Pending[i+1:]...)
			return
		}
	}
}

// RemovePendingByKey drops a pending request by normalized key.
func (s *State) RemovePendingByKey(key string) {
	for i := range s.Pending {
		if pendingKey(s.Pending[i].ID) == key {
			s.Pending = append(s.Pending[:i], s.Pending[i+1:]...)
			return
		}
	}
}

// SortedPending orders pending requests: current thread first, then oldest
// timestamp first.
func (s *State) SortedPending() []api.PendingRequest {
	out := append([]api.PendingRequest(nil), s.Pending...)
	sort.SliceStable(out, func(i, j int) bool {
		ic := out[i].ThreadID != "" && out[i].ThreadID == s.CurrentID
		jc := out[j].ThreadID != "" && out[j].ThreadID == s.CurrentID
		if ic != jc {
			return ic
		}
		return out[i].TS < out[j].TS
	})
	return out
}

// ApprovalCardKind classifies a pending request for rendering.
type ApprovalCardKind string

const (
	ApprovalCommand     ApprovalCardKind = "command"
	ApprovalFile        ApprovalCardKind = "file"
	ApprovalPermissions ApprovalCardKind = "permissions"
	ApprovalUserInput   ApprovalCardKind = "userInput"
	ApprovalElicitation ApprovalCardKind = "elicitation"
	ApprovalUnknown     ApprovalCardKind = "unknown"
)

// UserQuestion is one question of item/tool/requestUserInput.
type UserQuestion struct {
	ID       string            `json:"id"`
	Header   string            `json:"header"`
	Question string            `json:"question"`
	Options  []UserQuestionOpt `json:"options"`
	IsOther  bool              `json:"isOther"`
	IsSecret bool              `json:"isSecret"`
}

// UserQuestionOpt is one choice of a UserQuestion.
type UserQuestionOpt struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// ApprovalCard is the normalized view of a pending request.
type ApprovalCard struct {
	Request      api.PendingRequest
	Kind         ApprovalCardKind
	Title        string
	Command      string
	RiskTags     []string
	Cwd          string
	Reason       string
	Changes      []FileChange
	GrantRoot    string
	HasAmendment bool
	IsCurrent    bool
	ThreadLabel  string
	Questions    []UserQuestion
	ServerName   string
	Message      string
	Permissions  json.RawMessage
}

func approvalKind(method string) ApprovalCardKind {
	switch method {
	case "item/commandExecution/requestApproval", "execCommandApproval":
		return ApprovalCommand
	case "item/fileChange/requestApproval", "applyPatchApproval":
		return ApprovalFile
	case "item/permissions/requestApproval":
		return ApprovalPermissions
	case "item/tool/requestUserInput":
		return ApprovalUserInput
	case "mcpServer/elicitation/request":
		return ApprovalElicitation
	default:
		return ApprovalUnknown
	}
}

var riskRules = []struct {
	re    *regexp.Regexp
	label string
}{
	{regexp.MustCompile(`\brm\s+-(?:[a-zA-Z]*r[a-zA-Z]*f|[a-zA-Z]*f[a-zA-Z]*r)`), "递归删除"},
	{regexp.MustCompile(`\bsudo\b`), "sudo"},
	{regexp.MustCompile(`curl[^|]*\|\s*(?:ba|z)?sh`), "管道执行"},
	{regexp.MustCompile(`\bchmod\s+777\b`), "777 权限"},
	{regexp.MustCompile(`\bgit\s+push\b.*--force`), "强制推送"},
	{regexp.MustCompile(`\bdd\s+if=`), "dd 写盘"},
	{regexp.MustCompile(`>\s*/dev/(?:sd|disk)`), "写设备"},
	{regexp.MustCompile(`\bmkfs\.`), "格式化"},
	{regexp.MustCompile(`\bgit\s+reset\s+--hard\b`), "丢弃改动"},
}

// RiskTags labels a command with high-risk patterns.
func RiskTags(cmd string) []string {
	var tags []string
	for _, r := range riskRules {
		if r.re.MatchString(cmd) {
			tags = append(tags, r.label)
		}
	}
	return tags
}

func commandTextOf(params json.RawMessage) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(params, &m) != nil {
		return ""
	}
	raw, ok := m["command"]
	if !ok {
		return ""
	}
	var arr []string
	if json.Unmarshal(raw, &arr) == nil {
		return strings.Join(arr, " ")
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

// ApprovalCards returns the sorted, normalized approval cards for the UI.
func (s *State) ApprovalCards() []ApprovalCard {
	pending := s.SortedPending()
	cards := make([]ApprovalCard, 0, len(pending))
	for _, r := range pending {
		card := ApprovalCard{
			Request:   r,
			Kind:      approvalKind(r.Method),
			IsCurrent: r.ThreadID != "" && r.ThreadID == s.CurrentID,
		}
		if r.ThreadID != "" && r.ThreadID != s.CurrentID {
			if t := s.ThreadByID(r.ThreadID); t != nil {
				card.ThreadLabel = ThreadLabel(*t)
			} else if len(r.ThreadID) > 8 {
				card.ThreadLabel = r.ThreadID[:8]
			} else {
				card.ThreadLabel = r.ThreadID
			}
		}
		var p map[string]json.RawMessage
		_ = json.Unmarshal(r.Params, &p)
		switch card.Kind {
		case ApprovalCommand:
			card.Title = "需要批准：执行命令"
			card.Command = commandTextOf(r.Params)
			card.RiskTags = RiskTags(card.Command)
			card.Cwd = firstString(p, "cwd")
			card.Reason = firstString(p, "reason")
			var amend []string
			if raw, ok := p["proposedExecpolicyAmendment"]; ok {
				_ = json.Unmarshal(raw, &amend)
			}
			card.HasAmendment = len(amend) > 0
		case ApprovalFile:
			card.Title = "需要批准：修改文件"
			card.Reason = firstNonEmpty(firstString(p, "reason"), "Codex 想写入工作区文件。")
			card.GrantRoot = firstString(p, "grantRoot")
			itemID := firstString(p, "itemId")
			if ti, ii := s.findItemIndex(itemID); ti >= 0 {
				card.Changes = s.Current.Turns[ti].Items[ii].Changes
			}
		case ApprovalPermissions:
			card.Title = "请求额外权限"
			card.Reason = firstString(p, "reason")
			if raw, ok := p["permissions"]; ok {
				card.Permissions = raw
			}
		case ApprovalUserInput:
			card.Title = "需要你的选择"
			if raw, ok := p["questions"]; ok {
				_ = json.Unmarshal(raw, &card.Questions)
			}
		case ApprovalElicitation:
			card.Title = "MCP 服务器请求：" + firstString(p, "serverName")
			card.Message = firstNonEmpty(firstString(p, "message"), "这个请求类型暂不支持在网页里填写，建议在 CLI 里处理。")
		default:
			card.Title = "不支持的请求：" + r.Method
		}
		cards = append(cards, card)
	}
	return cards
}

// DecisionPayload mirrors decisionPayload() in public/app.js.
func DecisionPayload(method, kind string, params json.RawMessage) any {
	legacy := method == "execCommandApproval" || method == "applyPatchApproval"
	if kind == "amend" {
		var amend []any
		if raw := rawField(params, "proposedExecpolicyAmendment"); len(raw) > 0 {
			_ = json.Unmarshal(raw, &amend)
		}
		if legacy {
			return map[string]any{"decision": map[string]any{"approved_execpolicy_amendment": map[string]any{"proposed_execpolicy_amendment": amend}}}
		}
		return map[string]any{"decision": map[string]any{"acceptWithExecpolicyAmendment": map[string]any{"execpolicy_amendment": amend}}}
	}
	if legacy {
		switch kind {
		case "accept":
			return map[string]any{"decision": "approved"}
		case "session":
			return map[string]any{"decision": "approved_for_session"}
		case "decline":
			return map[string]any{"decision": map[string]any{"denied": map[string]any{"rejection": ""}}}
		default:
			return map[string]any{"decision": "abort"}
		}
	}
	m := map[string]string{
		"accept":  "accept",
		"session": "acceptForSession",
		"decline": "decline",
		"cancel":  "cancel",
	}
	decision, ok := m[kind]
	if !ok {
		decision = "decline"
	}
	return map[string]any{"decision": decision}
}

func rawField(params json.RawMessage, key string) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(params, &m) != nil {
		return nil
	}
	return m[key]
}

// Approve responds to one approval request with a decision
// (accept|session|decline|cancel|amend) and removes it from Pending on success.
func (s *State) Approve(ctx context.Context, id json.RawMessage, decision string) error {
	r, ok := s.findPending(id)
	if !ok {
		return nil
	}
	payload := DecisionPayload(r.Method, decision, r.Params)
	if err := s.Backend.Respond(ctx, r.ID, payload, nil); err != nil {
		s.Toast(err.Error())
		return err
	}
	s.RemovePending(r.ID)
	return nil
}

// ApproveIndex responds to the i-th card in ApprovalCards order.
func (s *State) ApproveIndex(ctx context.Context, index int, decision string) error {
	cards := s.ApprovalCards()
	if index < 0 || index >= len(cards) {
		return nil
	}
	return s.Approve(ctx, cards[index].Request.ID, decision)
}

// RespondPermission answers item/permissions/requestApproval.
func (s *State) RespondPermission(ctx context.Context, id json.RawMessage, scope string) error {
	r, ok := s.findPending(id)
	if !ok {
		return nil
	}
	var perms json.RawMessage
	if raw := rawField(r.Params, "permissions"); len(raw) > 0 {
		perms = raw
	} else {
		perms = json.RawMessage(`{}`)
	}
	var result any
	if scope == "deny" {
		result = map[string]any{"permissions": map[string]any{}, "scope": "turn"}
	} else {
		var p any
		_ = json.Unmarshal(perms, &p)
		if p == nil {
			p = map[string]any{}
		}
		result = map[string]any{"permissions": p, "scope": scope}
	}
	if err := s.Backend.Respond(ctx, r.ID, result, nil); err != nil {
		s.Toast(err.Error())
		return err
	}
	s.RemovePending(r.ID)
	return nil
}

// SubmitUserInput answers item/tool/requestUserInput with a map of
// question id → selected/other answers.
func (s *State) SubmitUserInput(ctx context.Context, id json.RawMessage, answers map[string][]string) error {
	r, ok := s.findPending(id)
	if !ok {
		return nil
	}
	out := make(map[string]any, len(answers))
	for qid, vals := range answers {
		if vals == nil {
			vals = []string{}
		}
		out[qid] = map[string]any{"answers": vals}
	}
	if err := s.Backend.Respond(ctx, r.ID, map[string]any{"answers": out}, nil); err != nil {
		s.Toast(err.Error())
		return err
	}
	s.RemovePending(r.ID)
	return nil
}

// SkipUserInput answers item/tool/requestUserInput with no answers.
func (s *State) SkipUserInput(ctx context.Context, id json.RawMessage) error {
	r, ok := s.findPending(id)
	if !ok {
		return nil
	}
	if err := s.Backend.Respond(ctx, r.ID, map[string]any{"answers": map[string]any{}}, nil); err != nil {
		s.Toast(err.Error())
		return err
	}
	s.RemovePending(r.ID)
	return nil
}

// RespondElicitation answers mcpServer/elicitation/request (decline|cancel).
func (s *State) RespondElicitation(ctx context.Context, id json.RawMessage, action string) error {
	r, ok := s.findPending(id)
	if !ok {
		return nil
	}
	if action != "decline" && action != "cancel" {
		action = "decline"
	}
	result := map[string]any{"action": action, "content": nil, "_meta": nil}
	if err := s.Backend.Respond(ctx, r.ID, result, nil); err != nil {
		s.Toast(err.Error())
		return err
	}
	s.RemovePending(r.ID)
	return nil
}

// RejectUnknown declines an unsupported request with a JSON-RPC error.
func (s *State) RejectUnknown(ctx context.Context, id json.RawMessage) error {
	r, ok := s.findPending(id)
	if !ok {
		return nil
	}
	rpcErr := map[string]any{"code": -32000, "message": "Declined by user in CDX"}
	if err := s.Backend.Respond(ctx, r.ID, nil, rpcErr); err != nil {
		s.Toast(err.Error())
		return err
	}
	s.RemovePending(r.ID)
	return nil
}

// DenyFirstEsc denies the top-most pending approval that does not require a
// form (command/file/legacy). Returns true when something was denied.
func (s *State) DenyFirstEsc(ctx context.Context) (bool, error) {
	for _, r := range s.SortedPending() {
		if !escApprovable(r.Method) {
			continue
		}
		if err := s.Approve(ctx, r.ID, "decline"); err != nil {
			return false, err
		}
		s.Toast("已拒绝 1 条审批（Esc）")
		return true, nil
	}
	return false, nil
}

func escApprovable(method string) bool {
	if method == "execCommandApproval" || method == "applyPatchApproval" {
		return true
	}
	return strings.HasPrefix(method, "item/") && strings.HasSuffix(method, "requestApproval")
}

// AutoApprovePending auto-approves command/file approvals in full-access mode.
// Permission requests, user input and MCP forms still wait for a human.
func (s *State) AutoApprovePending(ctx context.Context) int {
	if !s.FullAccess() {
		return 0
	}
	n := 0
	for _, r := range s.SortedPending() {
		switch r.Method {
		case "item/commandExecution/requestApproval", "item/fileChange/requestApproval", "execCommandApproval", "applyPatchApproval":
			payload := DecisionPayload(r.Method, "accept", r.Params)
			if err := s.Backend.Respond(ctx, r.ID, payload, nil); err == nil {
				s.RemovePending(r.ID)
				n++
			}
		}
	}
	return n
}

func (s *State) findPending(id json.RawMessage) (api.PendingRequest, bool) {
	key := pendingKey(id)
	for _, r := range s.Pending {
		if pendingKey(r.ID) == key {
			return r, true
		}
	}
	return api.PendingRequest{}, false
}
