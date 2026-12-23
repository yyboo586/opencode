package memory

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Frontmatter v2 rule codes. They extend the v1 codes in memory.go and are
// only applied to documents that opt into the v2 schema (see isV2).
const (
	CodeBadFrontmatter       = "bad_frontmatter"
	CodeBadStatusEnum        = "bad_status_enum"
	CodeBadType              = "bad_type"
	CodeStatusLocation       = "status_location_mismatch"
	CodeIndexStatus          = "index_status_mismatch"
	CodeTopicDuplicate       = "topic_duplicate_active"
	CodeNoteStatusForbidden  = "note_status_forbidden"
	CodeTimelineMissingEntry = "timeline_missing_entry"
	CodeTimelineOrder        = "timeline_order"
)

// V2CutoverDate is the first creation date that requires the v2 schema even
// when a document forgot to declare topic or template.
const V2CutoverDate = "2026-10-25"

// NoteTemplate is the current timeline-note template. Note documents using it
// carry no status: tracking/ means active, archive/tracking/ means archived.
const NoteTemplate = "note-v1"

// TaskStatuses, NoteStatuses and MemoryStatuses are the only legal status
// values. Tasks are frozen legacy documents: they keep their old lifecycle.
// note-v1 has no status at all; the legacy topic-note-v1 keeps the old note
// statuses until it is migrated or archived.
var (
	TaskStatuses   = []string{"未开始", "进行中", "受阻", "已完成", "已放弃", "已被取代"}
	NoteStatuses   = []string{"探索中", "已放弃", "已被取代"}
	MemoryStatuses = []string{"现行", "已过时", "已被取代"}

	taskActive = map[string]bool{"未开始": true, "进行中": true, "受阻": true}
	noteActive = map[string]bool{"探索中": true}

	typeStatuses = map[string][]string{
		"task":      TaskStatuses,
		"note":      NoteStatuses,
		"knowledge": MemoryStatuses,
		"howto":     MemoryStatuses,
	}

	timelineEntryRE = regexp.MustCompile(`^###\s+(20\d{2}-\d{2}-\d{2})(?:\s|$)`)
)

// frontmatter is the flat key/value view of a YAML header. Nested blocks and
// list continuations are ignored on purpose: the schema only uses scalars.
type frontmatter struct {
	has    bool
	fields map[string]string
}

func (f frontmatter) get(key string) string { return f.fields[key] }

// docKind says which lifecycle bucket a document belongs to.
type docKind int

const (
	docTracking docKind = iota
	docMemory
	docArchive
)

// docInfo is the parsed metadata of one memory document.
type docInfo struct {
	path     string // absolute
	rel      string // slash path relative to the repository root
	kind     docKind
	body     string
	fm       frontmatter
	docType  string
	status   string
	topic    string
	date     string
	updated  string
	summary  string
	template string
}

// parseFrontmatter reads the leading YAML block. Values are trimmed and
// unquoted; nested lines (indented) are skipped so legacy Obsidian metadata
// blocks do not leak into the schema.
func parseFrontmatter(body string) frontmatter {
	fm := frontmatter{fields: map[string]string{}}
	body = strings.TrimPrefix(body, "\ufeff")
	lines := strings.Split(body, "\n")
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			start = i
			break
		}
		if strings.TrimSpace(line) != "" {
			return fm
		}
	}
	if start < 0 {
		return fm
	}
	end := -1
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return fm
	}
	fm.has = true
	for _, line := range lines[start+1 : end] {
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		i := strings.IndexByte(line, ':')
		if i <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:i]))
		val := strings.TrimSpace(line[i+1:])
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		fm.fields[key] = val
	}
	return fm
}

func newDoc(repo, path string, kind docKind) docInfo {
	body, _ := os.ReadFile(path)
	fm := parseFrontmatter(string(body))
	rel, err := filepath.Rel(repo, path)
	if err != nil {
		rel = path
	}
	return docInfo{
		path:     path,
		rel:      filepath.ToSlash(rel),
		kind:     kind,
		body:     string(body),
		fm:       fm,
		docType:  fm.get("type"),
		status:   fm.get("status"),
		topic:    fm.get("topic"),
		date:     fm.get("date"),
		updated:  fm.get("updated"),
		summary:  fm.get("summary"),
		template: fm.get("template"),
	}
}

