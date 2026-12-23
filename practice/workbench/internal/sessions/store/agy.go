package store

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	SourceOpenCode = "opencode"
	SourceAgy      = "agy"
)

// ErrReadOnly is returned when attempting to modify or delete a read-only
// session (such as an Antigravity CLI transcript).
var ErrReadOnly = errors.New("read-only session")

type agySource struct {
	dir   string
	mu    sync.RWMutex
	cache map[string]*agyCached
}

type agyCached struct {
	mtime int64
	size  int64
	data  *agyParsed
}

type agyParsed struct {
	session  Session
	messages []Message
	calls    []agyCall
}

type agyCall struct {
	timeCreated int64
	input       int64
	output      int64
	cacheRead   int64
}

type agyEvent struct {
	StepIndex       int           `json:"step_index"`
	Source          string        `json:"source"`
	Type            string        `json:"type"`
	Status          string        `json:"status"`
	CreatedAt       string        `json:"created_at"`
	Content         string        `json:"content"`
	Model           string        `json:"model"`
	Thinking        string        `json:"thinking"`
	InputTokens     int64         `json:"input_tokens"`
	CacheReadTokens int64         `json:"cache_read_tokens"`
	OutputTokens    int64         `json:"output_tokens"`
	ToolCalls       []agyToolCall `json:"tool_calls"`
	ExitCode        *int          `json:"exit_code"`
	Error           string        `json:"error"`
}

type agyToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

func newAgySource(dir string) *agySource {
	return &agySource{
		dir:   dir,
		cache: make(map[string]*agyCached),
	}
}

