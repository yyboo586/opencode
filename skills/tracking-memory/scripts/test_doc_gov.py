#!/usr/bin/env python3
"""Unit tests for doc_gov.py using real temporary directories and git repos."""

from __future__ import annotations

import datetime as dt
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent
DOC_GOV = SCRIPTS_DIR / "doc_gov.py"


def run_cli(
    *args: str,
    cwd: Path | None = None,
    env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(DOC_GOV), *args],
        cwd=str(cwd) if cwd else None,
        capture_output=True,
        text=True,
        timeout=30,
        env=env,
        check=False,
    )


def git_run(repo: Path, *args: str, env: dict[str, str] | None = None) -> None:
    res = subprocess.run(
        ["git", "-C", str(repo), *args],
        capture_output=True,
        text=True,
        timeout=30,
        env=env,
        check=False,
    )
    if res.returncode != 0:
        raise RuntimeError(f"git {' '.join(args)} failed: {res.stderr or res.stdout}")


def write_text(path: Path, content: str) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")
    return path


class DocGovTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.base = Path(self._tmp.name)

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _make_memory_root(
        self,
        name: str = "memroot",
        *,
        flat_archive: bool = True,
        doc_gov_cfg: dict | None = None,
    ) -> Path:
        root = self.base / name
        opencode = root / ".opencode"
        (opencode / "tracking").mkdir(parents=True, exist_ok=True)
        (opencode / "archive" / "tracking").mkdir(parents=True, exist_ok=True)
        write_text(
            opencode / "MEMORY.md",
            "# MEMORY.md\n\n## Tracking — 正在追踪\n\n### demo\n\n> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。\n",
        )
        write_text(
            opencode / "archive" / "MEMORY-ARCHIVE.md",
            "# Memory Archive\n\n## demo\n",
        )
        if doc_gov_cfg is not None:
            write_text(
                opencode / "doc-gov.json",
                json.dumps(doc_gov_cfg, ensure_ascii=False, indent=2),
            )
        if not flat_archive:
            (opencode / "archive" / "tracking" / "demo").mkdir(parents=True, exist_ok=True)
        return root

    def test_check_legacy_and_new_probes(self) -> None:
        repo = self._make_memory_root(
            "dep",
            flat_archive=True,
            doc_gov_cfg={
                "archive_by_repo": False,
                "archived_paths": ["边缘服务器/1.7.1", "物联网服务器/1.7.0-ChengDu-Bank"],
            },
        )
        opencode = repo / ".opencode"
        today = dt.date.today()
        old_date = (today - dt.timedelta(days=70)).isoformat()
        blocked_date = (today - dt.timedelta(days=20)).isoformat()
        fresh_date = today.isoformat()

        # Real git repo with a source file committed after doc updated date
        git_repo = self.base / "src-repo"
        git_repo.mkdir()
        git_run(git_repo, "init")
        git_run(git_repo, "config", "user.email", "test@example.com")
        git_run(git_repo, "config", "user.name", "Test")
        src_file = write_text(git_repo / "app" / "config.yaml", "version: 2\n")
        git_run(git_repo, "add", ".")
        git_run(git_repo, "commit", "-m", "update config")

        # Main ledger fact-todo-v1 with stale todo link to archived doc + archived_paths ref
        write_text(
            opencode / "tracking" / "ledger.md",
            f"""---
title: 主台账
type: note
topic: ledger
date: {fresh_date}
updated: {fresh_date}
repo: demo
template: fact-todo-v1
sources:
  - {src_file}
---

# 主台账

## 事实
- 当前仍在引用 `边缘服务器/1.7.1/README.md` 作为部署入口。
- 历史迁移说明：已废弃 ../memory/old.md，不再使用。
- 真正断链：[旧笔记](../memory/gone.md) 与 [退役目录](../../Practice/doc.md)

## 待办
- [旧任务](../archive/tracking/old-task.md)
""",
        )

        # Completed feature-v1 task (archive candidate)
        write_text(
            opencode / "tracking" / "done-task.md",
            f"""---
title: 已勾完任务
type: task
topic: done-task
status: 进行中
date: {fresh_date}
updated: {fresh_date}
repo: demo
template: feature-v1
---

# 已勾完任务
- [x] 步骤 A
- [x] 步骤 B
""",
        )

        # Long-blocked task (archive candidate + stale_doc if > 60d, here 20d)
        write_text(
            opencode / "tracking" / "blocked-task.md",
            f"""---
title: 长期受阻任务
type: task
topic: blocked-task
status: 受阻
blocker: 等硬件
date: {blocked_date}
updated: {blocked_date}
repo: demo
template: feature-v1
---

# 长期受阻任务
- [ ] 待验证
""",
        )

        # Stale doc with wrong index date/status and missing template
        write_text(
            opencode / "tracking" / "stale-doc.md",
            f"""---
title: 过期文档
type: task
status: 进行中
date: {old_date}
updated: {old_date}
repo: demo
---

# 过期文档
- 参考 `no/such/file.go`
""",
        )

        # Doc with upstream drift (updated earlier than git commit today)
        drift_date = (today - dt.timedelta(days=5)).isoformat()
        write_text(
            opencode / "tracking" / "drift-doc.md",
            f"""---
title: 上游漂移文档
type: note
topic: drift-doc
date: {drift_date}
updated: {drift_date}
repo: demo
template: note-v1
sources: [{src_file}]
---

# 上游漂移文档

### {drift_date}
- 依赖 [config.yaml]({src_file})
""",
        )

        # Orphan doc (not in MEMORY.md)
        write_text(
            opencode / "tracking" / "orphan.md",
            f"""---
title: 孤儿文档
type: note
topic: orphan
date: {fresh_date}
updated: {fresh_date}
repo: demo
template: note-v1
---

# 孤儿文档

### {fresh_date}
- 内容
""",
        )

        # Archived doc with broken link + MUST NOT trigger upstream drift
        write_text(
            opencode / "archive" / "tracking" / "old-task.md",
            f"""---
title: 旧任务
type: task
topic: old-task
status: 已完成
date: {drift_date}
updated: {drift_date}
repo: demo
template: feature-v1
sources: [{src_file}]
---

# 旧任务
- 断链：[丢失](missing-archived-ref.md)
""",
        )

        # Also test retired backtick directory path (no file extension) is caught as medium broken_link
        write_text(
            opencode / "tracking" / "retired-bt.md",
            f"""---
title: 退役反引号目录测试
type: note
topic: retired-bt
date: {fresh_date}
updated: {fresh_date}
repo: demo
template: note-v1
---

# 退役反引号目录测试

### {fresh_date}
- 仍引用旧目录 `../memory/` 与 `Practice/old/`。
""",
        )

        write_text(
            opencode / "MEMORY.md",
            f"""# MEMORY.md

## Tracking — 正在追踪

### demo
- [主台账](tracking/ledger.md) — 现行（{fresh_date}）
- [已勾完任务](tracking/done-task.md) — 进行中（{fresh_date}）
- [长期受阻任务](tracking/blocked-task.md) — 受阻（{blocked_date}）
- [过期文档](tracking/stale-doc.md) — 未开始（{fresh_date}）
- [过期文档重复](tracking/stale-doc.md) — 进行中（{old_date}）
- [死链](tracking/not-exist.md) — 进行中（{fresh_date}）
- [上游漂移文档](tracking/drift-doc.md) — {drift_date}
- [退役反引号目录测试](tracking/retired-bt.md) — {fresh_date}

> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )
        write_text(
            opencode / "archive" / "MEMORY-ARCHIVE.md",
            f"# Memory Archive\n\n## demo\n- [旧任务](tracking/old-task.md) — 已完成（{drift_date}）\n",
        )

        # Pass parent dir (works with both parent and .opencode dir)
        res = run_cli("check", "--repo", str(repo), "--stale-days", "60", "--blocked-days", "14", "--json")
        self.assertEqual(res.returncode, 1, f"stderr={res.stderr}\nstdout={res.stdout}")
        data = json.loads(res.stdout)
        rules = {f["rule"] for f in data["findings"]}

        # Legacy checks
        for expected in (
            "index_duplicate",
            "index_dead_link",
            "orphan_doc",
            "index_date_mismatch",
            "index_status_mismatch",
            "stale_doc",
            "missing_template",
            "anchor_missing",
        ):
            self.assertIn(expected, rules, f"missing rule {expected} in {sorted(rules)}")

        # New probes
        for expected in (
            "broken_link",
            "archived_version_ref",
            "upstream_drift",
            "archive_count_mismatch",
            "stale_todo_ref",
            "archive_candidate",
        ):
            self.assertIn(expected, rules, f"missing rule {expected} in {sorted(rules)}")

        # Archive doc must report broken_link, NOT upstream_drift
        archived_findings = [
            f for f in data["findings"] if f["file"].endswith("archive/tracking/old-task.md")
        ]
        self.assertTrue(any(f["rule"] == "broken_link" for f in archived_findings))
        self.assertFalse(any(f["rule"] == "upstream_drift" for f in archived_findings))

        # Historical negation line in ledger should be skipped, real broken lines caught
        ledger_broken = [
            f
            for f in data["findings"]
            if f["file"].endswith("tracking/ledger.md") and f["rule"] == "broken_link"
        ]
        evidences = " ".join(f["evidence"] for f in ledger_broken)
        self.assertIn("../memory/gone.md", evidences)
        self.assertIn("../../Practice/doc.md", evidences)
        self.assertNotIn("../memory/old.md", evidences)

        # Archive candidates include done-task, blocked-task, stale_todo_ref
        cand_files = [
            Path(f["file"]).name for f in data["findings"] if f["rule"] == "archive_candidate"
        ]
        self.assertIn("done-task.md", cand_files)
        self.assertIn("blocked-task.md", cand_files)
        self.assertIn("ledger.md", cand_files)

        # Retired backtick dir paths (no extension) must be caught as medium broken_link
        bt_broken = [
            f
            for f in data["findings"]
            if f["file"].endswith("tracking/retired-bt.md")
            and f["rule"] == "broken_link"
            and f["severity"] == "medium"
        ]
        bt_ev = " ".join(f["evidence"] for f in bt_broken)
        self.assertIn("../memory/", bt_ev)
        self.assertIn("Practice/old/", bt_ev)

        # Passing .opencode directly also works
        res2 = run_cli("check", "--repo", str(opencode), "--json")
        self.assertEqual(res2.returncode, 1)
        data2 = json.loads(res2.stdout)
        self.assertEqual(data2["counts"], data["counts"])

    def test_check_archived_old_knowledge_backtick_downgraded_to_low(self) -> None:
        repo = self._make_memory_root("downgrade")
        opencode = repo / ".opencode"
        fresh_date = dt.date.today().isoformat()
        write_text(
            opencode / "tracking" / "active-ref.md",
            f"""---
title: 活跃引用
type: note
topic: active-ref
date: {fresh_date}
updated: {fresh_date}
repo: demo
template: note-v1
---

# 活跃引用

### {fresh_date}
- 旧知识库：`Practice/old/note.md`。
""",
        )
        write_text(
            opencode / "MEMORY.md",
            f"""# MEMORY.md

## Tracking — 正在追踪

### demo
- [活跃引用](tracking/active-ref.md) — {fresh_date}

> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )
        write_text(
            opencode / "archive" / "tracking" / "old-knowledge.md",
            f"""---
title: 归档旧知识库引用
type: note
topic: old-knowledge
date: {fresh_date}
updated: {fresh_date}
repo: demo
template: note-v1
---

# 归档旧知识库引用
- 旧知识库：`Practice/old/note.md`。
- 旧记忆：`../memory/gone.md`。
""",
        )

        res = run_cli("check", "--repo", str(repo), "--show-low", "--json")
        self.assertEqual(res.returncode, 1, f"stderr={res.stderr}\nstdout={res.stdout}")
        data = json.loads(res.stdout)
        broken = {
            (Path(f["file"]).name, f["evidence"]): f["severity"]
            for f in data["findings"]
            if f["rule"] == "broken_link"
        }
        self.assertEqual(broken.get(("active-ref.md", "Practice/old/note.md")), "medium")
        self.assertEqual(broken.get(("old-knowledge.md", "Practice/old/note.md")), "low")
        self.assertEqual(broken.get(("old-knowledge.md", "../memory/gone.md")), "medium")

    def test_archive_dry_run_and_apply_flat_with_backlinks(self) -> None:
        repo = self._make_memory_root(
            "dep",
            flat_archive=True,
            doc_gov_cfg={"archive_by_repo": False, "extra_ref_globs": ["AGENTS.md"]},
        )
        opencode = repo / ".opencode"
        asset = write_text(opencode / "assets" / "shot" / "README.md", "# shot\n")
        target = write_text(
            opencode / "tracking" / "task-a.md",
            """---
title: 任务 A
type: task
topic: task-a
status: 进行中
date: 2026-12-01
updated: 2026-12-01
repo: demo
template: feature-v1
---

# 任务 A

- 证据：[截图](../assets/shot/README.md#top)
- 同级：[笔记](note-b.md)
- 外链：[官网](https://example.com)
""",
        )
        note_b = write_text(
            opencode / "tracking" / "note-b.md",
            """---
title: 笔记 B
type: note
topic: note-b
date: 2026-12-02
updated: 2026-12-02
repo: demo
template: note-v1
---

# 笔记 B

### 2026-12-02
- 引用 [任务 A](task-a.md#top)
""",
        )
        agents = write_text(
            repo / "AGENTS.md",
            "# AGENTS\n\n见 [任务 A](.opencode/tracking/task-a.md)。\n",
        )
        write_text(
            opencode / "MEMORY.md",
            """# MEMORY.md

## Tracking — 正在追踪

### demo
- [任务 A](tracking/task-a.md) — 进行中（2026-12-01）
- [笔记 B](tracking/note-b.md) — 2026-12-02

> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )
        self.assertTrue(asset.is_file())

        # dry-run MUST NOT mutate files
        dry = run_cli("archive", str(target), "--json")
        self.assertEqual(dry.returncode, 0, f"stderr={dry.stderr}\nstdout={dry.stdout}")
        dry_data = json.loads(dry.stdout)
        self.assertFalse(dry_data["applied"])
        self.assertTrue(target.is_file())
        self.assertIn("tracking/task-a.md", (opencode / "MEMORY.md").read_text(encoding="utf-8"))
        self.assertIn("task-a.md#top", note_b.read_text(encoding="utf-8"))

        # apply
        app = run_cli("archive", str(target), "--apply", "--json")
        self.assertEqual(app.returncode, 0, f"stderr={app.stderr}\nstdout={app.stdout}")
        app_data = json.loads(app.stdout)
        self.assertTrue(app_data["applied"])
        dest = opencode / "archive" / "tracking" / "task-a.md"
        self.assertFalse(target.exists())
        self.assertTrue(dest.is_file())

        dest_text = dest.read_text(encoding="utf-8")
        today_s = dt.date.today().isoformat()
        self.assertIn("status: 已完成", dest_text)
        self.assertIn(f"updated: {today_s}", dest_text)
        # Recomputed relative links (flat archive -> 1 level deeper: ../assets -> ../../assets, note-b -> ../../tracking/note-b.md)
        self.assertIn("(../../assets/shot/README.md#top)", dest_text)
        self.assertIn("(../../tracking/note-b.md)", dest_text)
        self.assertIn("(https://example.com)", dest_text)

        mem_text = (opencode / "MEMORY.md").read_text(encoding="utf-8")
        self.assertNotIn("tracking/task-a.md", mem_text)
        self.assertIn("归档 1 篇", mem_text)

        arch_idx = (opencode / "archive" / "MEMORY-ARCHIVE.md").read_text(encoding="utf-8")
        self.assertIn(f"[任务 A](tracking/task-a.md) — 已完成（{today_s}）", arch_idx)

        # Backlinks rewritten
        self.assertIn("(../archive/tracking/task-a.md#top)", note_b.read_text(encoding="utf-8"))
        self.assertIn("(.opencode/archive/tracking/task-a.md)", agents.read_text(encoding="utf-8"))

        # Attempting to archive an already-archived doc MUST fail with exit 2
        dup_arch = run_cli("archive", str(dest), "--apply")
        self.assertEqual(dup_arch.returncode, 2)
        self.assertIn("archive/", dup_arch.stderr)

    def test_rewrite_backlinks_preserves_tilde_under_home(self) -> None:
        import importlib.util
        import os
        from unittest import mock

        spec = importlib.util.spec_from_file_location("doc_gov_mod", DOC_GOV)
        assert spec and spec.loader
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)

        fake_home = self.base / "fakehome"
        old_doc = write_text(fake_home / "ws" / ".opencode" / "tracking" / "a.md", "# a\n")
        new_doc = fake_home / "ws" / ".opencode" / "archive" / "tracking" / "a.md"
        ref_doc = write_text(
            fake_home / "other" / "ref.md",
            "见 [A](~/ws/.opencode/tracking/a.md#sec)。\n",
        )

        orig_home = mod.HOME
        try:
            mod.HOME = fake_home
            with mock.patch.dict(os.environ, {"HOME": str(fake_home)}):
                edits = mod._rewrite_backlinks([ref_doc], old_doc, new_doc, apply=True)
        finally:
            mod.HOME = orig_home

        self.assertEqual(len(edits), 1)
        self.assertEqual(edits[0]["new"], "~/ws/.opencode/archive/tracking/a.md#sec")
        self.assertIn("(~/ws/.opencode/archive/tracking/a.md#sec)", ref_doc.read_text(encoding="utf-8"))

    def test_archive_nested_by_repo_and_blocked_requires_status(self) -> None:
        repo = self._make_memory_root("ws", flat_archive=False)
        opencode = repo / ".opencode"
        write_text(opencode / "assets" / "gw" / "README.md", "# gw\n")
        blocked = write_text(
            opencode / "tracking" / "blk.md",
            """---
title: 受阻任务
type: task
topic: blk
status: 受阻
blocker: 等硬件
date: 2026-12-01
updated: 2026-12-01
repo: demo
template: feature-v1
---

# 受阻任务
- 资产：[gw](../assets/gw/README.md)
""",
        )
        write_text(
            opencode / "MEMORY.md",
            """# MEMORY.md

## Tracking — 正在追踪

### demo
- [受阻任务](tracking/blk.md) — 受阻（2026-12-01）

> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )

        # Blocked task without explicit --status MUST fail
        bad = run_cli("archive", str(blocked), "--apply")
        self.assertEqual(bad.returncode, 2)
        self.assertTrue(blocked.is_file())

        # Superseded without --superseded-by MUST fail
        bad2 = run_cli("archive", str(blocked), "--status", "已被取代", "--apply")
        self.assertEqual(bad2.returncode, 2)

        # Explicit 已被取代 + superseded_by succeeds and archives under archive/tracking/demo/ (2 levels deeper)
        ok = run_cli(
            "archive",
            str(blocked),
            "--status",
            "已被取代",
            "--superseded-by",
            "tracking/new.md",
            "--apply",
            "--json",
        )
        self.assertEqual(ok.returncode, 0, f"stderr={ok.stderr}\nstdout={ok.stdout}")
        dest = opencode / "archive" / "tracking" / "demo" / "blk.md"
        self.assertTrue(dest.is_file())
        text = dest.read_text(encoding="utf-8")
        self.assertIn("status: 已被取代", text)
        self.assertIn("superseded_by: tracking/new.md", text)
        self.assertNotIn("blocker:", text)
        self.assertIn("(../../../assets/gw/README.md)", text)

    def test_mv_updates_links_index_and_backlinks(self) -> None:
        repo = self._make_memory_root("mvroot", flat_archive=True)
        opencode = repo / ".opencode"
        write_text(opencode / "assets" / "x" / "README.md", "# x\n")
        old_doc = write_text(
            opencode / "tracking" / "old-name.md",
            """---
title: 原名笔记
type: note
topic: old-name
date: 2026-12-01
updated: 2026-12-01
repo: demo
template: note-v1
---

# 原名笔记

### 2026-12-01
- 资产：[x](../assets/x/README.md)
""",
        )
        ref_doc = write_text(
            opencode / "tracking" / "ref.md",
            """---
title: 引用者
type: note
topic: ref
date: 2026-12-02
updated: 2026-12-02
repo: demo
template: note-v1
---

# 引用者

### 2026-12-02
- 见 [原名](old-name.md#h)
""",
        )
        write_text(
            opencode / "MEMORY.md",
            "# MEMORY.md\n\n## Tracking — 正在追踪\n\n### demo\n- [原名笔记](tracking/old-name.md) — 2026-12-01\n- [引用者](tracking/ref.md) — 2026-12-02\n",
        )

        new_doc = opencode / "tracking" / "sub" / "new-name.md"
        res = run_cli("mv", str(old_doc), str(new_doc), "--apply", "--json")
        self.assertEqual(res.returncode, 0, f"stderr={res.stderr}\nstdout={res.stdout}")
        self.assertFalse(old_doc.exists())
        self.assertTrue(new_doc.is_file())
        self.assertIn("(../../assets/x/README.md)", new_doc.read_text(encoding="utf-8"))
        self.assertIn("(sub/new-name.md#h)", ref_doc.read_text(encoding="utf-8"))
        self.assertIn("(tracking/sub/new-name.md)", (opencode / "MEMORY.md").read_text(encoding="utf-8"))

    def test_practice_opencode_root_and_cross_root_backlinks(self) -> None:
        global_root = self.base / "global"
        practice = global_root / "practice"
        mem = practice / ".opencode"
        (mem / "tracking").mkdir(parents=True)
        (mem / "archive" / "tracking").mkdir(parents=True)
        write_text(
            mem / "archive" / "MEMORY-ARCHIVE.md",
            "# Memory Archive\n\n## Archive\n",
        )
        write_text(
            mem / "tracking" / "rules-change.md",
            """---
title: 规则改动
type: note
topic: rules-change
date: 2026-12-01
updated: 2026-12-01
repo: workspace
template: note-v1
---

# 规则改动

### 2026-12-01
- 关联 [工作区任务](../../../workspaces/.opencode/tracking/ws-task.md)。
""",
        )
        write_text(
            mem / "MEMORY.md",
            """# MEMORY.md

## Tracking — 正在追踪

### workspace
- [规则改动](tracking/rules-change.md) — 2026-12-01

> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )

        platform = self.base / "platform"
        ws_mem = global_root / "workspaces" / ".opencode"
        (ws_mem / "tracking").mkdir(parents=True)
        write_text(
            ws_mem / "tracking" / "ws-task.md",
            """---
title: 工作区任务
type: note
topic: ws-task
date: 2026-12-02
updated: 2026-12-02
repo: workspace
template: note-v1
---

# 工作区任务

### 2026-12-02
- 正文。
""",
        )
        write_text(
            ws_mem / "MEMORY.md",
            """# MEMORY.md

## Tracking — 正在追踪

### workspace
- [工作区任务](tracking/ws-task.md) — 2026-12-02

> 归档 0 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )
        env = {
            **os.environ,
            "OPENCODE_HOME": str(global_root),
            "OPENCODE_WORKSPACE": str(platform),
        }
        platform.mkdir(parents=True, exist_ok=True)

        practice_task = mem / "tracking" / "rules-change.md"
        archived = run_cli("archive", str(practice_task), "--apply", "--json", env=env)
        self.assertEqual(archived.returncode, 0, f"stderr={archived.stderr}\nstdout={archived.stdout}")
        archived_data = json.loads(archived.stdout)
        dest = mem / "archive" / "tracking" / "rules-change.md"
        self.assertTrue(dest.is_file())
        self.assertFalse(practice_task.exists())
        self.assertEqual(archived_data["memory_lint"]["ran"], False)
        self.assertIn("memory-lint", archived_data["memory_lint"]["reason"])
        self.assertIn("(../../../../workspaces/.opencode/tracking/ws-task.md)", dest.read_text(encoding="utf-8"))

        # practice/.opencode root is also a cross-root backlink target when moving a workspace doc
        practice_ref = write_text(
            mem / "tracking" / "rules-ref.md",
            """---
title: 规则引用
type: note
topic: rules-ref
date: 2026-12-03
updated: 2026-12-03
repo: workspace
template: note-v1
---

# 规则引用

### 2026-12-03
- 见 [工作区任务](../../../workspaces/.opencode/tracking/ws-task.md)。
- 索引锚点：`workspaces/.opencode/MEMORY.md`
""",
        )
        write_text(
            mem / "MEMORY.md",
            """# MEMORY.md

## Tracking — 正在追踪

### workspace
- [规则引用](tracking/rules-ref.md) — 2026-12-03

> 归档 1 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )
        checked = run_cli("check", "--repo", str(practice), "--show-low", "--json", env=env)
        self.assertEqual(checked.returncode, 0, f"stderr={checked.stderr}\nstdout={checked.stdout}")
        check_data = json.loads(checked.stdout)
        self.assertFalse(
            any(f["rule"] == "anchor_missing" and f["evidence"] == "workspaces/.opencode/MEMORY.md" for f in check_data["findings"])
        )

        ws_task = ws_mem / "tracking" / "ws-task.md"
        moved = run_cli("mv", str(ws_task), str(ws_mem / "tracking" / "ws-task-renamed.md"), "--apply", "--json", env=env)
        self.assertEqual(moved.returncode, 0, f"stderr={moved.stderr}\nstdout={moved.stdout}")
        self.assertIn(
            "(../../../workspaces/.opencode/tracking/ws-task-renamed.md)",
            practice_ref.read_text(encoding="utf-8"),
        )

    def test_diff_entities_detects_removed_and_added(self) -> None:
        before = write_text(
            self.base / "before.md",
            "发布日 2026-12-01，版本 v1.7.1，服务 192.168.1.10:8080，脚本 scripts/deploy.sh，键 `max_retry`。\n",
        )
        after = write_text(
            self.base / "after.md",
            "发布日 2026-12-24，版本 v1.7.2b，服务 192.168.1.10:8080，键 `retry_limit`。\n",
        )
        res = run_cli("diff-entities", str(before), str(after), "--json")
        self.assertEqual(res.returncode, 0, f"stderr={res.stderr}\nstdout={res.stdout}")
        data = json.loads(res.stdout)
        self.assertIn("2026-12-01", data["removed"]["dates"])
        self.assertIn("2026-12-24", data["added"]["dates"])
        self.assertIn("v1.7.1", data["removed"]["versions"])
        self.assertIn("v1.7.2b", data["added"]["versions"])
        self.assertIn("scripts/deploy.sh", data["removed"]["paths"])
        self.assertIn("max_retry", data["removed"]["config_keys"])
        self.assertIn("retry_limit", data["added"]["config_keys"])
        self.assertEqual(data["removed"]["ips_ports"], [])

    def test_check_orphan_asset(self) -> None:
        repo = self.base / "asset-repo"
        mem = repo / ".opencode"
        (mem / "tracking").mkdir(parents=True)
        (mem / "archive" / "tracking").mkdir(parents=True)
        for name in ("used_active", "used_archived", "unused_orphan", ".hidden"):
            d = mem / "assets" / name
            d.mkdir(parents=True)
            write_text(d / "README.md", f"# {name}\n")

        write_text(
            mem / "tracking" / "active.md",
            """---
title: 活跃文档
type: note
topic: active
date: 2026-12-20
updated: 2026-12-20
repo: demo
template: note-v1
---

# 活跃文档

### 2026-12-20
- 资产：[used_active](../assets/used_active/README.md)
""",
        )
        write_text(
            mem / "archive" / "tracking" / "old.md",
            """---
title: 归档文档
type: note
topic: old
date: 2026-12-01
updated: 2026-12-01
repo: demo
template: note-v1
---

# 归档文档

### 2026-12-01
- 资产：[used_archived](../../assets/used_archived/README.md)
""",
        )
        write_text(
            mem / "archive" / "MEMORY-ARCHIVE.md",
            "# Memory Archive\n\n## Archive\n- [归档文档](tracking/old.md) — 已归档（2026-12-01）\n",
        )
        write_text(
            mem / "MEMORY.md",
            """# MEMORY.md

## Tracking — 正在追踪

### demo
- [活跃文档](tracking/active.md) — 2026-12-20

> 归档 1 篇见 [archive/MEMORY-ARCHIVE.md](archive/MEMORY-ARCHIVE.md)。
""",
        )

        res = run_cli("check", "--repo", str(repo), "--json")
        self.assertEqual(res.returncode, 1, f"stderr={res.stderr}\nstdout={res.stdout}")
        data = json.loads(res.stdout)
        orphans = [f for f in data["findings"] if f["rule"] == "orphan_asset"]
        self.assertEqual(len(orphans), 1, f"orphans={orphans}")
        self.assertEqual(orphans[0]["severity"], "medium")
        self.assertEqual(orphans[0]["evidence"], "assets/unused_orphan")
        self.assertTrue(orphans[0]["file"].endswith("assets/unused_orphan/README.md"))


if __name__ == "__main__":
    unittest.main()
