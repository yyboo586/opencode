package memory

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Repo-case rule code. TOPICS.md validation was retired on 2026-12-16; this
// code and repoCaseIssues remain in place to keep the baseline fingerprint
// compatible.
const CodeRepoCaseMismatch = "repo_case_mismatch"

// repoCaseIssues catches repo values that match the directory name only
// case-insensitively, e.g. "rbedgeserver" under rbEdgeServer/. Multi-repo
// arrays and the workspace pseudo-repo are skipped. It applies to every
// document, not only v2 ones: the repo field is used for grouping and search
// regardless of schema version.
func repoCaseIssues(repo string, docsList []docInfo) []Issue {
	base := filepath.Base(repo)
	var issues []Issue
	for _, d := range docsList {
		value := strings.TrimSpace(d.fm.get("repo"))
		if value == "" || value == "workspace" || strings.ContainsAny(value, "[,") {
			continue
		}
		if strings.EqualFold(value, base) && value != base {
			issues = append(issues, Issue{
				Code: CodeRepoCaseMismatch, Severity: "error", Path: d.rel, Entry: d.rel,
				Message: fmt.Sprintf("repo %q does not match repository directory %q", value, base),
			})
		}
	}
	return issues
}
