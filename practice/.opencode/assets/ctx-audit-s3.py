#!/usr/bin/env python3
"""Slot S3: OpenCode 14-day context window watermark & attribution audit (read-only).

Outputs full structured JSON to /tmp/opencode/ctx-audit-s3.json.
Strictly read-only access to ~/.local/share/opencode/opencode.db (SQLite URI mode=ro).
"""

from __future__ import annotations

import json
import os
import re
import sqlite3
import statistics
import sys
import time
from collections import Counter, defaultdict
from datetime import datetime, timedelta
from typing import Any, Optional

LIB_DIR = "/home/yyboo/.config/opencode/lib"
if LIB_DIR not in sys.path:
    sys.path.insert(0, LIB_DIR)

from opencode_db import DB as OpenCodeDB  # noqa: E402
from opencode_db import Part, ToolCall, _loads, _table_exists  # noqa: E402

DB_PATH = os.environ.get(
    "OPENCODE_DB", os.path.expanduser("~/.local/share/opencode/opencode.db")
)
OUT_JSON = "/tmp/opencode/ctx-audit-s3.json"

WINDOW_START_STR = "2026-12-06"
WINDOW_END_STR = "2026-12-19"

BUCKETS = (
    "rules_memory",
    "skills_refs",
    "code_docs",
    "shell_ok",
    "shell_err_sandbox",
    "session_or_search",
    "model_user_overhead",
)

THRESHOLDS = (50_000, 100_000, 150_000, 200_000, 300_000)


def parse_day_ms(day_str: str, end_of_day: bool = False) -> int:
    dt = datetime.strptime(day_str, "%Y-%m-%d")
    if end_of_day:
        dt += timedelta(days=1)
        return int(dt.timestamp() * 1000) - 1
    return int(dt.timestamp() * 1000)


def fmt_ts(ms: Optional[int]) -> str:
    if not ms:
        return ""
    try:
        return datetime.fromtimestamp(int(ms) / 1000).strftime("%Y-%m-%d %H:%M:%S")
    except Exception:
        return ""


def fmt_day(ms: Optional[int]) -> str:
    if not ms:
        return ""
    try:
        return datetime.fromtimestamp(int(ms) / 1000).strftime("%Y-%m-%d")
    except Exception:
        return ""


def cut(s: str, n: int = 120) -> str:
    s = " ".join((s or "").split())
    return s if len(s) <= n else s[: n - 1] + "…"


def norm_path(p: str) -> str:
    if not p:
        return ""
    p = p.strip()
    home = os.path.expanduser("~")
    if p.startswith(home + "/"):
        return "~/" + p[len(home) + 1 :]
    return p


def pct(num: float, den: float) -> float:
    return round(100.0 * num / den, 2) if den else 0.0


def qstats(vals: list[float | int]) -> dict[str, Any]:
    if not vals:
        return {"n": 0, "min": 0, "p25": 0, "median": 0, "mean": 0, "p75": 0, "p90": 0, "max": 0}
    s = sorted(vals)
    n = len(s)

    def perc(p: float) -> float:
        idx = (n - 1) * p
        lo = int(idx)
        hi = min(n - 1, lo + 1)
        frac = idx - lo
        return round(s[lo] * (1 - frac) + s[hi] * frac, 1)

    return {
        "n": n,
        "min": round(s[0], 1),
        "p25": perc(0.25),
        "median": round(statistics.median(s), 1),
        "mean": round(sum(s) / n, 1),
        "p75": perc(0.75),
        "p90": perc(0.90),
        "max": round(s[-1], 1),
    }


def extract_model(sess: Any, msgs: list[Any]) -> str:
    def _from_val(v: Any) -> Optional[str]:
        if isinstance(v, str):
            try:
                parsed = json.loads(v)
                if isinstance(parsed, dict):
                    v = parsed
            except ValueError:
                pass
        if isinstance(v, dict):
            ident = v.get("id") or v.get("modelID") or v.get("model")
            prov = v.get("providerID") or v.get("provider")
            if ident:
                return f"{ident}@{prov}" if prov else str(ident)
        if isinstance(v, str) and v.strip():
            return v.strip()
        return None

    # Prefer assistant message model if present (more accurate for actual LLM call)
    for m in msgs:
        if (m.role or "") == "assistant":
            raw = m.raw or {}
            res = _from_val(raw.get("model"))
            if res:
                return res
            mid = raw.get("modelID")
            pid = raw.get("providerID")
            if mid:
                return f"{mid}@{pid}" if pid else str(mid)
    res = _from_val(sess.model)
    if res:
        return res
    for m in msgs:
        raw = m.raw or {}
        res = _from_val(raw.get("model"))
        if res:
            return res
    return "unknown"


def extract_agent(sess: Any, msgs: list[Any]) -> str:
    if sess.agent:
        return str(sess.agent)
    for m in msgs:
        if (m.role or "") == "assistant" and (m.raw or {}).get("agent"):
            return str(m.raw["agent"])
    return "unknown"


def extract_tokens(m: Any, msg_parts: list[Part]) -> dict[str, Any]:
    """Extract token stats from message.raw.tokens (and fallback to usage / step-finish parts)."""
    raw = m.raw or {}
    t = raw.get("tokens")
    source = "message.tokens"
    if not isinstance(t, dict) or not any(
        t.get(k) for k in ("input", "output", "cache", "cache_read", "cache_write", "total")
    ):
        u = raw.get("usage")
        if isinstance(u, dict) and any(
            u.get(k) for k in ("input", "inputTokens", "prompt_tokens", "cache", "cache_read")
        ):
            t = u
            source = "message.usage"
        else:
            # Check step-finish parts as fallback
            for p in reversed(msg_parts):
                if p.type == "step-finish" and isinstance((p.raw or {}).get("tokens"), dict):
                    t = p.raw["tokens"]
                    source = "step-finish"
                    break
            else:
                t = {}
                source = "none"

    cache = t.get("cache")
    if not isinstance(cache, dict):
        cache = {}

    inp = int(t.get("input") or t.get("inputTokens") or t.get("prompt_tokens") or 0)
    out = int(t.get("output") or t.get("outputTokens") or t.get("completion_tokens") or 0)
    reasoning = int(t.get("reasoning") or t.get("reasoningTokens") or 0)
    cache_read = int(cache.get("read") or t.get("cache_read") or t.get("cachedInputTokens") or 0)
    cache_write = int(
        cache.get("write")
        or cache.get("creation")
        or t.get("cache_write")
        or t.get("cache_creation")
        or 0
    )
    total_field = int(t.get("total") or 0)

    ctx_incl_cw = inp + cache_read + cache_write
    ctx_excl_cw = inp + cache_read

    return {
        "source": source,
        "input": inp,
        "output": out,
        "reasoning": reasoning,
        "cache_read": cache_read,
        "cache_write": cache_write,
        "total_field": total_field,
        "ctx": ctx_incl_cw,
        "ctx_excl_cw": ctx_excl_cw,
        "raw_tokens": t if source != "none" else None,
        "cost": float(raw.get("cost") or 0),
        "finish": str(raw.get("finish") or raw.get("rawFinish") or ""),
        "summary_flag": bool(raw.get("summary")),
        "mode": str(raw.get("mode") or ""),
    }


