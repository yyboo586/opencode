#!/usr/bin/env python3
"""memory_scan: read-only deterministic checks for memory/tracking docs.

Checks active memory roots (MEMORY.md + tracking/, and exception-root memory/)
for:
- index consistency: dead links, orphan docs, duplicate links, entry date vs
  frontmatter `updated`/`date`, entry status vs frontmatter status
- frontmatter quality: missing frontmatter/required fields/`updated`/template
- stale active docs: updated date older than --stale-days (default 60)
- stale file-path anchors in inline code (candidate; human verification needed)

Archive bodies are not scanned (only link targets/index are checked).

Usage:
    python3 memory_scan.py [--root PATH ...] [--stale-days 60] [--json]

Default root: ~/.config/opencode/workspaces/.opencode (workspace memory root).
Pass --root once per memory root (path containing MEMORY.md).

Exit code: 0 = no high/medium findings; 1 = high/medium findings found;
2 = usage/IO error.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import os
import re
import sys
from pathlib import Path

HOME = Path.home()
GLOBAL_ROOT = Path(os.environ.get("OPENCODE_HOME", HOME / ".config/opencode")).resolve()
WORKSPACE_ROOT = Path(os.environ.get("OPENCODE_WORKSPACE", "/mnt/d/platform"))
if not WORKSPACE_ROOT.exists():
    WORKSPACE_ROOT = HOME / "platform"
WORKSPACE_ROOT = WORKSPACE_ROOT.resolve()
DEFAULT_MEMORY_ROOT = GLOBAL_ROOT / "workspaces" / ".opencode"

ENTRY_RE = re.compile(r"^\s*-\s+\[([^\]]*)\]\(([^)]+)\)\s*[—-]?\s*(.*)$")
DATE_RE = re.compile(r"(\d{4}-\d{2}-\d{2})")
FENCE_RE = re.compile(r"^\s*(```|~~~)")
BACKTICK_RE = re.compile(r"`([^`\n]+)`")
URL_RE = re.compile(r"^[A-Za-z][A-Za-z0-9+.-]*:")
DRIVE_RE = re.compile(r"^[A-Za-z]:[\\/]")
HISTORY_LINE_RE = re.compile(
    r"(历史归档|已移走|历史调整|旧路径|原路径|已删除|旧名|移除|已移出|已迁|已废弃|"
    r"现已不存在|不存在的跳过|不依赖|不得|禁止|不要|归档到)"
)
ANCHOR_EXT_RE = re.compile(
    r"\.(?:go|md|proto|sh|ya?ml|conf|sql|js|ts|json|txt|py|html|css|toml|ini|csv)$",
    re.IGNORECASE,
)
REQUIRED_FIELDS = ("title", "type", "date", "repo")
KNOWN_STATUSES = {"现行", "已过时", "已被取代", "未开始", "进行中", "受阻"}


def parse_frontmatter(text: str) -> dict[str, str] | None:
    if not text.startswith("---"):
        return None
    lines = text.splitlines()
    if not lines or lines[0].strip() != "---":
        return None
    fm: dict[str, str] = {}
    for line in lines[1:]:
        if line.strip() == "---":
            return fm
        m = re.match(r"^([A-Za-z_][A-Za-z0-9_-]*):\s*(.*)$", line)
        if m:
            fm[m.group(1)] = m.group(2).strip()
    return None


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


def anchor_bases(doc: Path, root: Path, fm: dict[str, str], repo_map: dict[str, Path]) -> list[Path]:
    bases: list[Path] = [doc.parent, root]
    for name in repo_names_from_fm(fm):
        base = repo_map.get(name) or (WORKSPACE_ROOT / name)
        if base.exists():
            bases.append(base)
    bases.extend([WORKSPACE_ROOT, GLOBAL_ROOT / "skills"])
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


def resolve_anchor(token: str, bases: list[Path], repo_map: dict[str, Path]) -> bool:
    path_part = token.split("#", 1)[0]
    path_part = re.sub(r":\d+(?:-\d+)?$", "", path_part)
    if path_part.startswith("~"):
        return Path(os.path.expanduser(path_part)).exists()
    if Path(path_part).is_absolute():
        return Path(path_part).exists()
    for base in bases:
        if _exists(base / path_part):
            return True
    # repo-prefixed shorthand e.g. rb_log_go/http.go -> z_rb/rb_log_go/http.go
    first, sep, rest = path_part.partition("/")
    if sep and first in repo_map and _exists(repo_map[first] / rest):
        return True
    # repo-relative shorthand missing internal/ prefix e.g. biz/trace.go
    workspace_repo_dirs = set(p.resolve() for p in repo_map.values())
    for base in bases:
        try:
            resolved = base.resolve()
        except OSError:
            continue
        if resolved in workspace_repo_dirs and _exists(resolved / "internal" / path_part):
            return True
    return False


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
    # Nacos data-id / group pseudo paths (DEFAULT_GROUP/xxx.yaml), not files
    first = token.split("/", 1)[0]
    if re.fullmatch(r"[A-Z][A-Z0-9_]+", first):
        return False
    return True


def scan_doc_anchors(
    doc: Path, root: Path, fm: dict[str, str], repo_map: dict[str, Path]
) -> list[dict]:
    findings: list[dict] = []
    try:
        lines = doc.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError as exc:
        raise OSError(f"读取失败 {doc}: {exc}") from exc
    bases = anchor_bases(doc, root, fm, repo_map)
    in_fence = False
    for lineno, line in enumerate(lines, 1):
        if FENCE_RE.match(line):
            in_fence = not in_fence
            continue
        if in_fence or HISTORY_LINE_RE.search(line):
            continue
        seen_line: set[str] = set()
        for m in BACKTICK_RE.finditer(line):
            token = m.group(1).strip().strip("'\"")
            if token in seen_line or not is_anchor_candidate(token):
                continue
            seen_line.add(token)
            if not resolve_anchor(token, bases, repo_map):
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
    return findings


def scan_root(root: Path, stale_days: int, today: dt.date, repo_map: dict[str, Path]) -> tuple[list[dict], dict]:
    findings: list[dict] = []
    index_path = root / "MEMORY.md"
    if not index_path.is_file():
        raise OSError(f"缺少 MEMORY.md：{root}")

    entries: list[dict] = []
    seen_targets: set[str] = set()
    try:
        index_lines = index_path.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError as exc:
        raise OSError(f"读取失败 {index_path}: {exc}") from exc

    for lineno, line in enumerate(index_lines, 1):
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
        target_path = root / target
        if not target_path.is_file():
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

    docs: list[Path] = []
    for area in ("memory", "tracking"):
        area_root = root / area
        if not area_root.is_dir():
            continue
        for doc in sorted(area_root.rglob("*.md")):
            docs.append(doc)

    doc_rel_to_path = {str(doc.relative_to(root)).replace(os.sep, "/"): doc for doc in docs}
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

    entry_by_rel = {e["target"]: e for e in entries}
    for rel, doc in sorted(doc_rel_to_path.items()):
        try:
            text = doc.read_text(encoding="utf-8", errors="replace")
        except OSError as exc:
            raise OSError(f"读取失败 {doc}: {exc}") from exc
        fm = parse_frontmatter(text)
        if fm is None:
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
            fm = {}
        else:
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

        entry = entry_by_rel.get(rel)
        expected_date = fm.get("updated") or fm.get("date")
        if entry:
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

        findings.extend(scan_doc_anchors(doc, root, fm, repo_map))

    summary = {
        "root": str(root),
        "entries": len(entries),
        "docs": len(docs),
    }
    return findings, summary


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description="rules-audit 记忆库确定性体检（只读）")
    parser.add_argument(
        "--root",
        action="append",
        default=[],
        help="记忆根目录（含 MEMORY.md），可重复；默认工作区记忆根",
    )
    parser.add_argument("--stale-days", type=int, default=60, help="活跃文档未更新阈值天数（默认 60）")
    parser.add_argument("--json", action="store_true", help="输出 JSON")
    parser.add_argument("--show-low", action="store_true", help="文本输出同时列出 low 级别候选")
    args = parser.parse_args(argv)

    roots = [Path(r).expanduser().resolve() for r in args.root] or [DEFAULT_MEMORY_ROOT]
    today = dt.date.today()
    repo_map = workspace_repo_map()
    all_findings: list[dict] = []
    summaries: list[dict] = []
    try:
        for root in roots:
            findings, summary = scan_root(root, args.stale_days, today, repo_map)
            all_findings.extend(findings)
            summaries.append(summary)
    except OSError as exc:
        print(f"memory_scan: {exc}", file=sys.stderr)
        return 2

    counts = {sev: sum(1 for f in all_findings if f["severity"] == sev) for sev in ("high", "medium", "low")}
    if args.json:
        print(
            json.dumps(
                {"roots": summaries, "stale_days": args.stale_days, "counts": counts, "findings": all_findings},
                ensure_ascii=False,
                indent=2,
            )
        )
    else:
        print(f"memory_scan: roots={len(roots)} docs={sum(s['docs'] for s in summaries)} entries={sum(s['entries'] for s in summaries)}")
        print(f"findings: high={counts['high']} medium={counts['medium']} low={counts['low']}")
        order = {"high": 0, "medium": 1, "low": 2}
        shown = all_findings if args.show_low else [f for f in all_findings if f["severity"] != "low"]
        for f in sorted(shown, key=lambda x: (order.get(x["severity"], 9), x["rule"], x["file"], x["line"])):
            print(
                f"[{f['severity']:6s}] {f['rule']}: {f['file']}:{f['line']} — {f['message']} ({f['evidence']})"
            )
        if not args.show_low and counts["low"]:
            print("（low 级候选默认隐藏，加 --show-low 查看）")
    return 1 if (counts["high"] or counts["medium"]) else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
