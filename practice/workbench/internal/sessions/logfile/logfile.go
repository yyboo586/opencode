// Package logfile parses opencode's system-prompt records written by plugins,
// from two sources:
//
//   - v1: logfmt lines in the log directory's *.log files (rotated
//     YYYY-MM-DDTHHMMSS.log archives plus the active opencode.log) carrying a
//     "sessionID=ses_" attribute (no dot — opencode's own lines use
//     session.id=). Note: opencode 1.18.x drops the service= tag from app.log
//     entries, so the plugin name never appears in the file and cannot be used
//     for matching.
//   - v2: JSONL lines in <log dir>/system-prompt/YYYY-MM-DD.jsonl written by
//     the ported plugin (v2 has no app.log equivalent, so the sink is a file).
//
// A Reader parses each file incrementally from the last complete-line offset:
// archives are parsed once, the active log only grows by its new tail. Records
// from all files are merged in file-name order, then stably sorted by
// timestamp so cross-source records (e.g. a v1 log line and a v2 JSONL line of
// the same session) pair chronologically; indexes are global in that order.
package logfile

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Record is one LLM request's system-prompt entry. Index is the record's
// position in the merged cross-source order, used by the lazy full-text
// endpoint. Kind classifies the request: "main" for the agent loop, "title"
// for the thread-title generator (an auxiliary call that never produces a
// message), and — v2-only — "compaction"/"generate" for those auxiliary
// requests. Prompt text is not included here; fetch it via Prompt.
type Record struct {
	Index      int    `json:"index"`
	Time       string `json:"time"`
	SessionID  string `json:"session_id"`
	ProviderID string `json:"provider_id"`
	ModelID    string `json:"model_id"`
	Kind       string `json:"kind"`
	Bytes      int    `json:"bytes"`
}

type fileState struct {
	parsed int64    // offset of the first byte not yet parsed (complete-line boundary)
	recs   []Record // this file's records (file-local order; renumbered on merge)
	texts  []string // prompt full text, i-th matches recs[i]
	jsonl  bool     // true for v2 system-prompt JSONL files
}

// Reader reads system-prompt records from a log directory, caching parsed
// state per file (size-guarded: a smaller file means rotation/truncation and
// triggers a full re-parse of it).
type Reader struct {
	dir   string
	mu    sync.Mutex
	files map[string]*fileState
}

// OpenDir returns a Reader for the log directory at path (nothing is read
// until used, so a missing directory surfaces as an error on every call).
func OpenDir(dir string) *Reader { return &Reader{dir: dir, files: map[string]*fileState{}} }

