#!/usr/bin/env python3
"""Slot S2: Quantitative context window (ctx) audit for Antigravity CLI (agy) sessions.

Read-only analyzer. Scans ~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl
and writes structured metrics + top session drill-downs to /tmp/opencode/ctx-audit-s2.json.
"""

from __future__ import annotations

import json
import math
import os
import re
import sys
import time
from collections import Counter, defaultdict
from datetime import datetime
from pathlib import Path
from typing import Any

BRAIN_DIR = Path(
    os.environ.get("AGY_BRAIN_DIR", str(Path.home() / ".gemini" / "antigravity-cli" / "brain"))
)
OUT_JSON = Path("/tmp/opencode/ctx-audit-s2.json")

EXCLUDE_CIDS = {"a794f39f-3e9b-4a18-bbc3-67d65ed1180c"}
EXCLUDE_CREATED_GE = "2026-12-19T03:26:00Z"
RECENT_14D_START = "2026-12-06"
RECENT_14D_END = "2026-12-19"

TRUNCATED_RE = re.compile(r"<truncated\s+(\d+)\s+bytes>")
UUID_RE = re.compile(r"\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b")
SECRET_RE = re.compile(
    r"(?i)(password|passwd|pwd|secret|token|api[_-]?key|authorization)\s*[:=]\s*(['\"]?)([^\s'\",;}{]+)\2"
)
EXIT_CODE_RE = re.compile(r"Command exited with code\s+(-?\d+)")
SKILL_PATH_RE = re.compile(r"/skills/([^/]+)/")

BUCKETS = [
    "rules_memory",
    "skills_refs",
    "code_docs",
    "shell_ok",
    "shell_err_sandbox",
    "session_or_search",
    "model_user_overhead",
]

READ_TOOLS = {
    "read_file",
    "view_file",
    "view_file_outline",
    "view_code_item",
    "read_document",
    "list_dir",
    "find_by_name",
    "grep_search",
    "glob",
    "grep",
    "read_terminal",
}

SHELL_TOOLS = {
    "run_command",
    "bash",
    "execute_command",
    "command_status",
    "send_command_input",
}

SEARCH_TOOLS = {
    "search_web",
    "read_url_content",
    "web_fetch",
    "fetch_url",
}

OVERHEAD_TOOLS = {
    "write_file",
    "edit_file",
    "replace_file_content",
    "multi_replace_file_content",
    "write_to_file",
    "ask_question",
    "question",
    "update_steps",
    "invoke_subagent",
    "send_message",
    "define_subagent",
    "manage_subagents",
    "manage_task",
    "schedule",
    "run_workflow",
    "swarm",
    "todo_write",
    "notify_user",
    "task_boundary",
}


def redact(text: str) -> str:
    return SECRET_RE.sub(r"\1=\2***\2", text)


def cut(text: str, limit: int = 120) -> str:
    flat = " ".join((text or "").split())
    flat = redact(flat)
    return flat if len(flat) <= limit else flat[: limit - 1] + "…"


def unwrap_arg(val: Any) -> Any:
    """agy transcript tool_calls args often store JSON-encoded strings like '\"/path\"'."""
    if not isinstance(val, str):
        return val
    s = val.strip()
    if (s.startswith('"') and s.endswith('"')) or s in ("true", "false", "null"):
        try:
            return json.loads(s)
        except json.JSONDecodeError:
            return val
    if (s.startswith("[") and s.endswith("]")) or (s.startswith("{") and s.endswith("}")):
        try:
            return json.loads(s)
        except json.JSONDecodeError:
            return val
    # Try int for line numbers
    if re.fullmatch(r"-?\d+", s):
        try:
            return int(s)
        except ValueError:
            return val
    return val


def unwrap_args(args: Any) -> dict[str, Any]:
    if not isinstance(args, dict):
        return {}
    return {k: unwrap_arg(v) for k, v in args.items()}


def norm_path(p: str) -> str:
    if not p:
        return ""
    p = str(p).strip().strip('"').strip("'")
    if p.startswith("~/"):
        p = str(Path.home()) + p[1:]
    try:
        return os.path.normpath(p)
    except Exception:
        return p


def est_payload_bytes(content: str) -> tuple[int, int]:
    """Return (estimated_full_bytes, truncated_bytes)."""
    if not content:
        return 0, 0
    base = len(content.encode("utf-8", errors="replace"))
    trunc = sum(int(m.group(1)) for m in TRUNCATED_RE.finditer(content))
    return base + trunc, trunc


def is_rules_memory_path(path: str) -> bool:
    if not path:
        return False
    p = norm_path(path)
    base = os.path.basename(p)
    if base in {"AGENTS.md", "GEMINI.md", "CLAUDE.md", "MEMORY.md", "MEMORY-ARCHIVE.md"}:
        return True
    low = p.lower()
    if low.endswith("/workspaces/readme.md") or low.endswith("/.config/opencode/readme.md"):
        return True
    if "/workspaces/.opencode/" in low:
        return True
    if ("/tracking/" in low or "/.opencode/memory/" in low or "/memory/" in low) and low.endswith(".md"):
        return True
    return False


def is_skills_refs_path(path: str) -> bool:
    if not path:
        return False
    p = norm_path(path)
    base = os.path.basename(p)
    if base == "SKILL.md":
        return True
    if "/skills/" in p and (
        "/references/" in p or "/docs/" in p or base.endswith(".md")
    ):
        return True
    return False


def is_session_path(path: str) -> bool:
    if not path:
        return False
    low = norm_path(path).lower()
    if "transcript" in os.path.basename(low) and low.endswith(".jsonl"):
        return True
    if "/.system_generated/logs/" in low or low.endswith("opencode.db"):
        return True
    return False


def extract_skill_name(path: str) -> str | None:
    if not path:
        return None
    m = SKILL_PATH_RE.search(norm_path(path))
    return m.group(1) if m else None


def is_sandbox_error(res_ev: dict[str, Any] | None) -> bool:
    if not res_ev:
        return False
    content = str(res_ev.get("content") or "")
    err = str(res_ev.get("error") or "")
    blob = content + "\n" + err
    if "sandbox errors" in blob.lower() or "bypasssandbox" in blob.lower():
        return True
    if "operation not permitted" in blob.lower() and "sandbox" in blob.lower():
        return True
    return False


def is_shell_error(res_ev: dict[str, Any] | None) -> tuple[bool, int | None, bool]:
    """Return (is_err, exit_code, is_sandbox)."""
    if not res_ev:
        return False, None, False
    sb = is_sandbox_error(res_ev)
    ec = res_ev.get("exit_code")
    if ec is not None:
        try:
            ec_int = int(ec)
            if ec_int != 0:
                return True, ec_int, sb
        except (TypeError, ValueError):
            pass
    if res_ev.get("error"):
        return True, ec if isinstance(ec, int) else None, sb
    content = str(res_ev.get("content") or "")
    m = EXIT_CODE_RE.search(content[:500])
    if m:
        ec_int = int(m.group(1))
        if ec_int != 0:
            return True, ec_int, sb
    if sb:
        return True, ec if isinstance(ec, int) else None, True
    return False, 0 if ec == 0 else None, False


