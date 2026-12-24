package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeRepo builds a throwaway repository with .opencode/MEMORY.md and the
// given extra files (paths are relative to the repo root).
func writeRepo(t *testing.T, memory string, files map[string]string) string {
	t.Helper()
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, ".opencode", "MEMORY.md"), memory)
	for name, body := range files {
		writeFile(t, filepath.Join(repo, ".opencode", filepath.FromSlash(name)), body)
	}
	return repo
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func issueCodes(issues []Issue) map[string]int {
	codes := map[string]int{}
	for _, issue := range issues {
		codes[issue.Code]++
	}
	return codes
}

func TestLoad_ParsesSectionsEntriesAndStatus(t *testing.T) {
	repo := writeRepo(t, `---
name: test
---

# Memory Index

## Tracking — 当前追踪中的任务

- [Active](tracking/active.md) — **进行中**（2026-10-01）
- [Closed](tracking/closed.md) — **已结案**（2026-10-02）

## Memory — 参考

- [Doc](memory/doc.md) — 参考
`, map[string]string{
		"tracking/active.md":        "---\ntype: design\ndate: 2026-10-01\n---\n# active\n",
		"tracking/closed.md":        "---\ntype: design\ndate: 2026-10-02\nstatus: 已结案\n---\n# closed\n",
		"memory/doc.md":             "---\ntype: reference\ndate: 2026-10-03\n---\n# doc\n",
		"archive/MEMORY-ARCHIVE.md": "---\nname: archive\n---\n\n# Archive\n\n- [Old](tracking/closed.md) — 已结案 2026-10-02\n",
	})

	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(idx.Entries), 4; got != want {
		t.Fatalf("entries = %d; want %d", got, want)
	}
	if got, want := idx.Sections["tracking"], 2; got != want {
		t.Errorf("tracking entries = %d; want %d", got, want)
	}
	if got, want := idx.Sections["memory"], 1; got != want {
		t.Errorf("memory entries = %d; want %d", got, want)
	}
	if got, want := idx.Sections["archive"], 1; got != want {
		t.Errorf("archive entries = %d; want %d", got, want)
	}

	active := idx.Entries[0]
	if active.Status != StatusActive {
		t.Errorf("first entry status = %q; want %q", active.Status, StatusActive)
	}
	if active.Date != "2026-10-01" {
		t.Errorf("first entry date = %q; want 2026-10-01", active.Date)
	}
	closed := idx.Entries[1]
	if !closed.Closed || closed.Status != StatusClosed {
		t.Errorf("second entry = %+v; want closed", closed)
	}
}

func TestLint_FilenameRules(t *testing.T) {
	repo := writeRepo(t, `# Memory

## Tracking — 当前

- [Deploy](tracking/deploy-prep.md) — 进行中（2026-10-01）
- [Dup A](tracking/a/dup.md) — 进行中（2026-10-01）
- [Dup B](tracking/b/dup.md) — 进行中（2026-10-01）
- [Short](tracking/x.md) — 进行中（2026-10-01）
- [Mismatch](tracking/foo-bar.md) — 进行中（2026-10-01）
- [Good](tracking/txsql字符序冲突.md) — 进行中（2026-10-01）
- [Npc](tracking/npc.md) — 进行中（2026-10-01）
`, map[string]string{
		"tracking/deploy-prep.md": taskDoc("生产部署准备清单"),
		"tracking/a/dup.md":       taskDoc("重复 A"),
		"tracking/b/dup.md":       taskDoc("重复 B"),
		"tracking/x.md":           taskDoc("短名"),
		"tracking/foo-bar.md":     taskDoc("完全不同的内容"),
		"tracking/txsql字符序冲突.md":  taskDoc("TXSQL 字符序冲突"),
		"tracking/npc.md":         taskDoc("NPC"),
	})

	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	codes := issueCodes(issues)
	for _, code := range []string{CodeVagueFilename, CodeDuplicateFilename, CodeFilenameShort, CodeFilenameMismatch} {
		if codes[code] == 0 {
			t.Errorf("missing issue %s; got %+v", code, issues)
		}
	}
	if codes[CodeDuplicateFilename] != 2 {
		t.Errorf("duplicate_filename = %d; want 2", codes[CodeDuplicateFilename])
	}
	for _, good := range []string{"tracking/txsql字符序冲突.md", "tracking/npc.md"} {
		wantEntry := filepath.ToSlash(filepath.Join(".opencode", good))
		for _, issue := range issues {
			if issue.Entry != wantEntry {
				continue
			}
			switch issue.Code {
			case CodeFilenameShort, CodeVagueFilename, CodeFilenameMismatch, CodeDuplicateFilename:
				t.Errorf("good filename %s produced issue: %+v", good, issue)
			}
		}
	}
}

