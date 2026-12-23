package memory

import "testing"

// Task freeze and template-version rules were removed: legacy tasks and any
// declared template are accepted as long as the document structure is valid.
func TestLint_V2LegacyTaskAndTemplateAccepted(t *testing.T) {
	tests := []struct {
		name    string
		docType string
		status  string
		tpl     string
		date    string
	}{
		{name: "存量任务 task-v2", docType: "task", status: "进行中", tpl: "task-v2", date: "2026-11-05"},
		{name: "冻结日后新建任务", docType: "task", status: "进行中", tpl: "task-v2", date: "2026-11-06"},
		{name: "新笔记 note-v1", docType: "note", tpl: NoteTemplate, date: "2026-11-06"},
		{name: "旧模板笔记 topic-note-v1", docType: "note", status: "探索中", tpl: "topic-note-v1", date: "2026-11-05"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body, mem string
			if tt.docType == "note" {
				body = noteV1DocWith(map[string]string{
					"type":     tt.docType,
					"status":   tt.status,
					"template": tt.tpl,
					"date":     tt.date,
					"updated":  tt.date,
				}, "2026-11-06 — 记录")
				if tt.status == "" {
					mem = newNoteIndex("tracking/demo.md", "示例笔记", tt.date)
				} else {
					mem = noteIndex("tracking/demo.md", "示例笔记", tt.status)
				}
			} else {
				body = v2Doc(map[string]string{
					"type":     tt.docType,
					"status":   tt.status,
					"template": tt.tpl,
					"date":     tt.date,
					"updated":  tt.date,
				})
				mem = "## Tracking — 时间线笔记\n\n### 历史任务（legacy）\n\n- [示例任务](tracking/demo.md) — " + tt.status + "（" + tt.date + "）\n"
			}
			repo := writeRepo(t, mem, map[string]string{"tracking/demo.md": body})
			idx, err := Load(repo)
			if err != nil {
				t.Fatal(err)
			}
			issues, err := Lint(repo, idx)
			if err != nil {
				t.Fatal(err)
			}
			if len(issues) != 0 {
				t.Fatalf("unexpected issues: %+v", issues)
			}
		})
	}
}
