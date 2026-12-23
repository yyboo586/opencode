package logfile_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"workbench/internal/sessions/logfile"
)

// fixture lines: a plugin record, opencode's own session.id noise line, a
// record with logfmt escapes, and a non-log line.
const fixture = `timestamp=2026-09-15T03:20:21.144Z level=INFO run=64113ff4 message="\nYou are a title generator. You output ONLY a thread title." sessionID=ses_a providerID=p1 modelID=m1
timestamp=2026-09-15T03:30:00.000Z level=INFO run=x message=evaluated permission=bash session.id=ses_noise action=allow
timestamp=2026-09-15T03:52:44.720Z level=INFO run=11f9291c message="line1\nline2 with \"quotes\" and C:\\path and literal \\n" sessionID=ses_b providerID=p2 modelID=m2
this line is not logfmt at all
`

func TestSegments_ClassifiesByInjectionMarkers(t *testing.T) {
	home, _ := os.UserHomeDir()
	prompt := "You are opencode, an interactive CLI tool." +
		"Here is some useful information about the environment you are running in:\n<env>\n  Working directory: /w\n</env>\n" +
		"Instructions from: " + home + "/.config/opencode/AGENTS.md\nglobal rules body\n" +
		"Instructions from: /mnt/d/platform/Deployment/AGENTS.md\nproject rules body\n" +
		"<available_skills>\n  <skill>demo</skill>\n</available_skills>"

	segs := logfile.Segments(prompt)
	labels := make([]string, len(segs))
	var sb strings.Builder
	for i, s := range segs {
		labels[i] = s.Label
		sb.WriteString(s.Text)
		if s.Bytes != len(s.Text) {
			t.Fatalf("seg %d bytes = %d, want len(text) %d", i, s.Bytes, len(s.Text))
		}
	}
	want := []string{
		"基础提示（provider 模板）",
		"环境信息（工作目录/平台/日期）",
		"指令（全局）: " + home + "/.config/opencode/AGENTS.md",
		"指令（项目）: /mnt/d/platform/Deployment/AGENTS.md",
		"技能列表",
	}
	if !reflect.DeepEqual(labels, want) {
		t.Fatalf("labels = %#v, want %#v", labels, want)
	}
	if sb.String() != prompt {
		t.Fatal("segments 拼接必须还原全文（无缝分块）")
	}
}

func TestSegments_MarkerFreePrompt_ReturnsSingleChunk(t *testing.T) {
	prompt := "You are a title generator. You output ONLY a thread title."

	segs := logfile.Segments(prompt)
	if len(segs) != 1 || segs[0].Label != "系统提示" || segs[0].Text != prompt {
		t.Fatalf("segs = %+v, want 单段「系统提示」", segs)
	}
}

func TestSegments_CrossBoundaryInstructionOrder(t *testing.T) {
	// 指令文件出现在环境块之前时按位置排序，label 跟随内容
	prompt := "Instructions from: /x/AGENTS.md\nbody\nHere is some useful information about the environment:\n<env>wd</env>"

	segs := logfile.Segments(prompt)
	if len(segs) != 2 || segs[0].Label != "指令（项目）: /x/AGENTS.md" ||
		segs[1].Label != "环境信息（工作目录/平台/日期）" {
		t.Fatalf("segs labels = %#v, want 指令在前、环境在后", segs)
	}
}

// writeDir writes files (name → content) into a temp dir for OpenDir.
func writeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func openFixture(t *testing.T) *logfile.Reader {
	t.Helper()
	return logfile.OpenDir(writeDir(t, map[string]string{"opencode.log": fixture}))
}

func TestRecords_FiltersPluginLinesAndParsesFields(t *testing.T) {
	r := openFixture(t)

	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("ses_a records = %d, want 1（session.id= 带点的噪音行必须被排除）", len(recs))
	}
	// 插件把 system 数组每段前拼 \n 再 join，还原后 prompt 以换行开头 → Bytes = 1 + 正文
	want := logfile.Record{
		Index: 0, Time: "2026-09-15T03:20:21.144Z", SessionID: "ses_a",
		ProviderID: "p1", ModelID: "m1", Kind: "title",
		Bytes: 1 + len("You are a title generator. You output ONLY a thread title."),
	}
	if recs[0] != want {
		t.Fatalf("rec = %+v, want %+v", recs[0], want)
	}
}

