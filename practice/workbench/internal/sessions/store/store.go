package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

// ErrInvalidMonth is returned when a month filter is not "YYYY-MM".
var ErrInvalidMonth = errors.New("invalid month, want YYYY-MM")

type Store struct {
	db *sql.DB
	// hasSessionPart marks the opencode 2.4.1+ layout, where assistant parts
	// live in session_part instead of session_message.data.content. The table
	// is absent on older databases, so it is probed but not required.
	hasSessionPart bool
	agy            *agySource
}

// OpenSources opens any available subset of the opencode SQLite database and
// the Antigravity CLI brain directory. A missing path on one side is tolerated
// as long as the other source is available; if a database file exists but fails
// to open or fails schema validation, that error is returned immediately.
func OpenSources(dbPath, agyDir string) (*Store, error) {
	var st *Store
	if dbPath != "" {
		if info, err := os.Stat(dbPath); err == nil && !info.IsDir() {
			opened, openErr := Open(dbPath)
			if openErr != nil {
				return nil, openErr
			}
			st = opened
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat %s: %w", dbPath, err)
		}
	}
	var agy *agySource
	if agyDir != "" {
		if info, err := os.Stat(agyDir); err == nil && info.IsDir() {
			agy = newAgySource(agyDir)
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			if st != nil {
				st.Close()
			}
			return nil, fmt.Errorf("stat %s: %w", agyDir, err)
		}
	}
	if st == nil && agy == nil {
		return nil, fmt.Errorf("没有可用的会话数据源（opencode=%q，agy=%q 均不存在）", dbPath, agyDir)
	}
	if st == nil {
		st = &Store{}
	}
	st.agy = agy
	return st, nil
}

// HasOpenCode reports whether the opencode SQLite source is active.
func (s *Store) HasOpenCode() bool { return s.db != nil }

// HasAgy reports whether the Antigravity CLI transcript source is active.
func (s *Store) HasAgy() bool { return s.agy != nil }

// Open opens the SQLite database at path in read-write mode without creating
// it (mode=rw: missing file → error). Writes coexist with live opencode
// instances via WAL + busy_timeout. The returned Store is safe for concurrent
// use; caller must Close it.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=rw&_pragma=busy_timeout(5000)", path))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	db.SetMaxOpenConns(4)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping %s: %w", path, err)
	}
	have, err := probeSchema(db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Store{db: db, hasSessionPart: have["session_part"]}, nil
}

// OpenFromDB wraps an existing database connection (used by tests to inject
// the fixture DB). Caller keeps ownership of db lifecycle alongside the
// returned Store.
func OpenFromDB(db *sql.DB) (*Store, error) {
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	have, err := probeSchema(db)
	if err != nil {
		return nil, err
	}
	return &Store{db: db, hasSessionPart: have["session_part"]}, nil
}

// probeTables are the storage tables the viewer requires. opencode's DB
// layout is internal and has already drifted within v2.x; a missing table
// means an opencode upgrade changed storage — fail at startup with that hint
// instead of serving per-request SQL errors. session_part is probed
// separately: it only exists from 2.4.1 and older databases must still work.
var probeTables = [...]string{"session", "message", "part", "todo", "session_v2", "session_message"}

func probeSchema(db *sql.DB) (map[string]bool, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return nil, fmt.Errorf("probe schema: %w", err)
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("probe schema: %w", err)
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("probe schema: %w", err)
	}
	for _, t := range probeTables {
		if !have[t] {
			return nil, fmt.Errorf("storage schema drift: table %q missing — opencode 升级改了存储结构？(viewer 依赖 %v)", t, probeTables)
		}
	}
	return have, nil
}

func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// sessionIsV2 reports whether the session lives in the v2 tables
// (session_v2/session_message) instead of the legacy ones.
func (s *Store) sessionIsV2(ctx context.Context, id string) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_v2 WHERE id = ?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("session source %s: %w", id, err)
	}
	return n > 0, nil
}

type Session struct {
	ID               string  `json:"id"`
	Source           string  `json:"source,omitempty"`
	Title            string  `json:"title"`
	Directory        string  `json:"directory"`
	Agent            string  `json:"agent"`
	ModelID          string  `json:"model_id"`
	ProviderID       string  `json:"provider_id"`
	Cost             float64 `json:"cost"`
	TokensInput      int64   `json:"tokens_input"`
	TokensOutput     int64   `json:"tokens_output"`
	TokensReasoning  int64   `json:"-"`
	TokensCacheRead  int64   `json:"-"`
	TokensCacheWrite int64   `json:"-"`
	TimeCreated      int64   `json:"time_created"`
	TimeUpdated      int64   `json:"time_updated"`
	TimeIdle         int64   `json:"-"`
	ParentID         string  `json:"parent_id,omitempty"`
	ParentTitle      string  `json:"parent_title,omitempty"`
	Running          bool    `json:"running,omitempty"`
	Usage            *Usage  `json:"usage,omitempty"`
	MessageCount     int64   `json:"message_count"`
}

// Usage is one session's provider-reported token usage for a period.
type Usage struct {
	Calls      int64 `json:"calls"`
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	Reasoning  int64 `json:"reasoning"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
	Total      int64 `json:"total"`
}

// setTotal recomputes Total from the provider-reported components. Cache
// read/write are included because providers bill them as input tokens; output
// already excludes reasoning and input excludes the cache prefix, so the five
// components must be summed explicitly.
func (u *Usage) setTotal() {
	u.Total = u.Input + u.CacheRead + u.CacheWrite + u.Output + u.Reasoning
}

// Summary aggregates the filtered set, not just the visible page. Calls is
// nil for the all-time scope: counting every assistant call across both
// storage generations is a multi-second scan on the real DB, while the
// session-level tokens_* counters already answer "how many tokens".
type Summary struct {
	Sessions   int    `json:"sessions"`
	Calls      *int64 `json:"calls,omitempty"`
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	Reasoning  int64  `json:"reasoning"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
	Total      int64  `json:"total"`
}

// Period describes the usage window. Scope "all" leaves From/To zero.
type Period struct {
	Scope string `json:"scope"`
	From  int64  `json:"from,omitempty"`
	To    int64  `json:"to,omitempty"`
}

// SessionList is one page of sessions plus the summary for the whole
// filtered set.
type SessionList struct {
	Items   []Session `json:"items"`
	Total   int       `json:"total"`
	Summary Summary   `json:"summary"`
	Period  Period    `json:"period"`
}

// Usage scopes and sort modes accepted by SessionFilter.
const (
	ScopeAll   = "all"
	ScopeToday = "today"
	Scope7d    = "7d"
	SortRecent = "recent"
	SortUsage  = "usage"
)

// runningWindowMS is how recently a session must have changed after its last
// idle timestamp to earn the "running" badge. It is a display heuristic, not
// a live state.
const runningWindowMS = 10 * 60 * 1000

type Facet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type Meta struct {
	Dirs   []Facet `json:"dirs"`
	Repos  []Facet `json:"repos"`
	Months []Facet `json:"months"`
}

type SessionFilter struct {
	Source              string
	Dir, Repo, Q, Month string
	Limit, Offset       int
	// TopOnly hides subagent sessions (rows carrying a parent_id).
	TopOnly bool
	// Scope is all|today|7d (empty = all). today/7d use From/To to slice
	// assistant-message usage; all uses the session-level tokens_* counters.
	Scope string
	// Sort is recent|usage (empty = recent). usage sorts by the period's
	// total billed tokens (input + cache read/write + output + reasoning)
	// descending.
	Sort string
	// From/To are the UTC-millisecond period bounds [From, To) for today/7d.
	From, To int64
	// Now is the current UTC-millisecond time for the running badge. Zero
	// falls back to time.Now (tests inject a fixed value).
	Now int64
}

type modelJSON struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
}

const sessionCols = `id, title, directory, COALESCE(agent,''), COALESCE(model,''), cost,
	COALESCE(tokens_input,0), COALESCE(tokens_output,0), COALESCE(tokens_reasoning,0),
	COALESCE(tokens_cache_read,0), COALESCE(tokens_cache_write,0),
	time_created, time_updated, COALESCE(parent_id,''), COALESCE(time_idle,0)`