// collectDocs walks tracking/, memory/ and archive/tracking/. A missing
// directory is normal (repositories that never archived anything).
func collectDocs(repo string) []docInfo {
	var out []docInfo
	dirs := []struct {
		rel  string
		kind docKind
	}{
		{"tracking", docTracking},
		{"memory", docMemory},
		{"archive/tracking", docArchive},
	}
	for _, d := range dirs {
		root := filepath.Join(repo, ".opencode", filepath.FromSlash(d.rel))
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
				return nil
			}
			out = append(out, newDoc(repo, path, d.kind))
			return nil
		})
	}
	return out
}

// isV2 reports whether a document opted into the new schema. topic/template
// are explicit markers; the cutover date closes the loophole of a new document
// that forgets both.
func isV2(d docInfo) bool {
	if d.topic != "" || d.template != "" {
		return true
	}
	return d.date >= V2CutoverDate
}

// isNewNote reports whether the document uses the status-less timeline note
// schema. Active/archive is expressed by location only.
func isNewNote(d docInfo) bool {
	return d.docType == "note" && d.template == NoteTemplate
}

func inList(v string, list []string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// activeStatus reports whether a status belongs to an active task or an
// exploratory note. Active documents sort before history in search.
func activeStatus(status string) bool {
	return taskActive[status] || noteActive[status]
}

func validDate(v string) bool {
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

// validateDoc applies the structural rules to one document. Field completeness
// and formatting are deliberately not enforced: only the fields used for
// routing, sorting, grouping and display are required.
func validateDoc(d docInfo) []Issue {
	var issues []Issue
	add := func(code, severity, message string) {
		issues = append(issues, Issue{
			Code: code, Severity: severity, Path: d.rel, Entry: d.rel, Message: message,
		})
	}

	newNote := isNewNote(d)
	for _, key := range []string{"title", "type", "date", "repo"} {
		if d.fm.get(key) == "" {
			add(CodeBadFrontmatter, "error", "missing required field: "+key)
		}
	}
	if d.date != "" && !validDate(d.date) {
		add(CodeBadFrontmatter, "error", "invalid date: "+d.date)
	}
	if d.updated != "" && !validDate(d.updated) {
		add(CodeBadFrontmatter, "error", "invalid updated: "+d.updated)
	}

	statuses, typeOK := typeStatuses[d.docType]
	if !typeOK {
		if d.docType != "" {
			add(CodeBadType, "warning", "unknown legacy type (treated as legacy), got "+d.docType)
		}
	} else if d.status != "" && !inList(d.status, statuses) {
		add(CodeBadStatusEnum, "error", fmt.Sprintf("status %q is not allowed for type %s (%s)", d.status, d.docType, strings.Join(statuses, "/")))
	}
	if newNote && d.status != "" {
		add(CodeNoteStatusForbidden, "error", NoteTemplate+" must not declare status; active/archive is determined by location")
	}
	if newNote {
		validateTimeline(d, add)
	}

	// Location must agree with the lifecycle state. Unknown legacy types are
	// skipped: they predate the schema and cannot be routed by type.
	switch d.kind {
	case docTracking:
		switch d.docType {
		case "", "task":
			if d.status != "" && !taskActive[d.status] {
				add(CodeStatusLocation, "error", "tracking/ tasks must be 未开始/进行中/受阻, got "+d.status)
			}
		case "note":
			if !newNote && d.status != "" && !noteActive[d.status] {
				add(CodeStatusLocation, "error", "tracking/ legacy notes must be 探索中, got "+d.status)
			}
		default:
			if _, known := typeStatuses[d.docType]; known {
				add(CodeStatusLocation, "error", "tracking/ only holds type: note (task is legacy), got "+d.docType)
			}
		}
	case docArchive:
		switch d.docType {
		case "", "task":
			if d.status != "" && taskActive[d.status] {
				add(CodeStatusLocation, "error", "archive/tracking/ only holds terminal task statuses, got "+d.status)
			}
		case "note":
			if !newNote && d.status != "" && noteActive[d.status] {
				add(CodeStatusLocation, "error", "archive/tracking/ only holds terminal legacy note statuses, got "+d.status)
			}
		default:
			if _, known := typeStatuses[d.docType]; known {
				add(CodeStatusLocation, "error", "archive/tracking/ only holds type: note (task is legacy), got "+d.docType)
			}
		}
	case docMemory:
		if d.docType == "task" || d.docType == "note" {
			add(CodeStatusLocation, "error", "memory/ must not hold type: task|note, got "+d.docType)
		}
		if _, known := typeStatuses[d.docType]; known && d.status != "" && !inList(d.status, MemoryStatuses) {
			add(CodeStatusLocation, "error", "memory/ status must be 现行/已过时/已被取代, got "+d.status)
		}
	}
	return issues
}

// validateTimeline enforces the note-v1 journal shape: at least one dated
// entry, ordered oldest to newest. Entry bodies stay free-form.
func validateTimeline(d docInfo, add func(code, severity, message string)) {
	var dates []string
	for _, line := range strings.Split(d.body, "\n") {
		if m := timelineEntryRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			dates = append(dates, m[1])
		}
	}
	if len(dates) == 0 {
		add(CodeTimelineMissingEntry, "error", "note-v1 needs at least one '### YYYY-MM-DD' timeline entry")
		return
	}
	for i := 1; i < len(dates); i++ {
		if dates[i] < dates[i-1] {
			add(CodeTimelineOrder, "error", "timeline entries must be in non-decreasing date order; found "+dates[i]+" after "+dates[i-1])
			return
		}
	}
}

// templateSections returns the required "## " headings of a template.
func templateSections(dir, name string) ([]string, bool) {
	if dir == "" || name == "" {
		return nil, false
	}
	body, err := os.ReadFile(filepath.Join(dir, name+".md"))
	if err != nil {
		return nil, false
	}
	var sections []string
	for _, line := range strings.Split(string(body), "\n") {
		if strings.HasPrefix(line, "## ") {
			sections = append(sections, strings.TrimSpace(strings.TrimPrefix(line, "## ")))
		}
	}
	return sections, true
}

// defaultTemplateDir is the workspace-level template location.
func defaultTemplateDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "opencode", "templates", "tracking")
}