func TestRecords_FileOrderIndexAndUnescape(t *testing.T) {
	r := openFixture(t)
	ctx := context.Background()

	all, err := r.Records(ctx, "ses_b")
	if err != nil || len(all) != 1 {
		t.Fatalf("ses_b records = %v err=%v, want 1 条", all, err)
	}
	if all[0].Index != 1 { // 时间序：ses_a@03:20 在 ses_b@03:52 前，全局 index 连续
		t.Fatalf("index = %d, want 1（跨来源时间序）", all[0].Index)
	}
	prompt, err := r.Prompt(ctx, "ses_b", all[0].Index)
	if err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	want := "line1\nline2 with \"quotes\" and C:\\path and literal \\n"
	if prompt != want {
		t.Fatalf("prompt = %q, want %q（\\n 还原为换行、\\\" 还原引号、\\\\ 还原反斜杠、字面 \\n 保留）", prompt, want)
	}
}

func TestRecords_UnknownSession_ReturnsEmptyNonNil(t *testing.T) {
	r := openFixture(t)

	recs, err := r.Records(context.Background(), "ses_none")
	if err != nil || recs == nil || len(recs) != 0 {
		t.Fatalf("recs = %#v err = %v, want empty non-nil", recs, err)
	}
}

func TestPrompt_UnknownSessionOrIndex_ReturnsErrNotFound(t *testing.T) {
	r := openFixture(t)
	ctx := context.Background()

	cases := []struct {
		name    string
		session string
		index   int
	}{
		{"越界 index", "ses_a", 99},
		{"负 index", "ses_a", -1},
		{"跨 session 取 index", "ses_b", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := r.Prompt(ctx, c.session, c.index)
			if !errors.Is(err, logfile.ErrNotFound) {
				t.Fatalf("err = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestRecords_MissingFile_ReturnsError(t *testing.T) {
	r := logfile.OpenDir(filepath.Join(t.TempDir(), "nope"))

	_, err := r.Records(context.Background(), "ses_a")
	if err == nil || !strings.Contains(err.Error(), "read log") {
		t.Fatalf("err = %v, want read log 错误（目录缺失不得静默）", err)
	}
}

// recLine builds one plugin record line (with a logfmt-escaped message) for
// the multi-file fixtures below.
func recLine(time, session string) string {
	return `timestamp=` + time + ` level=INFO run=x message="body of ` + time + `" sessionID=` + session + ` providerID=p modelID=m` + "\n"
}

// jsonlLine builds one v2 system-prompt-logger JSONL record line.
func jsonlLine(t *testing.T, time, session, provider, model, kind, message string) string {
	t.Helper()
	b, err := json.Marshal(struct {
		Time       string `json:"time"`
		SessionID  string `json:"session_id"`
		ProviderID string `json:"provider_id"`
		ModelID    string `json:"model_id"`
		Kind       string `json:"kind"`
		Message    string `json:"message"`
	}{time, session, provider, model, kind, message})
	if err != nil {
		t.Fatalf("marshal jsonl line: %v", err)
	}
	return string(b) + "\n"
}

// writeJSONL writes content to the v2 plugin sink dir/system-prompt/<name>.
func writeJSONL(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, "system-prompt", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir system-prompt: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestRecords_JSONL_ParsesFieldsAndKindMapping(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		time, kind, message, wantKind string
	}{
		{"2026-09-28T01:00:00.000Z", "context", "base\nwith \"quotes\"", "main"},
		{"2026-09-28T01:01:00.000Z", "title", "You are a title generator.", "title"},
		{"2026-09-28T01:02:00.000Z", "compaction", "checkpoint summary", "compaction"},
		{"2026-09-28T01:03:00.000Z", "generate", "transient request", "generate"},
	}
	var content strings.Builder
	for _, c := range cases {
		content.WriteString(jsonlLine(t, c.time, "ses_j", "p1", "m1", c.kind, c.message))
	}
	writeJSONL(t, dir, "2026-09-28.jsonl", content.String())

	r := logfile.OpenDir(dir)
	ctx := context.Background()
	recs, err := r.Records(ctx, "ses_j")
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(recs) != len(cases) {
		t.Fatalf("records = %d, want %d", len(recs), len(cases))
	}
	for i, c := range cases {
		want := logfile.Record{
			Index: i, Time: c.time, SessionID: "ses_j",
			ProviderID: "p1", ModelID: "m1", Kind: c.wantKind, Bytes: len(c.message),
		}
		if recs[i] != want {
			t.Errorf("rec[%d] = %+v, want %+v", i, recs[i], want)
		}
		prompt, err := r.Prompt(ctx, "ses_j", i)
		if err != nil || prompt != c.message {
			t.Errorf("Prompt(%d) = %q err=%v, want %q", i, prompt, err, c.message)
		}
	}
}

func TestRecords_JSONL_SkipsMalformedAndUnkeyedLines(t *testing.T) {
	dir := t.TempDir()
	// "second valid" 用字面 JSON 行书写：线上格式契约不依赖本测试的构造 helper。
	content := jsonlLine(t, "2026-09-28T01:00:00.000Z", "ses_a", "p", "m", "context", "valid body") +
		"not json at all\n" +
		`{"kind":"context","message":"missing session"}` + "\n" +
		`{"session_id":"ses_a","message":""}` + "\n" +
		`{"time":"2026-09-28T01:02:00.000Z","session_id":"ses_a","provider_id":"p","model_id":"m","kind":"context","message":"second valid"}` + "\n"
	writeJSONL(t, dir, "2026-09-28.jsonl", content)

	r := logfile.OpenDir(dir)
	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2（坏行/无 session/空 message 必须跳过）: %+v", len(recs), recs)
	}
	if recs[0].Bytes != len("valid body") || recs[1].Bytes != len("second valid") {
		t.Fatalf("bytes = %d,%d, want 有效行正文长度", recs[0].Bytes, recs[1].Bytes)
	}
	// 无 session_id 的行若被收录（SessionID=""），按空 session 查询应能看到它：
	// 该断言让「缺 session 必须跳过」具备反证力。
	if empty, err := r.Records(context.Background(), ""); err != nil || len(empty) != 0 {
		t.Fatalf("Records(\"\") = %+v err=%v, want 空（无 session_id 行不得收录）", empty, err)
	}
}

func TestRecords_MergesLogfmtAndJSONLByTime(t *testing.T) {
	dir := writeDir(t, map[string]string{
		"opencode.log": recLine("2026-09-28T01:00:00.000Z", "ses_a") +
			recLine("2026-09-28T01:02:00.000Z", "ses_a"),
	})
	writeJSONL(t, dir, "2026-09-28.jsonl",
		jsonlLine(t, "2026-09-28T01:01:00.000Z", "ses_a", "p", "m", "context", "jsonl middle"))

	r := logfile.OpenDir(dir)
	ctx := context.Background()
	recs, err := r.Records(ctx, "ses_a")
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	times := []string{}
	for _, rec := range recs {
		times = append(times, rec.Time)
	}
	want := []string{"2026-09-28T01:00:00.000Z", "2026-09-28T01:01:00.000Z", "2026-09-28T01:02:00.000Z"}
	if !reflect.DeepEqual(times, want) {
		t.Fatalf("times = %#v, want 跨来源按时间合并：%#v", times, want)
	}
	if recs[1].Index != 1 || recs[1].ProviderID != "p" {
		t.Fatalf("recs[1] = %+v, want 中间位 JSONL 记录", recs[1])
	}
	prompt, err := r.Prompt(ctx, "ses_a", 1)
	if err != nil || prompt != "jsonl middle" {
		t.Fatalf("Prompt(1) = %q err=%v, want JSONL 正文（index 指向合并后正确文本）", prompt, err)
	}
}

func TestRecords_JSONL_IncrementalAppendAndTruncate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "system-prompt", "2026-09-28.jsonl")
	writeJSONL(t, dir, "2026-09-28.jsonl",
		jsonlLine(t, "2026-09-28T01:00:00.000Z", "ses_a", "p", "m", "context", "first"))
	r := logfile.OpenDir(dir)
	ctx := context.Background()

	if recs, _ := r.Records(ctx, "ses_a"); len(recs) != 1 {
		t.Fatalf("before append: %d records, want 1", len(recs))
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(jsonlLine(t, "2026-09-28T01:01:00.000Z", "ses_a", "p", "m", "context", "second")); err != nil {
		t.Fatal(err)
	}
	f.Close()

	recs, err := r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 2 || recs[0].Index != 0 || recs[1].Index != 1 {
		t.Fatalf("after append: %+v err=%v, want 2 条且旧 index 稳定", recs, err)
	}
	if err := os.WriteFile(path, []byte(
		jsonlLine(t, "2026-09-29T01:00:00.000Z", "ses_a", "p", "m", "context", "rewritten")), 0o644); err != nil {
		t.Fatal(err)
	}

	recs, err = r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 1 || recs[0].Time != "2026-09-29T01:00:00.000Z" {
		t.Fatalf("after truncate: %+v err=%v, want 仅新内容（截断重置状态）", recs, err)
	}
}

func TestRecords_JSONL_HalfLine_CompletesOnAppend(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "system-prompt", "2026-09-28.jsonl")
	writeJSONL(t, dir, "2026-09-28.jsonl",
		`{"time":"2026-09-28T01:00:00.000Z","session_id":"ses_a","provider_id":"p","model_id":"m","kind":"context","message":"hel`)
	r := logfile.OpenDir(dir)
	ctx := context.Background()

	if recs, _ := r.Records(ctx, "ses_a"); len(recs) != 0 {
		t.Fatalf("with half line: %d records, want 0（未写完的 JSON 行不得解析）", len(recs))
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`lo"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	recs, err := r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 1 || recs[0].Bytes != len("hello") {
		t.Fatalf("after completion: %+v err=%v, want 1 条完整记录（Bytes=len(hello)）", recs, err)
	}
}

func TestRecords_JSONL_LineWithoutTime_SortsLast(t *testing.T) {
	dir := t.TempDir()
	// 无 time 的行排在有时间记录之后（timeKey 契约），且仍被收录（Bytes/正文可查）。
	writeJSONL(t, dir, "2026-09-28.jsonl",
		`{"session_id":"ses_a","provider_id":"p","model_id":"m","kind":"context","message":"no time"}`+"\n"+
			jsonlLine(t, "2026-09-28T01:00:00.000Z", "ses_a", "p", "m", "context", "with time"))
	r := logfile.OpenDir(dir)

	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil || len(recs) != 2 {
		t.Fatalf("records = %+v err=%v, want 2 条", recs, err)
	}
	if recs[0].Time != "2026-09-28T01:00:00.000Z" || recs[1].Time != "" {
		t.Fatalf("times = %q,%q, want 有时间在前、无时间排最后", recs[0].Time, recs[1].Time)
	}
}

func TestRecords_JSONL_EmptyFile_NoRecordsNoError(t *testing.T) {
	dir := t.TempDir()
	writeJSONL(t, dir, "2026-09-28.jsonl", "")

	r := logfile.OpenDir(dir)
	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil || recs == nil || len(recs) != 0 {
		t.Fatalf("records = %#v err = %v, want empty non-nil（空文件不报错）", recs, err)
	}
}

func TestRecords_EqualTimestamp_LogSourceBeforeJSONL(t *testing.T) {
	// 同一时间戳的并列：稳定排序回落到来源键序（opencode.log < system-prompt/…）。
	dir := writeDir(t, map[string]string{
		"opencode.log": recLine("2026-09-28T01:00:00.000Z", "ses_a"),
	})
	writeJSONL(t, dir, "2026-09-28.jsonl",
		jsonlLine(t, "2026-09-28T01:00:00.000Z", "ses_a", "p2", "m2", "context", "jsonl tie"))

	r := logfile.OpenDir(dir)
	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil || len(recs) != 2 {
		t.Fatalf("records = %+v err=%v, want 2 条", recs, err)
	}
	if recs[0].ProviderID != "p" || recs[1].ProviderID != "p2" {
		t.Fatalf("order = %s,%s, want 等时时 logfmt（p1=p）在前、JSONL（p2）在后", recs[0].ProviderID, recs[1].ProviderID)
	}
}

func TestRecords_Kind_ClassifiesTitleAndMain(t *testing.T) {
	r := openFixture(t)

	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil || len(recs) != 1 {
		t.Fatalf("ses_a records = %v err=%v, want 1 条", recs, err)
	}
	if recs[0].Kind != "title" {
		t.Fatalf("ses_a kind = %q, want title（title generator 辅助请求）", recs[0].Kind)
	}
	main, err := r.Records(context.Background(), "ses_b")
	if err != nil || len(main) != 1 {
		t.Fatalf("ses_b records = %v err=%v, want 1 条", main, err)
	}
	if main[0].Kind != "main" {
		t.Fatalf("ses_b kind = %q, want main", main[0].Kind)
	}
}

func TestRecords_MergesChronologicallyAcrossArchiveFiles(t *testing.T) {
	dir := writeDir(t, map[string]string{
		"2026-09-01T000000.log": recLine("2026-09-01T01:00:00.000Z", "ses_a"),
		"2026-09-02T000000.log": recLine("2026-09-02T01:00:00.000Z", "ses_a"),
		"opencode.log":          recLine("2026-09-03T01:00:00.000Z", "ses_a"),
	})
	r := logfile.OpenDir(dir)

	recs, err := r.Records(context.Background(), "ses_a")
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	times := []string{}
	for _, rec := range recs {
		times = append(times, rec.Time)
	}
	// 文件名序与时间序一致；真正钉死「时间为主键」的是
	// TestRecords_MergesLogfmtAndJSONLByTime（跨来源时间乱序场景）。
	want := []string{"2026-09-01T01:00:00.000Z", "2026-09-02T01:00:00.000Z", "2026-09-03T01:00:00.000Z"}
	if !reflect.DeepEqual(times, want) {
		t.Fatalf("times = %#v, want 按时间升序：%#v", times, want)
	}
	for i, rec := range recs {
		if rec.Index != i {
			t.Fatalf("rec %d index = %d, want 全局连续编号 %d", i, rec.Index, i)
		}
	}
}

func TestRecords_IncrementalAppend_PicksUpNewLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.log")
	if err := os.WriteFile(path, []byte(recLine("2026-09-01T01:00:00.000Z", "ses_a")), 0o644); err != nil {
		t.Fatal(err)
	}
	r := logfile.OpenDir(dir)
	ctx := context.Background()

	if recs, _ := r.Records(ctx, "ses_a"); len(recs) != 1 {
		t.Fatalf("before append: %d records, want 1", len(recs))
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(recLine("2026-09-02T01:00:00.000Z", "ses_a") +
		recLine("2026-09-03T01:00:00.000Z", "ses_b")); err != nil {
		t.Fatal(err)
	}
	f.Close()

	recs, err := r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 2 {
		t.Fatalf("after append: %d records err=%v, want 2（追加被增量拾取，旧记录保留）", len(recs), err)
	}
	if recs[0].Index != 0 || recs[1].Index != 1 {
		t.Fatalf("indexes = %d,%d, want 0,1（旧记录 index 稳定）", recs[0].Index, recs[1].Index)
	}
}

func TestRecords_TruncatedFile_ResetsState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.log")
	if err := os.WriteFile(path, []byte(recLine("2026-09-01T01:00:00.000Z", "ses_a")+
		recLine("2026-09-02T01:00:00.000Z", "ses_a")), 0o644); err != nil {
		t.Fatal(err)
	}
	r := logfile.OpenDir(dir)
	ctx := context.Background()

	if recs, _ := r.Records(ctx, "ses_a"); len(recs) != 2 {
		t.Fatalf("before truncate: %d records, want 2", len(recs))
	}
	if err := os.WriteFile(path, []byte(recLine("2026-09-09T01:00:00.000Z", "ses_a")), 0o644); err != nil {
		t.Fatal(err)
	}

	recs, err := r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 1 {
		t.Fatalf("after truncate: %d records err=%v, want 1（截断/rotate 后不得残留旧记录）", len(recs), err)
	}
	if recs[0].Time != "2026-09-09T01:00:00.000Z" {
		t.Fatalf("time = %s, want 截断后新内容", recs[0].Time)
	}
}

func TestRecords_PartialTailLine_WaitsForCompletion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.log")
	full := recLine("2026-09-01T01:00:00.000Z", "ses_a")
	partial := `timestamp=2026-09-02T01:00:00.000Z level=INFO run=x message="half-writ`
	if err := os.WriteFile(path, []byte(full+partial), 0o644); err != nil {
		t.Fatal(err)
	}
	r := logfile.OpenDir(dir)
	ctx := context.Background()

	recs, err := r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 1 {
		t.Fatalf("with partial tail: %d records err=%v, want 1（未写完的尾行不得解析成半条记录）", len(recs), err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`ten" sessionID=ses_a providerID=p modelID=m` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	recs, err = r.Records(ctx, "ses_a")
	if err != nil || len(recs) != 2 {
		t.Fatalf("after completion: %d records err=%v, want 2", len(recs), err)
	}
	if recs[1].Bytes == 0 {
		t.Fatalf("补全后的记录 Bytes = 0, want 正文长度")
	}
}