def classify_tool_call(
    tc: dict[str, Any], res_ev: dict[str, Any] | None
) -> dict[str, Any]:
    name = str(tc.get("name") or "unknown")
    args = unwrap_args(tc.get("args") or {})
    args_str = json.dumps(args, ensure_ascii=False)
    args_bytes = len(args_str.encode("utf-8", errors="replace"))
    res_content = str((res_ev or {}).get("content") or "")
    res_bytes, trunc_bytes = est_payload_bytes(res_content)
    truncated = bool((res_ev or {}).get("truncated_fields")) or trunc_bytes > 0

    target = ""
    bucket = "model_user_overhead"
    shell_err = False
    sandbox_err = False
    exit_code = None
    bypass_sandbox = bool(args.get("BypassSandbox") is True or str(args.get("BypassSandbox")).lower() == "true")
    skill_name = None
    file_path = None
    read_range = None

    if name in SEARCH_TOOLS:
        bucket = "session_or_search"
        target = str(args.get("query") or args.get("Url") or args.get("url") or "")
    elif name in OVERHEAD_TOOLS:
        bucket = "model_user_overhead"
        p = args.get("Path") or args.get("TargetFile") or args.get("path") or ""
        if p:
            target = norm_path(str(p))
        elif name == "invoke_subagent":
            target = f"{args.get('TypeName', '')}:{args.get('Role', '')}"
        elif name == "send_message":
            target = f"to:{str(args.get('Recipient', ''))[:8]}"
        else:
            target = cut(args_str, 80)
    elif name in SHELL_TOOLS:
        cmd = str(args.get("CommandLine") or args.get("command") or "")
        target = cut(cmd, 120)
        shell_err, exit_code, sandbox_err = is_shell_error(res_ev)
        if shell_err or sandbox_err:
            bucket = "shell_err_sandbox"
        else:
            cmd_low = cmd.lower()
            if any(
                k in cmd_low
                for k in (
                    "agy_session.py",
                    "session.py",
                    "opencode-db",
                    "opencode.db",
                    "transcript.jsonl",
                    "transcript_full.jsonl",
                )
            ):
                bucket = "session_or_search"
            elif any(
                k in cmd_low
                for k in (
                    "agents.md",
                    "gemini.md",
                    "claude.md",
                    "memory.md",
                    "memory-lint",
                    "workspaces/readme.md",
                    "workspaces/.opencode/tracking",
                )
            ) and any(
                r in cmd_low for r in ("cat ", "head ", "tail ", "sed ", "memory-lint", "grep ", "rg ")
            ):
                bucket = "rules_memory"
            else:
                bucket = "shell_ok"
    elif name in READ_TOOLS or any(k in args for k in ("Path", "path", "AbsolutePath", "file_path", "DirectoryPath", "SearchPath")):
        raw_p = str(
            args.get("Path")
            or args.get("AbsolutePath")
            or args.get("path")
            or args.get("file_path")
            or args.get("DirectoryPath")
            or args.get("SearchPath")
            or ""
        )
        p = norm_path(raw_p) if raw_p else ""
        target = p or cut(args_str, 80)
        if name in {"read_file", "view_file"} and p:
            file_path = p
            sl = args.get("StartLine")
            el = args.get("EndLine")
            bo = args.get("ByteOffset")
            read_range = (
                int(sl) if isinstance(sl, int) else None,
                int(el) if isinstance(el, int) else None,
                int(bo) if isinstance(bo, int) else None,
            )
        if is_session_path(p):
            bucket = "session_or_search"
        elif is_rules_memory_path(p):
            bucket = "rules_memory"
        elif is_skills_refs_path(p):
            bucket = "skills_refs"
            skill_name = extract_skill_name(p)
        else:
            bucket = "code_docs"
            if "/skills/" in p:
                skill_name = extract_skill_name(p)
    else:
        bucket = "model_user_overhead"
        target = cut(args_str, 80)

    # Weight for attributing step Δctx:
    # For write/overhead tools, args contain the bulk (e.g. write_file content);
    # for read/shell tools, result contains the bulk. Using args_bytes + res_bytes
    # handles both fairly.
    weight = max(1, args_bytes + res_bytes)

    return {
        "name": name,
        "bucket": bucket,
        "target": target,
        "file_path": file_path,
        "read_range": read_range,
        "skill_name": skill_name,
        "args_bytes": args_bytes,
        "res_bytes": res_bytes,
        "trunc_bytes": trunc_bytes,
        "truncated": truncated,
        "weight": weight,
        "shell_err": shell_err,
        "sandbox_err": sandbox_err,
        "exit_code": exit_code,
        "bypass_sandbox": bypass_sandbox,
        "cmd_raw": str(args.get("CommandLine") or args.get("command") or "") if name in SHELL_TOOLS else "",
    }


def percentile(vals: list[float | int], q: float) -> float:
    if not vals:
        return 0.0
    s = sorted(vals)
    if len(s) == 1:
        return float(s[0])
    idx = (len(s) - 1) * q
    lo = math.floor(idx)
    hi = math.ceil(idx)
    if lo == hi:
        return float(s[lo])
    return float(s[lo]) + (float(s[hi]) - float(s[lo])) * (idx - lo)


def dist_stats(vals: list[float | int]) -> dict[str, Any]:
    if not vals:
        return {
            "count": 0,
            "min": 0,
            "p25": 0,
            "median": 0,
            "p75": 0,
            "p90": 0,
            "mean": 0,
            "max": 0,
        }
    return {
        "count": len(vals),
        "min": round(float(min(vals)), 2),
        "p25": round(percentile(vals, 0.25), 2),
        "median": round(percentile(vals, 0.50), 2),
        "p75": round(percentile(vals, 0.75), 2),
        "p90": round(percentile(vals, 0.90), 2),
        "mean": round(sum(vals) / len(vals), 2),
        "max": round(float(max(vals)), 2),
    }


def iter_events(path: Path) -> list[dict[str, Any]]:
    evs: list[dict[str, Any]] = []
    with path.open("r", encoding="utf-8", errors="replace") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                evs.append(json.loads(line))
            except json.JSONDecodeError:
                continue
    return evs