// sessionUnion lists every session from both generations: v2 rows (for
// migrated sessions these are the authoritative, still-updated copies) plus
// old-table rows v2 never migrated — e.g. sessions a v1 binary wrote after
// the upgrade. All nullable columns are coalesced: v2 may leave title NULL
// (title generation failed), and NULL cost/tokens would break row scanning
// the same way. parent_id feeds the top-level-only filter (subagent sessions
// carry their parent's id); time_idle is v2-only, so the legacy branch
// reports 0 (never idle) and the running badge falls back to time_updated.
const sessionUnion = `
SELECT id, COALESCE(title,'') AS title, COALESCE(directory,'') AS directory,
       COALESCE(agent,'') AS agent, COALESCE(model,'') AS model,
       COALESCE(cost,0) AS cost, COALESCE(tokens_input,0) AS tokens_input,
       COALESCE(tokens_output,0) AS tokens_output, COALESCE(tokens_reasoning,0) AS tokens_reasoning,
       COALESCE(tokens_cache_read,0) AS tokens_cache_read,
       COALESCE(tokens_cache_write,0) AS tokens_cache_write,
       time_created, time_updated, COALESCE(parent_id,'') AS parent_id,
       COALESCE(time_idle,0) AS time_idle
  FROM session_v2
 UNION ALL
SELECT id, COALESCE(title,''), COALESCE(directory,''), COALESCE(agent,''),
       COALESCE(model,''), COALESCE(cost,0), COALESCE(tokens_input,0), COALESCE(tokens_output,0),
       COALESCE(tokens_reasoning,0), COALESCE(tokens_cache_read,0), COALESCE(tokens_cache_write,0),
       time_created, time_updated, COALESCE(parent_id,''), 0
  FROM session
 WHERE id NOT IN (SELECT id FROM session_v2)`

func scanSession(row interface{ Scan(...any) error }) (Session, error) {
	var (
		s     Session
		model string
	)
	err := row.Scan(&s.ID, &s.Title, &s.Directory, &s.Agent, &model, &s.Cost,
		&s.TokensInput, &s.TokensOutput, &s.TokensReasoning,
		&s.TokensCacheRead, &s.TokensCacheWrite,
		&s.TimeCreated, &s.TimeUpdated, &s.ParentID, &s.TimeIdle)
	if err != nil {
		return Session{}, err
	}
	var mj modelJSON
	if model != "" && json.Unmarshal([]byte(model), &mj) == nil && mj.ID != "" {
		s.ModelID, s.ProviderID = mj.ID, mj.ProviderID
	} else if model != "" {
		s.ModelID = model
	}
	s.Source = SourceOpenCode
	return s, nil
}

// Meta returns distinct directories and months (YYYY-MM of time_updated) with
// session counts, each facet list sorted by value. Repos merges the directory
// facets by repo name (path base name), so one repository with sessions under
// different checkout prefixes shows up as a single entry.
func (s *Store) Meta(ctx context.Context) (*Meta, error) {
	m := &Meta{Dirs: []Facet{}, Repos: []Facet{}, Months: []Facet{}}
	monthCounts := map[string]int{}
	if s.db != nil {
		if err := facets(ctx, s.db, &m.Dirs, `SELECT COALESCE(directory,''), COUNT(*) FROM (`+sessionUnion+`) GROUP BY 1`); err != nil {
			return nil, err
		}
		m.Repos = reposFromDirs(m.Dirs)
		var dbMonths []Facet
		if err := facets(ctx, s.db, &dbMonths, `SELECT strftime('%Y-%m', time_updated/1000, 'unixepoch'), COUNT(*) FROM (`+sessionUnion+`) GROUP BY 1`); err != nil {
			return nil, err
		}
		for _, f := range dbMonths {
			monthCounts[f.Value] += f.Count
		}
	}
	if s.agy != nil {
		parsed, err := s.agy.loadAll()
		if err != nil {
			return nil, err
		}
		for _, p := range parsed {
			if p.session.TimeUpdated > 0 {
				ym := time.UnixMilli(p.session.TimeUpdated).UTC().Format("2006-01")
				monthCounts[ym]++
			}
		}
	}
	for ym, cnt := range monthCounts {
		m.Months = append(m.Months, Facet{Value: ym, Count: cnt})
	}
	sort.Slice(m.Months, func(i, j int) bool { return m.Months[i].Value < m.Months[j].Value })
	return m, nil
}

// repoName is a session directory's repository identity: the path's base
// name. Sessions run at a repo root in practice, and one repository checked
// out (or mounted) under different prefixes collapses to the same name. An
// empty or "/" directory has no repo name.
func repoName(dir string) string {
	if d := strings.TrimRight(dir, "/"); d != "" {
		return filepath.Base(d)
	}
	return ""
}

