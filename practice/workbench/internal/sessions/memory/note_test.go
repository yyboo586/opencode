package memory

import (
	"path/filepath"
	"strings"
	"testing"
)

// noteIndex renders a MEMORY.md index for a single tracking note or task.
func noteIndex(path, title, status string) string {
	return "## Tracking — 孵化区\n\n### 主题笔记\n\n- [" + title + "](" + path + ") — " + status + "（2026-10-24）\n"
}

func TestLint_V2NoteStatusLocation(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		body    string
		index   string
		archive string
		want    string
	}{
		{
			name:  "tracking 放探索中的笔记",
			file:  "tracking/note.md",
			body:  v2Doc(map[string]string{"type": "note", "status": "探索中"}),
			index: noteIndex("tracking/note.md", "示例任务", "探索中"),
			want:  "",
		},
		{
			name:  "tracking 放已放弃的笔记",
			file:  "tracking/note.md",
			body:  v2Doc(map[string]string{"type": "note", "status": "已放弃"}),
			index: noteIndex("tracking/note.md", "示例任务", "已放弃"),
			want:  CodeStatusLocation,
		},
		{
			name:  "笔记状态用任务枚举",
			file:  "tracking/note.md",
			body:  v2Doc(map[string]string{"type": "note", "status": "进行中"}),
			index: noteIndex("tracking/note.md", "示例任务", "进行中"),
			want:  CodeBadStatusEnum,
		},
		{
			name:  "memory 放笔记",
			file:  "memory/note.md",
			body:  v2Doc(map[string]string{"type": "note", "status": "探索中"}),
			index: "## Memory — 成熟主题\n\n- [示例任务](memory/note.md) — 探索中\n",
			want:  CodeStatusLocation,
		},
		{
			name:    "archive 放终态笔记",
			file:    "archive/tracking/note.md",
			body:    v2Doc(map[string]string{"type": "note", "status": "已放弃"}),
			index:   "## Tracking — 孵化区\n\n（暂无）\n",
			archive: "- [示例任务](tracking/note.md) — 已放弃 2026-10-24\n",
			want:    "",
		},
		{
			name:    "archive 放探索中的笔记",
			file:    "archive/tracking/note.md",
			body:    v2Doc(map[string]string{"type": "note", "status": "探索中"}),
			index:   "## Tracking — 孵化区\n\n（暂无）\n",
			archive: "- [示例任务](tracking/note.md) — 探索中 2026-10-24\n",
			want:    CodeStatusLocation,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{tt.file: tt.body}
			if tt.archive != "" {
				files["archive/MEMORY-ARCHIVE.md"] = tt.archive
			}
			repo := writeRepo(t, tt.index, files)
			idx, err := Load(repo)
			if err != nil {
				t.Fatal(err)
			}
			issues, err := Lint(repo, idx)
			if err != nil {
				t.Fatal(err)
			}
			codes := issueCodes(issues)
			if tt.want == "" {
				if codes[CodeStatusLocation] != 0 || codes[CodeBadStatusEnum] != 0 {
					t.Fatalf("unexpected note status/location error: %+v", issues)
				}
				return
			}
			if codes[tt.want] == 0 {
				t.Fatalf("missing %s; got %+v", tt.want, issues)
			}
		})
	}
}

func TestLint_V2NotesMayShareTopic(t *testing.T) {
	idx := "## Tracking — 时间线笔记\n\n### 笔记\n\n" +
		"- [A](tracking/note-a.md) — 2026-10-24\n" +
		"- [B](tracking/note-b.md) — 2026-10-24\n"
	repo := writeRepo(t, idx, map[string]string{
		"tracking/note-a.md": v2Doc(map[string]string{"type": "note", "status": "探索中", "title": "A"}),
		"tracking/note-b.md": v2Doc(map[string]string{"type": "note", "status": "探索中", "title": "B"}),
	})
	index, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, index)
	if err != nil {
		t.Fatal(err)
	}
	if got := issueCodes(issues)[CodeTopicDuplicate]; got != 0 {
		t.Fatalf("%s = %d; want 0 (multiple notes may share a topic); got %+v", CodeTopicDuplicate, got, issues)
	}
}