def is_same_or_overlapping_range(
    cur: tuple[int | None, int | None, int | None] | None,
    prev_ranges: list[tuple[int | None, int | None, int | None] | None],
) -> bool:
    """Distinguish same/overlapping repeat read vs non-overlapping pagination read."""
    if cur is None:
        return True
    c_sl, c_el, c_bo = cur
    # ByteOffset > 0 is explicit continuation of a byte-truncated range
    if c_bo is not None and c_bo > 0:
        for p in prev_ranges:
            if p == cur:
                return True
        return False
    for p in prev_ranges:
        if p is None:
            return True
        p_sl, p_el, p_bo = p
        if p == cur:
            return True
        # Whole file read previously (StartLine/EndLine both None)
        if p_sl is None and p_el is None and (p_bo is None or p_bo == 0):
            # If cur also starts at 1 or None, it overlaps default 1..800 window
            if c_sl is None or c_sl <= 800:
                return True
            continue
        if c_sl is None and c_el is None:
            if p_sl is None or p_sl <= 800:
                return True
            continue
        # Both have line bounds: check overlap
        p_lo = p_sl if p_sl is not None else 1
        p_hi = p_el if p_el is not None else (p_lo + 799)
        c_lo = c_sl if c_sl is not None else 1
        c_hi = c_el if c_el is not None else (c_lo + 799)
        if max(p_lo, c_lo) <= min(p_hi, c_hi):
            return True
    return False


def cmd_signature(cmd: str) -> str:
    """Rough command signature for matching sandbox-retry commands."""
    s = " ".join(cmd.split())
    # strip timeout prefix
    s = re.sub(r"^timeout\s+\d+[sm]?\s+", "", s)
    return s[:80]


