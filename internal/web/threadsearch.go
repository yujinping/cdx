package web

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	threadSearchDefaultLimit = 50
	threadSearchMaxLimit     = 200
	threadSearchMaxLineBytes = 8 << 20
)

// 变量而非常量：测试可以用更小的上限验证截断路径。
var threadSearchMaxBytes int64 = 100 << 20

type threadSearchHit struct {
	TurnID  string `json:"turnId"`
	ItemID  string `json:"itemId"`
	Role    string `json:"role"`
	Snippet string `json:"snippet"`
	TS      string `json:"ts,omitempty"`
}

type threadSearchResult struct {
	OK        bool              `json:"ok"`
	Available bool              `json:"available"`
	Matches   []threadSearchHit `json:"matches"`
	Truncated bool              `json:"truncated"`
}

type rolloutLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type rolloutPayload struct {
	Type            string            `json:"type"`
	TurnID          string            `json:"turn_id"`
	Role            string            `json:"role"`
	ID              string            `json:"id"`
	Message         string            `json:"message"`
	Content         []rolloutTextPart `json:"content"`
	TurnAttribution struct {
		TurnID string `json:"turn_id"`
	} `json:"turn_attribution"`
	Item struct {
		Type    string            `json:"type"`
		ID      string            `json:"id"`
		Content []rolloutTextPart `json:"content"`
	} `json:"item"`
}

type rolloutTextPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func rolloutText(parts []rolloutTextPart) string {
	var b strings.Builder
	for _, part := range parts {
		if strings.TrimSpace(part.Text) == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(part.Text)
	}
	return b.String()
}

func rolloutMessageText(role string, content []rolloutTextPart) string {
	role = strings.ToLower(role)
	if role != "user" && role != "assistant" {
		return ""
	}
	return rolloutText(content)
}

func snippetAround(text string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if end > len(text) {
		end = len(text)
	}
	runeStart := utf8.RuneCountInString(text[:start])
	runeEnd := utf8.RuneCountInString(text[:end])
	runes := []rune(text)
	from := runeStart - 40
	if from < 0 {
		from = 0
	}
	to := runeEnd + 40
	if to > len(runes) {
		to = len(runes)
	}
	clip := string(runes[from:to])
	var clean strings.Builder
	space := false
	for _, r := range clip {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			space = clean.Len() > 0
			continue
		}
		if space {
			clean.WriteByte(' ')
			space = false
		}
		clean.WriteRune(r)
	}
	out := clean.String()
	if from > 0 {
		out = "…" + out
	}
	if to < len(runes) {
		out += "…"
	}
	return out
}