func TestLint_V2TaskAndNoteMayShareTopic(t *testing.T) {
	idx := "## Tracking — 孵化区\n\n### 任务\n\n- [T](tracking/t.md) — 进行中（2026-10-24）\n\n" +
		"### 主题笔记\n\n- [N](tracking/n.md) — 探索中（2026-10-24）\n"
	repo := writeRepo(t, idx, map[string]string{
		"tracking/t.md": v2Doc(map[string]string{"type": "task", "status": "进行中", "title": "T", "topic": "same"}),
		"tracking/n.md": v2Doc(map[string]string{"type": "note", "status": "探索中", "title": "N", "topic": "same"}),
	})
	index, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, index)
	if err != nil {
		t.Fatal(err)
	}
	if got := issueCodes(issues)[CodeTopicDuplicate]; got != 0 {
		t.Fatalf("%s = %d; want 0 (task and note share topic); got %+v", CodeTopicDuplicate, got, issues)
	}
}

func TestLint_V2NoteTemplateSectionsIgnored(t *testing.T) {
	templates := t.TempDir()
	writeFile(t, filepath.Join(templates, "topic-note-v1.md"), "# T\n\n## 当前理解\n\n## 来源\n")
	repo := writeRepo(t, noteIndex("tracking/note.md", "示例任务", "探索中"), map[string]string{
		"tracking/note.md": v2Doc(map[string]string{
			"type": "note", "status": "探索中", "template": "topic-note-v1",
		}),
	})
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		if strings.Contains(issue.Message, "template") {
			t.Fatalf("template rules must not run: %+v", issue)
		}
	}
}

func TestSearch_NoteActiveBeforeArchive(t *testing.T) {
	repo := writeRepo(t, "## Tracking — 孵化区\n\n### 主题笔记\n\n- [Nacos 草稿](tracking/note.md) — 探索中（2026-10-24）\n", map[string]string{
		"tracking/note.md":          v2Doc(map[string]string{"type": "note", "status": "探索中", "title": "Nacos 草稿"}),
		"archive/tracking/old.md":   v2Doc(map[string]string{"title": "Nacos 旧问题", "status": "已完成"}),
		"archive/MEMORY-ARCHIVE.md": "- [Nacos 旧问题](tracking/old.md) — 已完成 2026-10-01\n",
	})
	hits, err := Search(repo, "Nacos", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d; want 2 (%+v)", len(hits), hits)
	}
	if hits[0].Path != "tracking/note.md" || hits[0].Status != "探索中" || !hits[0].Active {
		t.Fatalf("active note must come first, got %+v", hits)
	}
}

// noteV1Doc renders a note-v1 document with a timeline. Entry strings are
// heading suffixes such as "2026-11-06 — 记录"; the caller controls the dates.
func noteV1Doc(entries ...string) string {
	return noteV1DocWith(nil, entries...)
}

func noteV1DocWith(overrides map[string]string, entries ...string) string {
	fields := map[string]string{
		"title":    "示例笔记",
		"type":     "note",
		"topic":    "demo",
		"date":     "2026-11-06",
		"updated":  "2026-11-06",
		"repo":     "demo",
		"summary":  "一句话摘要",
		"template": NoteTemplate,
	}
	for k, v := range overrides {
		fields[k] = v
	}
	var b strings.Builder
	b.WriteString("---\n")
	for _, key := range []string{"title", "type", "topic", "status", "date", "updated", "repo", "summary", "template"} {
		if v := fields[key]; v != "" {
			b.WriteString(key + ": " + v + "\n")
		}
	}
	b.WriteString("---\n\n# " + fields["title"] + "\n\n## 时间线\n\n")
	for _, entry := range entries {
		b.WriteString("### " + entry + "\n\n内容\n\n")
	}
	return b.String()
}

func newNoteIndex(path, title, date string) string {
	return "## Tracking — 时间线笔记\n\n### 笔记\n\n- [" + title + "](" + path + ") — " + date + "\n"
}

