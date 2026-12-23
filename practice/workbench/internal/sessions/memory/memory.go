// Package memory parses .opencode/MEMORY.md and its archive, then applies the
// deterministic index rules used by the memory-lint CLI, the write guard, and
// the session viewer's memory panel.
package memory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Entry status values. Tracking entries must be active; archive entries must
// be closed. Memory-section entries are reference material and may be either.
const (
	StatusActive  = "active"
	StatusClosed  = "closed"
	StatusUnknown = "unknown"
)

// Issue codes. They are part of the baseline fingerprint, so renaming one
// invalidates existing baselines.
const (
	CodeDeadLink          = "dead_link"
	CodeAbsoluteLink      = "absolute_link"
	CodeLinkEscape        = "link_escape"
	CodeDuplicateLink     = "duplicate_link"
	CodeClosedInTracking  = "closed_in_tracking"
	CodeActiveInArchive   = "active_in_archive"
	CodeArchiveNotClosed  = "archive_not_closed"
	CodeMissingStatus     = "missing_status"
	CodeMissingDate       = "missing_date"
	CodeEntryTooLong      = "entry_too_long"
	CodeEntryLong         = "entry_long"
	CodeSubBullet         = "sub_bullet"
	CodeEntryNoLink       = "entry_no_link"
	CodeOrphanDoc         = "orphan_doc"
	CodeDocFrontmatter    = "doc_frontmatter"
	CodeDuplicateFilename = "duplicate_filename"
	CodeVagueFilename     = "vague_filename"
	CodeFilenameShort     = "filename_too_short"
	CodeFilenameMismatch  = "filename_mismatch"
	CodeMemoryTooLarge    = "memory_too_large"
	CodeTooManyLines      = "memory_too_many_lines"
)

const (
	baselineName = "memory-lint-baseline.json"
	archiveName  = "MEMORY-ARCHIVE.md"

	maxEntryRunes  = 160
	warnEntryRunes = 100
	maxMemoryBytes = 12 * 1024
	maxMemoryLines = 120
)

var (
	linkRE = regexp.MustCompile(`\[([^\]]*)\]\(([^)]+)\)`)
	dateRE = regexp.MustCompile(`20\d{2}-\d{2}-\d{2}`)

	activeWords = []string{
		"未开始", "进行中", "受阻", "探索中", "现行", "待决策", "待实测", "待验证", "待板测", "待烟测", "待执行",
		"待用户审核", "待刷机", "待复核", "待重打", "待回归", "待确认", "待办",
		"下一步", "未闭环", "待补验", "待现场",
	}
	closedWords = []string{
		"已闭环", "已结案", "已修复", "已处理", "已归档", "已回撤", "已完成",
		"已切换", "已定版", "已收敛", "已下沉", "已放弃", "已被取代", "已过时",
	}
)

// Link is one markdown link found in the index. Target is the raw target.
type Link struct {
	Line    int    `json:"line"`
	Section string `json:"section"`
	Source  string `json:"source"`
	Title   string `json:"title"`
	Target  string `json:"target"`
}

// Entry is one top-level bullet in MEMORY.md or the archive.
type Entry struct {
	Line    int    `json:"line"`
	Section string `json:"section"`
	Source  string `json:"source"`
	Title   string `json:"title"`
	Target  string `json:"target"`
	Status  string `json:"status"`
	Date    string `json:"date"`
	Closed  bool   `json:"closed"`
	Text    string `json:"-"`
}

// Index is the parsed MEMORY.md plus its archive (when present).
type Index struct {
	Path        string         `json:"path"`
	RelPath     string         `json:"rel_path"`
	ArchivePath string         `json:"archive_path,omitempty"`
	Size        int64          `json:"size"`
	Lines       int            `json:"lines"`
	Entries     []Entry        `json:"entries"`
	Links       []Link         `json:"links"`
	Sections    map[string]int `json:"sections"`
	Archive     bool           `json:"archive"`
}

// Issue is one deterministic lint finding.
type Issue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Line     int    `json:"line,omitempty"`
	Entry    string `json:"entry,omitempty"`
	Message  string `json:"message"`
}