def load_all_parts_by_msg(db: OpenCodeDB, sid: str) -> dict[str, list[Part]]:
    """Load full parts from both part/session_part tables and inline session_message.data.content[], deduplicated."""
    by_msg: dict[str, list[Part]] = defaultdict(list)
    seen_keys: set[tuple] = set()

    def _add(p: Part) -> None:
        if p.type == "tool":
            inp = (p.state or {}).get("input")
            inp_sig = (
                json.dumps(inp, sort_keys=True, ensure_ascii=False)[:200]
                if isinstance(inp, dict)
                else str(inp or "")[:200]
            )
            key = (p.message_id, "tool", p.tool or "", p.call_id or inp_sig)
        else:
            txt_sig = str((p.raw or {}).get("text") or "")[:200]
            key = (p.message_id, p.type, txt_sig)
        if key in seen_keys:
            return
        seen_keys.add(key)
        by_msg[p.message_id].append(p)

    for table in db._part_sources():
        if not _table_exists(db.con, table):
            continue
        for row in db._iter_part_rows(table, sid):
            _add(db._part_from_row(row, sid))

    if _table_exists(db.con, "session_message"):
        for p in db._iter_inline_parts(sid):
            _add(p)

    return by_msg


def get_msg_text_and_reasoning_chars(m: Any, parts: list[Part]) -> tuple[int, int, str]:
    text_chunks: list[str] = []
    reasoning_chars = 0

    if (m.role or "") == "user":
        raw_t = (m.raw or {}).get("text")
        if isinstance(raw_t, str) and raw_t:
            text_chunks.append(raw_t)

    for p in parts:
        if p.type in ("text", "compaction"):
            t = (p.raw or {}).get("text")
            if isinstance(t, str) and t:
                text_chunks.append(t)
        elif p.type == "reasoning":
            t = (p.raw or {}).get("text")
            if isinstance(t, str) and t:
                reasoning_chars += len(t)

    if not text_chunks:
        content = (m.raw or {}).get("content")
        if isinstance(content, list):
            for item in content:
                if isinstance(item, dict) and item.get("type") == "text":
                    t = item.get("text")
                    if isinstance(t, str) and t:
                        text_chunks.append(t)

    merged = "\n".join(text_chunks)
    return len(merged), reasoning_chars, merged


SESSION_CMD_RE = re.compile(
    r"(session\.py|session_audit\.py|local-session|opencode\.db|transcript(?:_full)?\.jsonl|memory-lint)",
    re.IGNORECASE,
)


def classify_read_path(file_path: str) -> str:
    p = (file_path or "").replace("\\", "/")
    pl = p.lower()
    base = os.path.basename(p)

    # 1. skills_refs
    if (
        base == "SKILL.md"
        or pl.endswith("/skill.md")
        or "/skills/" in pl
        and (
            "/references/" in pl
            or "/scripts/" in pl
            or "/assets/" in pl
            or pl.endswith(".md")
        )
    ):
        return "skills_refs"

    # 2. rules_memory
    if (
        base in ("AGENTS.md", "CLAUDE.md", "GEMINI.md", "MEMORY.md")
        or pl.endswith("/workspaces/readme.md")
        or pl.endswith("/.config/opencode/readme.md")
        or ("/tracking/" in pl and pl.endswith(".md"))
        or ("/memory/" in pl and pl.endswith(".md"))
        or ("/.opencode/archive/" in pl and pl.endswith(".md"))
        or "/workspaces/.opencode/" in pl
    ):
        return "rules_memory"

    # 3. session_or_search
    if "transcript.jsonl" in pl or "transcript_full.jsonl" in pl:
        return "session_or_search"

    # 4. code_docs
    return "code_docs"


def classify_tool_call(tc: ToolCall) -> tuple[str, str, str]:
    """Return (bucket, target_label, sub_tag)."""
    tool = (tc.tool or "").lower()
    inp = tc.input or {}

    if tool in ("bash", "shell"):
        cmd = str(inp.get("command") or "").strip()
        is_err = (
            tc.status == "error"
            or (tc.exit_code is not None and tc.exit_code != 0)
            or (tc.error_kind is not None and tc.error_kind != "running")
        )
        if is_err:
            return "shell_err_sandbox", f"shell_err:{cut(cmd, 80)}", "shell_err"
        if SESSION_CMD_RE.search(cmd):
            return "session_or_search", f"session_cmd:{cut(cmd, 80)}", "shell_session_cmd"
        return "shell_ok", f"shell:{cut(cmd, 80)}", "shell_ok"

    if tool == "skill":
        name = str(inp.get("name") or inp.get("skill") or "unknown").strip()
        return "skills_refs", f"skill:{name}", "skill_tool"

    if tool in ("read", "read_file", "view_file"):
        fp = str(inp.get("filePath") or inp.get("path") or inp.get("file") or "").strip()
        b = classify_read_path(fp)
        return b, norm_path(fp) if fp else "read:<unknown>", f"read_{b}"

    if tool in (
        "grep",
        "glob",
        "list",
        "ls",
        "find",
        "codesearch",
        "websearch",
        "webfetch",
        "search",
        "grep_search",
        "find_by_name",
    ):
        pat = str(
            inp.get("pattern")
            or inp.get("query")
            or inp.get("path")
            or inp.get("url")
            or ""
        ).strip()
        return "session_or_search", f"{tool}:{cut(pat, 80)}", f"tool_{tool}"

    # Write / edit / patch / task / todo / question / other -> model_user_overhead
    fp = str(inp.get("filePath") or inp.get("path") or "").strip()
    target = f"{tool}:{norm_path(fp)}" if fp else f"{tool}"
    return "model_user_overhead", target, f"tool_{tool}"