var unescape = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\"`, `"`)

// source is one file to parse: a v1 logfmt log or a v2 system-prompt JSONL.
type source struct {
	key   string // merge key: base name, or "system-prompt/<name>" for JSONL
	path  string
	jsonl bool
}

// sources lists the files to parse: *.log in the log dir plus
// system-prompt/*.jsonl in the v2 plugin sink subdirectory (a missing sink
// dir is normal on v1-only setups and is skipped silently). Keys are sorted
// for a deterministic pre-sort merge order.
func (r *Reader) sources() ([]source, error) {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return nil, fmt.Errorf("read log: %w", err)
	}
	var out []source
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".log") {
			out = append(out, source{key: e.Name(), path: filepath.Join(r.dir, e.Name())})
		}
	}
	sub := filepath.Join(r.dir, "system-prompt")
	entries, err = os.ReadDir(sub)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read log: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
			out = append(out, source{
				key:   "system-prompt/" + e.Name(),
				path:  filepath.Join(sub, e.Name()),
				jsonl: true,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out, nil
}

// records returns every plugin record (with prompt texts) in merged
// cross-source order, re-parsing only new tails since the last call.
func (r *Reader) records(ctx context.Context) ([]Record, []string, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	srcs, err := r.sources()
	if err != nil {
		return nil, nil, err
	}

	type entry struct {
		rec  Record
		text string
		key  int64
	}
	var merged []entry
	for _, src := range srcs {
		info, err := os.Stat(src.path)
		if err != nil {
			return nil, nil, fmt.Errorf("read log: %w", err)
		}
		st := r.files[src.key]
		if st == nil || info.Size() < st.parsed {
			st = &fileState{jsonl: src.jsonl} // new file, or rotated/truncated: parse from scratch
		}
		if info.Size() > st.parsed {
			if err := st.parseFrom(src.path); err != nil {
				return nil, nil, err
			}
		}
		r.files[src.key] = st
		for i, rec := range st.recs {
			merged = append(merged, entry{rec: rec, text: st.texts[i], key: timeKey(rec.Time)})
		}
	}

	// Stable time order: v1 logs and the v2 JSONL sink are separate files, so
	// file-name order alone would interleave one session's records wrongly.
	// Keys are precomputed; equal keys fall back to source-file order.
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].key < merged[j].key })

	all := make([]Record, len(merged))
	texts := make([]string, len(merged))
	for i, e := range merged {
		e.rec.Index = i
		all[i] = e.rec
		texts[i] = e.text
	}
	return all, texts, nil
}

// timeKey orders records by their RFC3339Nano timestamp. Unparseable or empty
// times — and any timestamp beyond UnixNano's range (year > 2262) — sort last
// so they never reorder real records.
func timeKey(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() > 2262 {
		return math.MaxInt64
	}
	return t.UnixNano()
}

// parseFrom reads the file from its parsed offset, appending records for
// complete lines only; a trailing line without \n (still being written) is
// left unparsed for the next call. Lines are parsed as v1 logfmt, or as v2
// JSONL when the state was created for a system-prompt sink file. parsed
// advances to the tail boundary.
func (st *fileState) parseFrom(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("read log: %w", err)
	}
	defer f.Close()
	if _, err := f.Seek(st.parsed, io.SeekStart); err != nil {
		return fmt.Errorf("read log: %w", err)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return fmt.Errorf("read log: %w", err)
	}
	cut := len(raw)
	if cut > 0 && raw[cut-1] != '\n' {
		if i := strings.LastIndexByte(string(raw), '\n'); i >= 0 {
			cut = i + 1
		} else {
			cut = 0
		}
	}
	parse := parseLine
	if st.jsonl {
		parse = parseJSONLine
	}
	for _, line := range strings.Split(string(raw[:cut]), "\n") {
		rec, text, ok := parse(line)
		if !ok {
			continue
		}
		rec.Index = len(st.recs)
		st.recs = append(st.recs, rec)
		st.texts = append(st.texts, text)
	}
	st.parsed += int64(cut)
	return nil
}

// parseLine extracts one plugin record from a log line; lines without the
// plugin markers yield ok=false.
func parseLine(line string) (rec Record, prompt string, ok bool) {
	j := strings.LastIndex(line, " sessionID=")
	if j < 0 {
		return rec, "", false
	}
	start := strings.Index(line, `message="`)
	if start < 0 || start > j {
		return rec, "", false
	}
	fields := strings.Fields(line[j+1:])
	if len(fields) == 0 {
		return rec, "", false
	}
	rec = Record{SessionID: strings.TrimPrefix(fields[0], "sessionID=")}
	for _, f := range fields[1:] {
		switch {
		case strings.HasPrefix(f, "providerID="):
			rec.ProviderID = f[len("providerID="):]
		case strings.HasPrefix(f, "modelID="):
			rec.ModelID = f[len("modelID="):]
		}
	}
	rec.Time = lineAttr(line, "timestamp=")
	// message value = between message=" and the closing quote right
	// before " sessionID="; unescape logfmt escapes.
	prompt = unescape.Replace(line[start+len(`message="`) : j])
	prompt = strings.TrimSuffix(prompt, `"`)
	rec.Bytes = len(prompt)
	rec.Kind = classify(prompt)
	return rec, prompt, true
}

// parseJSONLine extracts one record from a v2 system-prompt JSONL line
// (system-prompt/YYYY-MM-DD.jsonl). Lines that are not JSON, carry no
// session_id, or carry no message are ignored.
func parseJSONLine(line string) (rec Record, prompt string, ok bool) {
	var in struct {
		Time       string `json:"time"`
		SessionID  string `json:"session_id"`
		ProviderID string `json:"provider_id"`
		ModelID    string `json:"model_id"`
		Kind       string `json:"kind"`
		Message    string `json:"message"`
	}
	if err := json.Unmarshal([]byte(line), &in); err != nil {
		return rec, "", false
	}
	if in.SessionID == "" || in.Message == "" {
		return rec, "", false
	}
	rec = Record{
		Time:       in.Time,
		SessionID:  in.SessionID,
		ProviderID: in.ProviderID,
		ModelID:    in.ModelID,
		Kind:       viewerKind(in.Kind),
		Bytes:      len(in.Message),
	}
	return rec, in.Message, true
}

