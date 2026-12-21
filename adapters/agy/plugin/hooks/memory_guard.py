#!/usr/bin/env python3
"""Antigravity lifecycle hook adapter for memory-guard (reuses bin/memory-lint).

Modes:
  pre  (PreToolUse on edit_file|write_file|run_command):
       Record a batch snapshot of all memory roots (MEMORY.md sha256 + .md mtime/size)
       into <artifactDirectoryPath>/scratch/memory-guard/<conversationId>.snap.json.
  post (PostInvocation):
       Consume the batch snapshot. If any memory root changed, invoke existing
       ~/.config/opencode/bin/memory-lint --repo <repo> --json and, on new errors,
       return injectSteps with a systemMessage (preserving original tool outputs).
"""

from __future__ import annotations

import hashlib
import json
import os
import shlex
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path

_HOOKS_DIR = str(Path(__file__).resolve().parent)
if _HOOKS_DIR not in sys.path:
    sys.path.insert(0, _HOOKS_DIR)

from safety_guard import (  # noqa: E402
    ENV_ASSIGN_RE,
    GIT_FLAGS_WITH_ARG,
    git_subcommand,
    split_shell_segments,
    strip_wrappers,
)

HOME = Path.home()
LINT_BIN = os.environ.get(
    "MEMORY_LINT_BIN", str(HOME / ".config" / "opencode" / "bin" / "memory-lint")
)
BASELINE = "memory-lint-baseline.json"
LOG_FILE = HOME / ".local" / "share" / "opencode" / "log" / "memory-guard-agy.log"
MEMORY_DIRS = ("tracking", "memory", "archive")

READONLY_CMDS = frozenset(
    {
        "ls", "pwd", "echo", "printf", "cat", "head", "tail", "wc",
        "grep", "egrep", "fgrep", "rg", "ag", "fd",
        "stat", "file", "readlink", "realpath", "which", "type",
        "id", "whoami", "uname", "df", "du", "free",
        "ps", "pgrep", "ss", "netstat", "lsof", "printenv",
        "tr", "cut", "uniq", "diff", "cmp", "comm",
        "sha256sum", "md5sum", "sha1sum", "cksum",
        "jq", "basename", "dirname", "true", "false",
        "test", "[", "[[",
        "tree", "nl", "od", "hexdump", "strings", "less", "more",
        "cd", "rev", "fold", "column", "paste", "expand", "unexpand",
    }
)
READONLY_GIT_SUBCMDS = frozenset(
    {
        "status", "diff", "log", "show", "grep",
        "ls-files", "ls-tree", "rev-parse", "rev-list",
        "describe", "shortlog", "blame", "cat-file",
        "merge-base", "check-ignore", "count-objects",
    }
)
READONLY_DOCKER_SUBCMDS = frozenset(
    {"ps", "images", "inspect", "logs", "stats", "top", "port", "version", "info"}
)
FIND_UNSAFE_FLAGS = frozenset(
    {"-delete", "-exec", "-execdir", "-ok", "-okdir", "-fprint", "-fprint0", "-fprintf", "-fls"}
)
ENV_READONLY_FLAGS = frozenset({"-0", "--null", "--help", "--version", "-i", "--ignore-environment"})
_SAFE_REDIR_PREFIXED = ("2>&1", "1>&2", "1>/dev/null", "2>/dev/null", "&>/dev/null")
_SAFE_REDIR_BARE = (">&1", ">&2", ">/dev/null")
_REDIR_BOUNDARY = frozenset(" \t\r\n;|&)")


