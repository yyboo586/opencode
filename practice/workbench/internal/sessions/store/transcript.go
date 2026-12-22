package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// 001 请求快照 + 人话时间线：两条读取链路共用 allMessages（不分页）。
// 口径与 ContextStats 保持一致：index = conversationIndex 的 0 基序号，
// 真实上下文 = input + cache.read + cache.write，字节 = 存储近似。

// RequestHistory is one LLM call's "what was sent" view: the messages before
// it plus the provider-reported usage of the call itself. Content is read from
// local rows; the exact request was shaped by the provider layer, so the
// history list is an inference (the UI labels it 推定重建).
type RequestHistory struct {
	Index     int                `json:"index"`
	History   RequestHistoryPage `json:"history"`
	Actual    CallTokens         `json:"actual"`
	CacheMiss bool               `json:"cache_miss"`
	// Response is the target message's parts (raw JSON), so the step view can
	// show "what came back" without paging messages.
	Response []json.RawMessage `json:"response"`
}

// RequestHistoryPage is the preceding conversation slice. Bytes is the stored
// byte approximation (v1: message + parts; v2: the message blob).
type RequestHistoryPage struct {
	Count int                  `json:"count"`
	Bytes int                  `json:"bytes"`
	Items []RequestHistoryItem `json:"items"`
}

// RequestHistoryItem is one preceding message: role, size, and a one-line
// deterministic summary (last text, else thinking/tool names).
type RequestHistoryItem struct {
	Index   int      `json:"index"`
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	Bytes   int      `json:"bytes"`
	Summary string   `json:"summary"`
	Tools   []string `json:"tools"`
}

// CallTokens is the provider-reported usage of one call.
type CallTokens struct {
	Input      int64   `json:"input"`
	CacheRead  int64   `json:"cache_read"`
	CacheWrite int64   `json:"cache_write"`
	Output     int64   `json:"output"`
	Reasoning  int64   `json:"reasoning"`
	Cost       float64 `json:"cost"`
	Finish     string  `json:"finish"`
}

// Timeline is the deterministic per-turn report: totals, one row per user
// message, and a light per-step array shared by the step and report views.
type Timeline struct {
	Totals TimelineTotals `json:"totals"`
	Turns  []TimelineTurn `json:"turns"`
	Steps  []TimelineStep `json:"steps"`
}

type TimelineTotals struct {
	Turns           int     `json:"turns"`
	Steps           int     `json:"steps"`
	ToolCalls       int     `json:"tool_calls"`
	PeakContext     int64   `json:"peak_context"`
	BilledTokens    int64   `json:"billed_tokens"`
	Cost            float64 `json:"cost"`
	ToolOutputBytes int64   `json:"tool_output_bytes"`
}

type TimelineTurn struct {
	Index       int            `json:"index"`
	UserID      string         `json:"user_id"`
	Text        string         `json:"text"`
	TimeCreated int64          `json:"time_created"`
	Steps       int            `json:"steps"`
	Tools       map[string]int `json:"tools"`
	Files       []string       `json:"files"`
	Shell       []string       `json:"shell"`
	EndIndex    int            `json:"end_index"`
	Context     int64          `json:"context"`
	Answer      string         `json:"answer"`
	AnswerID    string         `json:"answer_id"`
}

type TimelineStep struct {
	Index   int      `json:"index"`
	ID      string   `json:"id"`
	Turn    int      `json:"turn"`
	Context int64    `json:"context"`
	Output  int64    `json:"output"`
	Tools   []string `json:"tools"`
}

// allMessages returns every conversation message of a session in order,
// without pagination. Same rows and role normalization as Messages.
func (s *Store) allMessages(ctx context.Context, sessionID string) ([]Message, error) {
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if v2 {
		return s.allMessagesV2(ctx, sessionID)
	}
	return s.allMessagesV1(ctx, sessionID)
}