// Baseline stores fingerprints of accepted existing violations (errors and
// warnings). New violations not present here are what a write/commit gate
// rejects.
type Baseline struct {
	Version int      `json:"version"`
	Issues  []string `json:"issues"`
}

// Options controls Check. Default mode is baseline-aware: existing debt does
// not fail, new errors do. Strict ignores the baseline. WarningsAsErrors also
// fails on new warnings.
type Options struct {
	Strict           bool
	WarningsAsErrors bool
	WriteBaseline    bool
	// ExternalRoots lists absolute directories outside the repository whose
	// files may be linked from memory documents. They are merged with the
	// optional .opencode/external-roots.json file.
	ExternalRoots []string
}

// Result is the CLI/JSON output of Check.
type Result struct {
	Found            bool     `json:"found"`
	Repo             string   `json:"repo"`
	Path             string   `json:"path,omitempty"`
	Issues           []Issue  `json:"issues"`
	NewIssues        []Issue  `json:"new_issues"`
	Stale            []string `json:"stale_baseline,omitempty"`
	Errors           int      `json:"errors"`
	NewErrors        int      `json:"new_errors"`
	Warnings         int      `json:"warnings"`
	NewWarnings      int      `json:"new_warnings"`
	Strict           bool     `json:"strict,omitempty"`
	WarningsAsErrors bool     `json:"warnings_as_errors,omitempty"`
}

// Failed reports whether the check should exit non-zero.
func (r *Result) Failed() bool {
	if !r.Found {
		return false
	}
	if r.Strict {
		return r.Errors > 0 || (r.WarningsAsErrors && r.Warnings > 0)
	}
	return r.NewErrors > 0 || (r.WarningsAsErrors && r.NewWarnings > 0)
}

// Load reads .opencode/MEMORY.md and .opencode/archive/MEMORY-ARCHIVE.md.
// A missing index returns an error wrapping os.ErrNotExist; a missing archive
// is not an error.
func Load(repo string) (*Index, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(repo, ".opencode", "MEMORY.md")
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	idx := &Index{
		Path:     path,
		RelPath:  filepath.ToSlash(filepath.Join(".opencode", "MEMORY.md")),
		Size:     int64(len(body)),
		Lines:    lineCount(string(body)),
		Sections: map[string]int{},
	}
	parseLines(idx, string(body), "", filepath.ToSlash(filepath.Join(".opencode", "MEMORY.md")))

	archivePath := filepath.Join(repo, ".opencode", "archive", archiveName)
	if body, err := os.ReadFile(archivePath); err == nil {
		idx.ArchivePath = archivePath
		parseLines(idx, string(body), "archive", filepath.ToSlash(filepath.Join(".opencode", "archive", archiveName)))
	}
	return idx, nil
}

func parseLines(idx *Index, body, forcedSection, source string) {
	section := forcedSection
	for n, line := range strings.Split(body, "\n") {
		lineNo := n + 1
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			section = classifySection(trimmed[3:])
			if forcedSection != "" {
				section = forcedSection
			}
			continue
		}
		for _, m := range linkRE.FindAllStringSubmatch(line, -1) {
			idx.Links = append(idx.Links, Link{
				Line: lineNo, Section: section, Source: source, Title: m[1], Target: strings.TrimSpace(m[2]),
			})
		}
		if !isBullet(line) {
			continue
		}
		indented := len(line) > 0 && (line[0] == ' ' || line[0] == '\t')
		if indented {
			continue
		}
		entry := Entry{Line: lineNo, Section: section, Source: source, Text: trimmed}
		if m := linkRE.FindStringSubmatch(line); m != nil {
			entry.Title = m[1]
			entry.Target = strings.TrimSpace(m[2])
		}
		entry.Status = statusOf(line)
		entry.Closed = entry.Status == StatusClosed
		if d := dateRE.FindString(line); d != "" {
			entry.Date = d
		}
		idx.Entries = append(idx.Entries, entry)
		idx.Sections[section]++
	}
}