def _strip_safe_redirections_and_validate(cmd: str) -> str | None:
    """Validate lexical safety and strip safe no-disk redirections.

    Returns None (fail-closed) on unclosed quotes, trailing escapes,
    command/process substitution, read-write redirections, or any output
    redirection outside the explicit safe allowlist.
    """
    out: list[str] = []
    in_single = False
    in_double = False
    escape = False
    i = 0
    n = len(cmd)

    while i < n:
        ch = cmd[i]
        if escape:
            out.append(ch)
            escape = False
            i += 1
            continue
        if ch == "\\" and not in_single:
            out.append(ch)
            escape = True
            i += 1
            continue
        if ch == "'" and not in_double:
            in_single = not in_single
            out.append(ch)
            i += 1
            continue
        if ch == '"' and not in_single:
            in_double = not in_double
            out.append(ch)
            i += 1
            continue

        if not in_single:
            if ch == "`":
                return None
            if ch == "$" and i + 1 < n and cmd[i + 1] == "(":
                return None

        if not in_single and not in_double:
            if ch == "<":
                if i + 1 < n and cmd[i + 1] in ("(", ">"):
                    return None
                out.append(ch)
                i += 1
                continue

            if ch in ("&", "1", "2") and i + 1 < n and cmd[i + 1] == ">":
                prev_ch = cmd[i - 1] if i > 0 else ""
                if prev_ch == "" or prev_ch in " \t\r\n;|&(":
                    matched = None
                    for redir in _SAFE_REDIR_PREFIXED:
                        end = i + len(redir)
                        if cmd.startswith(redir, i) and (end == n or cmd[end] in _REDIR_BOUNDARY):
                            matched = redir
                            break
                    if matched is None:
                        return None
                    out.append(" ")
                    i += len(matched)
                    continue

            if ch == ">":
                if i + 1 < n and cmd[i + 1] == "(":
                    return None
                matched = None
                for redir in _SAFE_REDIR_BARE:
                    end = i + len(redir)
                    if cmd.startswith(redir, i) and (end == n or cmd[end] in _REDIR_BOUNDARY):
                        matched = redir
                        break
                if matched is None:
                    return None
                out.append(" ")
                i += len(matched)
                continue

        out.append(ch)
        i += 1

    if in_single or in_double or escape:
        return None
    return "".join(out)


def _git_subcommand_args(args: list[str]) -> tuple[str | None, list[str]]:
    """Return (subcommand, subcommand_args) skipping git global flags."""
    i = 0
    n = len(args)
    while i < n:
        tok = args[i]
        if tok == "--":
            if i + 1 < n:
                return args[i + 1], args[i + 2 :]
            return None, []
        if tok in GIT_FLAGS_WITH_ARG:
            i += 2
            continue
        if tok.startswith("-"):
            i += 1
            continue
        return tok, args[i + 1 :]
    return None, []


def _is_readonly_segment(exe: str, rest: list[str]) -> bool:
    if exe in READONLY_CMDS:
        return True
    if exe == "date":
        return not any(
            tok == "-s"
            or tok == "--set"
            or tok.startswith("--set=")
            or (tok.startswith("-") and not tok.startswith("--") and "s" in tok[1:])
            for tok in rest
        )
    if exe == "env":
        return all(tok in ENV_READONLY_FLAGS for tok in rest)
    if exe == "sort":
        return not any(
            tok == "-o"
            or tok == "--output"
            or tok.startswith("--output=")
            or (tok.startswith("-") and not tok.startswith("--") and "o" in tok[1:])
            for tok in rest
        )
    if exe == "find":
        return not any(tok in FIND_UNSAFE_FLAGS for tok in rest)
    if exe == "git":
        sub = git_subcommand(rest)
        if sub not in READONLY_GIT_SUBCMDS:
            return False
        _, sub_args = _git_subcommand_args(rest)
        for tok in sub_args:
            if tok == "--":
                break
            if (
                tok == "--output"
                or tok.startswith("--output=")
                or tok == "-o"
                or (tok.startswith("-o") and not tok.startswith("--"))
            ):
                return False
        return True
    if exe == "docker":
        sub = next((tok for tok in rest if not tok.startswith("-")), None)
        return sub in READONLY_DOCKER_SUBCMDS
    return False


def is_readonly_command(command_line: str) -> bool:
    """Return True only if command_line is provably read-only (fail-closed)."""
    if not isinstance(command_line, str) or not command_line.strip():
        return False
    cleaned = _strip_safe_redirections_and_validate(command_line)
    if cleaned is None:
        return False
    segments = split_shell_segments(cleaned)
    if not segments:
        return False
    for seg in segments:
        s = seg.strip().lstrip("( ").rstrip(") ")
        if not s:
            return False
        try:
            raw_tokens = shlex.split(s)
        except ValueError:
            return False
        tokens = strip_wrappers(raw_tokens)
        if not tokens:
            idx = 0
            while idx < len(raw_tokens) and ENV_ASSIGN_RE.match(raw_tokens[idx]):
                idx += 1
            if (
                idx < len(raw_tokens)
                and os.path.basename(raw_tokens[idx]) == "env"
                and all(tok in ENV_READONLY_FLAGS for tok in raw_tokens[idx + 1 :])
            ):
                continue
            return False
        exe = os.path.basename(tokens[0])
        rest = tokens[1:]
        if not _is_readonly_segment(exe, rest):
            return False
    return True