// viewerKind maps v2 request kinds onto the viewer's classification: only the
// agent loop ("context") pairs with assistant messages, as "main". title,
// compaction, and generate keep their own labels — they are intentionally
// excluded from pairing (a compaction summary does produce a message, but its
// prompt entry is not surfaced). Unknown or future kinds are kept as-is, which
// also keeps them out of pairing (fail-closed).
func viewerKind(kind string) string {
	if kind == "context" {
		return "main"
	}
	return kind
}

// classify labels auxiliary requests by their prompt signature; the thread
// title generator is the only known one.
func classify(prompt string) string {
	if strings.HasPrefix(strings.TrimSpace(prompt), "You are a title generator") {
		return "title"
	}
	return "main"
}

func lineAttr(line, key string) string {
	i := strings.Index(line, key)
	if i < 0 {
		return ""
	}
	fields := strings.Fields(line[i+len(key):])
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// Records returns all records for one session in merged cross-source order
// (chronological; see records). Unknown session yields empty non-nil slice.
func (r *Reader) Records(ctx context.Context, sessionID string) ([]Record, error) {
	all, _, err := r.records(ctx)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	for _, rec := range all {
		if rec.SessionID == sessionID {
			out = append(out, rec)
		}
	}
	return out, nil
}

// Prompt returns the full system-prompt text of the record at merged index
// i. Out of range or a record belonging to another session → error, wrapped
// ErrNotFound.
var ErrNotFound = fmt.Errorf("log record not found")

func (r *Reader) Prompt(ctx context.Context, sessionID string, index int) (string, error) {
	all, prompts, err := r.records(ctx)
	if err != nil {
		return "", err
	}
	if index < 0 || index >= len(all) || all[index].SessionID != sessionID {
		return "", fmt.Errorf("%w: index %d", ErrNotFound, index)
	}
	return prompts[index], nil
}

// Segment is one classified chunk of a system prompt. Chunks tile the whole
// prompt in order; concatenating all Text reproduces the prompt.
type Segment struct {
	Label string `json:"label"`
	Bytes int    `json:"bytes"`
	Text  string `json:"text"`
}

var reInstructions = regexp.MustCompile(`Instructions from: ([^\n]+)`)

// Segments classifies a system prompt by opencode's injection markers:
// the provider base prompt (everything before the first marker), the
// environment block ("Here is some useful information… <env>"), each
// instruction file ("Instructions from: <path>", global ones living under
// ~/.config/opencode), the skills list (<available_skills>), and trailing
// others. Marker-free prompts come back as one unlabeled chunk.
func Segments(prompt string) []Segment {
	type mark struct {
		pos   int
		label string
	}
	var marks []mark
	if i := strings.Index(prompt, "Here is some useful information about the environment"); i >= 0 {
		marks = append(marks, mark{i, "环境信息（工作目录/平台/日期）"})
	}
	home, _ := os.UserHomeDir()
	globalPrefix := filepath.Join(home, ".config", "opencode") + string(os.PathSeparator)
	for _, m := range reInstructions.FindAllStringSubmatchIndex(prompt, -1) {
		path := prompt[m[2]:m[3]]
		kind := "项目"
		if strings.HasPrefix(path, globalPrefix) {
			kind = "全局"
		}
		marks = append(marks, mark{m[0], fmt.Sprintf("指令（%s）: %s", kind, path)})
	}
	if i := strings.Index(prompt, "<available_skills>"); i >= 0 {
		marks = append(marks, mark{i, "技能列表"})
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i].pos < marks[j].pos })

	var out []Segment
	appendSeg := func(label, text string) {
		out = append(out, Segment{Label: label, Bytes: len(text), Text: text})
	}
	if len(marks) == 0 {
		appendSeg("系统提示", prompt)
		return out
	}
	if marks[0].pos > 0 {
		appendSeg("基础提示（provider 模板）", prompt[:marks[0].pos])
	}
	for i, m := range marks {
		end := len(prompt)
		if i+1 < len(marks) {
			end = marks[i+1].pos
		}
		appendSeg(m.label, prompt[m.pos:end])
	}
	return out
}