def analyze_session(
    cid: str,
    events: list[dict[str, Any]],
    spawned_children: set[str],
) -> dict[str, Any]:
    # Timestamps
    first_ts = ""
    last_ts = ""
    event_types = Counter()
    tool_names = Counter()
    for ev in events:
        event_types[str(ev.get("type") or "")] += 1
        ts = str(ev.get("created_at") or "")
        if ts:
            if not first_ts:
                first_ts = ts
            last_ts = ts

    # Subagent classification
    first_ev = events[0] if events else {}
    first_type = str(first_ev.get("type") or "")
    first_source = str(first_ev.get("source") or "")
    first_content = str(first_ev.get("content") or "")

    user_inputs = [ev for ev in events if ev.get("type") == "USER_INPUT"]
    sys_msgs = [ev for ev in events if ev.get("type") == "SYSTEM_MESSAGE"]

    reasons: list[str] = []
    if cid in spawned_children:
        reasons.append("in_parent_invoke_set")
    if first_type == "SYSTEM_MESSAGE" or first_source == "SYSTEM":
        reasons.append("first_ev_system_msg")
    if len(user_inputs) == 0 and len(sys_msgs) > 0:
        reasons.append("no_user_input_has_sysmsg")
    if "[Message]" in first_content and "sender=" in first_content:
        reasons.append("message_sender_header")
    if "You are running as a subagent" in first_content:
        reasons.append("subagent_reminder_marker")
    has_user_request = "<USER_REQUEST>" in first_content
    if first_type == "USER_INPUT" and not has_user_request:
        reasons.append("first_user_no_tag_note")

    is_subagent = any(
        r in reasons
        for r in (
            "in_parent_invoke_set",
            "first_ev_system_msg",
            "no_user_input_has_sysmsg",
            "message_sender_header",
            "subagent_reminder_marker",
        )
    )

    # Map each event index to turn index
    turn_idx_by_pos: list[int] = []
    turns_meta: list[dict[str, Any]] = []
    cur_turn = -1
    for i, ev in enumerate(events):
        et = ev.get("type")
        if et == "USER_INPUT" or (is_subagent and et == "SYSTEM_MESSAGE" and cur_turn == -1):
            cur_turn += 1
            turns_meta.append(
                {
                    "turn_idx": cur_turn,
                    "start_step": ev.get("step_index", i),
                    "end_step": ev.get("step_index", i),
                    "ev_type": et,
                    "prompt_preview": cut(str(ev.get("content") or ""), 120),
                    "steps": 0,
                    "ctx_start": None,
                    "ctx_end": None,
                    "net_gain": 0,
                    "tools": Counter(),
                }
            )
        turn_idx_by_pos.append(max(cur_turn, 0))

    # Extract PLANNER_RESPONSE positions
    planner_positions: list[int] = []
    zero_token_planners = 0
    total_input_tokens = 0
    total_cache_read_tokens = 0
    total_output_tokens = 0
    models = Counter()

    for idx, ev in enumerate(events):
        if ev.get("type") != "PLANNER_RESPONSE":
            continue
        inp = int(ev.get("input_tokens") or 0)
        cr = int(ev.get("cache_read_tokens") or 0)
        out = int(ev.get("output_tokens") or 0)
        ctx = inp + cr
        if ev.get("model"):
            models[str(ev["model"])] += 1
        if ctx <= 0:
            zero_token_planners += 1
            continue
        total_input_tokens += inp
        total_cache_read_tokens += cr
        total_output_tokens += out
        planner_positions.append(idx)

    ctx_series = [
        int(events[pos].get("input_tokens") or 0) + int(events[pos].get("cache_read_tokens") or 0)
        for pos in planner_positions
    ]
    ctx_first = ctx_series[0] if ctx_series else 0
    ctx_peak = max(ctx_series) if ctx_series else 0
    ctx_last = ctx_series[-1] if ctx_series else 0

    # Fill per-turn start/end ctx
    for pos, ctx in zip(planner_positions, ctx_series):
        t_idx = turn_idx_by_pos[pos] if pos < len(turn_idx_by_pos) else 0
        if 0 <= t_idx < len(turns_meta):
            tm = turns_meta[t_idx]
            tm["steps"] += 1
            tm["end_step"] = events[pos].get("step_index", pos)
            if tm["ctx_start"] is None:
                tm["ctx_start"] = ctx
            tm["ctx_end"] = ctx

    # Step-by-step Δctx attribution
    bucket_tokens = {b: 0.0 for b in BUCKETS}
    ctx_net_gain_total = 0
    pos_delta_steps = 0
    delta_ge_5k = 0
    delta_ge_10k = 0
    delta_ge_20k = 0
    truncated_step_count = 0
    truncated_event_count = 0
    truncated_bytes_total = 0

    compact_events: list[dict[str, Any]] = []
    step_records: list[dict[str, Any]] = []

    # Tracking repeated reads within this session
    read_history: dict[str, list[tuple[int | None, int | None, int | None] | None]] = defaultdict(list)
    repeat_read_total_count = 0
    repeat_read_same_range_count = 0
    repeat_read_pagination_count = 0
    repeat_read_total_tokens = 0.0
    repeat_read_same_range_tokens = 0.0
    repeat_read_pagination_tokens = 0.0
    repeat_read_by_file: dict[str, dict[str, Any]] = defaultdict(
        lambda: {"total_reads": 0, "repeat_reads": 0, "same_range_reads": 0, "pagination_reads": 0, "repeat_tokens": 0.0, "same_range_tokens": 0.0}
    )

    # File / skill / shell command aggregation
    file_tokens: dict[str, dict[str, Any]] = defaultdict(
        lambda: {"tokens": 0.0, "reads": 0, "bucket": "code_docs"}
    )
    skill_tokens: dict[str, dict[str, Any]] = defaultdict(
        lambda: {"tokens": 0.0, "reads": 0}
    )
    shell_err_count = 0
    sandbox_err_count = 0
    sandbox_err_tokens = 0.0
    sandbox_retry_pairs = 0
    sandbox_retry_tokens = 0.0
    recent_sandbox_cmds: list[tuple[int, str]] = []  # (pair_idx, cmd_sig)

    for pair_idx in range(len(planner_positions) - 1):
        p_idx = planner_positions[pair_idx]
        c_idx = planner_positions[pair_idx + 1]
        prev_ev = events[p_idx]
        curr_ev = events[c_idx]
        prev_ctx = ctx_series[pair_idx]
        curr_ctx = ctx_series[pair_idx + 1]
        delta = curr_ctx - prev_ctx
        step_no = curr_ev.get("step_index", c_idx)
        turn_no = turn_idx_by_pos[c_idx] if c_idx < len(turn_idx_by_pos) else 0

        if delta < -10000:
            compact_events.append(
                {
                    "cid": cid,
                    "is_subagent": is_subagent,
                    "step": step_no,
                    "turn": turn_no,
                    "prev_ctx": prev_ctx,
                    "curr_ctx": curr_ctx,
                    "drop": prev_ctx - curr_ctx,
                }
            )
            continue

        if delta <= 0:
            continue

        ctx_net_gain_total += delta
        pos_delta_steps += 1
        if delta >= 5000:
            delta_ge_5k += 1
        if delta >= 10000:
            delta_ge_10k += 1
        if delta >= 20000:
            delta_ge_20k += 1

        if 0 <= turn_no < len(turns_meta):
            turns_meta[turn_no]["net_gain"] += delta

        between = events[p_idx + 1 : c_idx]
        tool_calls = [tc for tc in (prev_ev.get("tool_calls") or []) if isinstance(tc, dict)]

        # Separate tool results vs user/system messages in between
        tool_results: list[dict[str, Any]] = []
        non_tool_overhead_bytes = 0
        has_user_input_between = False
        for bev in between:
            bt = bev.get("type")
            if bt in ("USER_INPUT", "SYSTEM_MESSAGE"):
                if bt == "USER_INPUT":
                    has_user_input_between = True
                b_est, _ = est_payload_bytes(str(bev.get("content") or ""))
                non_tool_overhead_bytes += b_est
            else:
                tool_results.append(bev)

        # Previous assistant visible content adds overhead
        prev_content = str(prev_ev.get("content") or "")
        if prev_content:
            non_tool_overhead_bytes += len(prev_content.encode("utf-8", errors="replace"))

        items: list[dict[str, Any]] = []
        step_has_trunc = False

        for i, tc in enumerate(tool_calls):
            res_ev = tool_results[i] if i < len(tool_results) else None
            info = classify_tool_call(tc, res_ev)
            tool_names[info["name"]] += 1
            if 0 <= turn_no < len(turns_meta):
                turns_meta[turn_no]["tools"][info["name"]] += 1
            if info["truncated"]:
                step_has_trunc = True
                truncated_event_count += 1
                truncated_bytes_total += info["trunc_bytes"]
            items.append(info)

        # Extra unaligned tool_results (if any)
        for extra_res in tool_results[len(tool_calls) :]:
            eb, tb = est_payload_bytes(str(extra_res.get("content") or ""))
            if extra_res.get("truncated_fields") or tb > 0:
                step_has_trunc = True
                truncated_event_count += 1
                truncated_bytes_total += tb
            non_tool_overhead_bytes += eb

        if step_has_trunc:
            truncated_step_count += 1

        # Compute attribution weights
        step_buckets: dict[str, float] = defaultdict(float)
        if not items:
            step_buckets["model_user_overhead"] = float(delta)
            bucket_tokens["model_user_overhead"] += float(delta)
        else:
            total_w = sum(it["weight"] for it in items) + non_tool_overhead_bytes
            if total_w <= 0:
                total_w = 1
            if non_tool_overhead_bytes > 0:
                ov = delta * (non_tool_overhead_bytes / total_w)
                step_buckets["model_user_overhead"] += ov
                bucket_tokens["model_user_overhead"] += ov
            for it in items:
                alloc = delta * (it["weight"] / total_w)
                it["alloc_tokens"] = alloc
                b = it["bucket"]
                step_buckets[b] += alloc
                bucket_tokens[b] += alloc

                # Track file & skill consumption
                fp = it["file_path"]
                if fp:
                    file_tokens[fp]["tokens"] += alloc
                    file_tokens[fp]["reads"] += 1
                    file_tokens[fp]["bucket"] = b

                    # Repeat read check
                    prev_rs = read_history[fp]
                    repeat_read_by_file[fp]["total_reads"] += 1
                    if prev_rs:
                        repeat_read_total_count += 1
                        repeat_read_total_tokens += alloc
                        repeat_read_by_file[fp]["repeat_reads"] += 1
                        repeat_read_by_file[fp]["repeat_tokens"] += alloc
                        if is_same_or_overlapping_range(it["read_range"], prev_rs):
                            repeat_read_same_range_count += 1
                            repeat_read_same_range_tokens += alloc
                            repeat_read_by_file[fp]["same_range_reads"] += 1
                            repeat_read_by_file[fp]["same_range_tokens"] += alloc
                            it["repeat_kind"] = "same_range"
                        else:
                            repeat_read_pagination_count += 1
                            repeat_read_pagination_tokens += alloc
                            repeat_read_by_file[fp]["pagination_reads"] += 1
                            it["repeat_kind"] = "pagination"
                    else:
                        it["repeat_kind"] = "first"
                    prev_rs.append(it["read_range"])

                if it["skill_name"]:
                    skill_tokens[it["skill_name"]]["tokens"] += alloc
                    skill_tokens[it["skill_name"]]["reads"] += 1

                # Track shell errors & sandbox retries
                if it["shell_err"] or it["sandbox_err"]:
                    shell_err_count += 1
                if it["sandbox_err"]:
                    sandbox_err_count += 1
                    sandbox_err_tokens += alloc
                    recent_sandbox_cmds.append((pair_idx, cmd_signature(it["cmd_raw"])))
                elif it["bypass_sandbox"] and it["cmd_raw"]:
                    sig = cmd_signature(it["cmd_raw"])
                    # Check if a sandbox error occurred in the previous 3 steps
                    matched = any(
                        (pair_idx - prev_p) <= 3
                        and (prev_sig[:25] == sig[:25] or prev_sig in sig or sig in prev_sig)
                        for prev_p, prev_sig in recent_sandbox_cmds[-5:]
                    )
                    if matched:
                        sandbox_retry_pairs += 1
                        sandbox_retry_tokens += alloc

        primary_bucket = max(step_buckets.items(), key=lambda kv: kv[1])[0]
        tool_summaries = [
            {
                "name": it["name"],
                "bucket": it["bucket"],
                "target": cut(it["target"], 100),
                "res_bytes": it["res_bytes"],
                "trunc_bytes": it["trunc_bytes"],
                "alloc_tokens": round(it.get("alloc_tokens", 0.0), 1),
                "exit_code": it["exit_code"],
                "sandbox_err": it["sandbox_err"],
                "repeat_kind": it.get("repeat_kind"),
            }
            for it in items
        ]

        step_records.append(
            {
                "cid": cid,
                "is_subagent": is_subagent,
                "step": step_no,
                "prev_step": prev_ev.get("step_index", p_idx),
                "turn": turn_no,
                "prev_ctx": prev_ctx,
                "curr_ctx": curr_ctx,
                "delta_ctx": delta,
                "primary_bucket": primary_bucket,
                "bucket_breakdown": {k: round(v, 1) for k, v in step_buckets.items() if v > 0},
                "tools": tool_summaries,
                "has_user_input": has_user_input_between,
                "truncated": step_has_trunc,
            }
        )

    user_turns = len(user_inputs)
    effective_turns = user_turns if user_turns > 0 else max(1, len(sys_msgs))
    valid_steps = len(planner_positions)
    gain_per_turn = ctx_net_gain_total / effective_turns if effective_turns > 0 else 0.0
    gain_per_step = ctx_net_gain_total / valid_steps if valid_steps > 0 else 0.0
    total_ctx_sum = total_input_tokens + total_cache_read_tokens
    cache_hit_rate = (total_cache_read_tokens / total_ctx_sum) if total_ctx_sum > 0 else 0.0
    output_ratio = (
        total_output_tokens / (total_ctx_sum + total_output_tokens)
        if (total_ctx_sum + total_output_tokens) > 0
        else 0.0
    )

    # Convert turns_meta tool counters to dicts
    turns_out = []
    for tm in turns_meta:
        turns_out.append(
            {
                "turn_idx": tm["turn_idx"],
                "start_step": tm["start_step"],
                "end_step": tm["end_step"],
                "ev_type": tm["ev_type"],
                "prompt_preview": tm["prompt_preview"],
                "steps": tm["steps"],
                "ctx_start": tm["ctx_start"],
                "ctx_end": tm["ctx_end"],
                "net_gain": tm["net_gain"],
                "top_tools": dict(tm["tools"].most_common(6)),
            }
        )

    return {
        "cid": cid,
        "is_subagent": is_subagent,
        "subagent_reasons": reasons,
        "first_ev_type": first_type,
        "first_ev_source": first_source,
        "has_user_request_tag": has_user_request,
        "first_ts": first_ts,
        "last_ts": last_ts,
        "date": (first_ts or last_ts)[:10],
        "last_date": (last_ts or first_ts)[:10],
        "title": cut(first_content, 100),
        "models": dict(models),
        "primary_model": models.most_common(1)[0][0] if models else "—",
        "event_count": len(events),
        "event_types": dict(event_types),
        "tool_names": dict(tool_names),
        "user_turns": user_turns,
        "sys_msgs": len(sys_msgs),
        "effective_turns": effective_turns,
        "valid_steps": valid_steps,
        "zero_token_planners": zero_token_planners,
        "pos_delta_steps": pos_delta_steps,
        "ctx_first": ctx_first,
        "ctx_peak": ctx_peak,
        "ctx_last": ctx_last,
        "ctx_net_gain_total": ctx_net_gain_total,
        "gain_per_turn": round(gain_per_turn, 2),
        "gain_per_step": round(gain_per_step, 2),
        "total_input_tokens": total_input_tokens,
        "total_cache_read_tokens": total_cache_read_tokens,
        "total_output_tokens": total_output_tokens,
        "cache_hit_rate": round(cache_hit_rate, 6),
        "output_ratio": round(output_ratio, 6),
        "delta_ge_5k": delta_ge_5k,
        "delta_ge_10k": delta_ge_10k,
        "delta_ge_20k": delta_ge_20k,
        "truncated_step_count": truncated_step_count,
        "truncated_event_count": truncated_event_count,
        "truncated_bytes_total": truncated_bytes_total,
        "compact_events": compact_events,
        "bucket_tokens": {k: round(v, 2) for k, v in bucket_tokens.items()},
        "repeat_reads": {
            "total_count": repeat_read_total_count,
            "same_range_count": repeat_read_same_range_count,
            "pagination_count": repeat_read_pagination_count,
            "total_tokens": round(repeat_read_total_tokens, 2),
            "same_range_tokens": round(repeat_read_same_range_tokens, 2),
            "pagination_tokens": round(repeat_read_pagination_tokens, 2),
            "by_file": {
                fp: {
                    k: (round(v, 2) if isinstance(v, float) else v)
                    for k, v in d.items()
                }
                for fp, d in repeat_read_by_file.items()
                if d["repeat_reads"] > 0
            },
        },
        "sandbox_stats": {
            "shell_err_count": shell_err_count,
            "sandbox_err_count": sandbox_err_count,
            "sandbox_err_tokens": round(sandbox_err_tokens, 2),
            "sandbox_retry_pairs": sandbox_retry_pairs,
            "sandbox_retry_tokens": round(sandbox_retry_tokens, 2),
        },
        "file_tokens": {
            fp: {"tokens": round(d["tokens"], 2), "reads": d["reads"], "bucket": d["bucket"]}
            for fp, d in file_tokens.items()
        },
        "skill_tokens": {
            sk: {"tokens": round(d["tokens"], 2), "reads": d["reads"]}
            for sk, d in skill_tokens.items()
        },
        "turns": turns_out,
        "step_records": step_records,
    }


