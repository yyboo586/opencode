#!/usr/bin/env python3
"""doc_gov: Unified memory/tracking governance CLI (pure Python 3 stdlib).

Subcommands:
  check          Deterministic health audit across one or more memory roots.
  archive        Safely archive a tracking doc (dry-run by default, --apply to write).
  mv             Move/rename a memory doc with link/index/backlink sync (--apply to write).
  diff-entities  Compare extracted dates, versions, IPs/ports, paths, and config keys.

Exit codes:
  check:         0 = no high/medium findings; 1 = high/medium findings; 2 = usage/IO error.
  archive/mv:    0 = ok; 2 = usage/validation/IO error.
  diff-entities: 0 = ok; 2 = usage/IO error.
"""

from __future__ import annotations

import argparse
import datetime as dt
import glob
import json
import os
import re
import subprocess
import sys
from pathlib import Path
from typing import Any

HOME = Path.home()
GLOBAL_ROOT = Path(os.environ.get("OPENCODE_HOME", HOME / ".config/opencode")).resolve()
WORKSPACE_ROOT = Path(os.environ.get("OPENCODE_WORKSPACE", "/mnt/d/platform"))
if not WORKSPACE_ROOT.exists():
    WORKSPACE_ROOT = HOME / "platform"
WORKSPACE_ROOT = WORKSPACE_ROOT.resolve()
DEFAULT_MEMORY_ROOT = GLOBAL_ROOT / "workspaces" / ".opencode"
MEMORY_LINT_BIN = GLOBAL_ROOT / "bin" / "memory-lint"

# Regexes
ENTRY_RE = re.compile(r"^\s*-\s+\[([^\]]*)\]\(([^)]+)\)\s*[—-]?\s*(.*)$")
MD_LINK_RE = re.compile(r"(!?\[[^\]]*\])\(([^)\n]+)\)")
DATE_RE = re.compile(r"\b(\d{4}-\d{2}-\d{2})\b")
VERSION_RE = re.compile(r"(?<![A-Za-z0-9.])v?\d+\.\d+\.\d+[a-zA-Z0-9._-]*")
IP_PORT_RE = re.compile(r"\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b")
PORT_COLON_RE = re.compile(r"(?<![A-Za-z0-9.]):\d{2,5}\b")
SCRIPT_PATH_RE = re.compile(
    r"(?<![A-Za-z0-9_.-])(?:[A-Za-z0-9_.-]+/)+[A-Za-z0-9_.-]+\.(?:sh|py|go|js|ts|yaml|yml|json|conf|sql|md|toml|ini|txt)\b"
)
BACKTICK_KEY_RE = re.compile(r"`([A-Za-z_][A-Za-z0-9_.:-]{1,64})`")
FENCE_RE = re.compile(r"^\s*(```|~~~)")
BACKTICK_RE = re.compile(r"`([^`\n]+)`")
URL_RE = re.compile(r"^[A-Za-z][A-Za-z0-9+.-]*:")
DRIVE_RE = re.compile(r"^[A-Za-z]:[\\/]")
CHECKBOX_OPEN_RE = re.compile(r"^\s*[-*]\s+\[\s\]")
CHECKBOX_DONE_RE = re.compile(r"^\s*[-*]\s+\[[xX]\]")
ARCHIVE_COUNT_RE = re.compile(r"归档\s*(\d+)\s*篇")
HEADING_RE = re.compile(r"^(#{1,6})\s+(.*)$")

HISTORY_LINE_RE = re.compile(
    r"(历史归档|已移走|历史调整|旧路径|原路径|已删除|旧名|移除|已移出|已迁|已废弃|"
    r"现已不存在|不存在的跳过|不依赖|不得|禁止|不要|归档到|已退役)"
)
ARCHIVE_REF_SKIP_RE = re.compile(
    r"(历史|归档|旧版|已废弃|已停用|已替代|被替代|不再使用|不要使用|非新工作|问题版本|不发布|不使用)"
)
ANCHOR_EXT_RE = re.compile(
    r"\.(?:go|md|proto|sh|ya?ml|conf|sql|js|ts|json|txt|py|html|css|toml|ini|csv)$",
    re.IGNORECASE,
)
REQUIRED_FIELDS = ("title", "type", "date", "repo")
TERMINAL_STATUSES = ("已完成", "已放弃", "已被取代")
RETIRED_PATH_MARKERS = ("../memory/", "../../memory/", "Practice/")
ASSET_REF_RE = re.compile(r"assets/([^/\s\)\]`\"'>#]+)")


# ---------------------------------------------------------------------------
# Frontmatter helpers (preserve raw lines for clean surgical edits)
# ---------------------------------------------------------------------------

def split_frontmatter(text: str) -> tuple[list[str] | None, str, str]:
    """Return (fm_lines_without_delims_or_None, body, eol)."""
    eol = "\r\n" if "\r\n" in text else "\n"
    if not text.startswith("---"):
        return None, text, eol
    lines = text.splitlines()
    if not lines or lines[0].strip() != "---":
        return None, text, eol
    for idx in range(1, len(lines)):
        if lines[idx].strip() == "---":
            body = eol.join(lines[idx + 1 :])
            if text.endswith(("\n", "\r\n")):
                body += eol
            return lines[1:idx], body, eol
    return None, text, eol


def parse_frontmatter(text: str) -> tuple[dict[str, str] | None, list[str]]:
    """Return (scalar_map, sources_list)."""
    fm_lines, _, _ = split_frontmatter(text)
    if fm_lines is None:
        return None, []
    fm: dict[str, str] = {}
    sources: list[str] = []
    in_sources_list = False
    for line in fm_lines:
        if in_sources_list:
            m_item = re.match(r"^\s*-\s+(.+)$", line)
            if m_item:
                val = m_item.group(1).strip().strip("'\"")
                if val:
                    sources.append(val)
                continue
            if line.strip() and not line.startswith((" ", "\t")):
                in_sources_list = False
            elif not line.strip():
                continue
            else:
                continue
        m = re.match(r"^([A-Za-z_][A-Za-z0-9_-]*):\s*(.*)$", line)
        if not m:
            continue
        key, raw = m.group(1), m.group(2).strip()
        fm[key] = raw
        if key == "sources":
            if raw.startswith("[") and raw.endswith("]"):
                inner = raw[1:-1].strip()
                if inner:
                    for part in inner.split(","):
                        val = part.strip().strip("'\"")
                        if val:
                            sources.append(val)
            elif not raw:
                in_sources_list = True
            else:
                sources.append(raw.strip("'\""))
    return fm, sources


def update_frontmatter(
    text: str,
    updates: dict[str, str],
    remove_keys: tuple[str, ...] = (),
) -> str:
    fm_lines, body, eol = split_frontmatter(text)
    if fm_lines is None:
        return text
    new_lines: list[str] = []
    applied: set[str] = set()
    skip_indented = False
    for line in fm_lines:
        if skip_indented:
            if line.startswith((" ", "\t")) or not line.strip():
                continue
            skip_indented = False
        m = re.match(r"^([A-Za-z_][A-Za-z0-9_-]*):(.*)$", line)
        if m:
            key = m.group(1)
            if key in remove_keys:
                skip_indented = True
                continue
            if key in updates:
                new_lines.append(f"{key}: {updates[key]}")
                applied.add(key)
                skip_indented = False
                continue
        new_lines.append(line)
    for key, val in updates.items():
        if key not in applied:
            new_lines.append(f"{key}: {val}")
    return f"---{eol}{eol.join(new_lines)}{eol}---{eol}{body}"


