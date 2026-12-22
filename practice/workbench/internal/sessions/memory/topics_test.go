package memory

import (
	"path/filepath"
	"testing"
)

// writeNamedRepo builds a throwaway repository whose directory name is fixed,
// so repo-case checks have a stable expectation.
func writeNamedRepo(t *testing.T, name, memory string, files map[string]string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	writeFile(t, filepath.Join(root, ".opencode", "MEMORY.md"), memory)
	for path, body := range files {
		writeFile(t, filepath.Join(root, ".opencode", filepath.FromSlash(path)), body)
	}
	return root
}

func knowledgeDoc(repo, topic string) string {
	return v2Doc(map[string]string{
		"type":   "knowledge",
		"status": "现行",
		"topic":  topic,
		"repo":   repo,
	})
}

func lintIssues(t *testing.T, repo string) map[string]int {
	t.Helper()
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	return issueCodes(issues)
}

func TestLint_NoTopicsRequired(t *testing.T) {
	mem := "## Memory — 成熟主题\n\n- [示例任务](memory/demo.md) — 现行\n"
	repo := writeNamedRepo(t, "Demo", mem, map[string]string{
		"memory/demo.md": knowledgeDoc("Demo", "demo"),
	})
	codes := lintIssues(t, repo)
	for _, code := range []string{"topics_missing", "topics_missing_file", "topics_missing_heading", "topics_duplicate", "topics_unregistered_doc", "topics_invalid_row"} {
		if codes[code] != 0 {
			t.Fatalf("unexpected retired topic rule %s in repo without TOPICS.md: %+v", code, codes)
		}
	}
}

func TestLint_LegacyTopicsIgnored(t *testing.T) {
	mem := "## Memory — 成熟主题\n\n- [示例任务](memory/demo.md) — 现行\n"
	repo := writeNamedRepo(t, "Demo", mem, map[string]string{
		"memory/demo.md": knowledgeDoc("Demo", "demo"),
		"TOPICS.md":      "# TOPICS.md\n\n| `demo` | 文档 | `memory/missing.md` | Demo | 现行 | 2026-11-04 |\n",
	})
	codes := lintIssues(t, repo)
	for _, code := range []string{"topics_missing", "topics_missing_file", "topics_missing_heading", "topics_duplicate", "topics_unregistered_doc", "topics_invalid_row"} {
		if codes[code] != 0 {
			t.Fatalf("unexpected retired topic rule %s for legacy TOPICS.md: %+v", code, codes)
		}
	}
}

func TestLint_RepoCaseMismatch(t *testing.T) {
	mem := "## Memory — 成熟主题\n\n- [示例任务](memory/demo.md) — 现行\n"
	repo := writeNamedRepo(t, "Demo", mem, map[string]string{
		"memory/demo.md": knowledgeDoc("demo", "demo"),
	})
	if codes := lintIssues(t, repo); codes[CodeRepoCaseMismatch] != 1 {
		t.Fatalf("%s = %d; want 1", CodeRepoCaseMismatch, codes[CodeRepoCaseMismatch])
	}
}