def aggregate_group(sessions: list[dict[str, Any]]) -> dict[str, Any]:
    n = len(sessions)
    if n == 0:
        return {"session_count": 0}

    valid_sessions = [s for s in sessions if s["valid_steps"] > 0]
    nv = len(valid_sessions)

    tot_inp = sum(s["total_input_tokens"] for s in valid_sessions)
    tot_cr = sum(s["total_cache_read_tokens"] for s in valid_sessions)
    tot_out = sum(s["total_output_tokens"] for s in valid_sessions)
    tot_ctx = tot_inp + tot_cr

    buckets = {b: 0.0 for b in BUCKETS}
    for s in valid_sessions:
        for b in BUCKETS:
            buckets[b] += s["bucket_tokens"].get(b, 0.0)
    b_total = sum(buckets.values())

    compacts = [ce for s in valid_sessions for ce in s["compact_events"]]
    compact_sessions = sum(1 for s in valid_sessions if s["compact_events"])

    thresholds = {}
    for k in (50000, 100000, 150000, 200000, 300000):
        cnt = sum(1 for s in valid_sessions if s["ctx_peak"] >= k)
        thresholds[f"ge_{k // 1000}k"] = {
            "count": cnt,
            "pct": round(cnt * 100.0 / nv, 2) if nv else 0.0,
        }

    pos_steps_tot = sum(s["pos_delta_steps"] for s in valid_sessions)
    valid_steps_tot = sum(s["valid_steps"] for s in valid_sessions)
    ge_5k_tot = sum(s["delta_ge_5k"] for s in valid_sessions)
    ge_10k_tot = sum(s["delta_ge_10k"] for s in valid_sessions)
    ge_20k_tot = sum(s["delta_ge_20k"] for s in valid_sessions)

    rr_tot_cnt = sum(s["repeat_reads"]["total_count"] for s in valid_sessions)
    rr_same_cnt = sum(s["repeat_reads"]["same_range_count"] for s in valid_sessions)
    rr_page_cnt = sum(s["repeat_reads"]["pagination_count"] for s in valid_sessions)
    rr_tot_tok = sum(s["repeat_reads"]["total_tokens"] for s in valid_sessions)
    rr_same_tok = sum(s["repeat_reads"]["same_range_tokens"] for s in valid_sessions)
    rr_page_tok = sum(s["repeat_reads"]["pagination_tokens"] for s in valid_sessions)
    rr_sessions = sum(1 for s in valid_sessions if s["repeat_reads"]["total_count"] > 0)
    rr_same_sessions = sum(1 for s in valid_sessions if s["repeat_reads"]["same_range_count"] > 0)

    sb_err_cnt = sum(s["sandbox_stats"]["sandbox_err_count"] for s in valid_sessions)
    sb_err_tok = sum(s["sandbox_stats"]["sandbox_err_tokens"] for s in valid_sessions)
    sb_retry_cnt = sum(s["sandbox_stats"]["sandbox_retry_pairs"] for s in valid_sessions)
    sb_retry_tok = sum(s["sandbox_stats"]["sandbox_retry_tokens"] for s in valid_sessions)
    sb_sessions = sum(1 for s in valid_sessions if s["sandbox_stats"]["sandbox_err_count"] > 0)
    sh_err_cnt = sum(s["sandbox_stats"]["shell_err_count"] for s in valid_sessions)

    return {
        "session_count": n,
        "valid_session_count": nv,
        "total_valid_steps": valid_steps_tot,
        "total_pos_delta_steps": pos_steps_tot,
        "total_user_turns": sum(s["user_turns"] for s in valid_sessions),
        "total_effective_turns": sum(s["effective_turns"] for s in valid_sessions),
        "total_ctx_net_gain": sum(s["ctx_net_gain_total"] for s in valid_sessions),
        "truncated_steps": sum(s["truncated_step_count"] for s in valid_sessions),
        "truncated_events": sum(s["truncated_event_count"] for s in valid_sessions),
        "truncated_bytes_total": sum(s["truncated_bytes_total"] for s in valid_sessions),
        "distributions": {
            "valid_steps": dist_stats([s["valid_steps"] for s in valid_sessions]),
            "user_turns": dist_stats([s["user_turns"] for s in valid_sessions]),
            "effective_turns": dist_stats([s["effective_turns"] for s in valid_sessions]),
            "ctx_first": dist_stats([s["ctx_first"] for s in valid_sessions]),
            "ctx_peak": dist_stats([s["ctx_peak"] for s in valid_sessions]),
            "ctx_net_gain_total": dist_stats([s["ctx_net_gain_total"] for s in valid_sessions]),
            "gain_per_turn": dist_stats([s["gain_per_turn"] for s in valid_sessions]),
            "gain_per_step": dist_stats([s["gain_per_step"] for s in valid_sessions]),
            "cache_hit_rate_session": dist_stats([s["cache_hit_rate"] * 100 for s in valid_sessions]),
        },
        "high_water_sessions": thresholds,
        "tokens_overall": {
            "input_tokens": tot_inp,
            "cache_read_tokens": tot_cr,
            "output_tokens": tot_out,
            "cache_hit_rate_pct": round(tot_cr * 100.0 / tot_ctx, 2) if tot_ctx else 0.0,
            "output_share_of_total_pct": round(tot_out * 100.0 / (tot_ctx + tot_out), 2)
            if (tot_ctx + tot_out)
            else 0.0,
            "output_to_ctx_pct": round(tot_out * 100.0 / tot_ctx, 2) if tot_ctx else 0.0,
        },
        "compact_stats": {
            "event_count": len(compacts),
            "session_count": compact_sessions,
            "pre_ctx_dist": dist_stats([c["prev_ctx"] for c in compacts]),
            "post_ctx_dist": dist_stats([c["curr_ctx"] for c in compacts]),
            "events": sorted(compacts, key=lambda c: c["prev_ctx"], reverse=True)[:30],
        },
        "delta_buckets": {
            "total_attributed_tokens": round(b_total, 2),
            "buckets": {
                b: {
                    "tokens": round(buckets[b], 2),
                    "pct": round(buckets[b] * 100.0 / b_total, 2) if b_total else 0.0,
                }
                for b in BUCKETS
            },
        },
        "spike_steps": {
            "ge_5k_count": ge_5k_tot,
            "ge_5k_pct_of_pos": round(ge_5k_tot * 100.0 / pos_steps_tot, 2) if pos_steps_tot else 0.0,
            "ge_5k_pct_of_valid": round(ge_5k_tot * 100.0 / valid_steps_tot, 2) if valid_steps_tot else 0.0,
            "ge_10k_count": ge_10k_tot,
            "ge_10k_pct_of_pos": round(ge_10k_tot * 100.0 / pos_steps_tot, 2) if pos_steps_tot else 0.0,
            "ge_10k_pct_of_valid": round(ge_10k_tot * 100.0 / valid_steps_tot, 2) if valid_steps_tot else 0.0,
            "ge_20k_count": ge_20k_tot,
            "ge_20k_pct_of_pos": round(ge_20k_tot * 100.0 / pos_steps_tot, 2) if pos_steps_tot else 0.0,
            "ge_20k_pct_of_valid": round(ge_20k_tot * 100.0 / valid_steps_tot, 2) if valid_steps_tot else 0.0,
        },
        "repeat_read_summary": {
            "sessions_with_repeat": rr_sessions,
            "sessions_with_same_range_repeat": rr_same_sessions,
            "total_repeat_reads": rr_tot_cnt,
            "same_range_repeat_reads": rr_same_cnt,
            "pagination_reads": rr_page_cnt,
            "total_repeat_tokens": round(rr_tot_tok, 2),
            "total_repeat_pct_of_gain": round(rr_tot_tok * 100.0 / b_total, 2) if b_total else 0.0,
            "same_range_tokens": round(rr_same_tok, 2),
            "same_range_pct_of_gain": round(rr_same_tok * 100.0 / b_total, 2) if b_total else 0.0,
            "pagination_tokens": round(rr_page_tok, 2),
            "pagination_pct_of_gain": round(rr_page_tok * 100.0 / b_total, 2) if b_total else 0.0,
        },
        "sandbox_summary": {
            "shell_err_count": sh_err_cnt,
            "sandbox_err_count": sb_err_cnt,
            "sandbox_err_sessions": sb_sessions,
            "sandbox_err_tokens": round(sb_err_tok, 2),
            "sandbox_retry_pairs": sb_retry_cnt,
            "sandbox_retry_tokens": round(sb_retry_tok, 2),
        },
    }