func classifySection(s string) string {
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "tracking"):
		return "tracking"
	case strings.Contains(low, "memory"):
		return "memory"
	case strings.Contains(low, "archive") || strings.Contains(s, "归档"):
		return "archive"
	default:
		return "other"
	}
}

func isBullet(line string) bool {
	trimmed := strings.TrimLeft(line, " \t")
	return strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ")
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func statusOf(line string) string {
	for _, w := range activeWords {
		if strings.Contains(line, w) {
			return StatusActive
		}
	}
	for _, w := range closedWords {
		if strings.Contains(line, w) {
			return StatusClosed
		}
	}
	return StatusUnknown
}

// Lint applies the index rules with the default in-repository link rules.
func Lint(repo string, idx *Index) ([]Issue, error) {
	return LintWithOptions(repo, idx, Options{})
}

// LintWithOptions applies the index rules. All paths in issues are relative to
// repo. ExternalRoots, merged with the optional .opencode/external-roots.json,
// allows links that point outside the repository (for example when memory
// lives in a separate repository).
// A document opts into the v2 schema by declaring topic/template or by being
// created on/after V2CutoverDate; v1 documents keep the legacy rule set so the
// migration can proceed repository by repository.
func LintWithOptions(repo string, idx *Index, opts Options) ([]Issue, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	fileRoots, err := loadExternalRoots(repo)
	if err != nil {
		return nil, err
	}
	externalRoots, err := normalizeRoots(append(fileRoots, opts.ExternalRoots...))
	if err != nil {
		return nil, err
	}
	opencode := filepath.Join(repo, ".opencode")
	var issues []Issue
	addAt := func(path, code, severity string, line int, entry, message string) {
		if path == "" {
			path = filepath.ToSlash(filepath.Join(".opencode", "MEMORY.md"))
		}
		issues = append(issues, Issue{
			Code: code, Severity: severity,
			Path: path, Line: line, Entry: entry, Message: message,
		})
	}
	add := func(code, severity string, line int, entry, message string) {
		addAt("", code, severity, line, entry, message)
	}
	if idx.Size > maxMemoryBytes {
		add(CodeMemoryTooLarge, "warning", 0, idx.RelPath,
			fmt.Sprintf("MEMORY.md %d bytes > %d", idx.Size, maxMemoryBytes))
	}
	if idx.Lines > maxMemoryLines {
		add(CodeTooManyLines, "warning", 0, idx.RelPath,
			fmt.Sprintf("MEMORY.md %d lines > %d", idx.Lines, maxMemoryLines))
	}

	seen := map[string]Link{}
	linked := map[string]bool{}
	for _, link := range idx.Links {
		target := cleanTarget(link.Target)
		if target == "" {
			continue
		}
		if isAbsoluteTarget(target) {
			if !isExternalTarget(target, externalRoots) {
				addAt(link.Source, CodeAbsoluteLink, "error", link.Line, target, "link must be relative: "+target)
				continue
			}
			if !fileExists(target) {
				addAt(link.Source, CodeDeadLink, "error", link.Line, target, "link target missing: "+target)
			}
			continue
		}
		abs := resolveLink(idx, link.Source, target)
		if !within(repo, abs) {
			if !isExternalTarget(abs, externalRoots) {
				addAt(link.Source, CodeLinkEscape, "error", link.Line, target, "link escapes repository: "+target)
				continue
			}
			if !fileExists(abs) {
				addAt(link.Source, CodeDeadLink, "error", link.Line, target, "link target missing: "+target)
			}
			continue
		}
		if !fileExists(abs) {
			addAt(link.Source, CodeDeadLink, "error", link.Line, target, "link target missing: "+target)
			continue
		}
		linked[abs] = true
		if first, ok := seen[abs]; ok {
			addAt(link.Source, CodeDuplicateLink, "error", link.Line, target,
				fmt.Sprintf("duplicate link %s (first at line %d)", target, first.Line))
		} else {
			seen[abs] = link
		}
	}

	docsList := collectDocs(repo)
	byPath := make(map[string]docInfo, len(docsList))
	for _, d := range docsList {
		byPath[d.path] = d
	}

	for _, entry := range idx.Entries {
		line := entryDisplayText(entry.Text)
		if utf8.RuneCountInString(line) > maxEntryRunes {
			addAt(entry.Source, CodeEntryTooLong, "error", entry.Line, entryKey(entry),
				fmt.Sprintf("entry is %d runes > %d", utf8.RuneCountInString(line), maxEntryRunes))
		} else if utf8.RuneCountInString(line) > warnEntryRunes {
			addAt(entry.Source, CodeEntryLong, "warning", entry.Line, entryKey(entry),
				fmt.Sprintf("entry is %d runes > %d", utf8.RuneCountInString(line), warnEntryRunes))
		}
		if entry.Target == "" {
			addAt(entry.Source, CodeEntryNoLink, "error", entry.Line, entryKey(entry), "entry has no markdown link")
		}
		newNote := false
		if target := cleanTarget(entry.Target); target != "" {
			if doc, ok := byPath[resolveLink(idx, entry.Source, target)]; ok {
				newNote = isNewNote(doc)
			}
		}
		switch entry.Section {
		case "tracking":
			if !newNote {
				if entry.Status == StatusClosed {
					addAt(entry.Source, CodeClosedInTracking, "error", entry.Line, entryKey(entry),
						"closed entry must move to .opencode/archive/MEMORY-ARCHIVE.md")
				} else if entry.Status == StatusUnknown {
					addAt(entry.Source, CodeMissingStatus, "error", entry.Line, entryKey(entry), "tracking entry has no status")
				}
			}
			if entry.Date == "" {
				addAt(entry.Source, CodeMissingDate, "warning", entry.Line, entryKey(entry), "tracking entry has no date")
			}
		case "archive":
			if !newNote {
				if entry.Status == StatusActive {
					addAt(entry.Source, CodeActiveInArchive, "error", entry.Line, entryKey(entry), "active entry must not be in archive")
				} else if entry.Status != StatusClosed {
					addAt(entry.Source, CodeArchiveNotClosed, "error", entry.Line, entryKey(entry), "archive entry is not closed")
				}
			}
		}
	}

	for n, line := range strings.Split(readFileOrEmpty(idx.Path), "\n") {
		if isBullet(line) && len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			addAt(idx.RelPath, CodeSubBullet, "error", n+1, strings.TrimSpace(line), "sub-bullets are not allowed in MEMORY.md")
		}
	}

	issues = append(issues, repoCaseIssues(repo, docsList)...)
	for _, doc := range docs(opencode) {
		info, known := byPath[doc]
		v2 := known && isV2(info)
		if !linked[doc] {
			severity := "warning"
			if v2 {
				severity = "error"
			}
			issues = append(issues, Issue{
				Code: CodeOrphanDoc, Severity: severity,
				Path: filepath.ToSlash(rel(repo, doc)), Entry: filepath.ToSlash(rel(repo, doc)),
				Message: "document is not indexed from MEMORY.md or the archive",
			})
		}
		if !v2 {
			if missing := missingFrontmatter(doc); len(missing) > 0 {
				issues = append(issues, Issue{
					Code: CodeDocFrontmatter, Severity: "warning",
					Path: filepath.ToSlash(rel(repo, doc)), Entry: filepath.ToSlash(rel(repo, doc)),
					Message: "missing frontmatter fields: " + strings.Join(missing, ", "),
				})
			}
		}
	}

	issues = append(issues, filenameIssues(docsList)...)

	for _, d := range docsList {
		if isV2(d) {
			issues = append(issues, validateDoc(d)...)
		}
	}
	for topic, group := range duplicatedTopics(docsList) {
		for _, d := range group {
			issues = append(issues, Issue{
				Code: CodeTopicDuplicate, Severity: "error", Path: d.rel, Entry: d.rel,
				Message: fmt.Sprintf("topic %q has %d active task documents; append to the existing one", topic, len(group)),
			})
		}
	}
	allStatuses := append(append(append([]string{}, TaskStatuses...), NoteStatuses...), MemoryStatuses...)
	issues = append(issues, compareIndexStatus(idx, byPath, allStatuses)...)

	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Path != issues[j].Path {
			return issues[i].Path < issues[j].Path
		}
		if issues[i].Line != issues[j].Line {
			return issues[i].Line < issues[j].Line
		}
		return issues[i].Code < issues[j].Code
	})
	return issues, nil
}