// searchRolloutFile scans one Codex rollout file without retaining its full
// contents. Canonical event_msg item_completed records win over response_item
// messages (the same messages are written in both forms); response_item is a
// fallback for older layouts and excludes developer/system/reasoning records.
func searchRolloutFile(path, query string, limit int, maxBytes int64) (threadSearchResult, error) {
	res := threadSearchResult{OK: true, Matches: []threadSearchHit{}}
	query = strings.TrimSpace(query)
	if path == "" {
		return res, nil
	}
	if limit <= 0 {
		limit = threadSearchDefaultLimit
	}
	if limit > threadSearchMaxLimit {
		limit = threadSearchMaxLimit
	}
	if maxBytes <= 0 {
		maxBytes = threadSearchMaxBytes
	}
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	if err != nil || query == "" {
		re = nil
	}

	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return res, nil
		}
		return threadSearchResult{OK: false}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return threadSearchResult{OK: false}, err
	}
	if st.Size() <= 0 {
		return res, nil
	}

	res.Truncated = st.Size() > maxBytes
	var r io.Reader = f
	if res.Truncated {
		r = io.LimitReader(f, maxBytes)
	}

	recognized := false
	sawCanonical := false
	currentTurn := ""
	seen := map[string]bool{}
	var canonical, fallback []threadSearchHit
	canonicalOver := false
	fallbackOver := false

	consider := func(role, turnID, itemID, ts, text string, canonicalLine bool) {
		if re == nil || text == "" {
			return
		}
		loc := re.FindStringIndex(text)
		if loc == nil {
			return
		}
		// canonical 与 fallback 各自去重：同一条消息的 item id 在两处相同，
		// 若共用 seen，先读到的 response_item 会把后到的 canonical 压掉。
		key := fmt.Sprintf("%t\x00%s\x00%s\x00%s", canonicalLine, role, turnID, itemID)
		if itemID != "" {
			if seen[key] {
				return
			}
			seen[key] = true
		}
		hit := threadSearchHit{
			TurnID: turnID, ItemID: itemID, Role: role,
			Snippet: snippetAround(text, loc[0], loc[1]), TS: ts,
		}
		if canonicalLine {
			if len(canonical) < limit {
				canonical = append(canonical, hit)
			} else {
				canonicalOver = true
			}
		} else if len(fallback) < limit {
			fallback = append(fallback, hit)
		} else {
			fallbackOver = true
		}
	}

	br := bufio.NewReaderSize(r, 64<<10)
	var lineBuf []byte
	skipLine := false
	for {
		frag, readErr := br.ReadSlice('\n')
		if !skipLine && len(frag) > 0 {
			if len(lineBuf)+len(frag) <= threadSearchMaxLineBytes {
				lineBuf = append(lineBuf, frag...)
			} else {
				lineBuf = lineBuf[:0]
				skipLine = true
			}
		}
		if errors.Is(readErr, bufio.ErrBufferFull) {
			continue
		}

		if !skipLine {
			line := strings.TrimSpace(string(lineBuf))
			lineBuf = lineBuf[:0]
			if line != "" {
				var rec rolloutLine
				if json.Unmarshal([]byte(line), &rec) == nil && rec.Type != "" {
					switch rec.Type {
					case "session_meta", "event_msg", "response_item", "turn_context", "world_state":
						recognized = true
					}
					var p rolloutPayload
					if len(rec.Payload) > 0 && json.Unmarshal(rec.Payload, &p) == nil {
						if p.Type == "task_started" || rec.Type == "turn_context" {
							if id := firstNonEmpty(p.TurnID, p.TurnAttribution.TurnID); id != "" {
								currentTurn = id
							}
						}
						if rec.Type == "event_msg" && p.Type == "item_completed" {
							role := ""
							switch strings.ToLower(p.Item.Type) {
							case "usermessage":
								role = "user"
							case "agentmessage":
								role = "assistant"
							}
							if role != "" {
								sawCanonical = true
								turn := firstNonEmpty(p.TurnID, currentTurn)
								consider(role, turn, p.Item.ID, rec.Timestamp, rolloutText(p.Item.Content), true)
								if canonicalOver {
									// 已经有足够结果；后面不会出现能替代 canonical 的格式。
									res.Matches = append(res.Matches, canonical...)
									res.Truncated = true
									res.Available = true
									return res, nil
								}
							}
						} else if rec.Type == "response_item" && p.Type == "message" && !sawCanonical {
							if text := rolloutMessageText(p.Role, p.Content); text != "" {
								consider(strings.ToLower(p.Role), currentTurn, p.ID, rec.Timestamp, text, false)
							}
						}
					}
				}
			}
		}
		skipLine = false
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return threadSearchResult{OK: false}, readErr
		}
	}

	if !recognized {
		return threadSearchResult{OK: true, Matches: []threadSearchHit{}, Truncated: res.Truncated}, nil
	}
	res.Available = true
	if sawCanonical {
		res.Matches = append(res.Matches, canonical...)
		if canonicalOver {
			res.Truncated = true
		}
	} else {
		res.Matches = append(res.Matches, fallback...)
		if fallbackOver {
			res.Truncated = true
		}
	}
	return res, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (s *Server) handleThreadSearch(w http.ResponseWriter, r *http.Request) {
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		fail(w, http.StatusBadRequest, "缺少 threadId")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		sendJSON(w, http.StatusOK, threadSearchResult{
			OK: true, Available: true, Matches: []threadSearchHit{},
		})
		return
	}
	limit := threadSearchDefaultLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	path := rolloutPathForThread(threadID)
	if path == "" {
		sendJSON(w, http.StatusOK, threadSearchResult{
			OK: true, Available: false, Matches: []threadSearchHit{},
		})
		return
	}
	res, err := searchRolloutFile(path, query, limit, threadSearchMaxBytes)
	if err != nil {
		fail(w, http.StatusInternalServerError, "读取会话历史失败")
		return
	}
	sendJSON(w, http.StatusOK, res)
}
