package memory

import (
	"path/filepath"
	"strings"
	"testing"
)

// v2Doc renders a v2 task frontmatter with the caller's overrides.
func v2Doc(overrides map[string]string) string {
	fields := map[string]string{
		"title":    "示例任务",
		"type":     "task",
		"topic":    "demo",
		"status":   "进行中",
		"date":     "2026-10-24",
		"updated":  "2026-10-24",
		"repo":     "demo",
		"summary":  "一句话摘要",
		"template": "",
	}
	for k, v := range overrides {
		fields[k] = v
	}
	var b strings.Builder
	b.WriteString("---\n")
	order := []string{"title", "type", "topic", "status", "date", "updated", "repo", "summary", "template", "blocker", "superseded_by"}
	seen := map[string]bool{}
	for _, key := range order {
		if v, ok := fields[key]; ok {
			seen[key] = true
			if v == "" {
				continue
			}
			b.WriteString(key + ": " + v + "\n")
		}
	}
	for k, v := range fields {
		if !seen[k] {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	b.WriteString("---\n\n# 示例任务\n\n## 目标\n\n## 决策台账\n\n## 排查路径\n\n## 结果\n\n## 遗留 / 下一步\n")
	return b.String()
}

func TestLint_V2FrontmatterRules(t *testing.T) {
	tests := []struct {
		name string
		file string
		want string
	}{
		{name: "合法文档", file: "tracking/demo.md", want: ""},
		{name: "缺 title", file: "tracking/demo.md", want: CodeBadFrontmatter},
		{name: "缺 repo", file: "tracking/demo.md", want: CodeBadFrontmatter},
		{name: "未知类型降级", file: "tracking/demo.md", want: CodeBadType},
		{name: "状态非法", file: "tracking/demo.md", want: CodeBadStatusEnum},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			overrides := map[string]string{}
			switch tt.name {
			case "缺 title":
				overrides["title"] = ""
			case "缺 repo":
				overrides["repo"] = ""
			case "未知类型降级":
				overrides["type"] = "analysis"
			case "状态非法":
				overrides["status"] = "已完成一半"
			}
			body := v2Doc(overrides)
			link := strings.TrimPrefix(tt.file, "tracking/")
			mem := "## Tracking — 正在追踪\n\n- [示例任务](tracking/" + link + ") — " + statusOfBody(body) + "（2026-10-24）\n"
			repo := writeRepo(t, mem, map[string]string{tt.file: body})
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
				for _, code := range []string{CodeBadFrontmatter, CodeBadType, CodeBadStatusEnum} {
					if codes[code] != 0 {
						t.Fatalf("unexpected %s: %+v", code, issues)
					}
				}
				return
			}
			if codes[tt.want] == 0 {
				t.Fatalf("missing %s; got %+v", tt.want, issues)
			}
		})
	}
}

// statusOfBody extracts the frontmatter status for index construction.
func statusOfBody(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "status: ") {
			return strings.TrimPrefix(line, "status: ")
		}
	}
	return "进行中"
}

func TestLint_V2StatusLocation(t *testing.T) {
	tests := []struct {
		name string
		file string
		body string
		want string
	}{
		{
			name: "tracking 放终态任务",
			file: "tracking/demo.md",
			body: v2Doc(map[string]string{"status": "已完成"}),
			want: CodeStatusLocation,
		},
		{
			name: "archive 放活跃任务",
			file: "archive/tracking/demo.md",
			body: v2Doc(map[string]string{"status": "进行中"}),
			want: CodeStatusLocation,
		},
		{
			name: "memory 放 task",
			file: "memory/demo.md",
			body: v2Doc(map[string]string{}),
			want: CodeStatusLocation,
		},
		{
			name: "memory 放知识",
			file: "memory/demo.md",
			body: v2Doc(map[string]string{"type": "knowledge", "status": "现行"}),
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := "## Memory — 长期事实\n\n- [示例任务](memory/demo.md) — 现行\n\n## Tracking — 正在追踪\n\n- [示例任务](tracking/demo.md) — 进行中（2026-10-24）\n"
			repo := writeRepo(t, mem, map[string]string{tt.file: tt.body})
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
				if codes[CodeStatusLocation] != 0 {
					t.Fatalf("unexpected %s: %+v", CodeStatusLocation, issues)
				}
				return
			}
			if codes[tt.want] == 0 {
				t.Fatalf("missing %s; got %+v", tt.want, issues)
			}
		})
	}
}

func TestLint_V2TopicDuplicate(t *testing.T) {
	mem := "## Tracking — 正在追踪\n\n- [A](tracking/a.md) — 进行中（2026-10-24）\n- [B](tracking/b.md) — 受阻（2026-10-24）\n"
	repo := writeRepo(t, mem, map[string]string{
		"tracking/a.md": v2Doc(map[string]string{"title": "A"}),
		"tracking/b.md": v2Doc(map[string]string{"title": "B", "status": "受阻", "blocker": "等现场"}),
	})
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	if got := issueCodes(issues)[CodeTopicDuplicate]; got != 2 {
		t.Fatalf("%s = %d; want 2; got %+v", CodeTopicDuplicate, got, issues)
	}
}