def build_window_report(sessions: list[dict[str, Any]]) -> dict[str, Any]:
    main_s = [s for s in sessions if not s["is_subagent"]]
    sub_s = [s for s in sessions if s["is_subagent"]]

    # Aggregate top spikes
    all_steps = [st for s in sessions for st in s["step_records"]]
    main_steps = [st for s in main_s for st in s["step_records"]]
    top_spikes_all = sorted(all_steps, key=lambda x: x["delta_ctx"], reverse=True)[:20]
    top_spikes_main = sorted(main_steps, key=lambda x: x["delta_ctx"], reverse=True)[:20]

    # Aggregate files & skills across all & main
    def agg_files(sess_list: list[dict[str, Any]]) -> list[dict[str, Any]]:
        fmap: dict[str, dict[str, Any]] = defaultdict(
            lambda: {"tokens": 0.0, "reads": 0, "sessions": 0, "bucket": "code_docs"}
        )
        for s in sess_list:
            for fp, d in s["file_tokens"].items():
                fmap[fp]["tokens"] += d["tokens"]
                fmap[fp]["reads"] += d["reads"]
                fmap[fp]["sessions"] += 1
                fmap[fp]["bucket"] = d["bucket"]
        rows = [
            {
                "path": fp,
                "bucket": d["bucket"],
                "tokens": round(d["tokens"], 1),
                "reads": d["reads"],
                "sessions": d["sessions"],
                "avg_per_read": round(d["tokens"] / d["reads"], 1) if d["reads"] else 0.0,
            }
            for fp, d in fmap.items()
        ]
        return sorted(rows, key=lambda r: r["tokens"], reverse=True)[:25]

    def agg_skills(sess_list: list[dict[str, Any]]) -> list[dict[str, Any]]:
        smap: dict[str, dict[str, Any]] = defaultdict(
            lambda: {"tokens": 0.0, "reads": 0, "sessions": 0}
        )
        for s in sess_list:
            for sk, d in s["skill_tokens"].items():
                smap[sk]["tokens"] += d["tokens"]
                smap[sk]["reads"] += d["reads"]
                smap[sk]["sessions"] += 1
        rows = [
            {
                "skill": sk,
                "tokens": round(d["tokens"], 1),
                "reads": d["reads"],
                "sessions": d["sessions"],
                "avg_per_read": round(d["tokens"] / d["reads"], 1) if d["reads"] else 0.0,
            }
            for sk, d in smap.items()
        ]
        return sorted(rows, key=lambda r: r["tokens"], reverse=True)[:20]

    # Top repeat read cases
    repeat_cases = []
    for s in sessions:
        for fp, d in s["repeat_reads"]["by_file"].items():
            repeat_cases.append(
                {
                    "cid": s["cid"],
                    "is_subagent": s["is_subagent"],
                    "path": fp,
                    "total_reads": d["total_reads"],
                    "repeat_reads": d["repeat_reads"],
                    "same_range_reads": d["same_range_reads"],
                    "pagination_reads": d["pagination_reads"],
                    "repeat_tokens": d["repeat_tokens"],
                    "same_range_tokens": d["same_range_tokens"],
                }
            )
    top_repeat_cases = sorted(repeat_cases, key=lambda r: r["same_range_tokens"], reverse=True)[:20]

    # Top shell command tokens (all)
    cmd_agg: dict[str, dict[str, Any]] = defaultdict(lambda: {"tokens": 0.0, "calls": 0, "err_calls": 0})
    for st in all_steps:
        for t in st["tools"]:
            if t["name"] in SHELL_TOOLS:
                # Group by first 40 chars or tool target
                key = cut(t["target"], 60)
                cmd_agg[key]["tokens"] += t["alloc_tokens"]
                cmd_agg[key]["calls"] += 1
                if t["bucket"] == "shell_err_sandbox":
                    cmd_agg[key]["err_calls"] += 1
    top_shell_cmds = sorted(
        [
            {"cmd": k, "tokens": round(v["tokens"], 1), "calls": v["calls"], "err_calls": v["err_calls"]}
            for k, v in cmd_agg.items()
        ],
        key=lambda r: r["tokens"],
        reverse=True,
    )[:20]

    return {
        "all": aggregate_group(sessions),
        "main": aggregate_group(main_s),
        "subagent": aggregate_group(sub_s),
        "top_spikes_all": top_spikes_all,
        "top_spikes_main": top_spikes_main,
        "top_files_all": agg_files(sessions),
        "top_files_main": agg_files(main_s),
        "top_skills_all": agg_skills(sessions),
        "top_skills_main": agg_skills(main_s),
        "top_repeat_cases": top_repeat_cases,
        "top_shell_cmds": top_shell_cmds,
    }