func (s *Store) allMessagesV1(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, time_created, data FROM message WHERE session_id = ?
		 ORDER BY time_created, id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("all messages: %w", err)
	}
	defer rows.Close()
	items := []Message{}
	byID := map[string]int{}
	for rows.Next() {
		var m Message
		var data sql.NullString
		if err := rows.Scan(&m.ID, &m.TimeCreated, &data); err != nil {
			return nil, err
		}
		if data.Valid {
			m.Data = json.RawMessage(data.String)
			var r struct {
				Role string `json:"role"`
			}
			_ = json.Unmarshal(m.Data, &r)
			m.Role = r.Role
		} else {
			m.Data = json.RawMessage("{}")
		}
		m.Parts = []json.RawMessage{}
		byID[m.ID] = len(items)
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Join by session instead of an IN list: an all-messages call can exceed
	// SQLite's placeholder limit on long sessions.
	prows, err := s.db.QueryContext(ctx,
		`SELECT p.message_id, p.data FROM part p JOIN message m ON m.id = p.message_id
		 WHERE m.session_id = ? ORDER BY p.message_id, p.id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("all message parts: %w", err)
	}
	defer prows.Close()
	for prows.Next() {
		var mid string
		var data sql.NullString
		if err := prows.Scan(&mid, &data); err != nil {
			return nil, err
		}
		if !data.Valid {
			continue
		}
		if i, ok := byID[mid]; ok {
			items[i].Parts = append(items[i].Parts, json.RawMessage(data.String))
		}
	}
	return items, prows.Err()
}

func (s *Store) allMessagesV2(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, type, time_created, data FROM session_message
		 WHERE session_id = ? AND type IN ('user','assistant','compaction') ORDER BY seq`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("all messages: %w", err)
	}
	defer rows.Close()
	items := []Message{}
	for rows.Next() {
		var m Message
		var data sql.NullString
		if err := rows.Scan(&m.ID, &m.Role, &m.TimeCreated, &data); err != nil {
			return nil, err
		}
		if data.Valid {
			m.Data = json.RawMessage(data.String)
		} else {
			m.Data = json.RawMessage("{}")
		}
		m.Parts = []json.RawMessage{}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	byMsg, err := s.v2SessionParts(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if parts := byMsg[items[i].ID]; parts != nil {
			items[i].Parts = parts
		}
	}
	return items, nil
}

// partJSON is the subset of a part/content element the viewer reads. Tool
// name lives in "name" (v2) or "tool" (v1).
type partJSON struct {
	Type  string   `json:"type"`
	Text  string   `json:"text"`
	Name  string   `json:"name"`
	Tool  string   `json:"tool"`
	Files []string `json:"files"`
	State struct {
		Input   json.RawMessage `json:"input"`
		Output  json.RawMessage `json:"output"`
		Content json.RawMessage `json:"content"`
	} `json:"state"`
}

type toolInputJSON struct {
	Command     string `json:"command"`
	CommandLine string `json:"CommandLine"`
	FilePath    string `json:"filePath"`
	Path        string `json:"path"`
	PathCap     string `json:"Path"`
}

func (p partJSON) toolName() string {
	if p.Name != "" {
		return p.Name
	}
	return p.Tool
}

func decodeParts(parts []json.RawMessage) []partJSON {
	out := make([]partJSON, 0, len(parts))
	for _, raw := range parts {
		var p partJSON
		if json.Unmarshal(raw, &p) == nil {
			out = append(out, p)
		}
	}
	return out
}

func (p partJSON) outputBytes() int {
	if n := rawTextLen(p.State.Output); n > 0 {
		return n
	}
	if n := rawTextLen(p.State.Content); n > 0 {
		return n
	}
	return 0
}

// rawTextLen counts the text carried by a tool result: a plain string, an
// array of {type:"text",text:"..."} parts (v2), or the raw JSON as a fallback.
func rawTextLen(raw json.RawMessage) int {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return len(s)
		}
	case '[':
		var parts []struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &parts) == nil {
			n := 0
			for _, p := range parts {
				n += len(p.Text)
			}
			return n
		}
	}
	return len(raw)
}

func messageBytes(m Message, v2 bool) int {
	n := len(m.Data)
	if !v2 {
		for _, p := range m.Parts {
			n += len(p)
		}
	}
	return n
}

// userText prefers the v2 top-level text, falling back to the first text part
// (v1 keeps the text in a part).
func userText(m Message) string {
	var d struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(m.Data, &d)
	if d.Text != "" {
		return d.Text
	}
	for _, p := range decodeParts(m.Parts) {
		if p.Type == "text" && p.Text != "" {
			return p.Text
		}
	}
	return ""
}