func TestLint_V2TemplateSectionsIgnored(t *testing.T) {
	templates := t.TempDir()
	writeFile(t, filepath.Join(templates, "task-v1.md"), "# T\n\n## 目标\n\n## 决策台账\n\n## 不存在\n")
	mem := "## Tracking — 正在追踪\n\n- [A](tracking/a.md) — 进行中（2026-10-24）\n"
	repo := writeRepo(t, mem, map[string]string{
		"tracking/a.md": v2Doc(map[string]string{"template": "task-v1"}),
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

func TestLint_V2IndexStatusMismatch(t *testing.T) {
	mem := "## Tracking — 正在追踪\n\n- [A](tracking/a.md) — 进行中（2026-10-24）\n"
	repo := writeRepo(t, mem, map[string]string{
		"tracking/a.md": v2Doc(map[string]string{"status": "受阻", "blocker": "等现场"}),
	})
	idx, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := Lint(repo, idx)
	if err != nil {
		t.Fatal(err)
	}
	if got := issueCodes(issues)[CodeIndexStatus]; got != 1 {
		t.Fatalf("%s = %d; want 1; got %+v", CodeIndexStatus, got, issues)
	}
}

func TestLint_V2TaskStatusNotStarted(t *testing.T) {
	mem := "## Tracking — 正在追踪\n\n- [A](tracking/a.md) — 未开始（2026-10-24）\n"
	repo := writeRepo(t, mem, map[string]string{
		"tracking/a.md": v2Doc(map[string]string{"status": "未开始"}),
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
	for _, code := range []string{CodeBadStatusEnum, CodeStatusLocation, CodeIndexStatus, CodeMissingStatus} {
		if got := codes[code]; got != 0 {
			t.Fatalf("%s = %d; want 0; got %+v", code, got, issues)
		}
	}
}

func TestLint_V2OrphanIsError(t *testing.T) {
	repo := writeRepo(t, "## Tracking — 正在追踪\n\n（暂无）\n", map[string]string{
		"tracking/a.md": v2Doc(map[string]string{}),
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
		if issue.Code == CodeOrphanDoc {
			if issue.Severity != "error" {
				t.Fatalf("orphan severity = %s; want error", issue.Severity)
			}
			return
		}
	}
	t.Fatal("missing orphan issue")
}

func TestSearch_ActiveBeforeArchive(t *testing.T) {
	repo := writeRepo(t, "", map[string]string{
		"tracking/active.md":        v2Doc(map[string]string{"title": "TDSQL 主键 1503", "topic": "tdsql"}),
		"archive/tracking/old.md":   v2Doc(map[string]string{"title": "TDSQL 旧问题", "topic": "tdsql", "status": "已完成"}),
		"archive/MEMORY-ARCHIVE.md": "- [TDSQL 旧问题](tracking/old.md) — 已完成 2026-10-01\n",
	})
	hits, err := Search(repo, "1503", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 {
		t.Fatalf("hits = %d; want 1 (%+v)", len(hits), hits)
	}
	if hits[0].Path != "tracking/active.md" || hits[0].Status != "进行中" {
		t.Fatalf("hit = %+v; want tracking/active.md 进行中", hits[0])
	}

	all, err := Search(repo, "TDSQL", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("hits = %d; want 2", len(all))
	}
	if !strings.HasPrefix(all[0].Path, "tracking/") {
		t.Fatalf("active hit must come first, got %+v", all)
	}
}

func TestSearch_MemoryCurrentBeforeArchive(t *testing.T) {
	files := map[string]string{
		"memory/current.md": v2Doc(map[string]string{
			"title": "TDSQL 现行 1503", "type": "knowledge", "status": "现行", "topic": "tdsql",
		}),
		"archive/MEMORY-ARCHIVE.md": "- [旧](tracking/old.md) — 已完成 2026-10-01\n",
	}
	for i := 0; i < 20; i++ {
		files["archive/tracking/old-"+string(rune('a'+i))+".md"] = v2Doc(map[string]string{
			"title": "TDSQL 旧问题 1503", "topic": "tdsql", "status": "已完成",
		})
	}
	repo := writeRepo(t, "", files)
	hits, err := Search(repo, "1503", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 20 {
		t.Fatalf("hits = %d; want 20", len(hits))
	}
	if hits[0].Path != "memory/current.md" || !hits[0].Active || hits[0].Status != "现行" {
		t.Fatalf("hit = %+v; want active memory/current.md 现行", hits[0])
	}
}