// duplicatedActiveTopics returns topics carried by more than one active
// document of the given type. It is used for legacy tasks only; multiple
// timeline notes may share a topic.
func duplicatedActiveTopics(docs []docInfo, docType string, active map[string]bool) map[string][]docInfo {
	byTopic := map[string][]docInfo{}
	for _, d := range docs {
		if d.kind != docTracking || !isV2(d) || d.docType != docType {
			continue
		}
		if !active[d.status] || d.topic == "" {
			continue
		}
		byTopic[d.topic] = append(byTopic[d.topic], d)
	}
	out := map[string][]docInfo{}
	for topic, group := range byTopic {
		if len(group) > 1 {
			out[topic] = group
		}
	}
	return out
}

// duplicatedTopics returns the topics carried by more than one active task.
func duplicatedTopics(docs []docInfo) map[string][]docInfo {
	return duplicatedActiveTopics(docs, "task", taskActive)
}

// indexWord returns the exact status word used on an index line.
func indexWord(line string, statuses []string) string {
	best := ""
	for _, s := range statuses {
		if strings.Contains(line, s) && len(s) > len(best) {
			best = s
		}
	}
	return best
}

// compareIndexStatus checks that every index line mirrors its document's
// frontmatter status.
func compareIndexStatus(idx *Index, docs map[string]docInfo, statuses []string) []Issue {
	var issues []Issue
	for _, entry := range idx.Entries {
		if entry.Target == "" {
			continue
		}
		target := cleanTarget(entry.Target)
		if target == "" || isAbsoluteTarget(target) {
			continue
		}
		abs := resolveLink(idx, entry.Source, target)
		d, ok := docs[abs]
		if !ok || !isV2(d) || d.status == "" {
			continue
		}
		word := indexWord(entry.Text, statuses)
		if word == "" {
			continue // missing_status already covers this
		}
		if word != d.status {
			issues = append(issues, Issue{
				Code: CodeIndexStatus, Severity: "error", Path: entry.Source, Line: entry.Line,
				Entry:   entry.Target,
				Message: fmt.Sprintf("index says %s but document says %s", word, d.status),
			})
		}
	}
	return issues
}