def build_drilldowns(main_sessions: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Select top peak + top gain_per_turn main sessions (deduped) for full turn-by-turn drill-down."""
    by_peak = sorted(main_sessions, key=lambda s: s["ctx_peak"], reverse=True)[:10]
    by_rate = sorted(
        [s for s in main_sessions if s["valid_steps"] >= 4],
        key=lambda s: s["gain_per_turn"],
        reverse=True,
    )[:6]

    picked: list[dict[str, Any]] = []
    seen: set[str] = set()
    for s in by_peak + by_rate:
        if s["cid"] in seen:
            continue
        seen.add(s["cid"])
        top_steps = sorted(s["step_records"], key=lambda x: x["delta_ctx"], reverse=True)[:8]
        picked.append(
            {
                "cid": s["cid"],
                "date": s["date"],
                "first_ts": s["first_ts"],
                "last_ts": s["last_ts"],
                "title": s["title"],
                "primary_model": s["primary_model"],
                "models": s["models"],
                "user_turns": s["user_turns"],
                "valid_steps": s["valid_steps"],
                "ctx_first": s["ctx_first"],
                "ctx_peak": s["ctx_peak"],
                "ctx_last": s["ctx_last"],
                "ctx_net_gain_total": s["ctx_net_gain_total"],
                "gain_per_turn": s["gain_per_turn"],
                "gain_per_step": s["gain_per_step"],
                "cache_hit_rate_pct": round(s["cache_hit_rate"] * 100, 2),
                "compact_events": s["compact_events"],
                "bucket_tokens": s["bucket_tokens"],
                "repeat_reads": {
                    k: v for k, v in s["repeat_reads"].items() if k != "by_file"
                },
                "top_repeat_files": sorted(
                    [{"path": fp, **d} for fp, d in s["repeat_reads"]["by_file"].items()],
                    key=lambda x: x["repeat_tokens"],
                    reverse=True,
                )[:5],
                "sandbox_stats": s["sandbox_stats"],
                "turns": s["turns"],
                "top_spike_steps": top_steps,
            }
        )
    return picked


def main() -> int:
    t0 = time.time()
    print(f"START={datetime.now().strftime('%Y-%m-%d %H:%M:%S')}")
    exit_code = 0
    try:
        if not BRAIN_DIR.is_dir():
            print(f"ERROR: BRAIN_DIR not found: {BRAIN_DIR}", file=sys.stderr)
            exit_code = 1
            return exit_code

        transcript_files = sorted(BRAIN_DIR.glob("*/.system_generated/logs/transcript.jsonl"))
        print(f"Discovered {len(transcript_files)} transcript.jsonl files in {BRAIN_DIR}")

        # Pass 1: load events, apply exclusion filter, and collect spawned child CIDs
        raw_sessions: dict[str, list[dict[str, Any]]] = {}
        excluded: list[dict[str, Any]] = []
        spawned_children: set[str] = set()
        global_event_types = Counter()
        global_tool_names = Counter()

        for path in transcript_files:
            cid = path.parents[2].name
            evs = iter_events(path)
            first_ts = ""
            for ev in evs:
                ts = str(ev.get("created_at") or "")
                if ts:
                    first_ts = ts
                    break

            # Collect invoke_subagent / send_message child CIDs from all non-excluded sessions
            # (also exclude audit parent's spawned children via timestamp filter below)
            if cid in EXCLUDE_CIDS:
                excluded.append({"cid": cid, "reason": "explicit_exclude_cid", "first_ts": first_ts, "events": len(evs)})
                continue
            if first_ts and first_ts >= EXCLUDE_CREATED_GE:
                excluded.append({"cid": cid, "reason": f"created_at>={EXCLUDE_CREATED_GE}", "first_ts": first_ts, "events": len(evs)})
                continue

            raw_sessions[cid] = evs
            for i, ev in enumerate(evs):
                global_event_types[str(ev.get("type") or "")] += 1
                if ev.get("type") == "PLANNER_RESPONSE":
                    tcs = ev.get("tool_calls") or []
                    for j, tc in enumerate(tcs):
                        if not isinstance(tc, dict):
                            continue
                        tname = str(tc.get("name") or "")
                        global_tool_names[tname] += 1
                        if tname == "invoke_subagent":
                            # Look ahead for matching GENERIC result containing conversationId
                            for k in range(i + 1, min(len(evs), i + len(tcs) + 4)):
                                if evs[k].get("type") == "PLANNER_RESPONSE":
                                    break
                                txt = str(evs[k].get("content") or "")
                                for uid in UUID_RE.findall(txt):
                                    if uid != cid:
                                        spawned_children.add(uid)
                        elif tname == "send_message":
                            args = unwrap_args(tc.get("args") or {})
                            rec = str(args.get("Recipient") or "")
                            for uid in UUID_RE.findall(rec):
                                if uid != cid:
                                    spawned_children.add(uid)

        # Pass 2: analyze every included session
        analyzed: list[dict[str, Any]] = []
        for cid, evs in raw_sessions.items():
            analyzed.append(analyze_session(cid, evs, spawned_children))

        analyzed.sort(key=lambda s: s["first_ts"] or s["last_ts"])

        dates = [s["date"] for s in analyzed if s["date"]]
        last_dates = [s["last_date"] for s in analyzed if s["last_date"]]
        earliest = min(dates) if dates else ""
        latest = max(last_dates) if last_dates else ""

        # Check if span > 14 days (or earliest < 2026-12-06)
        has_recent_split = bool(earliest and earliest < RECENT_14D_START)
        recent_sessions = [
            s
            for s in analyzed
            if (s["date"] >= RECENT_14D_START and s["date"] <= RECENT_14D_END)
            or (s["last_date"] >= RECENT_14D_START and s["last_date"] <= RECENT_14D_END)
        ]

        main_sessions = [s for s in analyzed if not s["is_subagent"]]
        sub_sessions = [s for s in analyzed if s["is_subagent"]]

        # Classification audit table (compact per session)
        classification_audit = [
            {
                "cid": s["cid"],
                "is_subagent": s["is_subagent"],
                "reasons": s["subagent_reasons"],
                "first_ev_type": s["first_ev_type"],
                "first_ev_source": s["first_ev_source"],
                "has_user_request_tag": s["has_user_request_tag"],
                "date": s["date"],
                "user_turns": s["user_turns"],
                "sys_msgs": s["sys_msgs"],
                "valid_steps": s["valid_steps"],
                "ctx_first": s["ctx_first"],
                "ctx_peak": s["ctx_peak"],
                "ctx_net_gain_total": s["ctx_net_gain_total"],
                "gain_per_turn": s["gain_per_turn"],
                "primary_model": s["primary_model"],
                "title": s["title"],
            }
            for s in analyzed
        ]

        # Print verification summary to stdout
        reason_counts = Counter(
            r for s in analyzed for r in (s["subagent_reasons"] or ["main_clean"])
        )
        print(f"Included sessions: {len(analyzed)} (main={len(main_sessions)}, subagent={len(sub_sessions)}, excluded={len(excluded)})")
        print(f"Date range: {earliest} ~ {latest} (split_14d={has_recent_split}, recent_14d={len(recent_sessions)})")
        print(f"Subagent detection reasons: {dict(reason_counts)}")
        print(f"Global event types: {dict(global_event_types)}")
        print(f"Global tool names (top 20): {global_tool_names.most_common(20)}")

        report = {
            "meta": {
                "generated_at": datetime.now().isoformat(),
                "brain_dir": str(BRAIN_DIR),
                "total_discovered": len(transcript_files),
                "included_count": len(analyzed),
                "main_count": len(main_sessions),
                "subagent_count": len(sub_sessions),
                "excluded_count": len(excluded),
                "excluded_sessions": excluded,
                "earliest_date": earliest,
                "latest_date": latest,
                "has_recent_14d_split": has_recent_split,
                "recent_14d_window": f"{RECENT_14D_START}~{RECENT_14D_END}",
                "recent_14d_count": len(recent_sessions),
                "global_event_types": dict(global_event_types),
                "global_tool_names": dict(global_tool_names.most_common()),
                "subagent_reason_counts": dict(reason_counts),
            },
            "all_time": build_window_report(analyzed),
            "recent_14d": build_window_report(recent_sessions) if has_recent_split else None,
            "top_main_drilldowns": build_drilldowns(main_sessions),
            "sessions_index": classification_audit,
        }

        OUT_JSON.parent.mkdir(parents=True, exist_ok=True)
        OUT_JSON.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
        print(f"Wrote {OUT_JSON} ({OUT_JSON.stat().st_size} bytes)")
        return 0
    except Exception as exc:
        print(f"FATAL: {exc}", file=sys.stderr)
        import traceback
        traceback.print_exc()
        exit_code = 1
        return exit_code
    finally:
        elapsed = time.time() - t0
        print(f"END={datetime.now().strftime('%Y-%m-%d %H:%M:%S')} ELAPSED={elapsed:.2f}s EXIT={exit_code}")


if __name__ == "__main__":
    raise SystemExit(main())