// messageSummary is the one-line label shown in the request history list.
func messageSummary(m Message) string {
	text := ""
	tools := map[string]int{}
	var order []string
	for _, p := range decodeParts(m.Parts) {
		switch p.Type {
		case "text":
			if p.Text != "" {
				text = p.Text
			}
		case "tool":
			name := p.toolName()
			if name == "" {
				continue
			}
			if tools[name] == 0 {
				order = append(order, name)
			}
			tools[name]++
		}
	}
	if m.Role == "user" && text == "" {
		text = userText(m)
	}
	label := ""
	switch {
	case text != "":
		label = truncateRunes(strings.Join(strings.Fields(text), " "), 60)
	case m.Role == "user":
		label = "(no text)"
	case m.Role == "compaction":
		label = "📦 compaction"
	default:
		label = "thinking"
	}
	if len(order) > 0 {
		labels := make([]string, 0, len(order))
		for _, name := range order {
			labels = append(labels, fmt.Sprintf("%s×%d", name, tools[name]))
		}
		label += " · " + strings.Join(labels, " ")
	}
	return label
}

func messageTools(m Message) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range decodeParts(m.Parts) {
		if p.Type != "tool" {
			continue
		}
		name := p.toolName()
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// RequestHistory returns the request snapshot for one assistant message.
// Non-assistant, unknown, and cross-session IDs all yield ErrNotFound.
func (s *Store) RequestHistory(ctx context.Context, sessionID, messageID string) (*RequestHistory, error) {
	if s.agy != nil && s.agy.has(sessionID) {
		p, err := s.agy.load(sessionID)
		if err != nil {
			return nil, err
		}
		return buildRequestHistory(p.messages, messageID, false)
	}
	if s.db == nil {
		return nil, ErrNotFound
	}
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	items, err := s.allMessages(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return buildRequestHistory(items, messageID, v2)
}

func buildRequestHistory(items []Message, messageID string, v2 bool) (*RequestHistory, error) {
	target := -1
	for i, m := range items {
		if m.ID == messageID {
			target = i
			break
		}
	}
	if target < 0 || items[target].Role != "assistant" {
		return nil, ErrNotFound
	}

	out := &RequestHistory{
		Index:     target,
		History:   RequestHistoryPage{Items: []RequestHistoryItem{}},
		Actual:    callTokens(items[target]),
		CacheMiss: cacheMiss(items[target]),
		Response:  items[target].Parts,
	}
	if out.Response == nil {
		out.Response = []json.RawMessage{}
	}
	for i := 0; i < target; i++ {
		m := items[i]
		size := messageBytes(m, v2)
		out.History.Items = append(out.History.Items, RequestHistoryItem{
			Index:   i,
			ID:      m.ID,
			Role:    m.Role,
			Bytes:   size,
			Summary: messageSummary(m),
			Tools:   messageTools(m),
		})
		out.History.Bytes += size
	}
	out.History.Count = len(out.History.Items)
	return out, nil
}

func callTokens(m Message) CallTokens {
	var d struct {
		Cost   float64 `json:"cost"`
		Finish string  `json:"finish"`
		Tokens struct {
			Input     int64 `json:"input"`
			Output    int64 `json:"output"`
			Reasoning int64 `json:"reasoning"`
			Cache     struct {
				Read  int64 `json:"read"`
				Write int64 `json:"write"`
			} `json:"cache"`
		} `json:"tokens"`
	}
	_ = json.Unmarshal(m.Data, &d)
	return CallTokens{
		Input: d.Tokens.Input, CacheRead: d.Tokens.Cache.Read, CacheWrite: d.Tokens.Cache.Write,
		Output: d.Tokens.Output, Reasoning: d.Tokens.Reasoning, Cost: d.Cost, Finish: d.Finish,
	}
}

func cacheMiss(m Message) bool {
	t := callTokens(m)
	return t.CacheRead == 0 && t.Input > 2000
}

func contextOf(m Message) int64 {
	t := callTokens(m)
	return t.Input + t.CacheRead + t.CacheWrite
}

// Timeline aggregates the session into turns (split on user messages) and
// steps (one per assistant message). Unknown sessions yield empty non-nil
// slices and zero totals, matching ContextStats.
func (s *Store) Timeline(ctx context.Context, sessionID string) (*Timeline, error) {
	out := &Timeline{
		Turns: []TimelineTurn{},
		Steps: []TimelineStep{},
	}
	if s.agy != nil && s.agy.has(sessionID) {
		p, err := s.agy.load(sessionID)
		if err != nil {
			return nil, err
		}
		out.Totals.Cost = p.session.Cost
		out.Totals.BilledTokens = p.session.TokensInput + p.session.TokensCacheRead + p.session.TokensCacheWrite
		populateTimeline(p.messages, out)
		return out, nil
	}
	if s.db == nil {
		return out, nil
	}
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	items, err := s.allMessages(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return out, nil
	}
	if err := s.timelineBill(ctx, sessionID, v2, &out.Totals); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		}
		return nil, err
	}
	populateTimeline(items, out)
	return out, nil
}