def is_overlapping_read(
    prev_ranges: list[tuple[Optional[int], Optional[int]]],
    cur_offset: Optional[int],
    cur_limit: Optional[int],
) -> bool:
    """Check if (cur_offset, cur_limit) overlaps any previous read range of same file."""
    # None offset/limit means full file (or default start)
    c_start = int(cur_offset) if cur_offset is not None else 0
    c_end = c_start + int(cur_limit) if cur_limit is not None else 10**9
    for p_off, p_lim in prev_ranges:
        p_start = int(p_off) if p_off is not None else 0
        p_end = p_start + int(p_lim) if p_lim is not None else 10**9
        if c_start < p_end and p_start < c_end:
            return True
    return False


def analyze_window(
    db: OpenCodeDB,
    sessions: list[Any],
    label: str,
    start_str: str,
    end_str: str,
) -> dict[str, Any]:
    tiers = ("main", "subagent", "all")

    tier_sess_records: dict[str, list[dict[str, Any]]] = {t: [] for t in tiers}
    tier_buckets: dict[str, dict[str, float]] = {
        t: {b: 0.0 for b in BUCKETS} for t in tiers
    }
    tier_subtags: dict[str, Counter] = {t: Counter() for t in tiers}
    tier_step_deltas: dict[str, list[int]] = {t: [] for t in tiers}
    tier_pos_deltas: dict[str, list[int]] = {t: [] for t in tiers}
    tier_spikes: dict[str, list[dict[str, Any]]] = {t: [] for t in tiers}
    tier_target_stats: dict[str, dict[str, dict[str, Any]]] = {
        t: defaultdict(
            lambda: {
                "target": "",
                "bucket": "",
                "delta_ctx": 0.0,
                "calls": 0,
                "sessions": set(),
                "output_chars": 0,
            }
        )
        for t in tiers
    }
    tier_repeat_stats: dict[str, dict[str, Any]] = {
        t: {
            "total_read_calls": 0,
            "repeat_read_calls": 0,
            "overlap_repeat_calls": 0,
            "paginated_repeat_calls": 0,
            "repeat_read_delta_ctx": 0.0,
            "overlap_repeat_delta_ctx": 0.0,
            "sessions_with_repeat": 0,
            "by_file": defaultdict(
                lambda: {
                    "file": "",
                    "bucket": "",
                    "total_reads": 0,
                    "repeat_reads": 0,
                    "overlap_repeats": 0,
                    "sessions": set(),
                    "repeat_delta_ctx": 0.0,
                }
            ),
        }
        for t in tiers
    }

    # Token schema & provider verification
    token_keys_seen: Counter = Counter()
    cache_keys_seen: Counter = Counter()
    token_sources: Counter = Counter()
    model_token_samples: dict[str, list[dict[str, Any]]] = defaultdict(list)
    tool_name_counts: Counter = Counter()
    agent_counts: dict[str, Counter] = {"main": Counter(), "subagent": Counter()}

    # Model-level stats
    model_stats: dict[str, dict[str, Any]] = defaultdict(
        lambda: {
            "main_sessions": 0,
            "sub_sessions": 0,
            "valid_steps": 0,
            "main_ctx_first": [],
            "all_ctx_first": [],
            "main_ctx_first_excl_cw": [],
            "main_ctx_peak": [],
            "all_ctx_peak": [],
            "sum_ctx": 0,
            "sum_input": 0,
            "sum_cache_read": 0,
            "sum_cache_write": 0,
            "sum_output": 0,
            "sum_reasoning": 0,
            "steps_with_cache_write": 0,
        }
    )

    # Full drilldown candidates for main sessions
    main_drilldowns: list[dict[str, Any]] = []

    for sess in sessions:
        is_main = not bool(sess.parent_id)
        tier = "main" if is_main else "subagent"
        msgs = list(db.iter_messages(sess.id))
        parts_by_msg = load_all_parts_by_msg(db, sess.id)
        model = extract_model(sess, msgs)
        agent = extract_agent(sess, msgs)
        agent_counts[tier][agent] += 1

        user_turns = 0
        total_assistant_msgs = 0
        valid_steps: list[dict[str, Any]] = []

        # Track turns while iterating messages
        cur_turn_idx = -1
        turns_info: list[dict[str, Any]] = []

        # Precompute per-message info
        msg_infos: list[dict[str, Any]] = []
        for idx, m in enumerate(msgs):
            role = (m.role or "").lower()
            mparts = parts_by_msg.get(m.id, [])
            text_chars, reasoning_chars, text_str = get_msg_text_and_reasoning_chars(m, mparts)
            has_explicit_compact = any(p.type == "compaction" for p in mparts) or bool(
                (m.raw or {}).get("summary")
            ) or ((m.raw or {}).get("mode") == "compaction")

            tool_calls: list[ToolCall] = []
            for p in mparts:
                if p.type == "tool":
                    tc = OpenCodeDB._tool_call(p)
                    if tc is not None:
                        tool_calls.append(tc)
                        tool_name_counts[(tc.tool or "").lower()] += 1

            if role == "user":
                user_turns += 1
                cur_turn_idx += 1
                turns_info.append(
                    {
                        "turn_idx": cur_turn_idx,
                        "user_msg_id": m.id,
                        "user_snippet": cut(text_str, 100),
                        "user_chars": text_chars,
                        "step_count": 0,
                        "ctx_start": None,
                        "ctx_end": None,
                        "ctx_peak": 0,
                        "turn_delta_pos": 0,
                        "compact_in_turn": 0,
                        "tools": Counter(),
                    }
                )

            tok = None
            if role == "assistant":
                total_assistant_msgs += 1
                tok = extract_tokens(m, mparts)
                token_sources[tok["source"]] += 1
                if tok["raw_tokens"]:
                    for k in tok["raw_tokens"].keys():
                        token_keys_seen[k] += 1
                    c_dict = tok["raw_tokens"].get("cache")
                    if isinstance(c_dict, dict):
                        for k in c_dict.keys():
                            cache_keys_seen[k] += 1

            info = {
                "msg_idx": idx,
                "msg_id": m.id,
                "role": role,
                "turn_idx": cur_turn_idx,
                "time_created": m.time_created,
                "text_chars": text_chars,
                "reasoning_chars": reasoning_chars,
                "text_str": text_str,
                "has_explicit_compact": has_explicit_compact,
                "tool_calls": tool_calls,
                "tok": tok,
            }
            msg_infos.append(info)

            if role == "assistant" and tok and tok["ctx"] > 0:
                valid_steps.append(info)
                if cur_turn_idx >= 0:
                    ti = turns_info[cur_turn_idx]
                    ti["step_count"] += 1
                    if ti["ctx_start"] is None:
                        ti["ctx_start"] = tok["ctx"]
                    ti["ctx_end"] = tok["ctx"]
                    ti["ctx_peak"] = max(ti["ctx_peak"], tok["ctx"])
                    for tc in tool_calls:
                        ti["tools"][(tc.tool or "").lower()] += 1

        # Record sample token progression per model (up to 1 session, first 3 valid steps)
        if valid_steps and len(model_token_samples[model]) < 3:
            if not any(x["session_id"] == sess.id for x in model_token_samples[model]):
                for s_i, vs in enumerate(valid_steps[:3]):
                    model_token_samples[model].append(
                        {
                            "session_id": sess.id,
                            "step_idx": s_i,
                            "raw_tokens": vs["tok"]["raw_tokens"],
                            "ctx": vs["tok"]["ctx"],
                            "ctx_excl_cw": vs["tok"]["ctx_excl_cw"],
                        }
                    )

        # Session-level metrics
        n_valid = len(valid_steps)
        if n_valid == 0:
            rec = {
                "id": sess.id,
                "title": sess.title or "(untitled)",
                "directory": sess.directory,
                "is_main": is_main,
                "model": model,
                "agent": agent,
                "created": fmt_ts(sess.time_created),
                "updated": fmt_ts(sess.time_updated),
                "day": fmt_day(sess.time_updated),
                "user_turns": user_turns,
                "total_assistant_msgs": total_assistant_msgs,
                "valid_steps": 0,
            }
            tier_sess_records[tier].append(rec)
            tier_sess_records["all"].append(rec)
            continue

        ctx_first = valid_steps[0]["tok"]["ctx"]
        ctx_first_excl_cw = valid_steps[0]["tok"]["ctx_excl_cw"]
        ctx_peak = max(vs["tok"]["ctx"] for vs in valid_steps)
        ctx_last = valid_steps[-1]["tok"]["ctx"]

        sum_ctx = sum(vs["tok"]["ctx"] for vs in valid_steps)
        sum_ctx_excl_step0 = sum(vs["tok"]["ctx"] for vs in valid_steps[1:])
        sum_inp = sum(vs["tok"]["input"] for vs in valid_steps)
        sum_cr = sum(vs["tok"]["cache_read"] for vs in valid_steps)
        sum_cr_excl_step0 = sum(vs["tok"]["cache_read"] for vs in valid_steps[1:])
        sum_cw = sum(vs["tok"]["cache_write"] for vs in valid_steps)
        sum_out = sum(vs["tok"]["output"] for vs in valid_steps)
        sum_reas = sum(vs["tok"]["reasoning"] for vs in valid_steps)
        steps_with_cw = sum(1 for vs in valid_steps if vs["tok"]["cache_write"] > 0)

        # Update model_stats
        ms = model_stats[model]
        if is_main:
            ms["main_sessions"] += 1
            ms["main_ctx_first"].append(ctx_first)
            ms["main_ctx_first_excl_cw"].append(ctx_first_excl_cw)
            ms["main_ctx_peak"].append(ctx_peak)
        else:
            ms["sub_sessions"] += 1
        ms["valid_steps"] += n_valid
        ms["all_ctx_first"].append(ctx_first)
        ms["all_ctx_peak"].append(ctx_peak)
        ms["sum_ctx"] += sum_ctx
        ms["sum_input"] += sum_inp
        ms["sum_cache_read"] += sum_cr
        ms["sum_cache_write"] += sum_cw
        ms["sum_output"] += sum_out
        ms["sum_reasoning"] += sum_reas
        ms["steps_with_cache_write"] += steps_with_cw

        # Walk transitions prev_step -> curr_step
        ctx_net_gain_total = 0
        explicit_compacts = 0
        implicit_compacts = 0
        union_compacts = 0
        sess_buckets = {b: 0.0 for b in BUCKETS}
        sess_spikes: list[dict[str, Any]] = []

        # Track file reads within session for repeat detection
        file_read_history: dict[str, list[tuple[Optional[int], Optional[int]]]] = defaultdict(list)
        sess_had_repeat = False

        # Count reads in the very last valid step too for read counts (no subsequent delta)
        # Actually, to avoid double counting, process reads during transitions [0..n_valid-2]
        # and handle last step's reads separately for call counts only.

        for s_idx in range(1, n_valid):
            prev_vs = valid_steps[s_idx - 1]
            curr_vs = valid_steps[s_idx]
            prev_ctx = prev_vs["tok"]["ctx"]
            curr_ctx = curr_vs["tok"]["ctx"]
            delta = curr_ctx - prev_ctx

            # Check messages in [prev_vs.msg_idx, curr_vs.msg_idx)
            inter_msgs = msg_infos[prev_vs["msg_idx"] : curr_vs["msg_idx"]]
            has_exp = any(im["has_explicit_compact"] for im in inter_msgs) or curr_vs["has_explicit_compact"]
            has_imp = delta < -10_000
            if has_exp:
                explicit_compacts += 1
            if has_imp:
                implicit_compacts += 1
            if has_exp or has_imp:
                union_compacts += 1
                if curr_vs["turn_idx"] >= 0:
                    turns_info[curr_vs["turn_idx"]]["compact_in_turn"] += 1

            for t in (tier, "all"):
                tier_step_deltas[t].append(delta)

            # Collect tool calls & text/reasoning in inter_msgs
            step_items: list[dict[str, Any]] = []
            overhead_chars = 0
            user_snippet = ""

            for im in inter_msgs:
                if im["role"] == "user":
                    overhead_chars += im["text_chars"]
                    if im["text_str"]:
                        user_snippet = cut(im["text_str"], 100)
                else:
                    overhead_chars += im["text_chars"] + im["reasoning_chars"]
                    for tc in im["tool_calls"]:
                        bucket, target, sub_tag = classify_tool_call(tc)
                        out_len = len(tc.output or "")
                        inp_len = len(json.dumps(tc.input or {}, ensure_ascii=False))
                        weight = max(100, out_len + inp_len)

                        is_read = (tc.tool or "").lower() in ("read", "read_file", "view_file")
                        is_repeat = False
                        is_overlap = False
                        if is_read and target and not target.startswith("read:<"):
                            cur_off = (tc.input or {}).get("offset")
                            cur_lim = (tc.input or {}).get("limit")
                            prev_ranges = file_read_history[target]
                            if prev_ranges:
                                is_repeat = True
                                sess_had_repeat = True
                                is_overlap = is_overlapping_read(prev_ranges, cur_off, cur_lim)
                            prev_ranges.append((cur_off, cur_lim))

                            for t in (tier, "all"):
                                rs = tier_repeat_stats[t]
                                rs["total_read_calls"] += 1
                                bf = rs["by_file"][target]
                                bf["file"] = target
                                bf["bucket"] = bucket
                                bf["total_reads"] += 1
                                bf["sessions"].add(sess.id)
                                if is_repeat:
                                    rs["repeat_read_calls"] += 1
                                    bf["repeat_reads"] += 1
                                    if is_overlap:
                                        rs["overlap_repeat_calls"] += 1
                                        bf["overlap_repeats"] += 1
                                    else:
                                        rs["paginated_repeat_calls"] += 1

                        step_items.append(
                            {
                                "bucket": bucket,
                                "target": target,
                                "sub_tag": sub_tag,
                                "tool": (tc.tool or "").lower(),
                                "weight": weight,
                                "out_chars": out_len,
                                "is_read": is_read,
                                "is_skill": (tc.tool or "").lower() == "skill",
                                "is_repeat": is_repeat,
                                "is_overlap": is_overlap,
                            }
                        )

            if delta > 0:
                ctx_net_gain_total += delta
                if curr_vs["turn_idx"] >= 0:
                    turns_info[curr_vs["turn_idx"]]["turn_delta_pos"] += delta

                for t in (tier, "all"):
                    tier_pos_deltas[t].append(delta)

                if overhead_chars > 0 or not step_items:
                    step_items.append(
                        {
                            "bucket": "model_user_overhead",
                            "target": "overhead:text_reasoning_user",
                            "sub_tag": "text_reasoning_user",
                            "tool": "_overhead",
                            "weight": max(1, overhead_chars),
                            "out_chars": overhead_chars,
                            "is_read": False,
                            "is_skill": False,
                            "is_repeat": False,
                            "is_overlap": False,
                        }
                    )

                total_w = sum(it["weight"] for it in step_items)
                step_bucket_alloc: dict[str, float] = defaultdict(float)

                for it in step_items:
                    alloc = delta * (it["weight"] / total_w)
                    b = it["bucket"]
                    sess_buckets[b] += alloc
                    step_bucket_alloc[b] += alloc

                    for t in (tier, "all"):
                        tier_buckets[t][b] += alloc
                        tier_subtags[t][it["sub_tag"]] += alloc

                        if it["is_read"] or it["is_skill"]:
                            ts = tier_target_stats[t][it["target"]]
                            ts["target"] = it["target"]
                            ts["bucket"] = b
                            ts["delta_ctx"] += alloc
                            ts["calls"] += 1
                            ts["sessions"].add(sess.id)
                            ts["output_chars"] += it["out_chars"]

                        if it["is_read"] and it["is_repeat"]:
                            rs = tier_repeat_stats[t]
                            rs["repeat_read_delta_ctx"] += alloc
                            rs["by_file"][it["target"]]["repeat_delta_ctx"] += alloc
                            if it["is_overlap"]:
                                rs["overlap_repeat_delta_ctx"] += alloc

                # Record spike if >= 5000 (also keep top candidates per session)
                if delta >= 5_000:
                    primary_bucket = max(step_bucket_alloc.items(), key=lambda kv: kv[1])[0]
                    tool_summaries = [
                        {
                            "tool": it["tool"],
                            "bucket": it["bucket"],
                            "target": it["target"],
                            "out_chars": it["out_chars"],
                            "alloc_delta": round(delta * (it["weight"] / total_w), 1),
                            "is_repeat": it["is_repeat"],
                        }
                        for it in step_items
                        if it["tool"] != "_overhead"
                    ]
                    tool_summaries.sort(key=lambda x: -x["alloc_delta"])
                    spike_rec = {
                        "session_id": sess.id,
                        "title": cut(sess.title or "(untitled)", 60),
                        "is_main": is_main,
                        "day": fmt_day(curr_vs["time_created"]),
                        "turn_idx": curr_vs["turn_idx"],
                        "step_idx": s_idx,
                        "msg_id": curr_vs["msg_id"],
                        "prev_ctx": prev_ctx,
                        "curr_ctx": curr_ctx,
                        "delta_ctx": delta,
                        "primary_bucket": primary_bucket,
                        "bucket_alloc": {k: round(v, 1) for k, v in step_bucket_alloc.items()},
                        "tools": tool_summaries[:5],
                        "user_snippet": user_snippet,
                    }
                    sess_spikes.append(spike_rec)
                    for t in (tier, "all"):
                        tier_spikes[t].append(spike_rec)

        # Also count reads in the final valid step for repeat call totals (delta=0)
        last_vs = valid_steps[-1]
        for tc in last_vs["tool_calls"]:
            if (tc.tool or "").lower() in ("read", "read_file", "view_file"):
                bucket, target, _ = classify_tool_call(tc)
                if target and not target.startswith("read:<"):
                    cur_off = (tc.input or {}).get("offset")
                    cur_lim = (tc.input or {}).get("limit")
                    prev_ranges = file_read_history[target]
                    is_repeat = bool(prev_ranges)
                    is_overlap = is_overlapping_read(prev_ranges, cur_off, cur_lim) if is_repeat else False
                    if is_repeat:
                        sess_had_repeat = True
                    prev_ranges.append((cur_off, cur_lim))
                    for t in (tier, "all"):
                        rs = tier_repeat_stats[t]
                        rs["total_read_calls"] += 1
                        bf = rs["by_file"][target]
                        bf["file"] = target
                        bf["bucket"] = bucket
                        bf["total_reads"] += 1
                        bf["sessions"].add(sess.id)
                        if is_repeat:
                            rs["repeat_read_calls"] += 1
                            bf["repeat_reads"] += 1
                            if is_overlap:
                                rs["overlap_repeat_calls"] += 1
                                bf["overlap_repeats"] += 1
                            else:
                                rs["paginated_repeat_calls"] += 1

        if sess_had_repeat:
            for t in (tier, "all"):
                tier_repeat_stats[t]["sessions_with_repeat"] += 1

        gain_per_turn = ctx_net_gain_total / max(1, user_turns)
        gain_per_step = ctx_net_gain_total / max(1, n_valid - 1) if n_valid >= 2 else 0.0

        rec = {
            "id": sess.id,
            "title": sess.title or "(untitled)",
            "directory": sess.directory,
            "is_main": is_main,
            "model": model,
            "agent": agent,
            "created": fmt_ts(sess.time_created),
            "updated": fmt_ts(sess.time_updated),
            "day": fmt_day(sess.time_updated),
            "user_turns": user_turns,
            "total_assistant_msgs": total_assistant_msgs,
            "valid_steps": n_valid,
            "ctx_first": ctx_first,
            "ctx_first_excl_cw": ctx_first_excl_cw,
            "ctx_peak": ctx_peak,
            "ctx_last": ctx_last,
            "ctx_net_gain_total": ctx_net_gain_total,
            "gain_per_turn": round(gain_per_turn, 1),
            "gain_per_step": round(gain_per_step, 1),
            "explicit_compacts": explicit_compacts,
            "implicit_compacts": implicit_compacts,
            "union_compacts": union_compacts,
            "sum_ctx": sum_ctx,
            "sum_ctx_excl_step0": sum_ctx_excl_step0,
            "sum_input": sum_inp,
            "sum_cache_read": sum_cr,
            "sum_cache_read_excl_step0": sum_cr_excl_step0,
            "sum_cache_write": sum_cw,
            "sum_output": sum_out,
            "sum_reasoning": sum_reas,
            "steps_with_cw": steps_with_cw,
        }
        tier_sess_records[tier].append(rec)
        tier_sess_records["all"].append(rec)

        if is_main:
            sess_spikes.sort(key=lambda x: -x["delta_ctx"])
            main_drilldowns.append(
                {
                    "meta": rec,
                    "buckets": {k: round(v, 1) for k, v in sess_buckets.items()},
                    "turns": [
                        {
                            "turn_idx": ti["turn_idx"],
                            "user_snippet": ti["user_snippet"],
                            "step_count": ti["step_count"],
                            "ctx_start": ti["ctx_start"],
                            "ctx_end": ti["ctx_end"],
                            "ctx_peak": ti["ctx_peak"],
                            "turn_delta_pos": ti["turn_delta_pos"],
                            "compact_in_turn": ti["compact_in_turn"],
                            "top_tools": ti["tools"].most_common(4),
                        }
                        for ti in turns_info
                    ],
                    "top_spikes": sess_spikes[:8],
                }
            )

    # Summarize per tier
    tier_summary: dict[str, Any] = {}
    for t in tiers:
        all_recs = tier_sess_records[t]
        valid_recs = [r for r in all_recs if r["valid_steps"] > 0]
        n_total = len(all_recs)
        n_valid_sess = len(valid_recs)
        tot_valid_steps = sum(r["valid_steps"] for r in valid_recs)
        tot_asst_msgs = sum(r["total_assistant_msgs"] for r in all_recs)
        tot_turns = sum(r["user_turns"] for r in valid_recs)
        tot_net_gain = sum(r["ctx_net_gain_total"] for r in valid_recs)
        tot_transitions = len(tier_step_deltas[t])
        tot_pos_transitions = len(tier_pos_deltas[t])

        tot_sum_ctx = sum(r["sum_ctx"] for r in valid_recs)
        tot_sum_ctx_ex0 = sum(r["sum_ctx_excl_step0"] for r in valid_recs)
        tot_sum_inp = sum(r["sum_input"] for r in valid_recs)
        tot_sum_cr = sum(r["sum_cache_read"] for r in valid_recs)
        tot_sum_cr_ex0 = sum(r["sum_cache_read_excl_step0"] for r in valid_recs)
        tot_sum_cw = sum(r["sum_cache_write"] for r in valid_recs)
        tot_sum_out = sum(r["sum_output"] for r in valid_recs)
        tot_sum_reas = sum(r["sum_reasoning"] for r in valid_recs)

        hw = {}
        for th in THRESHOLDS:
            cnt = sum(1 for r in valid_recs if r["ctx_peak"] >= th)
            hw[f">={th // 1000}k"] = {"count": cnt, "pct": pct(cnt, n_valid_sess)}

        pos_d = tier_pos_deltas[t]
        sum_pos_d = sum(pos_d)
        spike_stats = {}
        for th in (5_000, 10_000, 20_000):
            matched = [d for d in pos_d if d >= th]
            spike_stats[f">={th // 1000}k"] = {
                "count": len(matched),
                "pct_of_all_transitions": pct(len(matched), tot_transitions),
                "pct_of_pos_transitions": pct(len(matched), tot_pos_transitions),
                "sum_delta": sum(matched),
                "pct_of_total_pos_delta": pct(sum(matched), sum_pos_d),
            }

        b_total = sum(tier_buckets[t].values())
        bucket_summary = {
            b: {
                "delta_ctx": round(tier_buckets[t][b], 1),
                "pct": pct(tier_buckets[t][b], b_total),
            }
            for b in BUCKETS
        }

        # Top 15 spikes
        top_spikes = sorted(tier_spikes[t], key=lambda x: -x["delta_ctx"])[:15]

        # Top 15 targets (files/skills)
        targets_list = []
        for ts in tier_target_stats[t].values():
            targets_list.append(
                {
                    "target": ts["target"],
                    "bucket": ts["bucket"],
                    "delta_ctx": round(ts["delta_ctx"], 1),
                    "pct_of_total_pos_delta": pct(ts["delta_ctx"], b_total),
                    "calls": ts["calls"],
                    "sessions": len(ts["sessions"]),
                    "avg_delta_per_call": round(ts["delta_ctx"] / max(1, ts["calls"]), 1),
                    "output_chars": ts["output_chars"],
                }
            )
        targets_list.sort(key=lambda x: -x["delta_ctx"])

        # Repeat read summary
        rs = tier_repeat_stats[t]
        rep_files = []
        for bf in rs["by_file"].values():
            if bf["repeat_reads"] > 0:
                rep_files.append(
                    {
                        "file": bf["file"],
                        "bucket": bf["bucket"],
                        "total_reads": bf["total_reads"],
                        "repeat_reads": bf["repeat_reads"],
                        "overlap_repeats": bf["overlap_repeats"],
                        "sessions": len(bf["sessions"]),
                        "repeat_delta_ctx": round(bf["repeat_delta_ctx"], 1),
                    }
                )
        rep_files.sort(key=lambda x: (-x["repeat_delta_ctx"], -x["repeat_reads"]))

        tier_summary[t] = {
            "sessions_total": n_total,
            "sessions_with_valid_steps": n_valid_sess,
            "user_turns_total": tot_turns,
            "assistant_msgs_total": tot_asst_msgs,
            "valid_steps_total": tot_valid_steps,
            "transitions_total": tot_transitions,
            "pos_transitions_total": tot_pos_transitions,
            "ctx_first": qstats([r["ctx_first"] for r in valid_recs]),
            "ctx_first_excl_cw": qstats([r["ctx_first_excl_cw"] for r in valid_recs]),
            "ctx_peak": qstats([r["ctx_peak"] for r in valid_recs]),
            "ctx_net_gain_total_sum": tot_net_gain,
            "ctx_net_gain_per_session": qstats([r["ctx_net_gain_total"] for r in valid_recs]),
            "gain_per_turn_corpus": round(tot_net_gain / max(1, tot_turns), 1),
            "gain_per_turn_session": qstats([r["gain_per_turn"] for r in valid_recs]),
            "gain_per_step_corpus": round(tot_net_gain / max(1, tot_transitions), 1),
            "gain_per_pos_step_corpus": round(tot_net_gain / max(1, tot_pos_transitions), 1),
            "gain_per_step_session": qstats(
                [r["gain_per_step"] for r in valid_recs if r["valid_steps"] >= 2]
            ),
            "compacts_explicit": sum(r["explicit_compacts"] for r in valid_recs),
            "compacts_implicit_drop10k": sum(r["implicit_compacts"] for r in valid_recs),
            "compacts_union": sum(r["union_compacts"] for r in valid_recs),
            "sessions_with_compact": sum(1 for r in valid_recs if r["union_compacts"] > 0),
            "high_watermark": hw,
            "tokens_corpus": {
                "sum_ctx": tot_sum_ctx,
                "sum_input": tot_sum_inp,
                "sum_cache_read": tot_sum_cr,
                "sum_cache_write": tot_sum_cw,
                "sum_output": tot_sum_out,
                "sum_reasoning": tot_sum_reas,
                "cache_hit_rate_all_pct": pct(tot_sum_cr, tot_sum_ctx),
                "cache_hit_rate_excl_step0_pct": pct(tot_sum_cr_ex0, tot_sum_ctx_ex0),
                "cache_hit_rate_vs_inp_plus_cr_pct": pct(tot_sum_cr, tot_sum_inp + tot_sum_cr),
                "cache_write_share_of_ctx_pct": pct(tot_sum_cw, tot_sum_ctx),
                "output_mean_per_step": round(tot_sum_out / max(1, tot_valid_steps), 1),
                "output_share_of_ctx_plus_out_pct": pct(tot_sum_out, tot_sum_ctx + tot_sum_out),
                "reasoning_mean_per_step": round(tot_sum_reas / max(1, tot_valid_steps), 1),
            },
            "buckets": bucket_summary,
            "subtags_delta_ctx": {k: round(v, 1) for k, v in tier_subtags[t].most_common(25)},
            "spike_stats": spike_stats,
            "top_15_spikes": top_spikes,
            "top_15_targets": targets_list[:15],
            "repeat_reads": {
                "total_read_calls": rs["total_read_calls"],
                "repeat_read_calls": rs["repeat_read_calls"],
                "repeat_read_call_pct": pct(rs["repeat_read_calls"], rs["total_read_calls"]),
                "overlap_repeat_calls": rs["overlap_repeat_calls"],
                "paginated_repeat_calls": rs["paginated_repeat_calls"],
                "sessions_with_repeat": rs["sessions_with_repeat"],
                "sessions_with_repeat_pct": pct(rs["sessions_with_repeat"], n_valid_sess),
                "repeat_read_delta_ctx": round(rs["repeat_read_delta_ctx"], 1),
                "repeat_read_delta_pct_of_total_pos": pct(rs["repeat_read_delta_ctx"], b_total),
                "overlap_repeat_delta_ctx": round(rs["overlap_repeat_delta_ctx"], 1),
                "top_15_repeat_files": rep_files[:15],
            },
        }

    # Model breakdown
    model_summary = []
    for m_name, ms in model_stats.items():
        model_summary.append(
            {
                "model": m_name,
                "main_sessions": ms["main_sessions"],
                "sub_sessions": ms["sub_sessions"],
                "valid_steps": ms["valid_steps"],
                "steps_with_cache_write": ms["steps_with_cache_write"],
                "main_ctx_first": qstats(ms["main_ctx_first"]),
                "all_ctx_first": qstats(ms["all_ctx_first"]),
                "main_ctx_first_excl_cw": qstats(ms["main_ctx_first_excl_cw"]),
                "main_ctx_peak": qstats(ms["main_ctx_peak"]),
                "cache_hit_rate_pct": pct(ms["sum_cache_read"], ms["sum_ctx"]),
                "cache_write_share_pct": pct(ms["sum_cache_write"], ms["sum_ctx"]),
                "output_mean_per_step": round(ms["sum_output"] / max(1, ms["valid_steps"]), 1),
            }
        )
    model_summary.sort(key=lambda x: -(x["main_sessions"] + x["sub_sessions"]))

    # Select top main drilldowns (union of top 6 by peak, top 4 by net gain, top 4 by gain_per_turn with >=3 turns)
    selected_ids: list[str] = []
    by_peak = sorted(main_drilldowns, key=lambda d: -d["meta"]["ctx_peak"])
    by_gain = sorted(main_drilldowns, key=lambda d: -d["meta"]["ctx_net_gain_total"])
    by_rate = sorted(
        [d for d in main_drilldowns if d["meta"]["user_turns"] >= 3 and d["meta"]["valid_steps"] >= 5],
        key=lambda d: -d["meta"]["gain_per_turn"],
    )
    for pool, k in ((by_peak, 6), (by_gain, 4), (by_rate, 4)):
        for d in pool[:k]:
            sid = d["meta"]["id"]
            if sid not in selected_ids:
                selected_ids.append(sid)

    drill_map = {d["meta"]["id"]: d for d in main_drilldowns}
    selected_drilldowns = [drill_map[sid] for sid in selected_ids]

    return {
        "window_label": label,
        "start_date": start_str,
        "end_date": end_str,
        "tier_summary": tier_summary,
        "model_summary": model_summary,
        "agent_counts": {k: dict(v.most_common(15)) for k, v in agent_counts.items()},
        "tool_name_counts": dict(tool_name_counts.most_common(30)),
        "token_schema_check": {
            "token_sources": dict(token_sources),
            "token_keys_seen": dict(token_keys_seen),
            "cache_keys_seen": dict(cache_keys_seen),
            "model_token_samples": dict(model_token_samples),
        },
        "top_main_drilldowns": selected_drilldowns,
    }