// reposFromDirs merges per-directory counts into per-repository counts.
func reposFromDirs(dirs []Facet) []Facet {
	counts := make(map[string]int)
	for _, d := range dirs {
		counts[repoName(d.Value)] += d.Count
	}
	out := make([]Facet, 0, len(counts))
	for name, n := range counts {
		out = append(out, Facet{Value: name, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return out
}

func facets(ctx context.Context, db *sql.DB, dst *[]Facet, q string) error {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return fmt.Errorf("facets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f Facet
		if err := rows.Scan(&f.Value, &f.Count); err != nil {
			return err
		}
		*dst = append(*dst, f)
	}
	sort.Slice(*dst, func(i, j int) bool { return (*dst)[i].Value < (*dst)[j].Value })
	return rows.Err()
}

// ListSessions is the legacy list shape: sessions matching the filter, ordered
// by time_updated descending, each with its message count. It keeps the
// pre-usage-view behaviour and ignores Scope/Sort. New callers that need the
// period summary should use ListSessionsPage.
//
// Month must be "YYYY-MM" (matched against time_updated) or empty; anything
// else → ErrInvalidMonth. Repo expands to every directory whose repo name
// matches (empty set → no sessions). total is the count matching the filter,
// ignoring Limit/Offset. Limit<=0 → 50, capped at 200; Offset<0 → 0.
func (s *Store) ListSessions(ctx context.Context, f SessionFilter) ([]Session, int, error) {
	list, err := s.listSessions(ctx, f, false)
	if err != nil {
		return nil, 0, err
	}
	return list.Items, list.Total, nil
}

// ListSessionsPage returns one page of sessions plus the usage summary for
// every session matching the filter (not just the page). Scope selects the
// period: all uses each session's lifetime tokens_* counters (the billing
// totals opencode maintains); today/7d sum the provider-reported tokens of
// assistant messages whose time_created falls in [From,To). Sort is "usage"
// (period total tokens descending, cache and reasoning included) or "recent"
// (time_updated descending). Unknown scope/sort values are treated as
// all/recent by the store; the HTTP layer rejects them.
func (s *Store) ListSessionsPage(ctx context.Context, f SessionFilter) (*SessionList, error) {
	return s.listSessions(ctx, f, true)
}

func (s *Store) listSessions(ctx context.Context, f SessionFilter, withUsage bool) (*SessionList, error) {
	var monthStart, monthEnd int64
	if f.Month != "" {
		start, err := time.Parse("2006-01", f.Month)
		if err != nil {
			return nil, ErrInvalidMonth
		}
		monthStart = start.UnixMilli()
		monthEnd = start.AddDate(0, 1, 0).UnixMilli()
	}

	scope, sortBy := ScopeAll, SortRecent
	if withUsage {
		scope, sortBy = normalizeScope(f.Scope), normalizeSort(f.Sort)
	}
	list := &SessionList{Period: Period{Scope: scope}, Summary: Summary{}}
	if withUsage && (scope == ScopeToday || scope == Scope7d) {
		list.Period.From, list.Period.To = f.From, f.To
	}

	var all []Session
	if s.db != nil && f.Source != SourceAgy {
		ocSessions, err := s.listOpenCodeSessions(ctx, f, withUsage, scope, monthStart, monthEnd)
		if err != nil {
			return nil, err
		}
		all = append(all, ocSessions...)
	}
	if s.agy != nil && f.Source != SourceOpenCode && f.Dir == "" && f.Repo == "" {
		agySessions, err := s.listAgySessions(f, withUsage, scope, monthStart, monthEnd)
		if err != nil {
			return nil, err
		}
		all = append(all, agySessions...)
	}

	if withUsage {
		calls := int64(0)
		for i := range all {
			u := all[i].Usage
			if u == nil {
				continue
			}
			list.Summary.Input += u.Input
			list.Summary.Output += u.Output
			list.Summary.Reasoning += u.Reasoning
			list.Summary.CacheRead += u.CacheRead
			list.Summary.CacheWrite += u.CacheWrite
			list.Summary.Total += u.Total
			calls += u.Calls
		}
		list.Summary.Sessions = len(all)
		if scope == ScopeToday || scope == Scope7d {
			list.Summary.Calls = &calls
		}
	}

	switch sortBy {
	case SortUsage:
		sort.SliceStable(all, func(i, j int) bool {
			ui, uj := usageTotal(all[i]), usageTotal(all[j])
			if ui != uj {
				return ui > uj
			}
			return all[i].TimeUpdated > all[j].TimeUpdated
		})
	default:
		sort.SliceStable(all, func(i, j int) bool { return all[i].TimeUpdated > all[j].TimeUpdated })
	}

	limit := clampLimit(f.Limit)
	offset := max(f.Offset, 0)
	items := []Session{}
	if offset < len(all) {
		items = append(items, all[offset:min(offset+limit, len(all))]...)
	}
	if len(items) > 0 {
		var ocIDs []string
		var ocIdx []int
		for i, it := range items {
			if it.Source != SourceAgy {
				ocIDs = append(ocIDs, it.ID)
				ocIdx = append(ocIdx, i)
			}
		}
		if len(ocIDs) > 0 && s.db != nil {
			counts, err := s.messageCounts(ctx, ocIDs)
			if err != nil {
				return nil, err
			}
			for _, i := range ocIdx {
				items[i].MessageCount = counts[items[i].ID]
			}
			if withUsage {
				ocPage := make([]Session, len(ocIdx))
				for k, i := range ocIdx {
					ocPage[k] = items[i]
				}
				if scope == ScopeAll {
					if err := s.attachCalls(ctx, ocPage); err != nil {
						return nil, err
					}
				}
				if err := s.attachParents(ctx, ocPage); err != nil {
					return nil, err
				}
				for k, i := range ocIdx {
					items[i] = ocPage[k]
				}
			}
		}
		if withUsage {
			now := f.Now
			if now == 0 {
				now = time.Now().UnixMilli()
			}
			for i := range items {
				// time_idle is the last idle timestamp, not a live flag: a
				// session is running when it changed after that timestamp
				// and the change is recent.
				items[i].Running = items[i].TimeUpdated > items[i].TimeIdle && now-items[i].TimeUpdated < runningWindowMS
			}
		}
	}
	list.Items, list.Total = items, len(all)
	return list, nil
}

func (s *Store) listOpenCodeSessions(ctx context.Context, f SessionFilter, withUsage bool, scope string, monthStart, monthEnd int64) ([]Session, error) {
	where, args := []string{"1=1"}, []any{}
	if f.Dir != "" {
		where = append(where, "COALESCE(directory,'') = ?")
		args = append(args, f.Dir)
	}
	if f.Repo != "" {
		dirs, err := s.dirsForRepo(ctx, f.Repo)
		if err != nil {
			return nil, err
		}
		if len(dirs) == 0 {
			return nil, nil
		}
		where = append(where, "directory IN ("+strings.TrimSuffix(strings.Repeat("?,", len(dirs)), ",")+")")
		for _, d := range dirs {
			args = append(args, d)
		}
	}
	if f.Q != "" {
		where = append(where, "title LIKE '%'||?||'%'")
		args = append(args, f.Q)
	}
	if f.Month != "" {
		where = append(where, "time_updated >= ? AND time_updated < ?")
		args = append(args, monthStart, monthEnd)
	}
	if f.TopOnly {
		where = append(where, "parent_id = ''")
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+sessionCols+` FROM (`+sessionUnion+`) WHERE `+strings.Join(where, " AND ")+` ORDER BY time_updated DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	var all []Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		all = append(all, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !withUsage {
		return all, nil
	}
	switch scope {
	case ScopeToday, Scope7d:
		ids := make([]string, len(all))
		for i := range all {
			ids[i] = all[i].ID
		}
		usage, err := s.usageInRange(ctx, f.From, f.To, ids)
		if err != nil {
			return nil, err
		}
		kept := make([]Session, 0, len(all))
		for _, sess := range all {
			u, ok := usage[sess.ID]
			if !ok {
				continue
			}
			sess.Usage = &u
			kept = append(kept, sess)
		}
		return kept, nil
	default:
		for i := range all {
			u := Usage{
				Input:      all[i].TokensInput,
				Output:     all[i].TokensOutput,
				Reasoning:  all[i].TokensReasoning,
				CacheRead:  all[i].TokensCacheRead,
				CacheWrite: all[i].TokensCacheWrite,
			}
			u.setTotal()
			all[i].Usage = &u
		}
		return all, nil
	}
}

func (s *Store) listAgySessions(f SessionFilter, withUsage bool, scope string, monthStart, monthEnd int64) ([]Session, error) {
	parsed, err := s.agy.loadAll()
	if err != nil {
		return nil, err
	}
	qLower := strings.ToLower(f.Q)
	out := make([]Session, 0, len(parsed))
	for _, p := range parsed {
		sess := p.session
		if qLower != "" && !strings.Contains(strings.ToLower(sess.Title), qLower) {
			continue
		}
		if f.Month != "" && (sess.TimeUpdated < monthStart || sess.TimeUpdated >= monthEnd) {
			continue
		}
		if withUsage {
			u, ok := p.usageFor(scope, f.From, f.To)
			if !ok {
				continue
			}
			sess.Usage = &u
		}
		out = append(out, sess)
	}
	return out, nil
}

func normalizeScope(scope string) string {
	switch scope {
	case ScopeToday, Scope7d:
		return scope
	default:
		return ScopeAll
	}
}

func normalizeSort(sortBy string) string {
	if sortBy == SortUsage {
		return SortUsage
	}
	return SortRecent
}

func usageTotal(s Session) int64 {
	if s.Usage == nil {
		return 0
	}
	return s.Usage.Total
}

// emptySessionList keeps the early-exit path (repo filter with no matching
// directory) shaped like the normal response.
func emptySessionList(withUsage bool, f SessionFilter) *SessionList {
	scope := ScopeAll
	if withUsage {
		scope = normalizeScope(f.Scope)
	}
	list := &SessionList{Items: []Session{}, Summary: Summary{}, Period: Period{Scope: scope}}
	if withUsage && (scope == ScopeToday || scope == Scope7d) {
		list.Period.From, list.Period.To = f.From, f.To
		calls := int64(0)
		list.Summary.Calls = &calls
	}
	return list
}

// usageInRange sums assistant-message tokens per session for [from,to),
// restricted to ids (the filtered session set). v2 rows are authoritative;
// legacy rows are read only for sessions v2 never migrated, so migrated
// copies cannot double-count.
func (s *Store) usageInRange(ctx context.Context, from, to int64, ids []string) (map[string]Usage, error) {
	out := map[string]Usage{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, 0, len(ids)+2)
	args = append(args, from, to)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx,
		`WITH r AS (
		   SELECT session_id, json_extract(data,'$.tokens') AS tok
		     FROM session_message
		    WHERE type = 'assistant' AND time_created >= ? AND time_created < ?
		      AND session_id IN (`+ph+`)
		 )
		 SELECT session_id, COUNT(*),
		        COALESCE(SUM(json_extract(tok,'$.input')),0),
		        COALESCE(SUM(json_extract(tok,'$.output')),0),
		        COALESCE(SUM(json_extract(tok,'$.reasoning')),0),
		        COALESCE(SUM(json_extract(tok,'$.cache.read')),0),
		        COALESCE(SUM(json_extract(tok,'$.cache.write')),0)
		   FROM r GROUP BY session_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("usage today/7d (v2): %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id string
			u  Usage
		)
		if err := rows.Scan(&id, &u.Calls, &u.Input, &u.Output, &u.Reasoning,
			&u.CacheRead, &u.CacheWrite); err != nil {
			return nil, err
		}
		u.setTotal()
		out[id] = u
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Legacy rows are read only for sessions v2 never migrated; the id list
	// already scopes the scan, so the (session_id, time_created) index is
	// enough even on the 93k-row old message table.
	args = make([]any, 0, len(ids)+2)
	args = append(args, from, to)
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err = s.db.QueryContext(ctx,
		`SELECT m.session_id, COUNT(*),
		        COALESCE(SUM(json_extract(m.data,'$.tokens.input')),0),
		        COALESCE(SUM(json_extract(m.data,'$.tokens.output')),0),
		        COALESCE(SUM(json_extract(m.data,'$.tokens.reasoning')),0),
		        COALESCE(SUM(json_extract(m.data,'$.tokens.cache.read')),0),
		        COALESCE(SUM(json_extract(m.data,'$.tokens.cache.write')),0)
		   FROM message m
		  WHERE m.time_created >= ? AND m.time_created < ?
		    AND m.session_id IN (`+ph+`)
		    AND json_extract(m.data,'$.role') = 'assistant'
		    AND m.session_id NOT IN (SELECT id FROM session_v2)
		  GROUP BY m.session_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("usage today/7d (v1): %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id string
			u  Usage
		)
		if err := rows.Scan(&id, &u.Calls, &u.Input, &u.Output, &u.Reasoning,
			&u.CacheRead, &u.CacheWrite); err != nil {
			return nil, err
		}
		u.setTotal()
		out[id] = u
	}
	return out, rows.Err()
}

// attachCalls fills Usage.Calls for the visible page when the scope uses
// session-level totals. Call counts are not stored per session, so they are
// read for the page only: counting all-time calls across the 100k+ message
// table would add seconds to every request.
func (s *Store) attachCalls(ctx context.Context, items []Session) error {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		if it.Usage != nil {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	v2 := map[string]bool{}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM session_v2 WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return fmt.Errorf("calls: split generations: %w", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		v2[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	var v2IDs, v1IDs []string
	for _, id := range ids {
		if v2[id] {
			v2IDs = append(v2IDs, id)
		} else {
			v1IDs = append(v1IDs, id)
		}
	}
	counts := map[string]int64{}
	if len(v2IDs) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(v2IDs)), ",")
		args := anyArgs(v2IDs)
		rows, err := s.db.QueryContext(ctx,
			`SELECT session_id, COUNT(*) FROM session_message
			  WHERE type = 'assistant' AND session_id IN (`+ph+`) GROUP BY session_id`, args...)
		if err != nil {
			return fmt.Errorf("calls (v2): %w", err)
		}
		if err := scanCounts(rows, counts); err != nil {
			return err
		}
	}
	if len(v1IDs) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(v1IDs)), ",")
		args := anyArgs(v1IDs)
		rows, err := s.db.QueryContext(ctx,
			`SELECT session_id, COUNT(*) FROM message
			  WHERE session_id IN (`+ph+`) AND json_extract(data,'$.role') = 'assistant'
			  GROUP BY session_id`, args...)
		if err != nil {
			return fmt.Errorf("calls (v1): %w", err)
		}
		if err := scanCounts(rows, counts); err != nil {
			return err
		}
	}
	for i := range items {
		if items[i].Usage != nil {
			items[i].Usage.Calls = counts[items[i].ID]
		}
	}
	return nil
}

func anyArgs(ids []string) []any {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}

func scanCounts(rows *sql.Rows, dst map[string]int64) error {
	defer rows.Close()
	for rows.Next() {
		var (
			id string
			n  int64
		)
		if err := rows.Scan(&id, &n); err != nil {
			return err
		}
		dst[id] = n
	}
	return rows.Err()
}

// attachParents resolves parent titles for subagent rows on the visible page.
func (s *Store) attachParents(ctx context.Context, items []Session) error {
	ids := []string{}
	seen := map[string]bool{}
	for _, it := range items {
		if it.ParentID != "" && !seen[it.ParentID] {
			seen[it.ParentID] = true
			ids = append(ids, it.ParentID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := anyArgs(ids)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title FROM (`+sessionUnion+`) WHERE id IN (`+ph+`)`, args...)
	if err != nil {
		return fmt.Errorf("parent titles: %w", err)
	}
	titles := map[string]string{}
	defer rows.Close()
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			return err
		}
		titles[id] = title
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		items[i].ParentTitle = titles[items[i].ParentID]
	}
	return nil
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	return min(limit, 200)
}

// dirsForRepo returns the distinct directories whose repo name matches repo.
// The session table holds few distinct directories, so expanding a repo name
// into a directory set in Go beats registering a SQL basename function.
func (s *Store) dirsForRepo(ctx context.Context, repo string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT COALESCE(directory,'') FROM (`+sessionUnion+`)`)
	if err != nil {
		return nil, fmt.Errorf("dirs for repo: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		if repoName(d) == repo {
			out = append(out, d)
		}
	}
	return out, rows.Err()
}

// messageCounts counts the messages each session exposes: v2 sessions count
// their user/assistant/compaction rows (the same sequence Messages returns);
// sessions v2 never migrated count their legacy message rows (migrated
// sessions keep legacy copies in the old table, which must not double-count).
const messageCountSource = `
SELECT session_id FROM session_message WHERE type IN ('user','assistant','compaction')
 UNION ALL
SELECT m.session_id FROM message m
 WHERE m.session_id NOT IN (SELECT id FROM session_v2)`

func (s *Store) messageCounts(ctx context.Context, ids []string) (map[string]int64, error) {
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT session_id, COUNT(*) FROM (`+messageCountSource+`) WHERE session_id IN (`+ph+`) GROUP BY session_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("message counts: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

type Todo struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
	Position int    `json:"position"`
}

// SessionDetail returns the session (with MessageCount filled) and its todos
// ordered by position; todos is empty non-nil when none exist. Unknown id →
// ErrNotFound.
func (s *Store) SessionDetail(ctx context.Context, id string) (*Session, []Todo, error) {
	if s.agy != nil && s.agy.has(id) {
		p, err := s.agy.load(id)
		if err != nil {
			return nil, nil, err
		}
		sess := p.session
		return &sess, []Todo{}, nil
	}
	if s.db == nil {
		return nil, nil, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM (`+sessionUnion+`) WHERE id = ?`, id)
	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("session %s: %w", id, err)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT content, COALESCE(status,''), COALESCE(priority,''), position FROM todo WHERE session_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, nil, fmt.Errorf("todos %s: %w", id, err)
	}
	defer rows.Close()
	todos := []Todo{}
	for rows.Next() {
		var td Todo
		if err := rows.Scan(&td.Content, &td.Status, &td.Priority, &td.Position); err != nil {
			return nil, nil, err
		}
		todos = append(todos, td)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	counts, err := s.messageCounts(ctx, []string{id})
	if err != nil {
		return nil, nil, err
	}
	sess.MessageCount = counts[id]
	return &sess, todos, nil
}

// Message is one conversation message. Role is normalized across generations:
// v1 keeps it in the data JSON ($.role), v2 in the row's type column — the
// viewer always exposes it as the top-level role field. Compaction rows (v2
// only) surface with role "compaction".
type Message struct {
	ID          string            `json:"id"`
	Role        string            `json:"role"`
	TimeCreated int64             `json:"time_created"`
	Data        json.RawMessage   `json:"data"`
	Parts       []json.RawMessage `json:"parts"`
}

// Messages returns one page of a session's messages ordered by time_created
// ascending, each with its parts in id order (raw JSON, unmodified). total is
// the session's full message count; an unknown session yields empty non-nil
// items and total 0 (not an error). Limit<=0 → 50, capped at 200; Offset<0 → 0.
// v2 sessions read session_message instead (role = type column, seq ordering,
// parts embedded in the message's $.content array); v2 compaction rows are
// part of the conversation sequence, synthetic/system rows are not.
func (s *Store) Messages(ctx context.Context, sessionID string, limit, offset int) ([]Message, int, error) {
	if s.agy != nil && s.agy.has(sessionID) {
		p, err := s.agy.load(sessionID)
		if err != nil {
			return nil, 0, err
		}
		total := len(p.messages)
		if total == 0 {
			return []Message{}, 0, nil
		}
		limit = clampLimit(limit)
		offset = max(offset, 0)
		if offset >= total {
			return []Message{}, total, nil
		}
		out := make([]Message, 0, min(limit, total-offset))
		out = append(out, p.messages[offset:min(offset+limit, total)]...)
		return out, total, nil
	}
	if s.db == nil {
		return []Message{}, 0, nil
	}
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, 0, err
	}
	if v2 {
		return s.messagesV2(ctx, sessionID, limit, offset)
	}
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM message WHERE session_id = ?`, sessionID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count messages: %w", err)
	}
	if total == 0 {
		return []Message{}, 0, nil
	}
	limit = clampLimit(limit)
	offset = max(offset, 0)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, time_created, data FROM message WHERE session_id = ?
		 ORDER BY time_created, id LIMIT ? OFFSET ?`, sessionID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("messages: %w", err)
	}
	defer rows.Close()
	items := []Message{}
	ids := []string{}
	for rows.Next() {
		var m Message
		var data sql.NullString
		if err := rows.Scan(&m.ID, &m.TimeCreated, &data); err != nil {
			return nil, 0, err
		}
		if data.Valid {
			m.Data = json.RawMessage(data.String)
			var r struct {
				Role string `json:"role"`
			}
			_ = json.Unmarshal(m.Data, &r)
			m.Role = r.Role
		} else {
			m.Data = json.RawMessage("{}")
		}
		items = append(items, m)
		ids = append(ids, m.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(ids) > 0 {
		if err := s.attachParts(ctx, items, ids); err != nil {
			return nil, 0, err
		}
	}
	return items, total, nil
}

// scanPartRows appends each raw part JSON to its message's slice.
func scanPartRows(rows *sql.Rows, out map[string][]json.RawMessage) error {
	defer rows.Close()
	for rows.Next() {
		var mid string
		var data sql.NullString
		if err := rows.Scan(&mid, &data); err != nil {
			return err
		}
		if data.Valid {
			out[mid] = append(out[mid], json.RawMessage(data.String))
		}
	}
	return rows.Err()
}

// v2Parts loads the parts of the given v2 messages. opencode 2.4.1 moved
// assistant parts from session_message.data.content into session_part
// (ordinal order); messages written earlier keep them embedded in the JSON.
// A session can contain both layouts after an upgrade, and the two never
// overlap per message, so session_part wins and $.content is read only for
// messages without session part rows.
func (s *Store) v2Parts(ctx context.Context, sessionID string, ids []string) (map[string][]json.RawMessage, error) {
	out := make(map[string][]json.RawMessage, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := func(n int) string {
		return strings.TrimSuffix(strings.Repeat("?,", n), ",")
	}
	if s.hasSessionPart {
		args := make([]any, 0, len(ids)+1)
		args = append(args, sessionID)
		for _, id := range ids {
			args = append(args, id)
		}
		rows, err := s.db.QueryContext(ctx,
			`SELECT p.message_id, p.data FROM session_part p
			   JOIN session_message m ON m.id = p.message_id
			  WHERE m.session_id = ? AND m.type IN ('user','assistant')
			    AND p.message_id IN (`+placeholders(len(ids))+`)
			  ORDER BY p.message_id, p.ordinal`, args...)
		if err != nil {
			return nil, fmt.Errorf("session parts: %w", err)
		}
		if err := scanPartRows(rows, out); err != nil {
			return nil, err
		}
	}

	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if len(out[id]) == 0 {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(missing)+1)
	args = append(args, sessionID)
	for _, id := range missing {
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT sm.id, je.value FROM session_message sm,
		        json_each(CASE WHEN json_valid(sm.data)
		                       THEN COALESCE(json_extract(sm.data,'$.content'),'[]')
		                       ELSE '[]' END) je
		  WHERE sm.session_id = ? AND sm.type IN ('user','assistant')
		    AND sm.id IN (`+placeholders(len(missing))+`)
		  ORDER BY sm.seq, je.key`, args...)
	if err != nil {
		return nil, fmt.Errorf("message parts: %w", err)
	}
	if err := scanPartRows(rows, out); err != nil {
		return nil, err
	}
	return out, nil
}

// v2SessionParts is the whole-session variant of v2Parts. It avoids an IN
// list because a long session can exceed SQLite's placeholder limit.
func (s *Store) v2SessionParts(ctx context.Context, sessionID string) (map[string][]json.RawMessage, error) {
	out := map[string][]json.RawMessage{}
	if s.hasSessionPart {
		rows, err := s.db.QueryContext(ctx,
			`SELECT p.message_id, p.data FROM session_part p
			   JOIN session_message m ON m.id = p.message_id
			  WHERE m.session_id = ? AND m.type IN ('user','assistant')
			  ORDER BY p.message_id, p.ordinal`, sessionID)
		if err != nil {
			return nil, fmt.Errorf("session parts: %w", err)
		}
		if err := scanPartRows(rows, out); err != nil {
			return nil, err
		}
	}
	q := `SELECT sm.id, je.value FROM session_message sm,
	             json_each(CASE WHEN json_valid(sm.data)
	                            THEN COALESCE(json_extract(sm.data,'$.content'),'[]')
	                            ELSE '[]' END) je
	       WHERE sm.session_id = ? AND sm.type IN ('user','assistant')`
	if s.hasSessionPart {
		q += ` AND NOT EXISTS (SELECT 1 FROM session_part sp
		                         WHERE sp.session_id = sm.session_id AND sp.message_id = sm.id)`
	}
	q += ` ORDER BY sm.seq, je.key`
	rows, err := s.db.QueryContext(ctx, q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("message parts: %w", err)
	}
	if err := scanPartRows(rows, out); err != nil {
		return nil, err
	}
	return out, nil
}

// messagesV2 is the v2-source Messages path: session_message rows, role =
// type (user/assistant/compaction — the conversation sequence; agent-switched/
// idle/synthetic/system rows are not), ordered by seq, parts read through
// v2Parts (session_part, falling back to the embedded $.content array).
func (s *Store) messagesV2(ctx context.Context, sessionID string, limit, offset int) ([]Message, int, error) {
	where := `WHERE session_id = ? AND type IN ('user','assistant','compaction')`
	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM session_message `+where, sessionID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count messages: %w", err)
	}
	if total == 0 {
		return []Message{}, 0, nil
	}
	limit = clampLimit(limit)
	offset = max(offset, 0)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, type, time_created, data FROM session_message `+where+`
		 ORDER BY seq LIMIT ? OFFSET ?`, sessionID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("messages: %w", err)
	}
	defer rows.Close()
	items := []Message{}
	ids := []string{}
	for rows.Next() {
		var m Message
		var data sql.NullString
		if err := rows.Scan(&m.ID, &m.Role, &m.TimeCreated, &data); err != nil {
			return nil, 0, err
		}
		if data.Valid {
			m.Data = json.RawMessage(data.String)
		} else {
			m.Data = json.RawMessage("{}")
		}
		items = append(items, m)
		ids = append(ids, m.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if len(ids) > 0 {
		byMsg, err := s.v2Parts(ctx, sessionID, ids)
		if err != nil {
			return nil, 0, err
		}
		for i := range items {
			items[i].Parts = byMsg[items[i].ID]
			if items[i].Parts == nil {
				items[i].Parts = []json.RawMessage{}
			}
		}
	}
	return items, total, nil
}

func (s *Store) attachParts(ctx context.Context, items []Message, ids []string) error {
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT message_id, data FROM part WHERE message_id IN (`+ph+`) ORDER BY message_id, id`, args...)
	if err != nil {
		return fmt.Errorf("parts: %w", err)
	}
	defer rows.Close()
	byMsg := map[string][]json.RawMessage{}
	for rows.Next() {
		var mid string
		var data sql.NullString
		if err := rows.Scan(&mid, &data); err != nil {
			return err
		}
		if !data.Valid {
			continue
		}
		byMsg[mid] = append(byMsg[mid], json.RawMessage(data.String))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		items[i].Parts = byMsg[items[i].ID]
		if items[i].Parts == nil {
			items[i].Parts = []json.RawMessage{}
		}
	}
	return nil
}

// MsgTime identifies one assistant message: its ID and creation time. The
// times feed the LLM-log pairing in the web layer.
type MsgTime struct {
	ID          string `json:"id"`
	TimeCreated int64  `json:"time_created"`
}

// AssistantTimes returns all assistant-role messages of a session in message
// order (v1: time_created, id; v2: type='assistant' by seq). Unknown session
// yields empty non-nil slice.
func (s *Store) AssistantTimes(ctx context.Context, sessionID string) ([]MsgTime, error) {
	if s.agy != nil && s.agy.has(sessionID) {
		p, err := s.agy.load(sessionID)
		if err != nil {
			return nil, err
		}
		items := []MsgTime{}
		for _, m := range p.messages {
			if m.Role == "assistant" {
				items = append(items, MsgTime{ID: m.ID, TimeCreated: m.TimeCreated})
			}
		}
		return items, nil
	}
	if s.db == nil {
		return []MsgTime{}, nil
	}
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	q := `SELECT id, time_created FROM message
	      WHERE session_id = ? AND json_extract(data,'$.role') = 'assistant'
	      ORDER BY time_created, id`
	if v2 {
		q = `SELECT id, time_created FROM session_message
		     WHERE session_id = ? AND type = 'assistant'
		     ORDER BY seq`
	}
	rows, err := s.db.QueryContext(ctx, q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("assistant times: %w", err)
	}
	defer rows.Close()
	items := []MsgTime{}
	for rows.Next() {
		var mt MsgTime
		if err := rows.Scan(&mt.ID, &mt.TimeCreated); err != nil {
			return nil, err
		}
		items = append(items, mt)
	}
	return items, rows.Err()
}

// truncateRunes cuts s to at most n runes.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// TokenPoint is one assistant message's token snapshot: Index is its position
// in the session's full message sequence (same ordering key as Messages), so
// the frontend can jump to the message with the existing page math.
type TokenPoint struct {
	MessageID   string `json:"mid"`
	Index       int    `json:"index"`
	TimeCreated int64  `json:"time_created"`
	Input       int64  `json:"input"`
	Output      int64  `json:"output"`
	Reasoning   int64  `json:"reasoning"`
	CacheRead   int64  `json:"cache_read"`
	CacheWrite  int64  `json:"cache_write"`
}

// TypeStat aggregates one part type's share of the session's stored bytes.
type TypeStat struct {
	Type  string `json:"type"`
	Count int64  `json:"count"`
	Bytes int64  `json:"bytes"`
}

// ToolStat aggregates one tool's stored input/output/metadata bytes.
type ToolStat struct {
	Tool          string `json:"tool"`
	Count         int64  `json:"count"`
	InputBytes    int64  `json:"input_bytes"`
	OutputBytes   int64  `json:"output_bytes"`
	MetadataBytes int64  `json:"metadata_bytes"`
}

// TopPart is one of the session's largest individual parts (Title from
// state.title, tool parts only).
type TopPart struct {
	MessageID string `json:"mid"`
	Index     int    `json:"index"`
	Type      string `json:"type"`
	Tool      string `json:"tool"`
	Title     string `json:"title"`
	Bytes     int64  `json:"bytes"`
}

// Compaction marks one compaction part (context was summarized there).
type Compaction struct {
	MessageID   string `json:"mid"`
	Index       int    `json:"index"`
	TimeCreated int64  `json:"time_created"`
	Bytes       int64  `json:"bytes"`
}

// ContextStats is what makes up a session's LLM context. Byte counts are
// stored-bytes approximations; exact per-turn context size is the tokens
// curve (last Input = current context size; session.tokens_input is a
// cumulative sum, not context size).
type ContextStats struct {
	Tokens      []TokenPoint `json:"tokens"`
	Types       []TypeStat   `json:"types"`
	Tools       []ToolStat   `json:"tools"`
	TopParts    []TopPart    `json:"top_parts"`
	Compactions []Compaction `json:"compactions"`
}

const topPartsLimit = 10

// conversationIndex maps every conversation message id to its position in the
// session's full message sequence — the same rows Messages exposes (v1: all
// message rows; v2: user/assistant/compaction by seq). Every per-message
// index in ContextStats (token points, top parts, compactions) comes from
// here, so the frontend's page math (index / page size) lands on the right
// message.
func (s *Store) conversationIndex(ctx context.Context, sessionID string, v2 bool) (map[string]int, error) {
	q := `SELECT id FROM message WHERE session_id = ? ORDER BY time_created, id`
	if v2 {
		q = `SELECT id FROM session_message
		     WHERE session_id = ? AND type IN ('user','assistant','compaction') ORDER BY seq`
	}
	rows, err := s.db.QueryContext(ctx, q, sessionID)
	if err != nil {
		return nil, fmt.Errorf("conversation index: %w", err)
	}
	defer rows.Close()
	idx := map[string]int{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		idx[id] = len(idx)
	}
	return idx, rows.Err()
}

// ContextStats aggregates a session's context composition: the token snapshot
// of every assistant message (context growth curve), part bytes by type,
// stored bytes per tool, the largest individual parts, and compaction events.
// Unknown session yields empty non-nil slices (not an error).
func (s *Store) ContextStats(ctx context.Context, sessionID string) (*ContextStats, error) {
	if s.agy != nil && s.agy.has(sessionID) {
		p, err := s.agy.load(sessionID)
		if err != nil {
			return nil, err
		}
		return p.contextStats(), nil
	}
	if s.db == nil {
		return &ContextStats{
			Tokens: []TokenPoint{}, Types: []TypeStat{}, Tools: []ToolStat{},
			TopParts: []TopPart{}, Compactions: []Compaction{},
		}, nil
	}
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	cs := &ContextStats{
		Tokens: []TokenPoint{}, Types: []TypeStat{}, Tools: []ToolStat{},
		TopParts: []TopPart{}, Compactions: []Compaction{},
	}
	msgIdx, err := s.conversationIndex(ctx, sessionID, v2)
	if err != nil {
		return nil, err
	}
	tokenQ := `SELECT id, time_created,
			json_extract(data,'$.tokens.input'),
			json_extract(data,'$.tokens.output'),
			json_extract(data,'$.tokens.reasoning'),
			json_extract(data,'$.tokens.cache.read'),
			json_extract(data,'$.tokens.cache.write')
		FROM message WHERE session_id = ? ORDER BY time_created, id`
	if v2 {
		tokenQ = `SELECT id, time_created,
			json_extract(data,'$.tokens.input'),
			json_extract(data,'$.tokens.output'),
			json_extract(data,'$.tokens.reasoning'),
			json_extract(data,'$.tokens.cache.read'),
			json_extract(data,'$.tokens.cache.write')
		FROM session_message WHERE session_id = ? AND type = 'assistant' ORDER BY seq`
	}
	rows, err := s.db.QueryContext(ctx, tokenQ, sessionID)
	if err != nil {
		return nil, fmt.Errorf("context stats messages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id   string
			tC   int64
			tIn  sql.NullInt64
			tOut sql.NullInt64
			tRea sql.NullInt64
			tCr  sql.NullInt64
			tCw  sql.NullInt64
		)
		if err := rows.Scan(&id, &tC, &tIn, &tOut, &tRea, &tCr, &tCw); err != nil {
			return nil, err
		}
		if tIn.Valid {
			cs.Tokens = append(cs.Tokens, TokenPoint{
				MessageID: id, Index: msgIdx[id], TimeCreated: tC, Input: tIn.Int64, Output: tOut.Int64,
				Reasoning: tRea.Int64, CacheRead: tCr.Int64, CacheWrite: tCw.Int64,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("context stats messages: %w", err)
	}

	// v2 parts live either in session_part (2.4.1+, tool name in $.name,
	// output bytes in $.state.content) or, for older messages, in the
	// assistant message's $.content array. Shapes below match the legacy part
	// query so all sources share the aggregation loop; a message present in
	// session_part skips its embedded copy.
	partQ := `SELECT message_id, time_created,
			COALESCE(json_extract(data,'$.type'),''),
			COALESCE(json_extract(data,'$.tool'),''),
			LENGTH(CAST(data AS BLOB)),
			COALESCE(LENGTH(CAST(json_extract(data,'$.state.input') AS BLOB)),0),
			COALESCE(LENGTH(CAST(json_extract(data,'$.state.output') AS BLOB)),0),
			COALESCE(LENGTH(CAST(json_extract(data,'$.state.metadata') AS BLOB)),0),
			COALESCE(json_extract(data,'$.state.title'),'')
		FROM part WHERE session_id = ?`
	partArgs := []any{sessionID}
	if v2 {
		if s.hasSessionPart {
			partQ = `SELECT sm.id, sm.time_created,
				COALESCE(json_extract(je.value,'$.type'),''),
				COALESCE(json_extract(je.value,'$.name'),''),
				LENGTH(CAST(je.value AS BLOB)),
				COALESCE(LENGTH(CAST(json_extract(je.value,'$.state.input') AS BLOB)),0),
				COALESCE(LENGTH(CAST(json_extract(je.value,'$.state.content') AS BLOB)),0),
				COALESCE(LENGTH(CAST(json_extract(je.value,'$.state.metadata') AS BLOB)),0),
				COALESCE(json_extract(je.value,'$.state.title'),'')
			FROM session_message sm, json_each(COALESCE(json_extract(sm.data,'$.content'),'[]')) je
			WHERE sm.session_id = ? AND sm.type IN ('user','assistant')
			  AND NOT EXISTS (SELECT 1 FROM session_part sp
			                   WHERE sp.session_id = sm.session_id AND sp.message_id = sm.id)
			UNION ALL
			SELECT sm.id, sm.time_created,
				COALESCE(json_extract(sp.data,'$.type'),''),
				COALESCE(json_extract(sp.data,'$.name'),''),
				LENGTH(CAST(sp.data AS BLOB)),
				COALESCE(LENGTH(CAST(json_extract(sp.data,'$.state.input') AS BLOB)),0),
				COALESCE(LENGTH(CAST(json_extract(sp.data,'$.state.content') AS BLOB)),0),
				COALESCE(LENGTH(CAST(json_extract(sp.data,'$.state.metadata') AS BLOB)),0),
				COALESCE(json_extract(sp.data,'$.state.title'),'')
			FROM session_part sp JOIN session_message sm ON sm.id = sp.message_id
			WHERE sm.session_id = ? AND sm.type IN ('user','assistant')`
			partArgs = append(partArgs, sessionID)
		} else {
			partQ = `SELECT sm.id, sm.time_created,
				COALESCE(json_extract(je.value,'$.type'),''),
				COALESCE(json_extract(je.value,'$.name'),''),
				LENGTH(CAST(je.value AS BLOB)),
				COALESCE(LENGTH(CAST(json_extract(je.value,'$.state.input') AS BLOB)),0),
				COALESCE(LENGTH(CAST(json_extract(je.value,'$.state.content') AS BLOB)),0),
				COALESCE(LENGTH(CAST(json_extract(je.value,'$.state.metadata') AS BLOB)),0),
				COALESCE(json_extract(je.value,'$.state.title'),'')
			FROM session_message sm, json_each(COALESCE(json_extract(sm.data,'$.content'),'[]')) je
			WHERE sm.session_id = ? AND sm.type IN ('user','assistant')`
		}
	}
	rows, err = s.db.QueryContext(ctx, partQ, partArgs...)
	if err != nil {
		return nil, fmt.Errorf("context stats parts: %w", err)
	}
	defer rows.Close()
	type toolAgg struct{ ToolStat }
	tools := map[string]*toolAgg{}
	types := map[string]*TypeStat{}
	type partRef struct {
		mid   string
		timeC int64
		typ   string
		tool  string
		title string
		bytes int64
	}
	var all []partRef
	for rows.Next() {
		var (
			mid   string
			timeC int64
			p     partRef
			inB   int64
			outB  int64
			metaB int64
		)
		if err := rows.Scan(&mid, &timeC, &p.typ, &p.tool, &p.bytes, &inB, &outB, &metaB, &p.title); err != nil {
			return nil, err
		}
		p.mid, p.timeC = mid, timeC
		t := types[p.typ]
		if t == nil {
			t = &TypeStat{Type: p.typ}
			types[p.typ] = t
		}
		t.Count++
		t.Bytes += p.bytes
		if p.typ == "tool" {
			t := tools[p.tool]
			if t == nil {
				t = &toolAgg{}
				tools[p.tool] = t
			}
			t.Tool = p.tool
			t.Count++
			t.InputBytes += inB
			t.OutputBytes += outB
			t.MetadataBytes += metaB
		}
		if p.typ == "compaction" {
			cs.Compactions = append(cs.Compactions, Compaction{
				MessageID: mid, Index: msgIdx[mid], TimeCreated: timeC, Bytes: p.bytes,
			})
		}
		all = append(all, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("context stats parts: %w", err)
	}

	// v2 keeps compaction events as top-level session_message rows (with the
	// summary text), not as parts inside a message's content array.
	if v2 {
		crows, err := s.db.QueryContext(ctx,
			`SELECT id, time_created, LENGTH(CAST(data AS BLOB))
			 FROM session_message WHERE session_id = ? AND type = 'compaction' ORDER BY seq`, sessionID)
		if err != nil {
			return nil, fmt.Errorf("context stats compactions: %w", err)
		}
		defer crows.Close()
		for crows.Next() {
			var (
				id    string
				tC    int64
				bytes int64
			)
			if err := crows.Scan(&id, &tC, &bytes); err != nil {
				return nil, err
			}
			if idx, ok := msgIdx[id]; ok {
				cs.Compactions = append(cs.Compactions, Compaction{
					MessageID: id, Index: idx, TimeCreated: tC, Bytes: bytes,
				})
			}
		}
		if err := crows.Err(); err != nil {
			return nil, fmt.Errorf("context stats compactions: %w", err)
		}
	}

	for _, st := range types {
		cs.Types = append(cs.Types, *st)
	}
	sort.Slice(cs.Types, func(i, j int) bool { return cs.Types[i].Bytes > cs.Types[j].Bytes })
	for _, t := range tools {
		cs.Tools = append(cs.Tools, t.ToolStat)
	}
	sort.Slice(cs.Tools, func(i, j int) bool {
		ti, tj := cs.Tools[i], cs.Tools[j]
		return ti.InputBytes+ti.OutputBytes+ti.MetadataBytes > tj.InputBytes+tj.OutputBytes+tj.MetadataBytes
	})
	sort.Slice(all, func(i, j int) bool { return all[i].bytes > all[j].bytes })
	if len(all) > topPartsLimit {
		all = all[:topPartsLimit]
	}
	for _, p := range all {
		cs.TopParts = append(cs.TopParts, TopPart{
			MessageID: p.mid, Index: msgIdx[p.mid], Type: p.typ, Tool: p.tool, Title: p.title, Bytes: p.bytes,
		})
	}
	return cs, nil
}

// MemoryEvent is one tool-level access to .opencode/MEMORY.md or a memory
// document. Index is the conversation position used by the viewer's jump
// links; Seq is the v2 sequence (zero for v1 rows).
type MemoryEvent struct {
	Index   int    `json:"index"`
	Seq     int    `json:"seq,omitempty"`
	Kind    string `json:"kind"`  // read | write
	Scope   string `json:"scope"` // memory | doc
	Tool    string `json:"tool"`
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	Full    bool   `json:"full"`
	Purpose string `json:"purpose,omitempty"`
}

// SessionWorktree returns the project worktree when known, falling back to
// the session's recorded directory. The recorded directory may be stale (a
// renamed or moved checkout), so callers should treat a missing worktree as
// "memory unavailable" rather than a hard failure.
func (s *Store) SessionWorktree(ctx context.Context, id string) (string, error) {
	if s.agy != nil && s.agy.has(id) {
		return "", nil
	}
	if s.db == nil {
		return "", ErrNotFound
	}
	var worktree string
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(p.worktree,'') FROM session_v2 x
		 LEFT JOIN project p ON p.id = x.project_id WHERE x.id = ?`, id).Scan(&worktree)
	if err == nil && worktree != "" {
		return worktree, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("session worktree %s: %w", id, err)
	}

	worktree = ""
	err = s.db.QueryRowContext(ctx,
		`SELECT COALESCE(p.worktree,'') FROM session x
		 LEFT JOIN project p ON p.id = x.project_id WHERE x.id = ?`, id).Scan(&worktree)
	if err == nil && worktree != "" {
		return worktree, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("session worktree %s: %w", id, err)
	}

	var dir string
	err = s.db.QueryRowContext(ctx,
		`SELECT directory FROM (`+sessionUnion+`) WHERE id = ?`, id).Scan(&dir)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("session directory %s: %w", id, err)
	}
	return dir, nil
}

// MemoryEvents extracts tool calls that read or write MEMORY.md and the
// tracking/memory documents. It understands both database generations. A
// malformed tool payload is skipped, not fatal.
func (s *Store) MemoryEvents(ctx context.Context, sessionID string) ([]MemoryEvent, error) {
	if s.agy != nil && s.agy.has(sessionID) {
		p, err := s.agy.load(sessionID)
		if err != nil {
			return nil, err
		}
		return p.memoryEvents(), nil
	}
	if s.db == nil {
		return []MemoryEvent{}, nil
	}
	v2, err := s.sessionIsV2(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	msgIdx, err := s.conversationIndex(ctx, sessionID, v2)
	if err != nil {
		return nil, err
	}
	out := []MemoryEvent{}
	if v2 {
		rows, err := s.db.QueryContext(ctx,
			`SELECT id, seq FROM session_message
			 WHERE session_id = ? AND type = 'assistant' ORDER BY seq`, sessionID)
		if err != nil {
			return nil, fmt.Errorf("memory events: %w", err)
		}
		ids := []string{}
		seqByID := map[string]int{}
		for rows.Next() {
			var id string
			var seq int
			if err := rows.Scan(&id, &seq); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
			seqByID[id] = seq
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		parts, err := s.v2Parts(ctx, sessionID, ids)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			for _, raw := range parts[id] {
				call, ok := parseV2ToolCallPart(raw)
				if !ok {
					continue
				}
				if ev, ok := eventFromCall(call, msgIdx[id], seqByID[id]); ok {
					out = append(out, ev)
				}
			}
		}
		return out, nil
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT message_id, data FROM part
		 WHERE session_id = ? AND json_extract(data,'$.type') = 'tool'
		 ORDER BY time_created, id`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("memory events: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var msgID string
		var data []byte
		if err := rows.Scan(&msgID, &data); err != nil {
			return nil, err
		}
		if call, ok := parseV1ToolCall(data); ok {
			if ev, ok := eventFromCall(call, msgIdx[msgID], 0); ok {
				out = append(out, ev)
			}
		}
	}
	return out, rows.Err()
}

type memoryToolCall struct {
	Tool   string
	Input  map[string]any
	Output string
}

// parseV2ToolCallPart decodes one v2 part (session_part row or an element of
// the legacy $.content array) and reports whether it is a tool call.
func parseV2ToolCallPart(data []byte) (memoryToolCall, bool) {
	var part struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		State struct {
			Input   map[string]any `json:"input"`
			Output  string         `json:"output"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"state"`
	}
	if json.Unmarshal(data, &part) != nil || part.Type != "tool" {
		return memoryToolCall{}, false
	}
	var b strings.Builder
	for _, c := range part.State.Content {
		b.WriteString(c.Text)
	}
	if b.Len() == 0 {
		b.WriteString(part.State.Output)
	}
	return memoryToolCall{Tool: part.Name, Input: part.State.Input, Output: b.String()}, true
}

func parseV1ToolCall(data []byte) (memoryToolCall, bool) {
	var part struct {
		Type  string `json:"type"`
		Tool  string `json:"tool"`
		State struct {
			Input  map[string]any `json:"input"`
			Output string         `json:"output"`
		} `json:"state"`
	}
	if json.Unmarshal(data, &part) != nil || part.Type != "tool" {
		return memoryToolCall{}, false
	}
	return memoryToolCall{Tool: part.Tool, Input: part.State.Input, Output: part.State.Output}, true
}

func eventFromCall(call memoryToolCall, index, seq int) (MemoryEvent, bool) {
	path := stringArg(call.Input, "path")
	if path == "" {
		path = stringArg(call.Input, "filePath")
	}
	if path == "" {
		path = stringArg(call.Input, "Path")
	}
	command := stringArg(call.Input, "command")
	if command == "" {
		command = stringArg(call.Input, "CommandLine")
	}
	kind := ""
	scope := memoryScope(path)
	switch call.Tool {
	case "read", "read_file":
		kind = "read"
	case "edit", "write", "edit_file", "write_file":
		kind = "write"
	case "shell", "run_command":
		if memoryWriteCommand(command) {
			kind = "write"
			path = commandMemoryPath(command)
			scope = memoryScope(path)
		} else if p, ok := shellMemoryPath(command); ok {
			kind = "read"
			path = p
			scope = memoryScope(path)
		}
	}
	if scope == "" || kind == "" {
		return MemoryEvent{}, false
	}
	ev := MemoryEvent{
		Index: index, Seq: seq, Kind: kind, Scope: scope, Tool: call.Tool,
		Path: path, Bytes: int64(len(call.Output)),
		Full: kind == "read" && len(call.Output) >= 5000,
	}
	return ev, true
}

func stringArg(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func memoryScope(path string) string {
	p := filepath.ToSlash(path)
	switch {
	case strings.HasSuffix(p, ".opencode/MEMORY.md"):
		return "memory"
	case strings.Contains(p, "/.opencode/tracking/"),
		strings.HasPrefix(p, ".opencode/tracking/"),
		strings.Contains(p, "/.opencode/memory/"),
		strings.HasPrefix(p, ".opencode/memory/"),
		strings.Contains(p, "/.opencode/archive/tracking/"),
		strings.HasPrefix(p, ".opencode/archive/tracking/"):
		return "doc"
	default:
		return ""
	}
}

func commandMemoryPath(command string) string {
	for _, token := range strings.Fields(command) {
		token = strings.Trim(token, "'\"`;|&()[]{}<>")
		if memoryScope(token) != "" {
			return token
		}
	}
	return ""
}

// shellMemoryPath accepts only simple read commands (cat/head/tail/sed/grep...)
// and ignores heredocs and interpreter snippets. Without this filter a
// `python3 - <<'PY' ... MEMORY.md ...` block looks like a memory read and
// inflates the viewer's counters.
func shellMemoryPath(command string) (string, bool) {
	if strings.Contains(command, "<<") {
		return "", false
	}
	for _, segment := range splitShell(command) {
		fields := strings.Fields(segment)
		if len(fields) == 0 {
			continue
		}
		switch filepath.Base(fields[0]) {
		case "cat", "head", "tail", "sed", "less", "more", "grep", "rg", "wc", "awk":
		default:
			continue
		}
		for _, token := range fields[1:] {
			token = strings.Trim(token, "'\"`;|&()[]{}<>")
			if memoryScope(token) != "" {
				return token, true
			}
		}
	}
	return "", false
}

func splitShell(command string) []string {
	replacer := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	return strings.Split(replacer.Replace(command), "\n")
}

func memoryWriteCommand(command string) bool {
	for _, marker := range []string{"sed -i", "tee ", "cp ", "mv ", ">>", " > "} {
		if strings.Contains(command, marker) {
			return true
		}
	}
	return false
}

// DeleteSession removes the session from both generations in one transaction:
// v2 rows (session_v2/session_message) and legacy rows (session/message/part)
// plus todos — migrated sessions live in both tables, so nothing may survive
// in either. Unknown id (no row anywhere) → ErrNotFound.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	if s.agy != nil && s.agy.has(id) {
		return ErrReadOnly
	}
	if s.db == nil {
		return ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delete %s: %w", id, err)
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM part WHERE session_id = ?`,
		`DELETE FROM message WHERE session_id = ?`,
		`DELETE FROM todo WHERE session_id = ?`,
		`DELETE FROM session_message WHERE session_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("delete %s: %w", id, err)
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM session WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	res2, err := tx.ExecContext(ctx, `DELETE FROM session_v2 WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete %s: %w", id, err)
	}
	n2, _ := res2.RowsAffected()
	if n+n2 == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// RenameSession sets the session's title verbatim (empty string allowed) in
// both generations — migrated sessions have rows in either or both, and the
// title must not resurface from the shadowed table. Other columns are
// untouched. Unknown id → ErrNotFound.
func (s *Store) RenameSession(ctx context.Context, id, title string) error {
	if s.agy != nil && s.agy.has(id) {
		return ErrReadOnly
	}
	if s.db == nil {
		return ErrNotFound
	}
	res, err := s.db.ExecContext(ctx, `UPDATE session_v2 SET title = ? WHERE id = ?`, title, id)
	if err != nil {
		return fmt.Errorf("rename %s: %w", id, err)
	}
	n, _ := res.RowsAffected()
	res, err = s.db.ExecContext(ctx, `UPDATE session SET title = ? WHERE id = ?`, title, id)
	if err != nil {
		return fmt.Errorf("rename %s: %w", id, err)
	}
	n2, _ := res.RowsAffected()
	if n+n2 == 0 {
		return ErrNotFound
	}
	return nil
}
