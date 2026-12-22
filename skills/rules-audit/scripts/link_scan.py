#!/usr/bin/env python3
"""link_scan: read-only dead-link scanner for rules-audit documents.

Extracts inline-code paths and Markdown link targets from rule docs and
checks them against the resolution bases defined in rules-audit/SKILL.md
阶段 1「死链」: file dir -> skill dir -> owning repo root -> workspace root ->
memory root -> global config repo.

Usage:
    python3 link_scan.py [paths ...] [--budget] [--budget-only] [--json]

Without paths, scans the rules-audit 阶段 1 default scope (global rules + skills
+ references, adapters/agy/plugin skills/references/agents, ~/.agents/skills if
present, workspace rules, repo AGENTS/CLAUDE and repo .opencode/skills/references).
Explicit paths may be files or directories (directories are walked for *.md).

With --budget, also runs stage 1/2 static volume & frontmatter checks
(rule file >= 24,000B, 3-layer stack vs 20k tok, skill description > 150 tok,
single SKILL.md > 4k tok, composite chains > 8k tok). --budget-only skips
dead-link scanning.

Exit code: 0 = ok (soft warnings allowed); 1 = dead links or hard budget
violations found; 2 = usage/IO error.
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
    r"现已不存在|不存在的跳过|按需自建|不依赖|不得|禁止|不要|归档到)"
)
FENCE_RE = re.compile(r"^\s*(```|~~~)")
GENERATED_SKILL_PREFIX = "openspec-"
HISTORY_EXCLUDE_NAMES = {"z_archive"}
EXCLUDED_SKILLS = {"archify", "grill-me", "web-tools-guide"}
REPO_EXCLUDED_SKILLS = {"git-commit"}
RULE_HARD_BYTES = 24_000
STACK_WARN_TOKENS = 15_000
STACK_HIGH_TOKENS = 18_000
STACK_BUDGET_TOKENS = 20_000
DESC_HARD_TOKENS = 150
SKILL_WARN_TOKENS = 4_000
CHAIN_WARN_TOKENS = 8_000
CJK_RE = re.compile(r"[\u4e00-\u9fff]")
COMPOSITE_CHAINS: dict[str, list[str]] = {
    "code-review": [
        "engineering-practices",
        "code-review",
        "tdd",
    ],
    "tracking-memory": [
        "tracking-memory",
    ],
    "run-local": [
        "run-local",
    ],
    "rules-audit": [
        "rules-audit",
        "session",
    ],
    "dev-tdd": [
        "engineering-practices",
        "tdd",
    ],
}
NON_PATH_TOKENS = {
    "net/http",
    "title/type/date/repo",
    "list/summary/turn/step/context/raw",
    "恢复/回退/不行/有问题",
    "规则/skill/会话",
    "information_schema.tables/PARTITIONS/STATISTICS",
}
GIT_REF_PREFIXES = ("hotfix/", "feature/", "release/", "wip/")
AMBIGUOUS_PREFIXES = (
    "ollama-cloud/",
    "opencode-go/",
    "zhipuai-coding-plan/",
    "DEFAULT_GROUP/",
)
HISTORY_AUDIT_REPORT_RE = re.compile(r"^\d{4}-\d{2}-\d{2}-.*\.md$")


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
LOWER_ENUM_RE = re.compile(r"^[a-z][a-z0-9_.-]*(?:/[a-z][a-z0-9_-]*)+$")
CJK_ENUM_RE = re.compile(r"^[\u4e00-\u9fffA-Za-z0-9_-]+(?:/[\u4e00-\u9fffA-Za-z0-9_-]+)+$")


def is_historical_path(path: Path) -> bool:
    parts = path.parts
    if any(part in HISTORY_EXCLUDE_NAMES for part in parts):
        return True
    if path.parent.name == "audit" and HISTORY_AUDIT_REPORT_RE.match(path.name):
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
        for path in sorted(skills.glob("*/references/**/*.md")):
            add_file(files, path)

    agy_plugin = GLOBAL_ROOT / "adapters" / "agy" / "plugin"
    if agy_plugin.is_dir():
        for path in sorted(agy_plugin.glob("skills/*/SKILL.md")):
            add_file(files, path)
        for path in sorted(agy_plugin.glob("skills/*/references/**/*.md")):
            add_file(files, path)
        for path in sorted(agy_plugin.glob("agents/*.md")):
            add_file(files, path)

    ext_agents_skills = HOME / ".agents" / "skills"
    if ext_agents_skills.is_dir():
        for path in sorted(ext_agents_skills.glob("*/SKILL.md")):
            add_file(files, path)
        for path in sorted(ext_agents_skills.glob("*/references/**/*.md")):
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
            for path in sorted(repo_skills.glob("*/references/**/*.md")):
                skill_dir_name = path.relative_to(repo_skills).parts[0]
                if skill_dir_name.startswith(GENERATED_SKILL_PREFIX):
                    continue
                add_file(files, path)

    for repo in WORKSPACE_REPO_ROOTS:
        add_repo(repo)

    assets = MEMORY_ROOT / "assets"
    if assets.is_dir():
        for path in sorted(assets.glob("*/README.md")):
            add_file(files, path)

    seen: set[str] = set()
    unique: list[Path] = []
    for path in files:
        try:
            key = str(path.resolve())
        except OSError:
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
    if path_part.endswith(".log") or re.search(r"(^|/)(logs?|cache)/", path_part):
        return True  # runtime log/cache artifacts: human judgement, not rule-doc links
    if "/" not in path_part:
        return True  # bare filename: human judgement per SKILL 阶段 1 死链
    if path_part.startswith(("/", ".opencode/", "repo_root/")):
        return True  # absolute/container or project-relative context path: human judgement
    if path_part.startswith(GIT_REF_PREFIXES) or path_part.startswith(AMBIGUOUS_PREFIXES):
        return True  # branch name example, model ID, or Nacos group/dataId prefix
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


def est_tok(text: str) -> float:
    if not text:
        return 0.0
    cjk = len(CJK_RE.findall(text))
    return round(cjk + (len(text) - cjk) / 3.5, 1)


def parse_frontmatter_description(text: str) -> str:
    """Parse YAML frontmatter `description` (supports single-line and > / | blocks)."""
    lines = text.splitlines()
    if not lines or lines[0].strip() != "---":
        return ""
    end_idx = None
    for i in range(1, len(lines)):
        if lines[i].strip() == "---":
            end_idx = i
            break
    if end_idx is None:
        return ""
    fm = lines[1:end_idx]
    i = 0
    while i < len(fm):
        line = fm[i]
        m = re.match(r"^description\s*:\s*(.*)$", line)
        if not m:
            i += 1
            continue
        rest = m.group(1).strip()
        if rest in (">", "|", ">-", "|-", ">+", "|+"):
            fold = rest.startswith(">")
            block: list[str] = []
            j = i + 1
            while j < len(fm):
                nxt = fm[j]
                if nxt.startswith((" ", "\t")) or not nxt.strip():
                    block.append(nxt.strip())
                    j += 1
                else:
                    break
            return (" ".join(x for x in block if x) if fold else "\n".join(block)).strip()
        if len(rest) >= 2 and rest[0] == rest[-1] and rest[0] in ("'", '"'):
            return rest[1:-1]
        return rest
    return ""


def _file_metrics(path: Path) -> dict:
    raw = path.read_bytes()
    text = raw.decode("utf-8", errors="replace")
    return {
        "file": str(path),
        "lines": len(text.splitlines()),
        "bytes": len(raw),
        "tokens": est_tok(text),
        "_text": text,
    }


def _collect_skill_files() -> list[tuple[str, Path]]:
    candidates: list[tuple[str, Path]] = []
    global_skills = GLOBAL_ROOT / "skills"
    if global_skills.is_dir():
        for p in sorted(global_skills.glob("*/SKILL.md")):
            candidates.append(("global", p))
    agy_skills = GLOBAL_ROOT / "adapters" / "agy" / "plugin" / "skills"
    if agy_skills.is_dir():
        for p in sorted(agy_skills.glob("*/SKILL.md")):
            candidates.append(("agy_plugin", p))
    ext_skills = HOME / ".agents" / "skills"
    if ext_skills.is_dir():
        for p in sorted(ext_skills.glob("*/SKILL.md")):
            candidates.append(("agents_ext", p))
    for repo in WORKSPACE_REPO_ROOTS:
        rs = repo / ".opencode" / "skills"
        if rs.is_dir():
            for p in sorted(rs.glob("*/SKILL.md")):
                if p.parent.name.startswith(GENERATED_SKILL_PREFIX):
                    continue
                candidates.append((f"repo:{repo.name}", p))
    seen: set[str] = set()
    out: list[tuple[str, Path]] = []
    for scope, p in candidates:
        try:
            key = str(p.resolve())
        except OSError:
            key = str(p)
        if key in seen or not p.is_file():
            continue
        seen.add(key)
        out.append((scope, p))
    return out


def run_budget_checks() -> dict:
    rule_files: list[dict] = []
    over_24kb: list[dict] = []

    global_agents = GLOBAL_ROOT / "AGENTS.md"
    workspace_agents = GLOBAL_ROOT / "workspaces" / "AGENTS.md"
    global_tok = 0.0
    workspace_tok = 0.0

    def record_rule(scope: str, path: Path) -> float:
        m = _file_metrics(path)
        item = {
            "scope": scope,
            "file": m["file"],
            "lines": m["lines"],
            "bytes": m["bytes"],
            "tokens": m["tokens"],
            "over_24kb": m["bytes"] >= RULE_HARD_BYTES,
        }
        rule_files.append(item)
        if item["over_24kb"]:
            over_24kb.append(item)
        return item["tokens"]

    if global_agents.is_file():
        global_tok = record_rule("global", global_agents)
    if workspace_agents.is_file():
        workspace_tok = record_rule("workspace", workspace_agents)

    repo_stacks: list[dict] = []
    for repo in WORKSPACE_REPO_ROOTS:
        repo_tok = 0.0
        for name in ("AGENTS.md", "CLAUDE.md"):
            p = repo / name
            if p.is_file():
                repo_tok += record_rule(f"repo:{repo.name}", p)
        if repo_tok > 0:
            total = round(global_tok + workspace_tok + repo_tok, 1)
            level = (
                "HIGH"
                if total >= STACK_HIGH_TOKENS
                else ("WARN" if total >= STACK_WARN_TOKENS else "OK")
            )
            repo_stacks.append(
                {
                    "repo": repo.name,
                    "global_tokens": global_tok,
                    "workspace_tokens": workspace_tok,
                    "repo_tokens": round(repo_tok, 1),
                    "total_tokens": total,
                    "budget_tokens": STACK_BUDGET_TOKENS,
                    "level": level,
                }
            )
    repo_stacks.sort(key=lambda x: -x["total_tokens"])

    unmanaged_agents_skills: list[str] = []
    ext_dir = HOME / ".agents" / "skills"
    if ext_dir.is_dir():
        for child in sorted(ext_dir.iterdir()):
            if child.is_dir() or child.is_symlink():
                unmanaged_agents_skills.append(child.name)

    skills_report: list[dict] = []
    desc_over_limit: list[dict] = []
    fat_skills: list[dict] = []
    global_skill_tokens: dict[str, float] = {}
    for scope, path in _collect_skill_files():
        name = path.parent.name
        m = _file_metrics(path)
        desc = parse_frontmatter_description(m["_text"])
        desc_tok = est_tok(desc)
        excluded = name.lower() in EXCLUDED_SKILLS or (
            scope.startswith("repo:") and name.lower() in REPO_EXCLUDED_SKILLS
        )
        entry = {
            "name": name,
            "scope": scope,
            "file": m["file"],
            "lines": m["lines"],
            "bytes": m["bytes"],
            "tokens": m["tokens"],
            "desc_tokens": desc_tok,
            "excluded": excluded,
            "desc_over_limit": (not excluded) and desc_tok > DESC_HARD_TOKENS,
            "fat_skill": (not excluded) and m["tokens"] > SKILL_WARN_TOKENS,
        }
        skills_report.append(entry)
        if entry["desc_over_limit"]:
            desc_over_limit.append(entry)
        if entry["fat_skill"]:
            fat_skills.append(entry)
        if scope == "global":
            global_skill_tokens[name] = m["tokens"]

    chains: list[dict] = []
    for chain_name, members in COMPOSITE_CHAINS.items():
        present = [s for s in members if s in global_skill_tokens]
        total = round(sum(global_skill_tokens[s] for s in present), 1)
        chains.append(
            {
                "chain": chain_name,
                "members": present,
                "total_tokens": total,
                "warn": total > CHAIN_WARN_TOKENS,
            }
        )

    hard_violations = len(over_24kb) + len(desc_over_limit)
    soft_warnings = (
        sum(1 for r in repo_stacks if r["level"] in ("WARN", "HIGH"))
        + len(fat_skills)
        + sum(1 for c in chains if c["warn"])
        + (1 if unmanaged_agents_skills else 0)
    )
    return {
        "thresholds": {
            "rule_hard_bytes": RULE_HARD_BYTES,
            "stack_warn_tokens": STACK_WARN_TOKENS,
            "stack_high_tokens": STACK_HIGH_TOKENS,
            "stack_budget_tokens": STACK_BUDGET_TOKENS,
            "desc_hard_tokens": DESC_HARD_TOKENS,
            "skill_warn_tokens": SKILL_WARN_TOKENS,
            "chain_warn_tokens": CHAIN_WARN_TOKENS,
        },
        "summary": {
            "rule_files": len(rule_files),
            "over_24kb": len(over_24kb),
            "stack_warn_or_high": sum(1 for r in repo_stacks if r["level"] in ("WARN", "HIGH")),
            "skills_scanned": len(skills_report),
            "desc_over_limit": len(desc_over_limit),
            "fat_skills": len(fat_skills),
            "chains_over_8k": sum(1 for c in chains if c["warn"]),
            "unmanaged_agents_skills": len(unmanaged_agents_skills),
            "hard_violations": hard_violations,
            "soft_warnings": soft_warnings,
        },
        "rule_files": rule_files,
        "over_24kb": over_24kb,
        "repo_stacks": repo_stacks,
        "unmanaged_agents_skills": unmanaged_agents_skills,
        "skills": skills_report,
        "desc_over_limit": desc_over_limit,
        "fat_skills": fat_skills,
        "composite_chains": chains,
    }


def print_budget_text(budget: dict) -> None:
    s = budget["summary"]
    print(
        f"[budget] rules={s['rule_files']} over_24kb={s['over_24kb']} "
        f"stack_warn={s['stack_warn_or_high']} skills={s['skills_scanned']} "
        f"desc_over_limit={s['desc_over_limit']} fat_skills={s['fat_skills']} "
        f"chains_over_8k={s['chains_over_8k']} unmanaged_ext={s['unmanaged_agents_skills']}"
    )
    for item in budget["over_24kb"]:
        print(f"  [HARD rule>=24KB] {item['file']}: {item['bytes']}B / {item['lines']}L / {item['tokens']}t")
    for item in budget["desc_over_limit"]:
        print(
            f"  [HARD desc>150t] {item['scope']}:{item['name']} ({item['file']}): {item['desc_tokens']}t"
        )
    for r in budget["repo_stacks"]:
        if r["level"] != "OK":
            print(
                f"  [{r['level']} stack] {r['repo']}: {r['total_tokens']}t / {r['budget_tokens']}t "
                f"(global={r['global_tokens']} + ws={r['workspace_tokens']} + repo={r['repo_tokens']})"
            )
    for item in budget["fat_skills"]:
        print(f"  [WARN skill>4k] {item['scope']}:{item['name']}: {item['tokens']}t ({item['lines']}L)")
    for c in budget["composite_chains"]:
        if c["warn"]:
            print(f"  [WARN chain>8k] {c['chain']} ({'+'.join(c['members'])}): {c['total_tokens']}t")
    if budget["unmanaged_agents_skills"]:
        print(
            f"  [WARN ~/.agents/skills] unmanaged: {', '.join(budget['unmanaged_agents_skills'])}"
        )


def main() -> int:
    parser = argparse.ArgumentParser(prog="link_scan.py", description="扫描规则文档中的死链/路径引用与阶段 1/2 体积预算")
    parser.add_argument("paths", nargs="*", help="要扫描的文件或目录；省略时按 rules-audit 阶段 1 默认范围")
    parser.add_argument("--budget", action="store_true", help="同时执行阶段 1/2 体积与 frontmatter 预算红线检查")
    parser.add_argument("--budget-only", action="store_true", help="仅执行预算检查，跳过死链扫描")
    parser.add_argument("--json", action="store_true", help="输出 JSON")
    args = parser.parse_args()

    do_budget = args.budget or args.budget_only
    do_links = not args.budget_only

    result: dict = {}
    has_dead = False
    if do_links:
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

        has_dead = bool(all_dead)
        result["counts"] = {
            "files": len(files),
            "lines": total_lines,
            "candidates": total_candidates,
            "ok": total_ok,
            "dead": len(all_dead),
            "ambiguous": len(all_ambiguous),
        }
        result["dead_links"] = all_dead
        result["ambiguous_links"] = all_ambiguous

    hard_violations = 0
    if do_budget:
        budget = run_budget_checks()
        result["budget"] = budget
        hard_violations = budget["summary"]["hard_violations"]

    if args.json:
        print(json.dumps(result, ensure_ascii=False, indent=2))
    else:
        if do_links:
            c = result["counts"]
            print(
                f"scanned {c['files']} files, {c['candidates']} candidates, "
                f"{c['ok']} ok, {c['dead']} dead, {c['ambiguous']} ambiguous"
            )
            for item in result["dead_links"]:
                print(f"{item['file']}:{item['line']}: dead [{item['kind']}] `{item['target']}`")
            if result["ambiguous_links"]:
                print(f"ambiguous (not counted as dead): {len(result['ambiguous_links'])}")
        if do_budget:
            print_budget_text(result["budget"])
    return 1 if (has_dead or hard_violations > 0) else 0


if __name__ == "__main__":
    raise SystemExit(main())