// SearchHit is one search result.
type SearchHit struct {
	Status string
	Active bool
	Path   string
	Line   int
	Text   string
}

// Search matches keyword against topic, title, filename and body. Active
// documents come first, then history.
func Search(repo, keyword string, limit int) ([]SearchHit, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	kw := strings.ToLower(keyword)
	if kw == "" {
		return nil, nil
	}
	var hits []SearchHit
	for _, d := range collectDocs(repo) {
		title := d.fm.get("title")
		if title == "" {
			title = firstHeading(d.body)
		}
		hit := SearchHit{
			Status: d.status,
			// Tracking docs are active by location; current memory docs are
			// active by status; archived/stale docs sort after both.
			Active: d.kind == docTracking || activeStatus(d.status) || (d.kind == docMemory && d.status == "现行"),
			Path:   relTo(d.path, filepath.Join(repo, ".opencode")),
		}
		switch {
		case strings.Contains(strings.ToLower(d.topic), kw), strings.Contains(strings.ToLower(title), kw),
			strings.Contains(strings.ToLower(filepath.Base(d.path)), kw):
			hit.Text = title
		default:
			for i, line := range strings.Split(d.body, "\n") {
				if strings.Contains(strings.ToLower(line), kw) {
					hit.Line = i + 1
					hit.Text = strings.TrimSpace(line)
					break
				}
			}
		}
		if hit.Text != "" {
			hits = append(hits, hit)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Active != hits[j].Active {
			return hits[i].Active
		}
		if hits[i].Path != hits[j].Path {
			return hits[i].Path < hits[j].Path
		}
		return hits[i].Line < hits[j].Line
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// Stats summarizes the memory tree for the periodic template review.
type Stats struct {
	Total          int
	ByType         map[string]int
	ByStatus       map[string]int
	Topics         int
	DuplicateTopic []string
	Archive        int
	Orphan         int
	AverageBytes   int
	LargestPath    string
	LargestBytes   int
	Sections       map[string]int
}

// Analyze walks the tree and aggregates the numbers used by --stats.
func Analyze(repo string) (*Stats, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return nil, err
	}
	docs := collectDocs(repo)
	st := &Stats{
		ByType: map[string]int{}, ByStatus: map[string]int{}, Sections: map[string]int{},
	}
	topics := map[string]bool{}
	missing := map[string]int{}
	for _, d := range docs {
		st.Total++
		st.ByType[d.docType]++
		st.ByStatus[d.status]++
		if d.kind == docArchive {
			st.Archive++
		}
		if d.topic != "" {
			topics[d.topic] = true
		}
		size := len(d.body)
		st.AverageBytes += size
		if size > st.LargestBytes {
			st.LargestBytes, st.LargestPath = size, d.rel
		}
		if d.template != "" {
			if sections, ok := templateSections(defaultTemplateDir(), d.template); ok {
				for _, s := range sections {
					if !strings.Contains(d.body, "## "+s) {
						missing[s]++
					}
				}
			}
		}
	}
	if st.Total > 0 {
		st.AverageBytes /= st.Total
	}
	st.Topics = len(topics)
	dupes := map[string]bool{}
	for topic := range duplicatedTopics(docs) {
		dupes[topic] = true
	}
	for topic := range dupes {
		st.DuplicateTopic = append(st.DuplicateTopic, topic)
	}
	sort.Strings(st.DuplicateTopic)
	idx, err := Load(repo)
	if err == nil {
		st.Orphan = DocCoverage(repo, idx).Orphans
	}
	st.Sections = missing
	return st, nil
}

func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

func docTitle(d docInfo) string {
	if t := d.fm.get("title"); t != "" {
		return t
	}
	if h := firstHeading(d.body); h != "" {
		return h
	}
	return strings.TrimSuffix(filepath.Base(d.path), ".md")
}

func relTo(path, base string) string {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
