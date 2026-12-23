package web

import (
	"errors"
	"net/http"
	"os"

	"workbench/internal/sessions/memory"
	"workbench/internal/sessions/store"
)

// memorySummary is the session-level view of memory usage. Byte counts are
// stored-byte approximations, consistent with the context panel.
type memorySummary struct {
	ReadCount       int     `json:"read_count"`
	ReadBytes       int64   `json:"read_bytes"`
	DocReads        int     `json:"doc_reads"`
	DocWrites       int     `json:"doc_writes"`
	MemWrites       int     `json:"mem_writes"`
	FirstReadIndex  int     `json:"first_read_index"`
	FirstWriteIndex int     `json:"first_write_index"`
	ReadAhead       bool    `json:"read_ahead"`
	PromptTokens    int64   `json:"prompt_tokens"`
	CurrentContext  int64   `json:"current_context"`
	PeakContext     int64   `json:"peak_context"`
	CacheHitPct     float64 `json:"cache_hit_pct"`
	StoredBytes     int64   `json:"stored_bytes"`
	ToolOutputBytes int64   `json:"tool_output_bytes"`
	ReasoningBytes  int64   `json:"reasoning_bytes"`
	MemoryReadShare float64 `json:"memory_read_share_pct"`
}

type memoryStats struct {
	Found    bool                `json:"found"`
	Path     string              `json:"path,omitempty"`
	Size     int64               `json:"size"`
	Entries  int                 `json:"entries"`
	Sections map[string]int      `json:"sections"`
	Summary  memorySummary       `json:"summary"`
	Events   []store.MemoryEvent `json:"events"`
	Docs     memory.Coverage     `json:"docs"`
	Lint     []memory.Issue      `json:"lint"`
}

// handleMemoryStats returns MEMORY.md health + this session's memory access
// timeline. A missing index is not an error: found=false with empty slices.
func (s *Server) handleMemoryStats(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, _, err := s.st.SessionDetail(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	worktree, err := s.st.SessionWorktree(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if worktree == "" {
		worktree = sess.Directory
	}

	stats := memoryStats{
		Found: false, Sections: map[string]int{},
		Events: []store.MemoryEvent{}, Lint: []memory.Issue{},
	}
	idx, err := memory.Load(worktree)
	switch {
	case err == nil:
		stats.Found = true
		stats.Path = idx.RelPath
		stats.Size = idx.Size
		stats.Entries = len(idx.Entries)
		stats.Sections = idx.Sections
		stats.Docs = memory.DocCoverage(worktree, idx)
		if issues, lerr := memory.Lint(worktree, idx); lerr == nil && issues != nil {
			stats.Lint = issues
		}
	case errors.Is(err, os.ErrNotExist):
		// Directory moved or repo without a memory index: show the empty state.
	default:
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	events, err := s.st.MemoryEvents(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	firstRead, firstWrite := -1, -1
	for i := range events {
		ev := &events[i]
		if ev.Kind == "read" && ev.Scope == "memory" && firstRead < 0 {
			firstRead = ev.Index
		}
		if ev.Kind == "write" && firstWrite < 0 {
			firstWrite = ev.Index
		}
	}
	for i := range events {
		if events[i].Kind == "read" && events[i].Scope == "memory" {
			if firstWrite >= 0 && events[i].Index > firstWrite {
				events[i].Purpose = "write_back"
			} else {
				events[i].Purpose = "read_ahead"
			}
		}
	}
	stats.Events = events
	stats.Summary = summarizeMemory(events, firstRead, firstWrite)
	if cs, cerr := s.st.ContextStats(r.Context(), id); cerr == nil {
		applyContext(&stats.Summary, cs)
	}
	writeJSON(w, stats)
}

func summarizeMemory(events []store.MemoryEvent, firstRead, firstWrite int) memorySummary {
	sum := memorySummary{
		FirstReadIndex: firstRead, FirstWriteIndex: firstWrite,
		ReadAhead: firstRead >= 0 && (firstWrite < 0 || firstRead < firstWrite),
	}
	for _, ev := range events {
		switch {
		case ev.Kind == "read" && ev.Scope == "memory":
			sum.ReadCount++
			sum.ReadBytes += ev.Bytes
		case ev.Kind == "read" && ev.Scope == "doc":
			sum.DocReads++
		case ev.Kind == "write" && ev.Scope == "doc":
			sum.DocWrites++
		case ev.Kind == "write" && ev.Scope == "memory":
			sum.MemWrites++
		}
	}
	return sum
}

func applyContext(sum *memorySummary, cs *store.ContextStats) {
	var cache int64
	for _, point := range cs.Tokens {
		ctx := point.Input + point.CacheRead + point.CacheWrite
		sum.PromptTokens += ctx
		if ctx > sum.PeakContext {
			sum.PeakContext = ctx
		}
		cache += point.CacheRead + point.CacheWrite
	}
	if len(cs.Tokens) > 0 {
		last := cs.Tokens[len(cs.Tokens)-1]
		sum.CurrentContext = last.Input + last.CacheRead + last.CacheWrite
	}
	if sum.PromptTokens > 0 {
		sum.CacheHitPct = float64(cache) / float64(sum.PromptTokens) * 100
	}
	for _, t := range cs.Types {
		sum.StoredBytes += t.Bytes
		if t.Type == "reasoning" {
			sum.ReasoningBytes = t.Bytes
		}
	}
	for _, t := range cs.Tools {
		sum.ToolOutputBytes += t.OutputBytes
	}
	if sum.StoredBytes > 0 {
		sum.MemoryReadShare = float64(sum.ReadBytes) / float64(sum.StoredBytes) * 100
	}
}
