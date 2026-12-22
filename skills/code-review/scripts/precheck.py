#!/usr/bin/env python3
"""Read-only preflight for code-review.

Usage:
    python3 ~/.config/opencode/skills/code-review/scripts/precheck.py [--repo <path>]

Prints staged/unstaged/untracked status summary (git status --porcelain),
diff stats (git diff --cached --stat / git diff --stat), untracked file hints,
and local replace directives found in go.mod files. Long lists are capped at
50 lines with a "... (N more)" marker. Never writes to the repository.

Exit codes:
    0  precheck completed (warnings do not fail)
    1  invalid path / not a git repository / git or file read error
    2  usage error
"""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
import time
from datetime import datetime
from pathlib import Path

GIT_TIMEOUT = 30
MAX_OUTPUT_LINES = 50
CONFLICT_CODES = {"DD", "AU", "UD", "UA", "DU", "AA", "UU"}
LOCAL_TARGET_RE = re.compile(r"^(?:\.{1,2}[/\\]|/|[A-Za-z]:[/\\])")


def run_git(repo: Path, args: list[str]) -> subprocess.CompletedProcess[str]:
    try:
        return subprocess.run(
            ["git", "-C", str(repo), *args],
            capture_output=True,
            text=True,
            timeout=GIT_TIMEOUT,
            check=False,
        )
    except FileNotFoundError as exc:
        raise RuntimeError("git not found in PATH") from exc
    except subprocess.TimeoutExpired as exc:
        raise RuntimeError(f"git {' '.join(args)} timed out after {GIT_TIMEOUT}s") from exc


def git_output(repo: Path, args: list[str]) -> str:
    proc = run_git(repo, args)
    if proc.returncode != 0:
        detail = (proc.stderr or proc.stdout).strip()
        raise RuntimeError(f"git {' '.join(args)} failed: {detail}")
    return proc.stdout


def print_stat_block(text: str) -> None:
    lines = text.splitlines()
    if not lines:
        print("(none)")
        return
    if len(lines) <= MAX_OUTPUT_LINES:
        print(text)
        return
    body, summary = lines[:-1], lines[-1]
    shown = body[:MAX_OUTPUT_LINES]
    print("\n".join(shown))
    remaining = len(body) - len(shown)
    if remaining > 0:
        print(f"... ({remaining} more)")
    print(summary)


def print_limited_items(items: list[str], prefix: str = "  ") -> None:
    if not items:
        print(f"{prefix}(none)")
        return
    shown = items[:MAX_OUTPUT_LINES]
    for item in shown:
        print(f"{prefix}{item}")
    remaining = len(items) - len(shown)
    if remaining > 0:
        print(f"{prefix}... ({remaining} more)")


def head_label(repo: Path) -> str:
    branch_proc = run_git(repo, ["branch", "--show-current"])
    commit_proc = run_git(repo, ["rev-parse", "--short", "HEAD"])
    branch = branch_proc.stdout.strip() if branch_proc.returncode == 0 else ""
    commit = commit_proc.stdout.strip() if commit_proc.returncode == 0 else "(no commit)"
    if branch:
        return f"{branch} @ {commit}"
    return commit


def parse_status(status_text: str) -> tuple[int, int, int, int, list[str]]:
    staged = unstaged = untracked = conflicts = 0
    untracked_files: list[str] = []
    for line in status_text.splitlines():
        if len(line) < 3:
            continue
        code = line[:2]
        if code == "??":
            untracked += 1
            untracked_files.append(line[3:])
            continue
        if code in CONFLICT_CODES:
            conflicts += 1
            continue
        if code[0] != " ":
            staged += 1
        if code[1] != " ":
            unstaged += 1
    return staged, unstaged, untracked, conflicts, untracked_files


def scan_go_mod_local_replace(repo: Path) -> tuple[list[str], list[str]]:
    listing = git_output(
        repo,
        ["ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "*go.mod"],
    )
    rel_paths = sorted(
        {
            item
            for item in listing.split("\0")
            if item and not item.startswith("vendor/") and "/vendor/" not in item
        }
    )
    hits: list[str] = []
    errors: list[str] = []
    for rel in rel_paths:
        path = repo / rel
        try:
            lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
        except OSError as exc:
            errors.append(f"{rel}: {exc}")
            continue
        for lineno, line in enumerate(lines, 1):
            cleaned = line.split("//", 1)[0].strip()
            if "=>" not in cleaned:
                continue
            rhs = cleaned.split("=>", 1)[1].strip()
            if not rhs:
                continue
            target = rhs.split()[0].strip('"')
            if LOCAL_TARGET_RE.match(target):
                hits.append(f"{rel}:{lineno}: {line.strip()}")
    return hits, errors


def run_precheck(repo_arg: str) -> int:
    repo = Path(repo_arg).expanduser().resolve()
    if not repo.is_dir():
        raise RuntimeError(f"path is not a directory: {repo}")
    root = Path(git_output(repo, ["rev-parse", "--show-toplevel"]).strip())
    if not root.is_dir():
        raise RuntimeError(f"cannot resolve repository root from: {repo}")

    status_text = git_output(root, ["status", "--porcelain", "--untracked-files=all"])
    staged, unstaged, untracked, conflicts, untracked_files = parse_status(status_text)
    staged_stat = git_output(root, ["diff", "--cached", "--stat"]).rstrip()
    unstaged_stat = git_output(root, ["diff", "--stat"]).rstrip()
    go_mod_hits, go_mod_errors = scan_go_mod_local_replace(root)

    print(f"REPO: {root}")
    print(f"HEAD: {head_label(root)}")
    print("STATUS:")
    print(f"  staged: {staged}")
    print(f"  unstaged: {unstaged}")
    print(f"  untracked: {untracked}")
    print(f"  conflicts: {conflicts}")
    print("STAGED_DIFF:")
    print_stat_block(staged_stat)
    print("UNSTAGED_DIFF:")
    print_stat_block(unstaged_stat)
    print(f"UNTRACKED_FILES ({len(untracked_files)}):")
    print_limited_items(untracked_files)
    print(f"GO_MOD_LOCAL_REPLACE ({len(go_mod_hits)}):")
    print_limited_items(go_mod_hits)
    if go_mod_errors:
        for item in go_mod_errors:
            print(f"ERROR: failed to read {item}", file=sys.stderr)
        return 1
    return 0


def main(argv: list[str] | None = None) -> int:
    print(f"START={datetime.now().astimezone().strftime('%F %T')}")
    started = time.monotonic()
    try:
        parser = argparse.ArgumentParser(
            description="Read-only code-review precheck (status/diff scope, untracked files, go.mod local replace).",
        )
        parser.add_argument("--repo", default=".", help="repository path (default: current directory)")
        try:
            args = parser.parse_args(argv)
        except SystemExit as exc:
            return int(exc.code) if isinstance(exc.code, int) else 2
        return run_precheck(args.repo)
    except RuntimeError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1
    finally:
        elapsed = time.monotonic() - started
        end_ts = datetime.now().astimezone().strftime("%F %T")
        print(f"END={end_ts} ELAPSED={elapsed:.2f}s")


if __name__ == "__main__":
    sys.exit(main())
