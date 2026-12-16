#!/usr/bin/env python3
"""link_scan: read-only dead-link scanner for rules-audit documents.

Extracts inline-code paths and Markdown link targets from rule docs and
checks them against the resolution bases defined in rules-audit/SKILL.md
阶段 1「死链」: file dir -> skill dir -> owning repo root -> workspace root ->
memory root -> global config repo.

Usage:
    python3 link_scan.py [paths ...] [--json]

Without paths, scans the rules-audit 阶段 1 default scope (global rules + skills,
workspace rules, repo AGENTS/CLAUDE and repo .opencode/skills). Explicit paths
may be files or directories (directories are walked for *.md).

Exit code: 0 = no dead links; 1 = dead links found; 2 = usage/IO error.
"""

import argparse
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
MEMORY_ROOT = GLOBAL_ROOT / "workspaces" / ".opencode"

LINK_RE = re.compile(r"!?\[[^\]]*\]\(([^)\n]+)\)")
BACKTICK_RE = re.compile(r"`([^`\n]+)`")
REF_LINK_RE = re.compile(r"^\s*\[[^\]]+\]:\s*(\S+)")
URL_RE = re.compile(r"^[A-Za-z][A-Za-z0-9+.-]*:")
DRIVE_RE = re.compile(r"^[A-Za-z]:[\\/]")
HISTORY_LINE_RE = re.compile(
    r"(历史归档|已移走|历史调整|旧路径|原路径|已删除|旧名|移除|已移出|已迁|已废弃|"
    r"现已不存在|不存在的跳过|不依赖|不得|禁止|不要|归档到)"
)
FENCE_RE = re.compile(r"^\s*(```|~~~)")
GENERATED_SKILL_PREFIX = "openspec-"
HISTORY_EXCLUDE_NAMES = {"z_archive"}
NON_PATH_TOKENS = {
    "net/http",
    "title/type/date/repo",
    "list/summary/turn/step/context/raw",
    "恢复/回退/不行/有问题",
    "规则/skill/会话",
    "information_schema.tables/PARTITIONS/STATISTICS",
}
GIT_REF_PREFIXES = ("hotfix/", "feature/", "release/", "wip/")


def workspace_repo_roots() -> list[Path]:
    roots: list[Path] = []
    if not WORKSPACE_ROOT.is_dir():
        return roots
    for child in sorted(WORKSPACE_ROOT.iterdir()):
        if not child.is_dir() or child.name.startswith("."):
            continue
        if child.name in ("z_archive", "z_刷机", "z_pytest"):
            continue
        if child.name == "z_rb":
            for sub in sorted(child.iterdir()):
                if sub.is_dir() and not sub.name.startswith("."):
                    roots.append(sub)
        else:
            roots.append(child)
    return roots


WORKSPACE_REPO_ROOTS = workspace_repo_roots()
LOWER_ENUM_RE = re.compile(r"^[a-z][a-z0-9_-]*(?:/[a-z][a-z0-9_-]*)+$")
CJK_ENUM_RE = re.compile(r"^[\u4e00-\u9fffA-Za-z0-9_-]+(?:/[\u4e00-\u9fffA-Za-z0-9_-]+)+$")


def is_historical_path(path: Path) -> bool:
    parts = path.parts
    if any(part in HISTORY_EXCLUDE_NAMES for part in parts):
        return True
    for i in range(len(parts) - 1):
        if parts[i] == ".opencode" and parts[i + 1] == "archive":
            return True
        if parts[i] == "docs" and parts[i + 1] == "archive":
            return True
    return False


def add_file(out: list[Path], path: Path) -> None:
    try:
        if path.is_file() and not is_historical_path(path):
            out.append(path)
    except OSError:
        return


def default_files() -> list[Path]:
    files: list[Path] = []
    for name in ("AGENTS.md", "README.md"):
        add_file(files, GLOBAL_ROOT / name)
    skills = GLOBAL_ROOT / "skills"
    if skills.is_dir():
        for path in sorted(skills.glob("*/SKILL.md")):
            add_file(files, path)
    docs = GLOBAL_ROOT / "docs"
    if docs.is_dir():
        for path in sorted(docs.glob("*.md")):
            add_file(files, path)
    for name in ("AGENTS.md", "README.md"):
        add_file(files, GLOBAL_ROOT / "workspaces" / name)

    for name in ("AGENTS.md", "CLAUDE.md"):
        add_file(files, WORKSPACE_ROOT / name)

    def add_repo(repo: Path) -> None:
        for name in ("AGENTS.md", "CLAUDE.md"):
            add_file(files, repo / name)
        repo_skills = repo / ".opencode" / "skills"
        if repo_skills.is_dir():
            for path in sorted(repo_skills.glob("*/SKILL.md")):
                if path.parent.name.startswith(GENERATED_SKILL_PREFIX):
                    continue
                add_file(files, path)

    if WORKSPACE_ROOT.is_dir():
        for child in sorted(WORKSPACE_ROOT.iterdir()):
            if not child.is_dir() or child.name.startswith("."):
                continue
            if child.name in ("z_archive", "z_刷机", "z_pytest"):
                continue
            if child.name == "z_rb":
                for sub in sorted(child.iterdir()):
                    if sub.is_dir() and not sub.name.startswith("."):
                        add_repo(sub)
            else:
                add_repo(child)

    assets = MEMORY_ROOT / "assets"
    if assets.is_dir():
        for path in sorted(assets.glob("*/README.md")):
            add_file(files, path)

    seen: set[str] = set()
    unique: list[Path] = []
    for path in files:
        key = str(path)
        if key not in seen:
            seen.add(key)
            unique.append(path)
    return unique