# ---------------------------------------------------------------------------
# Path & config helpers
# ---------------------------------------------------------------------------

def resolve_memory_root(path_arg: Path) -> Path:
    """Accept either <parent> containing .opencode/MEMORY.md or the .opencode dir itself."""
    p = path_arg.expanduser().resolve()
    if (p / "MEMORY.md").is_file():
        return p
    if (p / ".opencode" / "MEMORY.md").is_file():
        return p / ".opencode"
    raise OSError(f"找不到 MEMORY.md（传记忆根父目录或 .opencode 目录）：{p}")


def find_enclosing_memory_root(doc_path: Path) -> Path:
    p = doc_path.expanduser().resolve()
    for parent in [p.parent, *p.parents]:
        if (parent / "MEMORY.md").is_file() and parent.name == ".opencode":
            return parent
    for parent in [p.parent, *p.parents]:
        if (parent / "MEMORY.md").is_file():
            return parent
    raise OSError(f"无法向上定位所属记忆根（含 MEMORY.md）：{p}")


def load_doc_gov_config(mem_root: Path) -> dict[str, Any]:
    cfg_path = mem_root / "doc-gov.json"
    if not cfg_path.is_file():
        return {}
    try:
        data = json.loads(cfg_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise OSError(f"读取 doc-gov.json 失败 {cfg_path}: {exc}") from exc
    if not isinstance(data, dict):
        raise OSError(f"doc-gov.json 顶层必须是对象：{cfg_path}")
    return data


def known_other_memory_roots(current_mem_root: Path) -> list[Path]:
    candidates = [
        DEFAULT_MEMORY_ROOT,
        WORKSPACE_ROOT / "Deployment" / ".opencode",
        GLOBAL_ROOT / "practice" / ".opencode",
    ]
    roots: list[Path] = []
    cur = current_mem_root.resolve()
    seen: set[Path] = {cur}
    for c in candidates:
        try:
            rc = c.resolve()
        except OSError:
            continue
        if rc not in seen and (rc / "MEMORY.md").is_file():
            seen.add(rc)
            roots.append(rc)
    return roots


def workspace_repo_map() -> dict[str, Path]:
    repos: dict[str, Path] = {}
    if not WORKSPACE_ROOT.is_dir():
        return repos
    for child in sorted(WORKSPACE_ROOT.iterdir()):
        if not child.is_dir() or child.name.startswith("."):
            continue
        if child.name == "z_rb":
            for sub in sorted(child.iterdir()):
                if sub.is_dir() and not sub.name.startswith("."):
                    repos[sub.name] = sub
        else:
            repos[child.name] = child
    return repos


def repo_names_from_fm(fm: dict[str, str]) -> list[str]:
    names: list[str] = []
    for key in ("repo", "related_repos"):
        raw = fm.get(key, "")
        if not raw:
            continue
        for name in re.findall(r"[A-Za-z0-9_./-]+", raw):
            if name != "workspace":
                names.append(name)
    return names


def anchor_bases(doc: Path, mem_root: Path, fm: dict[str, str], repo_map: dict[str, Path]) -> list[Path]:
    bases: list[Path] = [doc.parent, mem_root, mem_root.parent]
    for name in repo_names_from_fm(fm):
        base = repo_map.get(name) or (WORKSPACE_ROOT / name)
        if base.exists():
            bases.append(base)
    bases.extend([WORKSPACE_ROOT, GLOBAL_ROOT])
    seen: set[str] = set()
    unique: list[Path] = []
    for base in bases:
        key = str(base)
        if key not in seen:
            seen.add(key)
            unique.append(base)
    return unique


def _exists(path: Path) -> bool:
    try:
        return path.exists()
    except OSError:
        return False


def _resolve_file_path(token: str, bases: list[Path], repo_map: dict[str, Path]) -> Path | None:
    path_part = token.split("#", 1)[0]
    path_part = re.sub(r":\d+(?:-\d+)?$", "", path_part).strip()
    if not path_part:
        return None
    if path_part.startswith("~"):
        p = Path(os.path.expanduser(path_part))
        return p.resolve() if _exists(p) else None
    if Path(path_part).is_absolute():
        p = Path(path_part)
        return p.resolve() if _exists(p) else None
    for base in bases:
        cand = base / path_part
        if _exists(cand):
            return cand.resolve()
    first, sep, rest = path_part.partition("/")
    if sep and first in repo_map:
        cand = repo_map[first] / rest
        if _exists(cand):
            return cand.resolve()
    workspace_repo_dirs = set(p.resolve() for p in repo_map.values())
    for base in bases:
        try:
            resolved = base.resolve()
        except OSError:
            continue
        if resolved in workspace_repo_dirs:
            cand = resolved / "internal" / path_part
            if _exists(cand):
                return cand.resolve()
    return None


def is_external_or_anchor_link(raw_target: str) -> bool:
    t = raw_target.strip()
    return (
        not t
        or t.startswith(("#", "http://", "https://", "mailto:", "tel:", "conversation://", "data:"))
        or bool(URL_RE.match(t) and not DRIVE_RE.match(t))
    )


def split_link_target(raw_target: str) -> tuple[str, str]:
    t = raw_target.strip()
    if t.startswith("<") and ">" in t:
        t = t[1 : t.index(">")]
    path_part, hash_sep, anchor = t.partition("#")
    return path_part.strip(), (hash_sep + anchor) if hash_sep else ""


def parse_entry_tail(tail: str) -> tuple[str | None, str | None]:
    tail = tail.strip()
    if not tail:
        return None, None
    dates = DATE_RE.findall(tail)
    date_val = dates[-1] if dates else None
    status_part = tail
    for token in re.findall(r"[（(][^）)]*[）)]", tail):
        status_part = status_part.replace(token, "")
    status_part = status_part.strip(" —-，,;；")
    status = status_part or None
    return status, date_val


def parse_date(value: str | None) -> dt.date | None:
    if not value:
        return None
    try:
        return dt.date.fromisoformat(value[:10])
    except ValueError:
        return None


def is_anchor_candidate(token: str) -> bool:
    token = token.strip()
    if not token or len(token) > 300:
        return False
    if any(ch.isspace() for ch in token):
        return False
    if any(ch in token for ch in "<>{}*$=|[];@\\"):
        return False
    if URL_RE.match(token) or DRIVE_RE.match(token):
        return False
    if token.startswith(("http://", "https://", "#", "--")):
        return False
    token = re.sub(r":\d+(?:-\d+)?$", "", token)
    if "/" not in token:
        return False
    if not ANCHOR_EXT_RE.search(token):
        return False
    if token.startswith(("/", ".")) or ".." in token:
        return False
    first = token.split("/", 1)[0]
    if re.fullmatch(r"[A-Z][A-Z0-9_]+", first):
        return False
    return True


def count_archive_entries(archive_index: Path) -> int:
    if not archive_index.is_file():
        return 0
    count = 0
    for line in archive_index.read_text(encoding="utf-8", errors="replace").splitlines():
        m = ENTRY_RE.match(line)
        if m and m.group(2).strip().startswith("tracking/"):
            count += 1
    return count


def extract_section_lines(lines: list[str], target_heading: str) -> list[tuple[int, str]]:
    """Return (lineno, text) for lines under `## <target_heading>` until next `## `."""
    result: list[tuple[int, str]] = []
    in_section = False
    for lineno, line in enumerate(lines, 1):
        m = HEADING_RE.match(line)
        if m:
            level, title = len(m.group(1)), m.group(2).strip()
            if level == 2:
                in_section = title.startswith(target_heading)
                continue
        if in_section:
            result.append((lineno, line))
    return result


def _parse_inline_list(raw: str) -> list[str]:
    """Parse YAML inline list `[a, b]` or single scalar into stripped non-empty items."""
    val = (raw or "").strip()
    if not val:
        return []
    if val.startswith("[") and val.endswith("]"):
        inner = val[1:-1].strip()
        if not inner:
            return []
        return [part.strip().strip("'\"") for part in inner.split(",") if part.strip().strip("'\"")]
    single = val.strip("'\"")
    return [single] if single else []


# ---------------------------------------------------------------------------
# Git upstream drift probe (one git log per repository)
# ---------------------------------------------------------------------------

def _git_toplevel(path: Path, cache: dict[Path, Path | None]) -> Path | None:
    d = path.parent if path.is_file() else path
    if d in cache:
        return cache[d]
    try:
        res = subprocess.run(
            ["git", "-C", str(d), "rev-parse", "--show-toplevel"],
            capture_output=True,
            text=True,
            timeout=10,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        cache[d] = None
        return None
    if res.returncode != 0 or not res.stdout.strip():
        cache[d] = None
        return None
    top = Path(res.stdout.strip()).resolve()
    cache[d] = top
    return top


def _git_latest_commit_dates(git_root: Path, since_date: dt.date) -> dict[str, dt.date]:
    since_str = (since_date - dt.timedelta(days=1)).isoformat()
    try:
        res = subprocess.run(
            [
                "git",
                "-C",
                str(git_root),
                "log",
                f"--since={since_str}",
                "--name-only",
                "--format=COMMIT:%cs",
            ],
            capture_output=True,
            text=True,
            timeout=30,
            check=False,
        )
    except (OSError, subprocess.SubprocessError):
        return {}
    if res.returncode != 0:
        return {}
    latest: dict[str, dt.date] = {}
    cur_date: dt.date | None = None
    for raw in res.stdout.splitlines():
        line = raw.strip()
        if not line:
            continue
        if line.startswith("COMMIT:"):
            cur_date = parse_date(line[7:].strip())
            continue
        if cur_date is None:
            continue
        prev = latest.get(line)
        if prev is None or cur_date > prev:
            latest[line] = cur_date
    return latest


def detect_upstream_drift(
    doc_deps: list[tuple[Path, dt.date, set[Path]]],
    mem_roots: set[Path],
) -> list[dict[str, Any]]:
    """Run at most 1 git log per enclosing git repo across all active docs."""
    toplevel_cache: dict[Path, Path | None] = {}
    # repo -> (earliest_doc_date, list[(doc, doc_date, rel_path)])
    repo_queries: dict[Path, tuple[dt.date, list[tuple[Path, dt.date, str]]]] = {}

    for doc, doc_date, deps in doc_deps:
        for dep in deps:
            # Skip memory docs themselves as upstream code/config sources
            if any(mr in dep.parents or dep == mr for mr in mem_roots):
                continue
            if not dep.is_file():
                continue
            top = _git_toplevel(dep, toplevel_cache)
            if top is None:
                continue
            try:
                rel = dep.relative_to(top).as_posix()
            except ValueError:
                continue
            if top not in repo_queries:
                repo_queries[top] = (doc_date, [(doc, doc_date, rel)])
            else:
                earliest, items = repo_queries[top]
                if doc_date < earliest:
                    earliest = doc_date
                items.append((doc, doc_date, rel))
                repo_queries[top] = (earliest, items)

    doc_drifts: dict[Path, list[tuple[str, dt.date]]] = {}
    for top, (earliest, items) in repo_queries.items():
        latest_map = _git_latest_commit_dates(top, earliest)
        if not latest_map:
            continue
        for doc, doc_date, rel in items:
            cdate = latest_map.get(rel)
            if cdate and cdate > doc_date:
                doc_drifts.setdefault(doc, []).append((rel, cdate))

    findings: list[dict[str, Any]] = []
    for doc, hits in sorted(doc_drifts.items()):
        # Deduplicate and keep newest first (max 3)
        uniq: dict[str, dt.date] = {}
        for rel, cdate in hits:
            if rel not in uniq or cdate > uniq[rel]:
                uniq[rel] = cdate
        top3 = sorted(uniq.items(), key=lambda kv: (-kv[1].toordinal(), kv[0]))[:3]
        evidence = ", ".join(f"{p}@{d.isoformat()}" for p, d in top3)
        findings.append(
            {
                "rule": "upstream_drift",
                "severity": "medium",
                "file": str(doc),
                "line": 1,
                "message": "依赖的上游 Git 文件存在晚于文档 updated 的提交",
                "evidence": evidence,
            }
        )
    return findings


# ---------------------------------------------------------------------------
# Subcommand: check
# ---------------------------------------------------------------------------

def _scan_body_links_and_refs(
    doc: Path,
    mem_root: Path,
    fm: dict[str, str],
    lines: list[str],
    bases: list[Path],
    repo_map: dict[str, Path],
    archived_paths: list[str],
    *,
    is_archived: bool,
) -> tuple[list[dict[str, Any]], set[Path]]:
    findings: list[dict[str, Any]] = []
    resolved_deps: set[Path] = set()
    in_fence = False
    is_ledger = fm.get("template") == "fact-todo-v1"
    todo_lines = {ln for ln, _ in extract_section_lines(lines, "待办")} if is_ledger else set()

    for lineno, line in enumerate(lines, 1):
        if FENCE_RE.match(line):
            in_fence = not in_fence
            continue
        if in_fence:
            continue

        is_hist_line = bool(HISTORY_LINE_RE.search(line))

        # Markdown links (scan both active & archived docs)
        for m in MD_LINK_RE.finditer(line):
            raw_target = m.group(2).strip()
            if is_external_or_anchor_link(raw_target):
                continue
            path_part, _ = split_link_target(raw_target)
            if not path_part:
                continue
            # Check relative to doc parent first, then fall back to explicit bases for non-relative
            cand = (
                Path(os.path.expanduser(path_part))
                if path_part.startswith("~")
                else Path(path_part)
                if Path(path_part).is_absolute()
                else (doc.parent / path_part)
            )
            exists = _exists(cand)
            if exists:
                rp = cand.resolve()
                if not is_archived:
                    resolved_deps.add(rp)
                    # Semi-updated ledger TODO pointing to archive/tracking/
                    if lineno in todo_lines and "archive/tracking/" in rp.as_posix():
                        findings.append(
                            {
                                "rule": "stale_todo_ref",
                                "severity": "medium",
                                "file": str(doc),
                                "line": lineno,
                                "message": "主台账 ## 待办 仍链接已归档文档",
                                "evidence": path_part,
                            }
                        )
                        findings.append(
                            {
                                "rule": "archive_candidate",
                                "severity": "info",
                                "file": str(doc),
                                "line": lineno,
                                "message": "主台账 ## 待办 指向已归档专题，可清理指针",
                                "evidence": path_part,
                            }
                        )
            else:
                is_retired = any(marker in path_part for marker in RETIRED_PATH_MARKERS)
                if not is_hist_line:
                    findings.append(
                        {
                            "rule": "broken_link",
                            "severity": "medium",
                            "file": str(doc),
                            "line": lineno,
                            "message": "Markdown 链接目标不存在（含已退役路径）" if is_retired else "Markdown 链接目标不存在",
                            "evidence": path_part,
                        }
                    )

        # Inline backtick retired paths (active & archived) + anchors (active only)
        if not is_hist_line:
            seen_line: set[str] = set()
            for m in BACKTICK_RE.finditer(line):
                token = m.group(1).strip().strip("'\"")
                if not token or token in seen_line:
                    continue
                if (
                    any(marker in token for marker in RETIRED_PATH_MARKERS)
                    and not any(ch.isspace() for ch in token)
                    and not URL_RE.match(token)
                ):
                    if _resolve_file_path(token, bases, repo_map) is None:
                        seen_line.add(token)
                        findings.append(
                            {
                                "rule": "broken_link",
                                "severity": (
                                    "low"
                                    if is_archived and token.startswith("Practice/")
                                    else "medium"
                                ),
                                "file": str(doc),
                                "line": lineno,
                                "message": "反引号路径引用了不存在的已退役路径",
                                "evidence": token,
                            }
                        )
                        continue
                if is_archived or not is_anchor_candidate(token):
                    continue
                seen_line.add(token)
                resolved = _resolve_file_path(token, bases, repo_map)
                if resolved is not None:
                    resolved_deps.add(resolved)
                else:
                    findings.append(
                        {
                            "rule": "anchor_missing",
                            "severity": "low",
                            "file": str(doc),
                            "line": lineno,
                            "message": "反引号文件路径锚点未找到（候选，需人工/仓库核对）",
                            "evidence": token,
                        }
                    )

        # Archived old-package references (active docs only, skip historical/negated lines)
        if not is_archived and archived_paths and not ARCHIVE_REF_SKIP_RE.search(line):
            for ap in archived_paths:
                if ap and ap in line:
                    findings.append(
                        {
                            "rule": "archived_version_ref",
                            "severity": "medium",
                            "file": str(doc),
                            "line": lineno,
                            "message": "活跃文档引用了已归档/禁用旧包路径",
                            "evidence": ap,
                        }
                    )
                    break

    return findings, resolved_deps


def scan_root(
    mem_root: Path,
    stale_days: int,
    blocked_days: int,
    today: dt.date,
    repo_map: dict[str, Path],
) -> tuple[list[dict[str, Any]], dict[str, Any], list[tuple[Path, dt.date, set[Path]]]]:
    findings: list[dict[str, Any]] = []
    doc_deps: list[tuple[Path, dt.date, set[Path]]] = []
    index_path = mem_root / "MEMORY.md"
    if not index_path.is_file():
        raise OSError(f"缺少 MEMORY.md：{mem_root}")

    cfg = load_doc_gov_config(mem_root)
    archived_paths = [str(p) for p in cfg.get("archived_paths", []) if p]

    entries: list[dict[str, Any]] = []
    seen_targets: set[str] = set()
    index_lines = index_path.read_text(encoding="utf-8", errors="replace").splitlines()

    for lineno, line in enumerate(index_lines, 1):
        m_cnt = ARCHIVE_COUNT_RE.search(line)
        if m_cnt:
            claimed = int(m_cnt.group(1))
            actual = count_archive_entries(mem_root / "archive" / "MEMORY-ARCHIVE.md")
            if claimed != actual:
                findings.append(
                    {
                        "rule": "archive_count_mismatch",
                        "severity": "medium",
                        "file": str(index_path),
                        "line": lineno,
                        "message": f"MEMORY.md 归档篇数({claimed})与 MEMORY-ARCHIVE.md 实际条目数({actual})不符",
                        "evidence": f"claimed={claimed} actual={actual}",
                    }
                )
        m = ENTRY_RE.match(line)
        if not m:
            continue
        title, target, tail = m.group(1), m.group(2).strip(), m.group(3)
        if not target.startswith(("memory/", "tracking/")):
            continue
        status, date_val = parse_entry_tail(tail)
        entries.append(
            {
                "line": lineno,
                "title": title,
                "target": target,
                "status": status,
                "date": date_val,
            }
        )
        if target in seen_targets:
            findings.append(
                {
                    "rule": "index_duplicate",
                    "severity": "medium",
                    "file": str(index_path),
                    "line": lineno,
                    "message": "MEMORY.md 重复索引同一条目",
                    "evidence": target,
                }
            )
        seen_targets.add(target)
        if not (mem_root / target).is_file():
            findings.append(
                {
                    "rule": "index_dead_link",
                    "severity": "high",
                    "file": str(index_path),
                    "line": lineno,
                    "message": "MEMORY.md 链接的活跃文档不存在",
                    "evidence": target,
                }
            )

    active_docs: list[Path] = []
    for area in ("memory", "tracking"):
        area_root = mem_root / area
        if area_root.is_dir():
            active_docs.extend(sorted(area_root.rglob("*.md")))

    doc_rel_to_path = {doc.relative_to(mem_root).as_posix(): doc for doc in active_docs}
    for rel in sorted(set(doc_rel_to_path) - seen_targets):
        findings.append(
            {
                "rule": "orphan_doc",
                "severity": "high",
                "file": str(doc_rel_to_path[rel]),
                "line": 1,
                "message": "活跃文档未登记在 MEMORY.md",
                "evidence": rel,
            }
        )

    entries_by_rel: dict[str, list[dict[str, Any]]] = {}
    for e in entries:
        entries_by_rel.setdefault(e["target"], []).append(e)
    ledgers_by_stem: dict[str, Path] = {}
    linked_from_todo: set[Path] = set()
    active_feature_tasks: list[tuple[Path, str, dict[str, str]]] = []
    referenced_assets: set[str] = set()
    for rel, doc in sorted(doc_rel_to_path.items()):
        text = doc.read_text(encoding="utf-8", errors="replace")
        referenced_assets.update(ASSET_REF_RE.findall(text))
        lines = text.splitlines()
        fm_parsed, sources = parse_frontmatter(text)
        if fm_parsed is None:
            findings.append(
                {
                    "rule": "missing_frontmatter",
                    "severity": "high",
                    "file": str(doc),
                    "line": 1,
                    "message": "文档缺少 frontmatter",
                    "evidence": rel,
                }
            )
            fm: dict[str, str] = {}
        else:
            fm = fm_parsed
            for field in REQUIRED_FIELDS:
                if not fm.get(field):
                    findings.append(
                        {
                            "rule": "missing_field",
                            "severity": "high",
                            "file": str(doc),
                            "line": 1,
                            "message": f"frontmatter 缺少必填字段 {field}",
                            "evidence": rel,
                        }
                    )
            if not fm.get("updated"):
                findings.append(
                    {
                        "rule": "missing_updated",
                        "severity": "medium",
                        "file": str(doc),
                        "line": 1,
                        "message": "frontmatter 缺少 updated 字段",
                        "evidence": rel,
                    }
                )
            if not fm.get("template"):
                findings.append(
                    {
                        "rule": "missing_template",
                        "severity": "low",
                        "file": str(doc),
                        "line": 1,
                        "message": "frontmatter 缺少 template 字段（旧格式或未声明模板）",
                        "evidence": rel,
                    }
                )

        expected_date = fm.get("updated") or fm.get("date")
        for entry in entries_by_rel.get(rel, []):
            if entry["date"] and expected_date and entry["date"] != expected_date[:10]:
                findings.append(
                    {
                        "rule": "index_date_mismatch",
                        "severity": "medium",
                        "file": str(index_path),
                        "line": entry["line"],
                        "message": "索引条目日期与 frontmatter updated/date 不一致",
                        "evidence": f"{rel}: index={entry['date']} frontmatter={expected_date[:10]}",
                    }
                )
            fm_status = fm.get("status")
            if fm_status and entry["status"] and entry["status"] != fm_status:
                findings.append(
                    {
                        "rule": "index_status_mismatch",
                        "severity": "medium",
                        "file": str(index_path),
                        "line": entry["line"],
                        "message": "索引条目状态与 frontmatter status 不一致",
                        "evidence": f"{rel}: index={entry['status']} frontmatter={fm_status}",
                    }
                )

        doc_date = parse_date(expected_date)
        if doc_date and (today - doc_date).days > stale_days:
            findings.append(
                {
                    "rule": "stale_doc",
                    "severity": "medium",
                    "file": str(doc),
                    "line": 1,
                    "message": f"活跃文档超过 {stale_days} 天未更新",
                    "evidence": f"{rel}: updated={doc_date.isoformat()} age={(today - doc_date).days}d",
                }
            )

        bases = anchor_bases(doc, mem_root, fm, repo_map)
        body_findings, resolved_deps = _scan_body_links_and_refs(
            doc, mem_root, fm, lines, bases, repo_map, archived_paths, is_archived=False
        )
        findings.extend(body_findings)

        # Include frontmatter sources for upstream drift
        for src in sources:
            rp = _resolve_file_path(src, bases, repo_map)
            if rp is not None:
                resolved_deps.add(rp)
        if doc_date and resolved_deps:
            doc_deps.append((doc, doc_date, resolved_deps))

        # Track fact-todo-v1 ledgers & their ## 待办 links for active task linkage check
        if fm.get("template") == "fact-todo-v1":
            ledgers_by_stem[doc.stem.lower()] = doc
            in_todo_fence = False
            for _, todo_line in extract_section_lines(lines, "待办"):
                if FENCE_RE.match(todo_line):
                    in_todo_fence = not in_todo_fence
                    continue
                if in_todo_fence:
                    continue
                for m in MD_LINK_RE.finditer(todo_line):
                    raw_target = m.group(2).strip()
                    if is_external_or_anchor_link(raw_target):
                        continue
                    path_part, _ = split_link_target(raw_target)
                    if not path_part:
                        continue
                    cand = (
                        Path(os.path.expanduser(path_part))
                        if path_part.startswith("~")
                        else Path(path_part)
                        if Path(path_part).is_absolute()
                        else (doc.parent / path_part)
                    )
                    if _exists(cand):
                        linked_from_todo.add(cand.resolve())

        # Archive candidates (severity: info)
        if fm.get("template") == "feature-v1" and fm.get("type") == "task":
            active_feature_tasks.append((doc, rel, fm))
            open_boxes = sum(1 for ln in lines if CHECKBOX_OPEN_RE.match(ln))
            done_boxes = sum(1 for ln in lines if CHECKBOX_DONE_RE.match(ln))
            if open_boxes == 0 and done_boxes >= 1:
                findings.append(
                    {
                        "rule": "archive_candidate",
                        "severity": "info",
                        "file": str(doc),
                        "line": 1,
                        "message": f"feature-v1 任务待办已全部勾完（[x]={done_boxes}, [ ]=0），建议核验归档",
                        "evidence": rel,
                    }
                )
            if fm.get("status") == "受阻" and doc_date and (today - doc_date).days > blocked_days:
                findings.append(
                    {
                        "rule": "archive_candidate",
                        "severity": "info",
                        "file": str(doc),
                        "line": 1,
                        "message": f"feature-v1 任务受阻超过 {blocked_days} 天（{(today - doc_date).days}d），建议评估归档或解阻",
                        "evidence": f"{rel}: status=受阻 updated={doc_date.isoformat()}",
                    }
                )
        title_and_src = f"{fm.get('title', '')} {' '.join(sources)}"
        for ap in archived_paths:
            if ap and ap in title_and_src:
                findings.append(
                    {
                        "rule": "archive_candidate",
                        "severity": "info",
                        "file": str(doc),
                        "line": 1,
                        "message": "活跃文档标题或主来源指向已归档旧包，建议评估归档",
                        "evidence": f"{rel}: {ap}",
                    }
                )
                break

    # Unlinked active feature-v1 tasks vs same-root fact-todo-v1 ledgers
    for doc, rel, fm in active_feature_tasks:
        if doc.resolve() in linked_from_todo:
            continue
        cand_ledger: Path | None = None
        repo_name = fm.get("repo", "").strip().strip("'\"")
        if repo_name and repo_name.lower() in ledgers_by_stem:
            cand_ledger = ledgers_by_stem[repo_name.lower()]
        else:
            rels = _parse_inline_list(fm.get("related_repos", ""))
            if rels and rels[0].lower() in ledgers_by_stem:
                cand_ledger = ledgers_by_stem[rels[0].lower()]
        if cand_ledger is not None and cand_ledger.resolve() != doc.resolve():
            findings.append(
                {
                    "rule": "unlinked_active_task",
                    "severity": "medium",
                    "file": str(doc),
                    "line": 1,
                    "message": f"活跃 feature-v1 未被同根主台账 ## 待办 链接（建议在 {cand_ledger.name} ## 待办 挂 1 行指针）",
                    "evidence": f"{rel} -> {cand_ledger.name}",
                }
            )

    # Archived docs: broken links ONLY (never upstream drift)
    arch_dir = mem_root / "archive" / "tracking"
    arch_count = 0
    if arch_dir.is_dir():
        for doc in sorted(arch_dir.rglob("*.md")):
            arch_count += 1
            text = doc.read_text(encoding="utf-8", errors="replace")
            referenced_assets.update(ASSET_REF_RE.findall(text))
            fm_parsed, _ = parse_frontmatter(text)
            fm = fm_parsed or {}
            bases = anchor_bases(doc, mem_root, fm, repo_map)
            body_findings, _ = _scan_body_links_and_refs(
                doc, mem_root, fm, text.splitlines(), bases, repo_map, [], is_archived=True
            )
            findings.extend(body_findings)

    # Orphan assets: assets/<dir>/ must be referenced by at least one tracking or archive doc
    assets_dir = mem_root / "assets"
    if assets_dir.is_dir():
        for asset_entry in sorted(
            p for p in assets_dir.iterdir() if p.is_dir() and not p.name.startswith(".")
        ):
            if asset_entry.name not in referenced_assets:
                target = asset_entry / "README.md" if (asset_entry / "README.md").is_file() else asset_entry
                findings.append(
                    {
                        "rule": "orphan_asset",
                        "severity": "medium",
                        "file": str(target),
                        "line": 1,
                        "message": "assets/ 子目录未被任何 tracking/ 或 archive/ 文档引用（MEMORY.md 不再单列资产索引）",
                        "evidence": f"assets/{asset_entry.name}",
                    }
                )

    summary = {
        "root": str(mem_root),
        "entries": len(entries),
        "docs": len(active_docs),
        "archived_docs": arch_count,
    }
    return findings, summary, doc_deps


def cmd_check(args: argparse.Namespace) -> int:
    raw_roots = args.repo or [str(DEFAULT_MEMORY_ROOT)]
    today = dt.date.today()
    repo_map = workspace_repo_map()
    all_findings: list[dict[str, Any]] = []
    summaries: list[dict[str, Any]] = []
    all_deps: list[tuple[Path, dt.date, set[Path]]] = []
    mem_roots: set[Path] = set()
    try:
        for r in raw_roots:
            mr = resolve_memory_root(Path(r))
            mem_roots.add(mr)
            f, s, deps = scan_root(mr, args.stale_days, args.blocked_days, today, repo_map)
            all_findings.extend(f)
            summaries.append(s)
            all_deps.extend(deps)
        if all_deps:
            all_findings.extend(detect_upstream_drift(all_deps, mem_roots))
    except OSError as exc:
        print(f"doc_gov check: {exc}", file=sys.stderr)
        return 2

    counts = {sev: sum(1 for f in all_findings if f["severity"] == sev) for sev in ("high", "medium", "low", "info")}
    if args.json:
        print(
            json.dumps(
                {
                    "roots": summaries,
                    "stale_days": args.stale_days,
                    "blocked_days": args.blocked_days,
                    "counts": counts,
                    "findings": all_findings,
                },
                ensure_ascii=False,
                indent=2,
            )
        )
    else:
        total_docs = sum(s["docs"] for s in summaries)
        total_arch = sum(s["archived_docs"] for s in summaries)
        total_entries = sum(s["entries"] for s in summaries)
        print(f"doc_gov check: roots={len(summaries)} active={total_docs} archived={total_arch} entries={total_entries}")
        print(f"findings: high={counts['high']} medium={counts['medium']} low={counts['low']} info={counts['info']}")
        order = {"high": 0, "medium": 1, "info": 2, "low": 3}
        shown = all_findings if args.show_low else [f for f in all_findings if f["severity"] != "low"]
        for f in sorted(shown, key=lambda x: (order.get(x["severity"], 9), x["rule"], x["file"], x["line"])):
            print(f"[{f['severity']:6s}] {f['rule']}: {f['file']}:{f['line']} — {f['message']} ({f['evidence']})")
        if not args.show_low and counts["low"]:
            print("（low 级候选默认隐藏，加 --show-low 查看）")
    return 1 if (counts["high"] or counts["medium"]) else 0


# ---------------------------------------------------------------------------
# Subcommands: archive & mv
# ---------------------------------------------------------------------------

def _rewrite_doc_links_for_move(text: str, old_path: Path, new_path: Path) -> tuple[str, list[dict[str, str]]]:
    """Recompute all relative non-URL Markdown links in doc body from old_path.parent to new_path.parent."""
    changes: list[dict[str, str]] = []
    if old_path.parent.resolve() == new_path.parent.resolve():
        return text, changes

    lines = text.splitlines(keepends=True)
    out: list[str] = []
    in_fence = False
    for line in lines:
        if FENCE_RE.match(line):
            in_fence = not in_fence
            out.append(line)
            continue
        if in_fence:
            out.append(line)
            continue

        def _repl(m: re.Match[str]) -> str:
            prefix, raw_target = m.group(1), m.group(2)
            if is_external_or_anchor_link(raw_target):
                return m.group(0)
            path_part, anchor = split_link_target(raw_target)
            if not path_part or path_part.startswith("~") or Path(path_part).is_absolute():
                return m.group(0)
            resolved_target = (old_path.parent / path_part).resolve()
            rel = os.path.relpath(resolved_target, new_path.parent.resolve()).replace(os.sep, "/")
            new_target = f"{rel}{anchor}"
            if new_target != raw_target.strip():
                changes.append({"old": raw_target.strip(), "new": new_target})
            return f"{prefix}({new_target})"

        out.append(MD_LINK_RE.sub(_repl, line))
    return "".join(out), changes


def _collect_backlink_files(mem_root: Path, cfg: dict[str, Any]) -> list[Path]:
    files: list[Path] = []
    seen: set[Path] = set()

    def _add(p: Path) -> None:
        if not p.is_file():
            return
        rp = p.resolve()
        if rp not in seen:
            seen.add(rp)
            files.append(rp)

    for root in [mem_root, *known_other_memory_roots(mem_root)]:
        for sub in ("tracking", "archive/tracking"):
            d = root / sub
            if d.is_dir():
                for f in sorted(d.rglob("*.md")):
                    _add(f)

    # Repo AGENTS.md + extra_ref_globs relative to mem_root.parent
    repo_root = mem_root.parent
    _add(repo_root / "AGENTS.md")
    for pattern in cfg.get("extra_ref_globs", []):
        for match in sorted(glob.glob(str(repo_root / pattern), recursive=True)):
            _add(Path(match))
    return files


def _rewrite_backlinks(
    files: list[Path],
    old_path: Path,
    new_path: Path,
    apply: bool,
) -> list[dict[str, Any]]:
    old_r = old_path.resolve()
    new_r = new_path.resolve()
    edits: list[dict[str, Any]] = []
    for f in files:
        if f in (old_r, new_r):
            continue
        text = f.read_text(encoding="utf-8", errors="replace")
        lines = text.splitlines(keepends=True)
        in_fence = False
        file_changed = False
        new_lines: list[str] = []
        for lineno, line in enumerate(lines, 1):
            if FENCE_RE.match(line):
                in_fence = not in_fence
                new_lines.append(line)
                continue
            if in_fence:
                new_lines.append(line)
                continue

            def _repl(m: re.Match[str]) -> str:
                nonlocal file_changed
                prefix, raw_target = m.group(1), m.group(2)
                if is_external_or_anchor_link(raw_target):
                    return m.group(0)
                path_part, anchor = split_link_target(raw_target)
                if not path_part:
                    return m.group(0)
                if path_part.startswith("~"):
                    resolved = Path(os.path.expanduser(path_part)).resolve()
                    is_tilde = True
                    is_abs = False
                elif Path(path_part).is_absolute():
                    resolved = Path(path_part).resolve()
                    is_tilde = False
                    is_abs = True
                else:
                    resolved = (f.parent / path_part).resolve()
                    is_tilde = False
                    is_abs = False
                if resolved != old_r:
                    return m.group(0)
                if is_tilde:
                    try:
                        rel_home = new_r.relative_to(HOME.resolve()).as_posix()
                        new_path_str = f"~/{rel_home}"
                    except ValueError:
                        new_path_str = new_r.as_posix()
                elif is_abs:
                    new_path_str = new_r.as_posix()
                else:
                    new_path_str = os.path.relpath(new_r, f.parent.resolve()).replace(os.sep, "/")
                new_target = f"{new_path_str}{anchor}"
                edits.append(
                    {
                        "file": str(f),
                        "line": lineno,
                        "old": raw_target.strip(),
                        "new": new_target,
                    }
                )
                file_changed = True
                return f"{prefix}({new_target})"

            new_lines.append(MD_LINK_RE.sub(_repl, line))
        if apply and file_changed:
            f.write_text("".join(new_lines), encoding="utf-8")
    return edits


def _run_memory_lint(repo_root: Path) -> dict[str, Any]:
    if not MEMORY_LINT_BIN.is_file():
        return {"ran": False, "reason": f"未找到 {MEMORY_LINT_BIN}"}
    try:
        res = subprocess.run(
            [str(MEMORY_LINT_BIN), "--repo", str(repo_root)],
            capture_output=True,
            text=True,
            timeout=60,
            check=False,
        )
    except (OSError, subprocess.SubprocessError) as exc:
        return {"ran": False, "reason": str(exc)}
    return {
        "ran": True,
        "returncode": res.returncode,
        "stdout": res.stdout.strip()[:2000],
        "stderr": res.stderr.strip()[:500],
    }


def _choose_archive_dest(mem_root: Path, src: Path, fm: dict[str, str], cfg: dict[str, Any]) -> Path:
    arch_tracking = mem_root / "archive" / "tracking"
    if "archive_by_repo" in cfg:
        by_repo = bool(cfg["archive_by_repo"])
    else:
        has_subdirs = arch_tracking.is_dir() and any(p.is_dir() for p in arch_tracking.iterdir())
        is_ws = mem_root.resolve() == DEFAULT_MEMORY_ROOT.resolve()
        by_repo = has_subdirs or is_ws
    if by_repo:
        repo_name = (fm.get("repo") or "workspace").strip()
        if repo_name == "workspace" or repo_name.startswith("["):
            return arch_tracking / src.name
        return arch_tracking / repo_name / src.name
    return arch_tracking / src.name


def cmd_archive(args: argparse.Namespace) -> int:
    try:
        src = Path(args.doc_path).expanduser().resolve()
        if not src.is_file():
            raise OSError(f"文件不存在：{src}")
        mem_root = find_enclosing_memory_root(src)
        if (mem_root / "archive").resolve() in src.parents:
            raise OSError(f"文档已位于 archive/ 下，不可重复归档：{src}")
        cfg = load_doc_gov_config(mem_root)
        raw_text = src.read_text(encoding="utf-8")
        fm_parsed, _ = parse_frontmatter(raw_text)
        if fm_parsed is None:
            raise OSError(f"文档缺少 frontmatter：{src}")
        fm = fm_parsed
        today_s = dt.date.today().isoformat()
        doc_type = fm.get("type", "").strip()
        cur_status = fm.get("status", "").strip()

        fm_updates: dict[str, str] = {"updated": today_s}
        remove_keys: tuple[str, ...] = ()
        archive_label = "已归档"
        if doc_type == "task":
            if cur_status == "受阻" and not args.status:
                raise OSError("受阻任务归档必须显式指定 --status 已完成|已放弃|已被取代")
            new_status = args.status or "已完成"
            if new_status == "已被取代" and not args.superseded_by:
                raise OSError("--status 已被取代 时必须提供 --superseded-by <path>")
            fm_updates["status"] = new_status
            remove_keys = ("blocker",)
            if args.superseded_by:
                fm_updates["superseded_by"] = args.superseded_by
            archive_label = new_status
        else:
            if args.status:
                raise OSError("note 类型文档不加 status 字段")

        dest = _choose_archive_dest(mem_root, src, fm, cfg)
        if dest.exists():
            raise OSError(f"归档目标已存在：{dest}")

        src_rel_mem = src.relative_to(mem_root).as_posix()
        dest_rel_arch = dest.relative_to(mem_root / "archive").as_posix()

        updated_text = update_frontmatter(raw_text, fm_updates, remove_keys=remove_keys)
        updated_text, body_link_changes = _rewrite_doc_links_for_move(updated_text, src, dest)

        # Prepare MEMORY.md update
        mem_idx = mem_root / "MEMORY.md"
        arch_idx = mem_root / "archive" / "MEMORY-ARCHIVE.md"
        title = fm.get("title") or src.stem
        arch_entry = f"- [{title}]({dest_rel_arch}) — {archive_label}（{today_s}）"

        mem_lines = mem_idx.read_text(encoding="utf-8").splitlines(keepends=True)
        new_mem_lines: list[str] = []
        removed_index_lines: list[str] = []
        for line in mem_lines:
            m = ENTRY_RE.match(line.rstrip("\r\n"))
            if m and m.group(2).strip() == src_rel_mem:
                removed_index_lines.append(line.rstrip("\r\n"))
                continue
            new_mem_lines.append(line)

        actual_arch_count = count_archive_entries(arch_idx) + 1
        final_mem_lines = [
            ARCHIVE_COUNT_RE.sub(f"归档 {actual_arch_count} 篇", ln) for ln in new_mem_lines
        ]

        # Backlink scan first on dry-run; on apply, move doc & update indexes BEFORE rewriting backlinks
        backlink_files = _collect_backlink_files(mem_root, cfg)
        lint_result: dict[str, Any] | None = None
        if args.apply:
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_text(updated_text, encoding="utf-8")
            src.unlink()
            mem_idx.write_text("".join(final_mem_lines), encoding="utf-8")
            if arch_idx.is_file():
                arch_text = arch_idx.read_text(encoding="utf-8")
                if not arch_text.endswith("\n"):
                    arch_text += "\n"
                arch_idx.write_text(arch_text + arch_entry + "\n", encoding="utf-8")
            else:
                arch_idx.parent.mkdir(parents=True, exist_ok=True)
                arch_idx.write_text(f"# Memory Archive\n\n## Archive\n{arch_entry}\n", encoding="utf-8")
            backlinks = _rewrite_backlinks(backlink_files, src, dest, apply=True)
            lint_result = _run_memory_lint(mem_root.parent)
        else:
            backlinks = _rewrite_backlinks(backlink_files, src, dest, apply=False)

        payload = {
            "applied": bool(args.apply),
            "src": str(src),
            "dest": str(dest),
            "archive_entry": arch_entry,
            "removed_index_lines": removed_index_lines,
            "archive_count_after": actual_arch_count,
            "body_link_changes": body_link_changes,
            "backlinks": backlinks,
            "memory_lint": lint_result,
        }
        if args.json:
            print(json.dumps(payload, ensure_ascii=False, indent=2))
        else:
            mode = "APPLY" if args.apply else "DRY-RUN"
            print(f"doc_gov archive [{mode}]: {src} -> {dest}")
            print(f"  archive_entry: {arch_entry}")
            print(f"  body_links_rewritten: {len(body_link_changes)}")
            print(f"  backlinks: {len(backlinks)}")
            for bl in backlinks:
                print(f"    - {bl['file']}:{bl['line']}  {bl['old']} -> {bl['new']}")
            if lint_result:
                print(f"  memory-lint: ran={lint_result.get('ran')} rc={lint_result.get('returncode')}")
        return 0
    except OSError as exc:
        print(f"doc_gov archive: {exc}", file=sys.stderr)
        return 2


def cmd_mv(args: argparse.Namespace) -> int:
    try:
        old_path = Path(args.old_path).expanduser().resolve()
        new_path = Path(args.new_path).expanduser().resolve()
        if not old_path.is_file():
            raise OSError(f"源文件不存在：{old_path}")
        if new_path.exists():
            raise OSError(f"目标已存在：{new_path}")
        mem_root = find_enclosing_memory_root(old_path)
        cfg = load_doc_gov_config(mem_root)
        today_s = dt.date.today().isoformat()

        raw_text = old_path.read_text(encoding="utf-8")
        updated_text = update_frontmatter(raw_text, {"updated": today_s})
        updated_text, body_link_changes = _rewrite_doc_links_for_move(updated_text, old_path, new_path)

        # Include MEMORY.md and MEMORY-ARCHIVE.md alongside backlink files
        idx_files = [mem_root / "MEMORY.md", mem_root / "archive" / "MEMORY-ARCHIVE.md"]
        all_files = _collect_backlink_files(mem_root, cfg)
        seen = set(all_files)
        for ix in idx_files:
            if ix.is_file() and ix.resolve() not in seen:
                all_files.append(ix.resolve())
                seen.add(ix.resolve())

        lint_result: dict[str, Any] | None = None
        if args.apply:
            new_path.parent.mkdir(parents=True, exist_ok=True)
            new_path.write_text(updated_text, encoding="utf-8")
            old_path.unlink()
            backlinks = _rewrite_backlinks(all_files, old_path, new_path, apply=True)
            lint_result = _run_memory_lint(mem_root.parent)
        else:
            backlinks = _rewrite_backlinks(all_files, old_path, new_path, apply=False)

        payload = {
            "applied": bool(args.apply),
            "old_path": str(old_path),
            "new_path": str(new_path),
            "body_link_changes": body_link_changes,
            "backlinks": backlinks,
            "memory_lint": lint_result,
        }
        if args.json:
            print(json.dumps(payload, ensure_ascii=False, indent=2))
        else:
            mode = "APPLY" if args.apply else "DRY-RUN"
            print(f"doc_gov mv [{mode}]: {old_path} -> {new_path}")
            print(f"  body_links_rewritten: {len(body_link_changes)}")
            print(f"  backlinks_and_index: {len(backlinks)}")
            for bl in backlinks:
                print(f"    - {bl['file']}:{bl['line']}  {bl['old']} -> {bl['new']}")
            if lint_result:
                print(f"  memory-lint: ran={lint_result.get('ran')} rc={lint_result.get('returncode')}")
        return 0
    except OSError as exc:
        print(f"doc_gov mv: {exc}", file=sys.stderr)
        return 2


# ---------------------------------------------------------------------------
# Subcommand: diff-entities
# ---------------------------------------------------------------------------

def extract_entities(text: str) -> dict[str, set[str]]:
    ips_ports = set(IP_PORT_RE.findall(text))
    for m in PORT_COLON_RE.findall(text):
        ips_ports.add(m)
    config_keys = {
        k
        for k in BACKTICK_KEY_RE.findall(text)
        if not k.startswith(("http", "v")) and "/" not in k
    }
    return {
        "dates": set(DATE_RE.findall(text)),
        "versions": set(VERSION_RE.findall(text)),
        "ips_ports": ips_ports,
        "paths": set(SCRIPT_PATH_RE.findall(text)),
        "config_keys": config_keys,
    }


def cmd_diff_entities(args: argparse.Namespace) -> int:
    try:
        before_path = Path(args.before_file).expanduser().resolve()
        after_path = Path(args.after_file).expanduser().resolve()
        before_text = before_path.read_text(encoding="utf-8", errors="replace")
        after_text = after_path.read_text(encoding="utf-8", errors="replace")
    except OSError as exc:
        print(f"doc_gov diff-entities: {exc}", file=sys.stderr)
        return 2

    b = extract_entities(before_text)
    a = extract_entities(after_text)
    keys = ("dates", "versions", "ips_ports", "paths", "config_keys")
    removed = {k: sorted(b[k] - a[k]) for k in keys}
    added = {k: sorted(a[k] - b[k]) for k in keys}

    if args.json:
        print(json.dumps({"before": str(before_path), "after": str(after_path), "removed": removed, "added": added}, ensure_ascii=False, indent=2))
    else:
        print(f"doc_gov diff-entities: {before_path.name} -> {after_path.name}")
        for k in keys:
            if removed[k]:
                print(f"  - {k}: {', '.join(removed[k])}")
            if added[k]:
                print(f"  + {k}: {', '.join(added[k])}")
        if not any(removed[k] or added[k] for k in keys):
            print("  （无实体增删）")
    return 0


# ---------------------------------------------------------------------------
# CLI entrypoint
# ---------------------------------------------------------------------------

def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="tracking-memory 文档治理工具（纯 Python 标准库）")
    sub = parser.add_subparsers(dest="command", required=True)

    p_check = sub.add_parser("check", help="只读确定性体检（继承 memory_scan + 4 项新探针）")
    p_check.add_argument("--repo", action="append", default=[], help="记忆根父目录或 .opencode 目录，可重复")
    p_check.add_argument("--stale-days", type=int, default=60, help="活跃文档未更新阈值天数（默认 60）")
    p_check.add_argument("--blocked-days", type=int, default=14, help="受阻任务可归档候选天数（默认 14）")
    p_check.add_argument("--show-low", action="store_true", help="文本模式同时显示 low 级别候选")
    p_check.add_argument("--json", action="store_true", help="输出 JSON")

    p_arch = sub.add_parser("archive", help="半自动原子归档（默认 --dry-run，传 --apply 才写盘）")
    p_arch.add_argument("doc_path", help="待归档文档路径")
    p_arch.add_argument("--status", choices=TERMINAL_STATUSES, default=None, help="task 终态（受阻任务必填）")
    p_arch.add_argument("--superseded-by", default=None, help="status=已被取代 时必填")
    p_arch.add_argument("--apply", action="store_true", help="真正写盘执行")
    p_arch.add_argument("--json", action="store_true", help="输出 JSON")

    p_mv = sub.add_parser("mv", help="移动/改名并重算正文相对链接与全量反链（默认 --dry-run）")
    p_mv.add_argument("old_path", help="原路径")
    p_mv.add_argument("new_path", help="新路径")
    p_mv.add_argument("--apply", action="store_true", help="真正写盘执行")
    p_mv.add_argument("--json", action="store_true", help="输出 JSON")

    p_diff = sub.add_parser("diff-entities", help="对比两文件实体增删（日期/版本/IP端口/路径/配置键）")
    p_diff.add_argument("before_file", help="修改前文件")
    p_diff.add_argument("after_file", help="修改后文件")
    p_diff.add_argument("--json", action="store_true", help="输出 JSON")

    return parser


def main(argv: list[str]) -> int:
    args = build_parser().parse_args(argv)
    if args.command == "check":
        return cmd_check(args)
    if args.command == "archive":
        return cmd_archive(args)
    if args.command == "mv":
        return cmd_mv(args)
    if args.command == "diff-entities":
        return cmd_diff_entities(args)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