func (a *agySource) transcriptPath(cid string) string {
	if cid == "" || strings.ContainsAny(cid, `/\`) || cid == "." || cid == ".." {
		return ""
	}
	return filepath.Join(a.dir, cid, ".system_generated", "logs", "transcript.jsonl")
}

func (a *agySource) has(cid string) bool {
	p := a.transcriptPath(cid)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func (a *agySource) load(cid string) (*agyParsed, error) {
	p := a.transcriptPath(cid)
	if p == "" {
		return nil, ErrNotFound
	}
	info, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("stat agy transcript %s: %w", cid, err)
	}
	if info.IsDir() {
		return nil, ErrNotFound
	}
	mtime := info.ModTime().UnixNano()
	size := info.Size()

	a.mu.RLock()
	if hit, ok := a.cache[cid]; ok && hit.mtime == mtime && hit.size == size {
		a.mu.RUnlock()
		return hit.data, nil
	}
	a.mu.RUnlock()

	parsed, err := parseAgyTranscript(cid, p, info.ModTime().UnixMilli())
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	a.cache[cid] = &agyCached{mtime: mtime, size: size, data: parsed}
	a.mu.Unlock()
	return parsed, nil
}

func (a *agySource) loadAll() ([]*agyParsed, error) {
	entries, err := os.ReadDir(a.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read agy brain dir %s: %w", a.dir, err)
	}
	out := make([]*agyParsed, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		parsed, err := a.load(ent.Name())
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, parsed)
	}
	return out, nil
}

var (
	reUserRequest  = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	reMetaBlock    = regexp.MustCompile(`(?s)<ADDITIONAL_METADATA>.*?</ADDITIONAL_METADATA>`)
	reSettingsBlk  = regexp.MustCompile(`(?s)<USER_SETTINGS_CHANGE>.*?</USER_SETTINGS_CHANGE>`)
)

func cleanAgyUserText(raw string) string {
	if m := reUserRequest.FindStringSubmatch(raw); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	s := reMetaBlock.ReplaceAllString(raw, "")
	s = reSettingsBlk.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func parseAgyTimeMilli(ts string) int64 {
	if ts == "" {
		return 0
	}
	if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func cleanAgyArgs(args map[string]any) map[string]any {
	if len(args) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		s, ok := v.(string)
		if !ok {
			out[k] = v
			continue
		}
		var decoded any
		if json.Unmarshal([]byte(s), &decoded) == nil {
			out[k] = decoded
		} else {
			out[k] = s
		}
	}
	return out
}

func parseAgyTranscript(cid, path string, fallbackMilli int64) (*agyParsed, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open agy transcript %s: %w", cid, err)
	}
	defer f.Close()

	var events []agyEvent
	reader := bufio.NewReaderSize(f, 64*1024)
	for {
		line, rerr := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var ev agyEvent
			if json.Unmarshal(trimmed, &ev) == nil && ev.Type != "" {
				events = append(events, ev)
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("read agy transcript %s: %w", cid, rerr)
		}
	}

	sess := Session{
		ID:         cid,
		Source:     SourceAgy,
		Agent:      "agy",
		ProviderID: "antigravity",
	}
	messages := make([]Message, 0, len(events))
	calls := make([]agyCall, 0)

	for i := 0; i < len(events); i++ {
		ev := events[i]
		ts := parseAgyTimeMilli(ev.CreatedAt)
		if ts > 0 {
			if sess.TimeCreated == 0 || ts < sess.TimeCreated {
				sess.TimeCreated = ts
			}
			if ts > sess.TimeUpdated {
				sess.TimeUpdated = ts
			}
		}

		switch ev.Type {
		case "USER_INPUT":
			text := cleanAgyUserText(ev.Content)
			if sess.Title == "" && text != "" {
				sess.Title = truncateRunes(strings.Join(strings.Fields(text), " "), 80)
			}
			data, _ := json.Marshal(map[string]any{"text": text})
			part, _ := json.Marshal(map[string]any{"type": "text", "text": text})
			messages = append(messages, Message{
				ID:          fmt.Sprintf("step_%d", ev.StepIndex),
				Role:        "user",
				TimeCreated: ts,
				Data:        data,
				Parts:       []json.RawMessage{part},
			})

		case "PLANNER_RESPONSE":
			if ev.Model != "" {
				sess.ModelID = ev.Model
			}
			sess.TokensInput += ev.InputTokens
			sess.TokensOutput += ev.OutputTokens
			sess.TokensCacheRead += ev.CacheReadTokens
			calls = append(calls, agyCall{
				timeCreated: ts,
				input:       ev.InputTokens,
				output:      ev.OutputTokens,
				cacheRead:   ev.CacheReadTokens,
			})

			parts := make([]json.RawMessage, 0, len(ev.ToolCalls)+2)
			if strings.TrimSpace(ev.Thinking) != "" {
				p, _ := json.Marshal(map[string]any{"type": "reasoning", "text": ev.Thinking})
				parts = append(parts, p)
			}
			// Pair each tool call with the immediately following GENERIC event.
			for _, tc := range ev.ToolCalls {
				status := "running"
				output := ""
				if i+1 < len(events) && events[i+1].Type == "GENERIC" {
					i++
					g := events[i]
					if gts := parseAgyTimeMilli(g.CreatedAt); gts > sess.TimeUpdated {
						sess.TimeUpdated = gts
					}
					if strings.EqualFold(g.Status, "ERROR") || g.Error != "" || (g.ExitCode != nil && *g.ExitCode != 0) {
						status = "error"
					} else {
						status = "completed"
					}
					output = g.Content
					if output == "" && g.Error != "" {
						output = g.Error
					}
				}
				state := map[string]any{
					"status": status,
					"input":  cleanAgyArgs(tc.Args),
					"output": output,
				}
				p, _ := json.Marshal(map[string]any{
					"type":  "tool",
					"name":  tc.Name,
					"state": state,
				})
				parts = append(parts, p)
			}
			if strings.TrimSpace(ev.Content) != "" {
				p, _ := json.Marshal(map[string]any{"type": "text", "text": ev.Content})
				parts = append(parts, p)
			}

			finish := "stop"
			if len(ev.ToolCalls) > 0 {
				finish = "tool-calls"
			}
			data, _ := json.Marshal(map[string]any{
				"modelID": ev.Model,
				"finish":  finish,
				"tokens": map[string]any{
					"input":     ev.InputTokens,
					"output":    ev.OutputTokens,
					"reasoning": 0,
					"cache": map[string]any{
						"read":  ev.CacheReadTokens,
						"write": 0,
					},
				},
			})
			messages = append(messages, Message{
				ID:          fmt.Sprintf("step_%d", ev.StepIndex),
				Role:        "assistant",
				TimeCreated: ts,
				Data:        data,
				Parts:       parts,
			})
		}
	}

	if sess.Title == "" {
		sess.Title = "(empty)"
	}
	if sess.TimeCreated == 0 {
		sess.TimeCreated = fallbackMilli
	}
	if sess.TimeUpdated == 0 {
		sess.TimeUpdated = fallbackMilli
	}
	sess.MessageCount = int64(len(messages))

	return &agyParsed{
		session:  sess,
		messages: messages,
		calls:    calls,
	}, nil
}

func (p *agyParsed) usageFor(scope string, from, to int64) (Usage, bool) {
	if scope == ScopeToday || scope == Scope7d {
		var u Usage
		for _, c := range p.calls {
			if c.timeCreated >= from && c.timeCreated < to {
				u.Calls++
				u.Input += c.input
				u.Output += c.output
				u.CacheRead += c.cacheRead
			}
		}
		if u.Calls == 0 {
			return Usage{}, false
		}
		u.setTotal()
		return u, true
	}
	u := Usage{
		Calls:     int64(len(p.calls)),
		Input:     p.session.TokensInput,
		Output:    p.session.TokensOutput,
		CacheRead: p.session.TokensCacheRead,
	}
	u.setTotal()
	return u, true
}

func (p *agyParsed) contextStats() *ContextStats {
	cs := &ContextStats{
		Tokens: []TokenPoint{}, Types: []TypeStat{}, Tools: []ToolStat{},
		TopParts: []TopPart{}, Compactions: []Compaction{},
	}
	types := map[string]*TypeStat{}
	tools := map[string]*ToolStat{}
	type partRef struct {
		mid   string
		index int
		typ   string
		tool  string
		bytes int64
	}
	var allParts []partRef

	for idx, m := range p.messages {
		if m.Role == "assistant" {
			ct := callTokens(m)
			cs.Tokens = append(cs.Tokens, TokenPoint{
				MessageID: m.ID, Index: idx, TimeCreated: m.TimeCreated,
				Input: ct.Input, Output: ct.Output, Reasoning: ct.Reasoning,
				CacheRead: ct.CacheRead, CacheWrite: ct.CacheWrite,
			})
		}
		for _, raw := range m.Parts {
			var pj partJSON
			if json.Unmarshal(raw, &pj) != nil {
				continue
			}
			b := int64(len(raw))
			ts := types[pj.Type]
			if ts == nil {
				ts = &TypeStat{Type: pj.Type}
				types[pj.Type] = ts
			}
			ts.Count++
			ts.Bytes += b
			toolName := pj.toolName()
			if pj.Type == "tool" {
				tl := tools[toolName]
				if tl == nil {
					tl = &ToolStat{Tool: toolName}
					tools[toolName] = tl
				}
				tl.Count++
				tl.InputBytes += int64(len(pj.State.Input))
				tl.OutputBytes += int64(pj.outputBytes())
			}
			allParts = append(allParts, partRef{
				mid: m.ID, index: idx, typ: pj.Type, tool: toolName, bytes: b,
			})
		}
	}

	for _, ts := range types {
		cs.Types = append(cs.Types, *ts)
	}
	sort.Slice(cs.Types, func(i, j int) bool { return cs.Types[i].Bytes > cs.Types[j].Bytes })

	for _, tl := range tools {
		cs.Tools = append(cs.Tools, *tl)
	}
	sort.Slice(cs.Tools, func(i, j int) bool {
		return cs.Tools[i].InputBytes+cs.Tools[i].OutputBytes > cs.Tools[j].InputBytes+cs.Tools[j].OutputBytes
	})

	sort.Slice(allParts, func(i, j int) bool { return allParts[i].bytes > allParts[j].bytes })
	if len(allParts) > topPartsLimit {
		allParts = allParts[:topPartsLimit]
	}
	for _, ref := range allParts {
		cs.TopParts = append(cs.TopParts, TopPart{
			MessageID: ref.mid, Index: ref.index, Type: ref.typ, Tool: ref.tool, Bytes: ref.bytes,
		})
	}
	return cs
}

func (p *agyParsed) memoryEvents() []MemoryEvent {
	out := []MemoryEvent{}
	for idx, m := range p.messages {
		if m.Role != "assistant" {
			continue
		}
		for _, raw := range m.Parts {
			call, ok := parseV2ToolCallPart(raw)
			if !ok {
				continue
			}
			if ev, ok := eventFromCall(call, idx, 0); ok {
				out = append(out, ev)
			}
		}
	}
	return out
}