func taskDoc(title string) string {
	return "---\n" +
		"title: " + title + "\n" +
		"type: task\n" +
		"topic: test-topic\n" +
		"status: 进行中\n" +
		"date: 2026-10-01\n" +
		"updated: 2026-10-01\n" +
		"repo: test\n" +
		"summary: test\n" +
		"---\n\n# " + title + "\n"
}

func TestLint_LinkRules(t *testing.T) {
	tests := []struct {
		name   string
		target string
		want   string
	}{
		{name: "存在的相对链接", target: "tracking/ok.md", want: ""},
		{name: "缺失的链接", target: "tracking/missing.md", want: CodeDeadLink},
		{name: "绝对路径", target: "/mnt/d/platform/Practice/x.md", want: CodeAbsoluteLink},
		{name: "逃逸仓库", target: "../../outside.md", want: CodeLinkEscape},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := "## Tracking — 当前\n\n- [Entry](" + tt.target + ") — **进行中**（2026-10-01）\n"
			repo := writeRepo(t, mem, map[string]string{
				"tracking/ok.md": "---\ntype: design\ndate: 2026-10-01\n---\n# ok\n",
			})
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
				if codes[CodeDeadLink]+codes[CodeAbsoluteLink]+codes[CodeLinkEscape] != 0 {
					t.Fatalf("unexpected link issues: %+v", issues)
				}
				return
			}
			if codes[tt.want] == 0 {
				t.Fatalf("missing issue %s; got %+v", tt.want, issues)
			}
		})
	}
}

func TestCheck_ExternalRoots(t *testing.T) {
	parent := t.TempDir()
	repo := filepath.Join(parent, "repo")
	ext := filepath.Join(parent, "ext")
	outside := filepath.Join(parent, "outside")
	writeFile(t, filepath.Join(ext, "doc.md"), "# doc\n")
	writeFile(t, filepath.Join(outside, "doc.md"), "# doc\n")
	config := filepath.Join(repo, ".opencode", "external-roots.json")

	tests := []struct {
		name    string
		config  string
		target  string
		want    []string
		absent  []string
		wantErr bool
	}{
		{
			name:   "允许的绝对链接",
			config: `{"roots":["` + ext + `"]}`,
			target: filepath.Join(ext, "doc.md"),
			absent: []string{CodeAbsoluteLink, CodeLinkEscape, CodeDeadLink},
		},
		{
			name:   "允许的相对逃逸链接",
			config: `{"roots":["` + ext + `"]}`,
			target: "../../ext/doc.md",
			absent: []string{CodeAbsoluteLink, CodeLinkEscape, CodeDeadLink},
		},
		{
			name:   "允许的根下目标缺失",
			config: `{"roots":["` + ext + `"]}`,
			target: filepath.Join(ext, "missing.md"),
			want:   []string{CodeDeadLink},
			absent: []string{CodeAbsoluteLink, CodeLinkEscape},
		},
		{
			name:   "根外绝对链接仍拒绝",
			config: `{"roots":["` + ext + `"]}`,
			target: filepath.Join(outside, "doc.md"),
			want:   []string{CodeAbsoluteLink},
		},
		{
			name:   "根外相对逃逸仍拒绝",
			config: `{"roots":["` + ext + `"]}`,
			target: "../../outside/doc.md",
			want:   []string{CodeLinkEscape},
		},
		{
			name:    "损坏的 roots 配置报错",
			config:  `{"roots":`,
			target:  filepath.Join(ext, "doc.md"),
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeFile(t, filepath.Join(repo, ".opencode", "MEMORY.md"),
				"## Tracking — 当前\n\n- [Entry]("+tt.target+") — **进行中**（2026-10-01）\n")
			writeFile(t, config, tt.config)

			res, err := Check(repo, Options{})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Check() error = nil; want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Check() error: %v", err)
			}

			codes := issueCodes(res.Issues)
			for _, code := range tt.want {
				if codes[code] == 0 {
					t.Fatalf("missing issue %s; got %+v", code, res.Issues)
				}
			}
			for _, code := range tt.absent {
				if codes[code] != 0 {
					t.Fatalf("unexpected issue %s; got %+v", code, res.Issues)
				}
			}
		})
	}
}