def collect_files(raw_paths: list[str]) -> tuple[list[Path], list[str]]:
    files: list[Path] = []
    errors: list[str] = []
    for raw in raw_paths:
        path = Path(raw).expanduser()
        if not path.exists():
            errors.append(f"路径不存在：{raw}")
            continue
        if path.is_file():
            add_file(files, path.resolve())
        elif path.is_dir():
            for item in sorted(path.rglob("*.md")):
                add_file(files, item.resolve())
        else:
            errors.append(f"不是文件或目录：{raw}")
    seen: set[str] = set()
    unique: list[Path] = []
    for path in files:
        key = str(path)
        if key not in seen:
            seen.add(key)
            unique.append(path)
    return unique, errors


def bases_for(path: Path) -> list[Path]:
    resolved = path.resolve()
    bases: list[Path] = [resolved.parent]
    parts = resolved.parts
    for i, part in enumerate(parts):
        if part == "skills" and i + 1 < len(parts) - 1:
            bases.append(Path(*parts[: i + 2]))
    current = resolved.parent
    while True:
        if (current / ".git").exists():
            bases.append(current)
            break
        if current == current.parent:
            break
        current = current.parent
    bases.extend(
        [
            GLOBAL_ROOT / "skills",
            GLOBAL_ROOT / "workspaces",
            WORKSPACE_ROOT,
            *WORKSPACE_REPO_ROOTS,
            MEMORY_ROOT,
            GLOBAL_ROOT,
        ]
    )
    seen: set[str] = set()
    unique: list[Path] = []
    for base in bases:
        key = str(base)
        if key not in seen:
            seen.add(key)
            unique.append(base)
    return unique


def extract_markdown_target(raw: str) -> str:
    value = raw.strip()
    if value.startswith("<") and ">" in value:
        return value[1 : value.index(">")].strip()
    return value.split()[0] if value.split() else ""


def is_candidate_token(token: str) -> bool:
    if not token or len(token) > 400:
        return False
    if token in NON_PATH_TOKENS:
        return False
    if URL_RE.match(token) or DRIVE_RE.match(token):
        return False
    if token.startswith("#") or token.startswith("--"):
        return False
    if any(ch in token for ch in "<>{}*$=,|[]:;@\\"):
        return False
    if "..." in token or re.match(r"^\d{1,3}(?:\.\d{1,3}){3}/\d+$", token):
        return False
    if any(ch.isspace() for ch in token):
        return False
    if "/" in token or token.startswith("."):
        return True
    return bool(re.search(r"\.[A-Za-z0-9]{1,8}$", token))


def is_ambiguous_token(token: str) -> bool:
    """Tokens that are probably not filesystem paths (bare names, type/API enums)."""
    path_part = token.split("#", 1)[0]
    if not path_part:
        return False
    if "/" not in path_part:
        return True  # bare filename: human judgement per SKILL 阶段 1 死链
    if path_part.startswith(("/", ".opencode/", "repo_root/")):
        return True  # absolute/container or project-relative context path: human judgement
    if path_part.startswith(GIT_REF_PREFIXES):
        return True  # branch name example
    if path_part.count("/") == 1 and path_part.endswith("/"):
        return True  # single generic directory fragment (commands/, src/, images/)
    if path_part.startswith(("./", "../")) and path_part.endswith("/"):
        return True  # generic relative example directory
    if path_has_extension(path_part) or path_part.endswith("/"):
        return False
    if path_part.startswith(("./", "../", "~")):
        return False
    return bool(LOWER_ENUM_RE.match(path_part) or CJK_ENUM_RE.match(path_part))


def path_has_extension(value: str) -> bool:
    last = value.replace("\\", "/").rsplit("/", 1)[-1]
    return bool(re.search(r"\.[A-Za-z0-9]{1,8}$", last))


