// Command memory-lint checks .opencode/MEMORY.md and its documents against the
// deterministic memory-index rules. It is the single implementation used by
// the pre-commit hook, the write guard plugin, and the workbench memory
// panel.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"workbench/internal/sessions/memory"
)

func main() {
	repo := flag.String("repo", ".", "repository root (the directory containing .opencode)")
	asJSON := flag.Bool("json", false, "emit machine-readable JSON")
	strict := flag.Bool("strict", false, "ignore the baseline; fail on every existing error")
	warningsAsErrors := flag.Bool("warnings-as-errors", false, "fail on new warnings too")
	writeBaseline := flag.Bool("write-baseline", false, "record current errors as accepted debt")
	quiet := flag.Bool("quiet", false, "only print failures and the summary")
	search := flag.String("search", "", "search topic, title, filename and body; then exit")
	stats := flag.Bool("stats", false, "print aggregate memory statistics; then exit")
	limit := flag.Int("limit", 20, "maximum search hits")
	externalRoots := flag.String("external-roots", "", "comma-separated absolute roots allowed for cross-repo links (merged with .opencode/external-roots.json)")
	flag.Parse()

	if *search != "" {
		hits, err := memory.Search(*repo, *search, *limit)
		if err != nil {
			fmt.Fprintf(os.Stderr, "memory-lint: %v\n", err)
			os.Exit(2)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(hits); err != nil {
				fmt.Fprintf(os.Stderr, "memory-lint: %v\n", err)
				os.Exit(2)
			}
			return
		}
		for _, hit := range hits {
			where := hit.Path
			if hit.Line > 0 {
				where = fmt.Sprintf("%s:%d", hit.Path, hit.Line)
			}
			status := hit.Status
			if status == "" {
				status = "-"
			}
			fmt.Printf("[%s] %s — %s\n", status, where, hit.Text)
		}
		fmt.Printf("memory-lint: %d hits\n", len(hits))
		return
	}

	if *stats {
		st, err := memory.Analyze(*repo)
		if err != nil {
			fmt.Fprintf(os.Stderr, "memory-lint: %v\n", err)
			os.Exit(2)
		}
		if *asJSON {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(st); err != nil {
				fmt.Fprintf(os.Stderr, "memory-lint: %v\n", err)
				os.Exit(2)
			}
			return
		}
		printStats(st)
		return
	}

	res, err := memory.Check(*repo, memory.Options{
		Strict:           *strict,
		WarningsAsErrors: *warningsAsErrors,
		WriteBaseline:    *writeBaseline,
		ExternalRoots:    splitRoots(*externalRoots),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "memory-lint: %v\n", err)
		os.Exit(2)
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fmt.Fprintf(os.Stderr, "memory-lint: %v\n", err)
			os.Exit(2)
		}
	} else {
		printHuman(res, *strict, *quiet)
	}

	if *writeBaseline && res.Found {
		fmt.Fprintf(os.Stderr, "memory-lint: baseline written to %s\n", memory.BaselinePath(res.Repo))
	}
	if res.Failed() && !*writeBaseline {
		os.Exit(1)
	}
}

func printHuman(res *memory.Result, strict, quiet bool) {
	if !res.Found {
		if !quiet {
			fmt.Println("memory-lint: no .opencode/MEMORY.md (skipped)")
		}
		return
	}
	issues := res.NewIssues
	if strict {
		issues = res.Issues
	}
	for _, issue := range issues {
		if quiet && issue.Severity != "error" {
			continue
		}
		where := issue.Path
		if issue.Line > 0 {
			where = fmt.Sprintf("%s:%d", issue.Path, issue.Line)
		}
		fmt.Printf("%-7s %-22s %s — %s\n", issue.Severity, issue.Code, where, issue.Message)
	}
	fmt.Printf("memory-lint: %d errors (%d new), %d warnings (%d new), %d stale baseline\n",
		res.Errors, res.NewErrors, res.Warnings, res.NewWarnings, len(res.Stale))
}

func printStats(st *memory.Stats) {
	fmt.Printf("documents: %d (archive %d, orphan %d)\n", st.Total, st.Archive, st.Orphan)
	fmt.Printf("types:     %s\n", formatCounts(st.ByType))
	fmt.Printf("statuses:  %s\n", formatCounts(st.ByStatus))
	fmt.Printf("topics:    %d", st.Topics)
	if len(st.DuplicateTopic) > 0 {
		fmt.Printf(" (duplicated active: %s)", strings.Join(st.DuplicateTopic, ", "))
	}
	fmt.Println()
	fmt.Printf("size:      avg %d B, largest %d B (%s)\n", st.AverageBytes, st.LargestBytes, st.LargestPath)
	if len(st.Sections) > 0 {
		fmt.Printf("template section hints (advisory, not lint): %s\n", formatCounts(st.Sections))
	}
}

func splitRoots(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func formatCounts(m map[string]int) string {
	var parts []string
	for k, v := range m {
		if k == "" {
			k = "(none)"
		}
		parts = append(parts, fmt.Sprintf("%s %d", k, v))
	}
	return strings.Join(parts, " / ")
}