func TestCheck_EntryLengthIgnoresLinkTarget(t *testing.T) {
	name := strings.Repeat("a", 90) + ".md"
	repo := writeRepo(t,
		"## Tracking — 当前\n\n- [短标题](tracking/"+name+") — **进行中**（2026-10-01）\n",
		map[string]string{"tracking/" + name: taskDoc("长文件名")},
	)

	res, err := Check(repo, Options{})
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	codes := issueCodes(res.Issues)
	if codes[CodeEntryLong] != 0 || codes[CodeEntryTooLong] != 0 {
		t.Fatalf("link target length must not count as entry length; got %+v", res.Issues)
	}
}

func TestLint_StatusRules(t *testing.T) {
	tests := []struct {
		name string
		mem  string
		want string
	}{
		{
			name: "Tracking 中出现闭环",
			mem:  "## Tracking — 当前\n\n- [Closed](tracking/closed.md) — **已结案**（2026-10-01）\n",
			want: CodeClosedInTracking,
		},
		{
			name: "Tracking 中出现进行中",
			mem:  "## Tracking — 当前\n\n- [Active](tracking/active.md) — **进行中**（2026-10-01）\n",
			want: "",
		},
		{
			name: "Tracking 状态缺失",
			mem:  "## Tracking — 当前\n\n- [Unknown](tracking/active.md) — 没有状态\n",
			want: CodeMissingStatus,
		},
		{
			name: "Memory 中允许闭环",
			mem:  "## Memory — 参考\n\n- [Closed](tracking/closed.md) — **已结案**（2026-10-01）\n",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := writeRepo(t, tt.mem, map[string]string{
				"tracking/active.md": "---\ntype: design\ndate: 2026-10-01\n---\n# active\n",
				"tracking/closed.md": "---\ntype: design\ndate: 2026-10-01\nstatus: 已结案\n---\n# closed\n",
			})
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
				if codes[CodeClosedInTracking]+codes[CodeMissingStatus]+codes[CodeActiveInArchive]+codes[CodeArchiveNotClosed] != 0 {
					t.Fatalf("unexpected status issues: %+v", issues)
				}
				return
			}
			if codes[tt.want] == 0 {
				t.Fatalf("missing issue %s; got %+v", tt.want, issues)
			}
		})
	}
}

func TestLint_ArchiveStatusRules(t *testing.T) {
	repo := writeRepo(t, "## Tracking — 当前\n\n- [Active](tracking/active.md) — **进行中**（2026-10-01）\n", map[string]string{
		"tracking/active.md":        "---\ntype: design\ndate: 2026-10-01\n---\n# active\n",
		"tracking/old.md":           "---\ntype: design\ndate: 2026-09-01\nstatus: 已结案\n---\n# old\n",
		"archive/MEMORY-ARCHIVE.md": "## Archive\n\n- [Old](tracking/old.md) — **进行中**（2026-09-01）\n- [Unknown](tracking/old.md) — 没有状态\n",
	})
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	codes := issueCodes(issues)
	if codes[CodeActiveInArchive] == 0 {
		t.Errorf("missing %s; got %+v", CodeActiveInArchive, issues)
	}
	if codes[CodeArchiveNotClosed] == 0 {
		t.Errorf("missing %s; got %+v", CodeArchiveNotClosed, issues)
	}
	if codes[CodeDuplicateLink] == 0 {
		t.Errorf("missing %s; got %+v", CodeDuplicateLink, issues)
	}
}

func TestLint_EntryRules(t *testing.T) {
	long := strings.Repeat("x", 301)
	mem := "## Tracking — 当前\n\n" +
		"- [Long](tracking/active.md) — **进行中**（2026-10-01）" + long + "\n" +
		"  - 子条目\n" +
		"- 没有链接的条目 — **进行中**（2026-10-01）\n"
	repo := writeRepo(t, mem, map[string]string{
		"tracking/active.md": "---\ntype: design\ndate: 2026-10-01\n---\n# active\n",
	})
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	codes := issueCodes(issues)
	for _, want := range []string{CodeEntryTooLong, CodeSubBullet, CodeEntryNoLink} {
		if codes[want] == 0 {
			t.Errorf("missing %s; got %+v", want, issues)
		}
	}
}