def resolve_path(token: str, path: Path) -> tuple[bool, list[str]]:
    path_part = token.split("#", 1)[0]
    if path_part.startswith("~"):
        expanded = Path(os.path.expanduser(path_part))
        return expanded.exists(), [str(expanded)]
    if Path(path_part).is_absolute():
        return Path(path_part).exists(), [path_part]
    tried: list[str] = []
    for base in bases_for(path):
        candidate = Path(os.path.normpath(str(base / path_part)))
        tried.append(str(candidate))
        try:
            if candidate.exists():
                return True, tried
        except OSError:
            continue
    return False, tried


def is_repo_agent_doc(path: Path) -> bool:
    if path.name not in ("AGENTS.md", "CLAUDE.md"):
        return False
    if ".opencode" in path.parts:
        return False
    try:
        path.resolve().relative_to(WORKSPACE_ROOT)
    except ValueError:
        return False
    return True


def scan_file(path: Path) -> tuple[int, int, int, list[dict], list[dict]]:
    candidates = 0
    ok = 0
    dead: list[dict] = []
    ambiguous: list[dict] = []
    try:
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError as exc:
        raise OSError(f"读取失败 {path}: {exc}") from exc

    in_fence = False
    for lineno, line in enumerate(lines, 1):
        if FENCE_RE.match(line):
            in_fence = not in_fence
            continue
        if in_fence:
            continue
        if HISTORY_LINE_RE.search(line):
            continue
        raw_targets: list[tuple[str, str]] = []
        for match in LINK_RE.finditer(line):
            raw_targets.append(("markdown_link", extract_markdown_target(match.group(1))))
        ref_match = REF_LINK_RE.match(line)
        if ref_match:
            raw_targets.append(("markdown_ref", extract_markdown_target(ref_match.group(1))))
        for match in BACKTICK_RE.finditer(line):
            raw_targets.append(("backtick", match.group(1).strip()))

        seen_line: set[tuple[str, str]] = set()
        for kind, token in raw_targets:
            token = token.strip().strip("'\"")
            if (kind, token) in seen_line:
                continue
            seen_line.add((kind, token))
            if not is_candidate_token(token):
                continue
            path_part = token.split("#", 1)[0]
            if not path_part:
                continue
            candidates += 1
            exists, tried = resolve_path(token, path)
            if exists:
                ok += 1
                continue
            if kind == "backtick" and is_ambiguous_token(token):
                ambiguous.append(
                    {
                        "file": str(path),
                        "line": lineno,
                        "kind": kind,
                        "target": token,
                        "reason": "bare_or_enum_path",
                    }
                )
                continue
            if is_repo_agent_doc(path):
                ambiguous.append(
                    {
                        "file": str(path),
                        "line": lineno,
                        "kind": kind,
                        "target": token,
                        "reason": "repo_relative_context",
                    }
                )
                continue
            dead.append(
                {
                    "file": str(path),
                    "line": lineno,
                    "kind": kind,
                    "target": token,
                    "tried": tried,
                }
            )
    return len(lines), candidates, ok, dead, ambiguous


def main() -> int:
    parser = argparse.ArgumentParser(prog="link_scan.py", description="扫描规则文档中的死链/路径引用")
    parser.add_argument("paths", nargs="*", help="要扫描的文件或目录；省略时按 rules-audit 阶段 1 默认范围")
    parser.add_argument("--json", action="store_true", help="输出 JSON")
    args = parser.parse_args()

    if args.paths:
        files, errors = collect_files(args.paths)
    else:
        files, errors = default_files(), []
    if errors:
        for error in errors:
            print(error, file=sys.stderr)
        return 2

    total_lines = 0
    total_candidates = 0
    total_ok = 0
    all_dead: list[dict] = []
    all_ambiguous: list[dict] = []
    for path in files:
        try:
            line_count, candidates, ok, dead, ambiguous = scan_file(path)
        except OSError as exc:
            print(exc, file=sys.stderr)
            return 2
        total_lines += line_count
        total_candidates += candidates
        total_ok += ok
        all_dead.extend(dead)
        all_ambiguous.extend(ambiguous)

    result = {
        "counts": {
            "files": len(files),
            "lines": total_lines,
            "candidates": total_candidates,
            "ok": total_ok,
            "dead": len(all_dead),
            "ambiguous": len(all_ambiguous),
        },
        "dead_links": all_dead,
        "ambiguous_links": all_ambiguous,
    }
    if args.json:
        print(json.dumps(result, ensure_ascii=False, indent=2))
    else:
        print(
            f"scanned {len(files)} files, {total_candidates} candidates, "
            f"{total_ok} ok, {len(all_dead)} dead, {len(all_ambiguous)} ambiguous"
        )
        for item in all_dead:
            print(f"{item['file']}:{item['line']}: dead [{item['kind']}] `{item['target']}`")
        if all_ambiguous:
            print(f"ambiguous (not counted as dead): {len(all_ambiguous)}")
    return 1 if all_dead else 0


if __name__ == "__main__":
    raise SystemExit(main())