def main() -> int:
    t0 = time.monotonic()
    start_wall = datetime.now().strftime("%Y-%m-%d %H:%M:%S")
    print(f"[START] ctx-audit-s3.py at {start_wall}", flush=True)
    exit_code = 0
    try:
        os.makedirs(os.path.dirname(OUT_JSON), exist_ok=True)
        if not os.path.exists(DB_PATH):
            result = {
                "error": f"opencode.db not found at {DB_PATH}",
                "db_exists": False,
            }
            with open(OUT_JSON, "w", encoding="utf-8") as f:
                json.dump(result, f, ensure_ascii=False, indent=2)
            print(f"[ERROR] {result['error']}", file=sys.stderr)
            exit_code = 2
            return exit_code

        db_size = os.path.getsize(DB_PATH)
        with OpenCodeDB(DB_PATH) as db:
            all_sessions = list(db.iter_sessions())
            all_updated = [s.time_updated for s in all_sessions if s.time_updated]
            all_created = [s.time_created for s in all_sessions if s.time_created]

            daily_counts: Counter = Counter()
            daily_main_counts: Counter = Counter()
            for s in all_sessions:
                d = fmt_day(s.time_updated)
                if d:
                    daily_counts[d] += 1
                    if not s.parent_id:
                        daily_main_counts[d] += 1

            sorted_days = sorted(daily_counts.keys())
            recent_30_days = [
                {
                    "day": d,
                    "all_sessions": daily_counts[d],
                    "main_sessions": daily_main_counts[d],
                }
                for d in sorted_days[-30:]
            ]

            since_ms = parse_day_ms(WINDOW_START_STR, end_of_day=False)
            until_ms = parse_day_ms(WINDOW_END_STR, end_of_day=True)
            primary_sessions = [
                s for s in all_sessions if since_ms <= (s.time_updated or 0) <= until_ms
            ]
            created_before_window = sum(
                1 for s in primary_sessions if (s.time_created or 0) < since_ms
            )

            print(
                f"[INFO] DB total sessions={len(all_sessions)}, "
                f"range={fmt_day(min(all_updated)) if all_updated else 'none'}.."
                f"{fmt_day(max(all_updated)) if all_updated else 'none'}, "
                f"primary window ({WINDOW_START_STR}..{WINDOW_END_STR}) sessions={len(primary_sessions)}",
                flush=True,
            )

            primary_report = analyze_window(
                db, primary_sessions, "primary_14d", WINDOW_START_STR, WINDOW_END_STR
            )

            # Fallback / supplement: if primary window has < 10 sessions or latest DB date < WINDOW_END_STR - 2d
            fallback_report = None
            if len(primary_sessions) < 10 and sorted_days:
                active_14 = sorted_days[-14:]
                active_set = set(active_14)
                fb_sessions = [
                    s for s in all_sessions if fmt_day(s.time_updated) in active_set
                ]
                print(
                    f"[INFO] Computing fallback latest_14_active_days "
                    f"({active_14[0]}..{active_14[-1]}, sessions={len(fb_sessions)})",
                    flush=True,
                )
                fallback_report = analyze_window(
                    db, fb_sessions, "latest_14_active_days", active_14[0], active_14[-1]
                )

            result = {
                "meta": {
                    "generated_at": datetime.now().strftime("%Y-%m-%d %H:%M:%S"),
                    "db_path": DB_PATH,
                    "db_size_bytes": db_size,
                    "layout": {
                        "sessions_table": db.layout.sessions_table,
                        "messages_table": db.layout.messages_table,
                        "parts_table": db.layout.parts_table,
                        "session_message_parts": db.layout.session_message_parts,
                        "counts": db.layout.counts,
                    },
                    "parse_errors": db.parse_errors,
                    "db_total_sessions": len(all_sessions),
                    "db_min_created": fmt_ts(min(all_created)) if all_created else "",
                    "db_max_created": fmt_ts(max(all_created)) if all_created else "",
                    "db_min_updated": fmt_ts(min(all_updated)) if all_updated else "",
                    "db_max_updated": fmt_ts(max(all_updated)) if all_updated else "",
                    "primary_window_created_before_start": created_before_window,
                    "recent_30_active_days": recent_30_days,
                },
                "primary": primary_report,
                "fallback_latest_14_active_days": fallback_report,
            }

            with open(OUT_JSON, "w", encoding="utf-8") as f:
                json.dump(result, f, ensure_ascii=False, indent=2)

            print(
                f"[OK] Wrote {OUT_JSON} ({os.path.getsize(OUT_JSON):,} bytes)",
                flush=True,
            )
    except Exception as exc:
        import traceback

        traceback.print_exc()
        exit_code = 1
    finally:
        elapsed = time.monotonic() - t0
        end_wall = datetime.now().strftime("%Y-%m-%d %H:%M:%S")
        print(
            f"[END] ctx-audit-s3.py at {end_wall} elapsed={elapsed:.2f}s exit_code={exit_code}",
            flush=True,
        )
    return exit_code


if __name__ == "__main__":
    sys.exit(main())