func TestLint_DuplicateAndOrphan(t *testing.T) {
	repo := writeRepo(t, `## Tracking — 当前

- [A](tracking/a.md) — **进行中**（2026-10-01）
- [A again](tracking/a.md) — **进行中**（2026-10-01）

## Memory — 参考

- [B](memory/b.md) — 参考
`, map[string]string{
		"tracking/a.md":      "---\ntype: design\ndate: 2026-10-01\n---\n# a\n",
		"tracking/orphan.md": "---\ntype: design\ndate: 2026-10-01\n---\n# orphan\n",
		"memory/b.md":        "---\ntype: reference\ndate: 2026-10-01\n---\n# b\n",
		"memory/orphan.md":   "---\ntype: reference\ndate: 2026-10-01\n---\n# orphan\n",
	})
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	codes := issueCodes(issues)
	if codes[CodeDuplicateLink] == 0 {
		t.Errorf("missing %s; got %+v", CodeDuplicateLink, issues)
	}
	if codes[CodeOrphanDoc] != 2 {
		t.Errorf("orphans = %d; want 2; got %+v", codes[CodeOrphanDoc], issues)
	}
}

func TestCheck_BaselineSuppressesExistingAndFailsNew(t *testing.T) {
	repo := writeRepo(t, `## Tracking — 当前

- [A](tracking/missing-a.md) — **进行中**（2026-10-01）
`, map[string]string{
		"tracking/a.md": "---\ntype: design\ndate: 2026-10-01\n---\n# a\n",
	})

	first, err := Check(repo, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if first.NewErrors != 1 {
		t.Fatalf("first new errors = %d; want 1 (%+v)", first.NewErrors, first.Issues)
	}

	written, err := Check(repo, Options{WriteBaseline: true})
	if err != nil {
		t.Fatal(err)
	}
	if written.NewErrors != 1 {
		t.Fatalf("write baseline new errors = %d; want 1", written.NewErrors)
	}
	if _, err := os.Stat(filepath.Join(repo, ".opencode", "memory-lint-baseline.json")); err != nil {
		t.Fatalf("baseline not written: %v", err)
	}

	second, err := Check(repo, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if second.NewErrors != 0 {
		t.Fatalf("baseline should suppress existing, new errors = %d (%+v)", second.NewErrors, second.NewIssues)
	}

	writeFile(t, filepath.Join(repo, ".opencode", "MEMORY.md"), `## Tracking — 当前

- [A](tracking/missing-a.md) — **进行中**（2026-10-01）
- [B](tracking/missing-b.md) — **进行中**（2026-10-01）
`)
	third, err := Check(repo, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if third.NewErrors != 1 {
		t.Fatalf("new issue should fail, got %d (%+v)", third.NewErrors, third.NewIssues)
	}

	writeFile(t, filepath.Join(repo, ".opencode", "MEMORY.md"), `## Tracking — 当前

- [B](tracking/missing-b.md) — **进行中**（2026-10-01）
`)
	fourth, err := Check(repo, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(fourth.Stale) == 0 {
		t.Fatalf("expected stale baseline entries, got none")
	}
}

func TestCheck_MissingMemoryIsNoop(t *testing.T) {
	repo := t.TempDir()
	res, err := Check(repo, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Found {
		t.Fatal("found = true; want false")
	}
	if res.NewErrors != 0 {
		t.Fatalf("new errors = %d; want 0", res.NewErrors)
	}
}

func TestCheck_StrictIgnoresBaseline(t *testing.T) {
	repo := writeRepo(t, "## Tracking — 当前\n\n- [A](tracking/missing.md) — **进行中**（2026-10-01）\n", nil)
	if _, err := Check(repo, Options{WriteBaseline: true}); err != nil {
		t.Fatal(err)
	}
	res, err := Check(repo, Options{Strict: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.NewErrors != 0 {
		t.Fatalf("baseline should still suppress new errors, got %d", res.NewErrors)
	}
	if res.Errors == 0 {
		t.Fatal("strict should report existing errors")
	}
	if !res.Failed() {
		t.Fatal("strict check should fail")
	}
}