func populateTimeline(items []Message, out *Timeline) {
	turn := -1
	var cur *TimelineTurn
	for i, m := range items {
		if m.Role == "user" {
			turn++
			t := TimelineTurn{
				Index: i, UserID: m.ID, Text: truncateRunes(strings.Join(strings.Fields(userText(m)), " "), 60),
				TimeCreated: m.TimeCreated, Tools: map[string]int{}, Files: []string{}, Shell: []string{},
				EndIndex: i,
			}
			out.Turns = append(out.Turns, t)
			cur = &out.Turns[len(out.Turns)-1]
			continue
		}
		if m.Role != "assistant" || cur == nil {
			continue
		}

		size := contextOf(m)
		step := TimelineStep{Index: i, ID: m.ID, Turn: turn, Context: size, Output: callTokens(m).Output, Tools: []string{}}
		seen := map[string]bool{}
		lastText := ""
		for _, p := range decodeParts(m.Parts) {
			switch p.Type {
			case "tool":
				name := p.toolName()
				if name == "" {
					continue
				}
				if !seen[name] {
					seen[name] = true
					step.Tools = append(step.Tools, name)
				}
				cur.Tools[name]++
				out.Totals.ToolCalls++
				out.Totals.ToolOutputBytes += int64(p.outputBytes())
				var in toolInputJSON
				_ = json.Unmarshal(p.State.Input, &in)
				switch name {
				case "edit", "write", "edit_file", "write_file":
					path := in.FilePath
					if path == "" {
						path = in.Path
					}
					if path == "" {
						path = in.PathCap
					}
					if path != "" {
						cur.Files = appendUnique(cur.Files, path)
					}
				case "shell", "run_command":
					cmd := in.Command
					if cmd == "" {
						cmd = in.CommandLine
					}
					if len(cur.Shell) < 3 && cmd != "" {
						line := strings.TrimSpace(strings.Split(cmd, "\n")[0])
						if line != "" {
							cur.Shell = append(cur.Shell, truncateRunes(line, 60))
						}
					}
				}
			case "patch":
				for _, f := range p.Files {
					cur.Files = appendUnique(cur.Files, f)
				}
			case "text":
				if strings.TrimSpace(p.Text) != "" {
					lastText = p.Text
				}
			}
		}

		cur.Steps++
		cur.EndIndex = i
		cur.Context = size
		if lastText != "" {
			cur.Answer = truncateRunes(strings.Join(strings.Fields(lastText), " "), 120)
			cur.AnswerID = m.ID
		}
		if size > out.Totals.PeakContext {
			out.Totals.PeakContext = size
		}
		out.Steps = append(out.Steps, step)
	}
	out.Totals.Turns = len(out.Turns)
	out.Totals.Steps = len(out.Steps)
}

func (s *Store) timelineBill(ctx context.Context, sessionID string, v2 bool, totals *TimelineTotals) error {
	q := `SELECT cost, tokens_input, tokens_cache_read, tokens_cache_write
	      FROM session_v2 WHERE id = ?`
	if !v2 {
		q = `SELECT cost, tokens_input, tokens_cache_read, tokens_cache_write
		     FROM session WHERE id = ?`
	}
	var cost sql.NullFloat64
	var in, read, write sql.NullInt64
	if err := s.db.QueryRowContext(ctx, q, sessionID).Scan(&cost, &in, &read, &write); err != nil {
		return err
	}
	totals.Cost = cost.Float64
	totals.BilledTokens = in.Int64 + read.Int64 + write.Int64
	return nil
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