func TestLint_NewNoteAllowsMultiplePerTopic(t *testing.T) {
	idx := "## Tracking — 时间线笔记\n\n### 笔记\n\n" +
		"- [A](tracking/note-a.md) — 2026-11-06\n" +
		"- [B](tracking/note-b.md) — 2026-11-06\n"
	repo := writeRepo(t, idx, map[string]string{
		"tracking/note-a.md": noteV1Doc("2026-11-06 — A"),
		"tracking/note-b.md": noteV1Doc("2026-11-06 — B"),
	})
	index, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, index)
	if err != nil {
		t.Fatal(err)
	}
	codes := issueCodes(issues)
	for _, code := range []string{CodeTopicDuplicate, CodeMissingStatus, CodeNoteStatusForbidden, CodeTimelineMissingEntry, CodeTimelineOrder} {
		if codes[code] != 0 {
			t.Fatalf("unexpected %s: %+v", code, issues)
		}
	}
}

func TestLint_NewNoteForbidsStatus(t *testing.T) {
	body := noteV1DocWith(map[string]string{"status": "探索中"}, "2026-11-06 — 记录")
	repo := writeRepo(t, newNoteIndex("tracking/demo-note.md", "示例笔记", "2026-11-06"), map[string]string{
		"tracking/demo-note.md": body,
	})
	index, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, index)
	if err != nil {
		t.Fatal(err)
	}
	if got := issueCodes(issues)[CodeNoteStatusForbidden]; got != 1 {
		t.Fatalf("%s = %d; want 1; got %+v", CodeNoteStatusForbidden, got, issues)
	}
}

func TestLint_NewNoteTimeline(t *testing.T) {
	tests := []struct {
		name    string
		entries []string
		want    string
	}{
		{name: "有序时间线", entries: []string{"2026-11-05 — 先", "2026-11-06 — 后"}},
		{name: "缺少日期条目", want: CodeTimelineMissingEntry},
		{name: "日期倒序", entries: []string{"2026-11-07 — 后", "2026-11-06 — 先"}, want: CodeTimelineOrder},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := writeRepo(t, newNoteIndex("tracking/demo-note.md", "示例笔记", "2026-11-06"), map[string]string{
				"tracking/demo-note.md": noteV1Doc(tt.entries...),
			})
			index, err := Load(repo)
			if err != nil {
				t.Fatal(err)
			}
			issues, err := Lint(repo, index)
			if err != nil {
				t.Fatal(err)
			}
			codes := issueCodes(issues)
			if tt.want == "" {
				if codes[CodeTimelineMissingEntry]+codes[CodeTimelineOrder] != 0 {
					t.Fatalf("unexpected timeline issue: %+v", issues)
				}
				return
			}
			if codes[tt.want] == 0 {
				t.Fatalf("missing %s; got %+v", tt.want, issues)
			}
		})
	}
}

func TestLint_ArchiveNewNoteWithoutStatus(t *testing.T) {
	repo := writeRepo(t, "## Tracking — 时间线笔记\n\n### 笔记\n\n（暂无）\n", map[string]string{
		"archive/tracking/note-old.md": noteV1Doc("2026-11-05 — 记录"),
		"archive/MEMORY-ARCHIVE.md":    "- [旧笔记](tracking/note-old.md) — 2026-11-05\n",
	})
	index, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, index)
	if err != nil {
		t.Fatal(err)
	}
	codes := issueCodes(issues)
	for _, code := range []string{CodeActiveInArchive, CodeArchiveNotClosed, CodeMissingStatus} {
		if codes[code] != 0 {
			t.Fatalf("unexpected %s: %+v", code, issues)
		}
	}
}

func TestSearch_NewNoteActiveBeforeArchive(t *testing.T) {
	repo := writeRepo(t, newNoteIndex("tracking/demo-note.md", "Nacos 笔记", "2026-11-06"), map[string]string{
		"tracking/demo-note.md":     noteV1DocWith(map[string]string{"title": "Nacos 笔记"}, "2026-11-06 — 记录"),
		"archive/tracking/old.md":   noteV1DocWith(map[string]string{"title": "Nacos 旧笔记"}, "2026-11-05 — 旧记录"),
		"archive/MEMORY-ARCHIVE.md": "- [Nacos 旧笔记](tracking/old.md) — 2026-11-05\n",
	})
	hits, err := Search(repo, "Nacos", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 {
		t.Fatalf("hits = %d; want 2 (%+v)", len(hits), hits)
	}
	if hits[0].Path != "tracking/demo-note.md" || !hits[0].Active || hits[0].Status != "" {
		t.Fatalf("active new note must come first without status, got %+v", hits)
	}
	if hits[1].Active {
		t.Fatalf("archived note must be inactive, got %+v", hits)
	}
}