def configured_roots() -> list[str]:
    raw = os.environ.get("MEMORY_GUARD_ROOTS")
    if raw:
        return [p.strip() for p in raw.split(os.pathsep) if p.strip()]
    workspace = os.environ.get("OPENCODE_WORKSPACE")
    if not workspace:
        workspace = "/mnt/d/platform" if os.path.isdir("/mnt/d/platform") else str(HOME / "platform")
    return [
        str(HOME / ".config" / "opencode" / "workspaces"),
        os.path.join(workspace, "Deployment"),
        os.path.join(workspace, "Practice"),
    ]


def log_line(line: str) -> None:
    try:
        LOG_FILE.parent.mkdir(parents=True, exist_ok=True)
        ts = datetime.now(timezone.utc).isoformat()
        with LOG_FILE.open("a", encoding="utf-8") as f:
            f.write(f"{ts} {line}\n")
    except OSError:
        pass


def sha256_file(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def find_repo(start: str | None) -> str | None:
    if not start:
        return None
    cur = Path(start).resolve()
    if cur.is_file():
        cur = cur.parent
    while True:
        if (cur / ".opencode" / "MEMORY.md").is_file():
            return str(cur)
        if cur.parent == cur:
            return None
        cur = cur.parent


def run_lint(repo: str, write_baseline: bool = False) -> dict:
    args = [LINT_BIN, "--repo", repo, "--json"]
    if write_baseline:
        args.append("--write-baseline")
    try:
        proc = subprocess.run(
            args,
            capture_output=True,
            text=True,
            timeout=15,
            check=False,
        )
        out = (proc.stdout or "").strip()
        if out:
            try:
                data = json.loads(out)
                if isinstance(data, dict):
                    data["status"] = proc.returncode
                    return data
            except json.JSONDecodeError:
                pass
        return {"status": proc.returncode}
    except (OSError, subprocess.TimeoutExpired):
        return {"status": -1}


def ensure_baseline(repo: str) -> None:
    baseline_path = Path(repo) / ".opencode" / BASELINE
    if not baseline_path.exists():
        res = run_lint(repo, write_baseline=True)
        log_line(f"baseline {repo}: status={res.get('status')}")


def collect_stamps(opencode_dir: Path) -> dict[str, list[int]]:
    stamps: dict[str, list[int]] = {}
    for sub in MEMORY_DIRS:
        root = opencode_dir / sub
        if not root.is_dir():
            continue
        for dirpath, dirnames, filenames in os.walk(root):
            dirnames[:] = [d for d in dirnames if d != "node_modules"]
            for fn in filenames:
                if not fn.endswith(".md"):
                    continue
                fp = os.path.join(dirpath, fn)
                try:
                    st = os.stat(fp)
                    stamps[fp] = [st.st_mtime_ns, st.st_size]
                except OSError:
                    pass
    return stamps


def snapshot_root(repo: str) -> dict | None:
    resolved = str(Path(repo).resolve())
    opencode_dir = Path(resolved) / ".opencode"
    memory_path = opencode_dir / "MEMORY.md"
    if not memory_path.is_file():
        return None
    ensure_baseline(resolved)
    return {
        "repo": resolved,
        "memoryPath": str(memory_path),
        "hash": sha256_file(memory_path),
        "stamps": collect_stamps(opencode_dir),
    }


def snapshot_file_for(payload: dict) -> Path:
    cid = str(payload.get("conversationId") or "default")
    safe_cid = "".join(c if c.isalnum() or c in "-_" else "_" for c in cid)
    art = str(payload.get("artifactDirectoryPath") or "")
    if art:
        base = Path(art) / "scratch" / "memory-guard"
    else:
        base = Path("/tmp/opencode/agy-memory-guard")
    return base / f"{safe_cid}.snap.json"


def target_path_from(payload: dict) -> str | None:
    tc = payload.get("toolCall") or {}
    args = tc.get("args") or {}
    if not isinstance(args, dict):
        return None
    raw = args.get("Path") or args.get("path") or args.get("filePath")
    if not isinstance(raw, str) or not raw:
        return None
    if os.path.isabs(raw):
        return raw
    cwd = str(payload.get("cwd") or os.getcwd())
    return os.path.join(cwd, raw)


def handle_pre(payload: dict) -> dict:
    tc = payload.get("toolCall") or {}
    if tc.get("name") == "run_command":
        args = tc.get("args") or {}
        cmd = (args.get("CommandLine") or args.get("command") or "") if isinstance(args, dict) else ""
        if isinstance(cmd, str) and is_readonly_command(cmd):
            return {}

    snap_path = snapshot_file_for(payload)
    existing_roots: dict[str, dict] = {}
    if snap_path.is_file():
        try:
            data = json.loads(snap_path.read_text(encoding="utf-8"))
            for r in data.get("roots") or []:
                if isinstance(r, dict) and r.get("repo"):
                    existing_roots[r["repo"]] = r
        except (OSError, json.JSONDecodeError):
            existing_roots = {}

    candidates = list(configured_roots())
    target = target_path_from(payload)
    cwd = str(payload.get("cwd") or os.getcwd())
    discovered = find_repo(os.path.dirname(target) if target else cwd)
    if discovered:
        candidates.append(discovered)

    changed = False
    for raw_repo in candidates:
        resolved = str(Path(raw_repo).resolve())
        if resolved in existing_roots:
            continue
        snap = snapshot_root(resolved)
        if snap is not None:
            existing_roots[resolved] = snap
            changed = True

    if existing_roots and (changed or not snap_path.is_file()):
        snap_path.parent.mkdir(parents=True, exist_ok=True)
        tmp = snap_path.with_suffix(".tmp")
        tmp.write_text(
            json.dumps({"roots": list(existing_roots.values())}, ensure_ascii=False),
            encoding="utf-8",
        )
        os.replace(tmp, snap_path)

    return {}


def violation_text(repo: str, res: dict) -> str:
    issues = res.get("new_issues") or []
    lines = []
    for item in issues:
        if not isinstance(item, dict) or item.get("severity") != "error":
            continue
        line_no = f":{item['line']}" if item.get("line") else ""
        lines.append(
            f"- {item.get('code', '')} {item.get('path', '')}{line_no} — {item.get('message', '')}"
        )
        if len(lines) >= 12:
            break
    body = "\n".join(lines)
    return (
        f"[memory-guard] 记忆文档校验失败（{repo}）：新增 {res.get('new_errors', 0)} 个错误"
        f"（未自动回滚文件，请修正后重跑 memory-lint）。\n"
        f"{body}\n"
        f"历史欠账见 .opencode/{BASELINE}。\n"
        f"规则：tracking 放任务与主题/参考笔记（feature-v1 / note-v1 / fact-todo-v1）；"
        f"终态移 archive/tracking/ 或 /tmp；frontmatter 必填 title/type/date/repo；"
        f"同一 topic 只留 1 篇 active task。"
    )


def handle_post(payload: dict) -> dict:
    snap_path = snapshot_file_for(payload)
    if not snap_path.is_file():
        return {}

    try:
        snap = json.loads(snap_path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        snap = {}
    try:
        snap_path.unlink(missing_ok=True)
    except OSError:
        pass

    messages: list[str] = []
    for root in snap.get("roots") or []:
        repo = root.get("repo")
        mem_path_str = root.get("memoryPath")
        if not repo or not mem_path_str:
            continue
        mem_path = Path(mem_path_str)
        opencode_dir = Path(repo) / ".opencode"
        memory_changed = mem_path.is_file() and sha256_file(mem_path) != root.get("hash")
        before_stamps = root.get("stamps") or {}
        after_stamps = collect_stamps(opencode_dir)
        files_changed = before_stamps != after_stamps
        if not memory_changed and not files_changed:
            continue

        res = run_lint(repo)
        status = res.get("status", -1)
        if status == 0:
            continue
        if status == 1 and (res.get("new_errors") or 0) > 0:
            log_line(f"violation {repo}: new_errors={res.get('new_errors')}")
            messages.append(violation_text(repo, res))
        else:
            log_line(f"violation {repo}: linter status={status}")
            messages.append(
                f"[memory-guard] memory-lint 失败（{repo}, status={status}）；"
                f"未自动回滚文件，先修 linter 再继续。"
            )

    if not messages:
        return {}
    return {
        "injectSteps": [
            {
                "systemMessage": {
                    "systemMessage": "\n\n".join(messages),
                }
            }
        ]
    }


def main() -> int:
    mode = sys.argv[1] if len(sys.argv) > 1 else ""
    raw = sys.stdin.read().strip()
    payload = {}
    if raw:
        try:
            payload = json.loads(raw)
        except json.JSONDecodeError:
            payload = {}

    if mode == "pre":
        out = handle_pre(payload)
    elif mode == "post":
        out = handle_post(payload)
    else:
        out = {}

    sys.stdout.write(json.dumps(out, ensure_ascii=False) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