func entryKey(e Entry) string {
	if e.Target != "" {
		return e.Target
	}
	return e.Title
}

func cleanTarget(target string) string {
	target = strings.TrimSpace(target)
	target = strings.TrimPrefix(target, "<")
	target = strings.TrimSuffix(target, ">")
	if i := strings.IndexByte(target, '#'); i >= 0 {
		target = target[:i]
	}
	return strings.TrimSpace(target)
}

func isAbsoluteTarget(target string) bool {
	low := strings.ToLower(target)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
		strings.HasPrefix(low, "mailto:") || strings.HasPrefix(target, "#") {
		return true
	}
	return filepath.IsAbs(target) || strings.HasPrefix(target, "/")
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// loadExternalRoots reads the optional .opencode/external-roots.json file. A
// missing file means no external roots; a malformed file is an error so the
// allowlist never silently degrades into absolute_link/link_escape noise.
func loadExternalRoots(repo string) ([]string, error) {
	path := filepath.Join(repo, ".opencode", "external-roots.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg struct {
		Roots []string `json:"roots"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg.Roots, nil
}

// normalizeRoots resolves, validates, and deduplicates external roots. A
// missing root is an error: links under it would otherwise all become
// dead_link on a machine that lacks the workspace checkout.
func normalizeRoots(roots []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return nil, fmt.Errorf("resolve external root %q: %w", root, err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("external root %s: %w", abs, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("external root %s is not a directory", abs)
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
	}
	return out, nil
}

func isExternalTarget(target string, roots []string) bool {
	if target == "" || len(roots) == 0 {
		return false
	}
	cleaned := filepath.Clean(target)
	for _, root := range roots {
		if within(root, cleaned) {
			return true
		}
	}
	return false
}

// entryDisplayText removes the markdown link destination so entry length
// measures what readers see, not the length of an absolute path.
func entryDisplayText(line string) string {
	if i := strings.Index(line, "]("); i >= 0 {
		if j := strings.IndexByte(line[i+2:], ')'); j >= 0 {
			return line[:i+2] + line[i+2+j:]
		}
	}
	return line
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// resolveLink resolves a markdown target relative to the file that contains
// it, then falls back to the .opencode root. The fallback keeps legacy archive
// entries valid while new entries can live next to the documents they index.
func resolveLink(idx *Index, source, target string) string {
	repo := filepath.Dir(filepath.Dir(idx.Path))
	base := filepath.Dir(filepath.Join(repo, filepath.FromSlash(source)))
	first := filepath.Clean(filepath.Join(base, filepath.FromSlash(target)))
	if fileExists(first) {
		return first
	}
	fallback := filepath.Clean(filepath.Join(repo, ".opencode", filepath.FromSlash(target)))
	if fileExists(fallback) {
		return fallback
	}
	return first
}

func rel(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return r
}

func readFileOrEmpty(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

var vagueFilenameStems = map[string]bool{
	"deploy-prep": true,
	"run-local":   true,
	"note":        true,
	"notes":       true,
	"misc":        true,
	"tmp":         true,
	"temp":        true,
	"todo":        true,
	"draft":       true,
	"untitled":    true,
	"design":      true,
	"analysis":    true,
	"review":      true,
	"fix":         true,
	"test":        true,
	"doc":         true,
	"docs":        true,
	"index":       true,
	"readme":      true,
	"其他":          true,
	"杂项":          true,
	"临时":          true,
	"草稿":          true,
	"待定":          true,
	"未命名":         true,
	"文档":          true,
	"笔记":          true,
}

func filenameStem(path string) string {
	return strings.TrimSpace(strings.TrimSuffix(filepath.Base(path), ".md"))
}

func isVagueFilename(stem string) bool {
	return vagueFilenameStems[strings.ToLower(strings.TrimSpace(stem))]
}

// asciiTokenCount counts ASCII letter/digit runs. CJK-only names are treated
// as descriptive and skip the mismatch heuristic.
func asciiTokenCount(s string) int {
	count, inToken := 0, false
	for _, r := range s {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if !inToken {
				count++
				inToken = true
			}
			continue
		}
		inToken = false
	}
	return count
}

func normalizedFilenameText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func filenameOverlaps(stem, title, topic string) bool {
	stemNorm := normalizedFilenameText(stem)
	if stemNorm == "" {
		return true
	}
	for _, ref := range []string{title, topic} {
		refNorm := normalizedFilenameText(ref)
		if refNorm == "" {
			continue
		}
		if strings.Contains(refNorm, stemNorm) || strings.Contains(stemNorm, refNorm) {
			return true
		}
		runes := []rune(stemNorm)
		for i := 0; i+1 < len(runes); i++ {
			if strings.Contains(refNorm, string(runes[i:i+2])) {
				return true
			}
		}
	}
	return false
}

// filenameIssues enforces the flat-tracking naming rules. It only applies to
// active tracking documents: archive files are cold storage and keep their
// historical names.
func filenameIssues(docsList []docInfo) []Issue {
	var issues []Issue
	byName := map[string][]docInfo{}
	for _, d := range docsList {
		if d.kind != docTracking {
			continue
		}
		stem := filenameStem(d.path)
		key := strings.ToLower(stem)
		byName[key] = append(byName[key], d)

		vague := isVagueFilename(stem)
		if vague {
			severity := "warning"
			if isV2(d) {
				severity = "error"
			}
			issues = append(issues, Issue{
				Code: CodeVagueFilename, Severity: severity, Path: d.rel, Entry: d.rel,
				Message: fmt.Sprintf("filename %q is too generic; use a content-specific name", stem),
			})
		}
		if utf8.RuneCountInString(stem) < 4 {
			issues = append(issues, Issue{
				Code: CodeFilenameShort, Severity: "warning", Path: d.rel, Entry: d.rel,
				Message: fmt.Sprintf("filename %q is shorter than 4 runes", stem),
			})
		}
		if !vague && asciiTokenCount(stem) <= 2 {
			if title := docTitle(d); title != "" && !filenameOverlaps(stem, title, d.topic) {
				issues = append(issues, Issue{
					Code: CodeFilenameMismatch, Severity: "warning", Path: d.rel, Entry: d.rel,
					Message: fmt.Sprintf("filename %q does not share a meaningful term with title %q", stem, title),
				})
			}
		}
	}
	for name, group := range byName {
		if len(group) < 2 {
			continue
		}
		for _, d := range group {
			issues = append(issues, Issue{
				Code: CodeDuplicateFilename, Severity: "error", Path: d.rel, Entry: d.rel,
				Message: fmt.Sprintf("filename %q is used by %d tracking documents", name, len(group)),
			})
		}
	}
	return issues
}

func docs(opencode string) []string {
	var out []string
	for _, dir := range []string{"tracking", "memory", "archive/tracking"} {
		root := filepath.Join(opencode, dir)
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
				return nil
			}
			out = append(out, path)
			return nil
		})
	}
	return out
}

func missingFrontmatter(path string) []string {
	body := readFileOrEmpty(path)
	if !strings.HasPrefix(strings.TrimSpace(body), "---") {
		return []string{"frontmatter"}
	}
	parts := strings.SplitN(strings.TrimPrefix(strings.TrimSpace(body), "---"), "\n---", 2)
	if len(parts) != 2 {
		return []string{"frontmatter"}
	}
	fields := map[string]bool{}
	for _, line := range strings.Split(parts[0], "\n") {
		if i := strings.IndexByte(line, ':'); i > 0 {
			fields[strings.TrimSpace(line[:i])] = true
		}
	}
	var missing []string
	for _, key := range []string{"type", "date"} {
		if !fields[key] {
			missing = append(missing, key)
		}
	}
	return missing
}

// Load reads the baseline. A missing file is an empty baseline, not an error.
func loadBaseline(repo string) Baseline {
	path := filepath.Join(repo, ".opencode", baselineName)
	b, err := os.ReadFile(path)
	if err != nil {
		return Baseline{Version: 1}
	}
	var base Baseline
	if err := json.Unmarshal(b, &base); err != nil {
		return Baseline{Version: 1}
	}
	if base.Version == 0 {
		base.Version = 1
	}
	return base
}

func writeBaseline(repo string, issues []Issue) error {
	keys := map[string]bool{}
	for _, issue := range issues {
		keys[fingerprint(issue)] = true
	}
	base := Baseline{Version: 1}
	for key := range keys {
		base.Issues = append(base.Issues, key)
	}
	sort.Strings(base.Issues)
	body, err := json.MarshalIndent(base, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	path := filepath.Join(repo, ".opencode", baselineName)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o644)
}

func fingerprint(issue Issue) string {
	return strings.Join([]string{issue.Code, issue.Path, issue.Entry}, "|")
}

// Coverage summarizes whether tracking/memory documents are reachable from
// the index. It is display-only; Lint owns the pass/fail rules.
type Coverage struct {
	Total       int      `json:"total"`
	Linked      int      `json:"linked"`
	Orphans     int      `json:"orphans"`
	OrphanPaths []string `json:"orphan_paths,omitempty"`
}

// DocCoverage walks .opencode/tracking and .opencode/memory and compares them
// with the links in the index + archive.
func DocCoverage(repo string, idx *Index) Coverage {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return Coverage{}
	}
	opencode := filepath.Join(repo, ".opencode")
	linked := map[string]bool{}
	for _, link := range idx.Links {
		target := cleanTarget(link.Target)
		if target == "" || isAbsoluteTarget(target) {
			continue
		}
		abs := resolveLink(idx, link.Source, target)
		linked[abs] = true
	}
	cov := Coverage{}
	for _, doc := range docs(opencode) {
		cov.Total++
		if linked[doc] {
			cov.Linked++
		} else {
			cov.Orphans++
			cov.OrphanPaths = append(cov.OrphanPaths, filepath.ToSlash(rel(repo, doc)))
		}
	}
	return cov
}

// Check is the single entry point used by the CLI, the guard, and the viewer.
func Check(repo string, opts Options) (*Result, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	res := &Result{
		Repo: repo, Issues: []Issue{}, NewIssues: []Issue{},
		Strict: opts.Strict, WarningsAsErrors: opts.WarningsAsErrors,
	}
	idx, err := Load(repo)
	if errors.Is(err, os.ErrNotExist) {
		return res, nil
	}
	if err != nil {
		return nil, err
	}
	res.Found = true
	res.Path = idx.RelPath
	issues, err := LintWithOptions(repo, idx, opts)
	if err != nil {
		return nil, err
	}
	res.Issues = issues
	base := loadBaseline(repo)
	known := map[string]bool{}
	for _, key := range base.Issues {
		known[key] = true
	}
	current := map[string]bool{}
	for _, issue := range issues {
		key := fingerprint(issue)
		current[key] = true
		if !known[key] {
			res.NewIssues = append(res.NewIssues, issue)
			if issue.Severity == "error" {
				res.NewErrors++
			} else {
				res.NewWarnings++
			}
		}
		if issue.Severity == "error" {
			res.Errors++
		} else {
			res.Warnings++
		}
	}
	for key := range known {
		if !current[key] {
			res.Stale = append(res.Stale, key)
		}
	}
	sort.Strings(res.Stale)
	if opts.WriteBaseline {
		if err := writeBaseline(repo, issues); err != nil {
			return nil, err
		}
	}
	return res, nil
}

// BaselinePath returns the baseline file path for a repository.
func BaselinePath(repo string) string {
	return filepath.Join(repo, ".opencode", baselineName)
}
