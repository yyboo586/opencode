#!/usr/bin/env python3
"""PreToolUse safety redline hook mirroring ~/.config/opencode/opencode.jsonc.

Rules enforced:
1. read_file:
   - Allow *.env.example
   - Deny *.pem, *.key, *.env, *.env.*
2. run_command:
   - Deny independent commands: rm, git push, git stash
   - Inspects compound commands separated by &&, ||, ;, |, &, newlines,
     and sh/bash -c "..." sub-commands.
   - Does NOT block `docker rm` (docker is the executable, not rm).
"""

from __future__ import annotations

import json
import os
import re
import shlex
import sys
from pathlib import PurePath

WRAPPER_CMDS = {"sudo", "env", "command", "nohup", "nice", "exec", "time"}
SHELL_CMDS = {"sh", "bash", "zsh", "dash", "ksh"}
ENV_ASSIGN_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*=.*$")

GIT_FLAGS_WITH_ARG = {
    "-C",
    "-c",
    "--git-dir",
    "--work-tree",
    "--namespace",
    "--super-prefix",
    "--config-env",
}


def check_read_path(raw_path: str) -> str | None:
    """Return a deny reason if raw_path matches sensitive file patterns."""
    if not raw_path:
        return None
    name = PurePath(raw_path.replace("\\", "/")).name.lower()
    if not name:
        return None
    if name.endswith(".env.example"):
        return None
    if name.endswith(".pem") or name.endswith(".key"):
        return f"[safety-redline] 禁止读取敏感密钥/证书文件：{name}"
    if name == ".env" or name.endswith(".env") or ".env." in name:
        return f"[safety-redline] 禁止读取敏感环境文件（仅放行 *.env.example）：{name}"
    return None


def split_shell_segments(cmd: str) -> list[str]:
    """Split a shell command string on control operators outside quotes."""
    segments: list[str] = []
    buf: list[str] = []
    in_single = False
    in_double = False
    escape = False
    i = 0
    n = len(cmd)

    while i < n:
        ch = cmd[i]
        if escape:
            buf.append(ch)
            escape = False
            i += 1
            continue
        if ch == "\\" and not in_single:
            buf.append(ch)
            escape = True
            i += 1
            continue
        if ch == "'" and not in_double:
            in_single = not in_single
            buf.append(ch)
            i += 1
            continue
        if ch == '"' and not in_single:
            in_double = not in_double
            buf.append(ch)
            i += 1
            continue
        if not in_single and not in_double:
            if ch in ";|\n":
                seg = "".join(buf).strip()
                if seg:
                    segments.append(seg)
                buf = []
                # skip || second char
                if ch == "|" and i + 1 < n and cmd[i + 1] == "|":
                    i += 2
                else:
                    i += 1
                continue
            if ch == "&":
                # Do not split redirections like 2>&1 or >&2 or &>/dev/null
                prev_ch = cmd[i - 1] if i > 0 else ""
                next_ch = cmd[i + 1] if i + 1 < n else ""
                if prev_ch == ">" or next_ch == ">":
                    buf.append(ch)
                    i += 1
                    continue
                seg = "".join(buf).strip()
                if seg:
                    segments.append(seg)
                buf = []
                if next_ch == "&":
                    i += 2
                else:
                    i += 1
                continue
        buf.append(ch)
        i += 1

    tail = "".join(buf).strip()
    if tail:
        segments.append(tail)
    return segments


def strip_wrappers(tokens: list[str]) -> list[str]:
    """Strip leading env assignments and wrapper commands (sudo/env/timeout/etc.)."""
    idx = 0
    n = len(tokens)
    while idx < n:
        tok = tokens[idx]
        if ENV_ASSIGN_RE.match(tok):
            idx += 1
            continue
        base = os.path.basename(tok)
        if base in WRAPPER_CMDS:
            idx += 1
            # skip short flags like sudo -u user / env -i / nice -n 10
            while idx < n and tokens[idx].startswith("-"):
                flag = tokens[idx]
                idx += 1
                if base == "sudo" and flag in {"-u", "-g", "-C"} and idx < n:
                    idx += 1
                elif base == "nice" and flag == "-n" and idx < n:
                    idx += 1
                elif base == "env" and flag in {"-u", "-C"} and idx < n:
                    idx += 1
            continue
        if base == "timeout":
            idx += 1
            while idx < n and tokens[idx].startswith("-"):
                flag = tokens[idx]
                idx += 1
                if flag in {"-k", "-s", "--kill-after", "--signal"} and idx < n:
                    idx += 1
            # skip duration argument
            if idx < n:
                idx += 1
            continue
        break
    return tokens[idx:]


def git_subcommand(args: list[str]) -> str | None:
    """Extract the git subcommand, skipping global options like -C <dir>."""
    i = 0
    n = len(args)
    while i < n:
        tok = args[i]
        if tok == "--":
            return args[i + 1] if i + 1 < n else None
        if tok in GIT_FLAGS_WITH_ARG:
            i += 2
            continue
        if tok.startswith("-"):
            i += 1
            continue
        return tok
    return None


def check_command(command_line: str, depth: int = 0) -> str | None:
    """Return a deny reason if command_line invokes rm, git push, or git stash."""
    if not command_line or depth > 4:
        return None
    for seg in split_shell_segments(command_line):
        # Strip leading subshell parentheses
        cleaned = seg.lstrip("( ").rstrip(") ")
        if not cleaned:
            continue
        try:
            tokens = shlex.split(cleaned)
        except ValueError:
            tokens = cleaned.split()
        tokens = strip_wrappers(tokens)
        if not tokens:
            continue

        exe = os.path.basename(tokens[0])
        rest = tokens[1:]

        if exe == "rm":
            return (
                "[safety-redline] 禁止使用 rm 删除文件（opencode.jsonc / AGENTS.md 操作红线）；"
                "请先 df -h /tmp 检查余量，再改用 mv 移至 /tmp/。"
            )

        if exe == "git":
            sub = git_subcommand(rest)
            if sub == "push":
                return "[safety-redline] 禁止执行 git push（需用户显式同意后执行）。"
            if sub == "stash":
                return "[safety-redline] 禁止执行 git stash（需用户显式同意后执行）。"

        if exe in SHELL_CMDS:
            for i, tok in enumerate(rest):
                if tok in {"-c", "-lc", "-ec", "-xc"} and i + 1 < len(rest):
                    reason = check_command(rest[i + 1], depth + 1)
                    if reason:
                        return reason
    return None


def evaluate(payload: dict) -> dict:
    tool_call = payload.get("toolCall") or {}
    name = str(tool_call.get("name") or "")
    args = tool_call.get("args") or {}
    if not isinstance(args, dict):
        return {"decision": "allow"}

    if name == "read_file":
        path = str(args.get("Path") or args.get("path") or "")
        reason = check_read_path(path)
        if reason:
            return {"decision": "deny", "reason": reason}
    elif name == "run_command":
        cmd = str(args.get("CommandLine") or args.get("command") or "")
        reason = check_command(cmd)
        if reason:
            return {"decision": "deny", "reason": reason}

    return {"decision": "allow"}


def main() -> int:
    raw = sys.stdin.read().strip()
    if not raw:
        sys.stdout.write('{"decision":"allow"}\n')
        return 0
    try:
        payload = json.loads(raw)
    except json.JSONDecodeError:
        sys.stdout.write('{"decision":"allow"}\n')
        return 0
    result = evaluate(payload)
    sys.stdout.write(json.dumps(result, ensure_ascii=False) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
