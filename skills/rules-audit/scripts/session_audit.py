#!/usr/bin/env python3
"""session_audit: read-only session efficiency & context-window (ctx) audit.

Aggregates step/friction metrics and ctx/Δctx/7-bucket/compact metrics across
both OpenCode (`opencode.db`) and Antigravity CLI (`agy` `transcript.jsonl`),
strictly read-only. Method and thresholds live in
`skills/rules-audit/references/audit/README.md`.
"""

import argparse
import json
import os
import re
import sys
from collections import Counter, defaultdict
from datetime import datetime, timedelta

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if SCRIPT_DIR not in sys.path:
    sys.path.insert(0, SCRIPT_DIR)

LIB_DIR = os.path.abspath(os.path.join(SCRIPT_DIR, "..", "..", "..", "lib"))
if LIB_DIR not in sys.path:
    sys.path.insert(0, LIB_DIR)

import _agy_reader as agy  # noqa: E402
from opencode_db import DB as OpenCodeDB  # noqa: E402

DB_PATH = os.environ.get("OPENCODE_DB", os.path.expanduser("~/.local/share/opencode/opencode.db"))

AGY_READ_TOOLS = {"read_file", "view_file", "view_file_outline", "view_code_item", "list_dir", "find_by_name", "grep_search", "glob", "grep", "read_document"}
AGY_EDIT_TOOLS = {"edit_file", "write_file", "replace_file_content", "multi_replace_file_content", "write_to_file"}
AGY_SHELL_TOOLS = {"run_command", "bash", "execute_command", "command_status", "send_command_input"}
AGY_SEARCH_TOOLS = {"search_web", "read_url_content", "web_fetch", "fetch_url"}
SESSION_CMD_RE = re.compile(
    r"(session\.py|session_audit\.py|agy_session\.py|local-session|opencode\.db|transcript(?:_full)?\.jsonl|memory-lint)",
    re.IGNORECASE,
)


def fmt_time(ms):
    try:
        return datetime.fromtimestamp(int(ms) / 1000).strftime("%Y-%m-%d %H:%M")
    except Exception:
        return "—"


def fmt_date(ms):
    try:
        return datetime.fromtimestamp(int(ms) / 1000).strftime("%Y-%m-%d")
    except Exception:
        return ""


def parse_day(value, end_of_day=False):
    try:
        dt = datetime.strptime(value, "%Y-%m-%d")
    except ValueError:
        die(f"日期格式应为 YYYY-MM-DD：{value}", 2)
    if end_of_day:
        dt += timedelta(days=1)
        return int(dt.timestamp() * 1000) - 1
    return int(dt.timestamp() * 1000)


def cut(s, n):
    return agy.cut(s or "", n)


def cell(s, n):
    """One markdown table cell: collapse whitespace and escape pipes."""
    return cut((s or "").replace("|", "\\|"), n)


def die(msg, code=1):
    print(msg, file=sys.stderr)
    sys.exit(code)


def open_db():
    if not os.path.exists(DB_PATH):
        die(f"找不到 opencode.db：{DB_PATH}", 2)
    try:
        return OpenCodeDB(DB_PATH)
    except Exception as exc:  # noqa: BLE001 - 只读入口，给出可操作错误
        die(f"打开 opencode.db 失败：{exc}", 2)


def part_text(p):
    if p.type not in ("text", "compaction"):
        return ""
    text = getattr(p, "text", None)
    if isinstance(text, str):
        return text
    raw = getattr(p, "raw", None) or {}
    text = raw.get("text")
    return text if isinstance(text, str) else ""


def message_text(m, parts):
    raw = getattr(m, "raw", None) or {}
    if (m.role or "") == "user":
        text = raw.get("text")
        if isinstance(text, str) and text:
            return text
    texts = [part_text(p) for p in parts]
    texts = [t for t in texts if t]
    if texts:
        return "\n".join(texts)
    content = raw.get("content")
    if isinstance(content, list):
        texts = [
            item.get("text") or ""
            for item in content
            if isinstance(item, dict) and item.get("type") == "text"
        ]
        return "\n".join(t for t in texts if t)
    return ""


CORRECTION_RE = re.compile(
    r"(不对[，。,.!！\s]|说错了|理解错了|你错了|(?<!出)错了[，。,.!！\s]|不是这样|重来|重新做|撤销|发错|漏了|没解决|还是不行|改错|修错)"
)

POP_LABELS = {
    "main": "主会话",
    "subagent_doc_write": "子 Agent（doc-write）",
    "subagent_other": "子 Agent（其他）",
}

TASK_CATEGORIES = [
    ("rules-skill", "规则/skill/会话", ("规则", "skill", "agents", "claude", "rules-audit", "write-doc", "会话", "审计", "复盘", "memory")),
    ("docs", "文档/台账", ("文档", "台账", "记录", "site_records", "site_infos", "收口", "迁移", "整理", "readme")),
    ("release-deploy", "发版/部署/升级", ("nacos", "升级", "发版", "发布", "补丁", "patch", "镜像", "安装", "部署", "刷机", "firmware", "tmpfs", "端口")),
    ("troubleshoot", "排障/验证", ("异常", "排查", "报错", "失败", "回执", "修复", "定位", "验证", "卡死", "退出", "占用", "慢")),
    ("code-review", "代码/审核", ("审核", "review", "代码", "diff", "拆分", "实现", "提交", ".go", "函数")),
]


def new_pop_stats():
    return {
        "sessions": 0,
        "user_turns": 0,
        "assistant_steps": 0,
        "tool_calls": 0,
        "errors": 0,
        "long_turn_sessions": 0,
        "long_turns": 0,
        "long_steps": 0,
        "dominant_sessions": 0,
        "user20_sessions": 0,
        "buckets": Counter(),
        "shell": Counter(),
        "friction": Counter(),
        "long_low_friction_turns": 0,
    }


def is_doc_write_subagent(sess, turns, parts_by_msg):
    if not sess.parent_id:
        return False
    title = sess.title or ""
    first_text = ""
    if turns:
        first_text = message_text(turns[0]["user"], parts_by_msg.get(turns[0]["user"].id, []))
    hay = f"{title} {first_text}".lower()
    return any(m in hay for m in agy.DOC_WRITE_MARKERS)


def classify_task(title, directory):
    text = f"{title or ''} {directory or ''}".lower()
    for key, label, words in TASK_CATEGORIES:
        for w in words:
            if w in text:
                return key, label
    return "other", "其他"


def median(values):
    if not values:
        return 0
    s = sorted(values)
    return s[len(s) // 2]


def p90(values):
    if not values:
        return 0
    s = sorted(values)
    return s[int((len(s) - 1) * 0.9)]


def pct(n, d):
    return round(n / d * 100, 1) if d else 0.0


def _is_compact_drop(prev_ctx, curr_ctx):
    if prev_ctx <= 0 or curr_ctx >= prev_ctx:
        return False
    drop = prev_ctx - curr_ctx
    return drop >= 50_000 and (drop / prev_ctx) > 0.40


def _extract_oc_tokens(m, msg_parts):
    raw = getattr(m, "raw", None) or {}
    t = raw.get("tokens")
    if not isinstance(t, dict) or not any(
        t.get(k) for k in ("input", "output", "cache", "cache_read", "cache_write", "total")
    ):
        u = raw.get("usage")
        if isinstance(u, dict) and any(
            u.get(k) for k in ("input", "inputTokens", "prompt_tokens", "cache", "cache_read")
        ):
            t = u
        else:
            t = {}
            for p in reversed(msg_parts):
                pr = getattr(p, "raw", None) or {}
                if p.type == "step-finish" and isinstance(pr.get("tokens"), dict):
                    t = pr["tokens"]
                    break
    cache = t.get("cache") if isinstance(t.get("cache"), dict) else {}
    inp = int(t.get("input") or t.get("inputTokens") or t.get("prompt_tokens") or 0)
    cr = int(cache.get("read") or t.get("cache_read") or t.get("cachedInputTokens") or 0)
    cw = int(
        cache.get("write")
        or cache.get("creation")
        or t.get("cache_write")
        or t.get("cache_creation")
        or 0
    )
    return inp, cr, cw, inp + cr + cw, bool(raw.get("summary"))


def _oc_tool_state(p):
    state = getattr(p, "state", None)
    if isinstance(state, dict):
        return state
    raw = getattr(p, "raw", None) or {}
    rs = raw.get("state")
    return rs if isinstance(rs, dict) else {}


def _oc_tool_payload_bytes(p):
    state = _oc_tool_state(p)
    inp = state.get("input")
    out = state.get("output")
    if not out and isinstance(state.get("content"), list):
        out = "\n".join(
            str(item.get("text") or "")
            for item in state["content"]
            if isinstance(item, dict)
        )
    if not out:
        meta = state.get("metadata") if isinstance(state.get("metadata"), dict) else {}
        out = meta.get("output") or state.get("error")
    if inp is None and out is None:
        cmd = getattr(p, "command", None) or ""
        txt = getattr(p, "text", None) or ""
        fp = getattr(p, "file_path", None) or getattr(p, "path", None) or ""
        return max(1, len((str(cmd) + str(txt) + str(fp)).encode("utf-8", errors="replace")))
    inp_s = json.dumps(inp, ensure_ascii=False) if isinstance(inp, (dict, list)) else str(inp or "")
    out_s = json.dumps(out, ensure_ascii=False) if isinstance(out, (dict, list)) else str(out or "")
    b_out, _ = agy.est_payload_bytes(out_s)
    return max(1, len(inp_s.encode("utf-8", errors="replace")) + b_out)


def _classify_oc_tool_bucket(p):
    name = (getattr(p, "tool", None) or "").lower()
    state = _oc_tool_state(p)
    inp = state.get("input") if isinstance(state.get("input"), dict) else {}
    status = str(state.get("status") or getattr(p, "status", None) or "").lower()
    is_err = status in ("error", "failed")
    cmd = str(inp.get("command") or inp.get("cmd") or getattr(p, "command", None) or "").strip()
    fp = str(
        inp.get("filePath")
        or inp.get("file_path")
        or inp.get("path")
        or getattr(p, "file_path", None)
        or getattr(p, "path", None)
        or ""
    ).strip()
    if name in ("shell", "bash"):
        if is_err:
            return "shell_err_sandbox", cmd, None
        if SESSION_CMD_RE.search(cmd):
            return "session_or_search", cmd, None
        return "shell_ok", cmd, None
    if name in ("webfetch", "websearch", "search_web", "grep", "glob"):
        return "session_or_search", (fp or str(inp.get("pattern") or inp.get("query") or name)), None
    if name in ("read",):
        return agy.classify_path_bucket(fp), fp, (agy.norm_path(fp) if fp else None)
    if name in ("edit", "write", "patch", "todowrite", "question", "task", "subagent"):
        return "model_user_overhead", (fp or name), None
    if name == "skill":
        return "skills_refs", "skill", None
    if fp:
        return agy.classify_path_bucket(fp), fp, None
    return "model_user_overhead", name or "tool", None


IO_CATEGORIES = (
    "read_unbounded_gt12k",
    "read_ranged_gt12k",
    "read_normal",
    "shell_clipped",
    "shell_unclipped_gt12k",
    "shell_normal",
    "skill_load",
    "write_gt8k",
    "write_normal",
    "edit_args",
    "subagent_prompt",
    "subagent_return",
    "user_input",
    "assistant_text",
    "other_tool",
)
IO_EVENT_MIN_BYTES = 4_000


def _new_io_stats():
    return {
        "categories": {c: {"calls": 0, "bytes": 0} for c in IO_CATEGORIES},
        "read_repeat": {"calls": 0, "bytes": 0},
        "subagent_prompt_gt3k": 0,
        "user_input_gt4k": 0,
    }


def _io_bump(io_aggs, src, cat, b, count_call=True):
    if b <= 0 and not count_call:
        return
    for k in (src, "all"):
        slot = io_aggs[k]["categories"][cat]
        if count_call:
            slot["calls"] += 1
        slot["bytes"] += b


def _io_push_event(io_events, meta, kind, tool, b, flags, detail):
    if b < IO_EVENT_MIN_BYTES:
        return
    io_events.append({
        "source": meta["source"],
        "session_id": meta["session_id"],
        "turn": meta["turn"],
        "step": meta["step"],
        "kind": kind,
        "tool": tool,
        "bytes": int(b),
        "flags": list(flags),
        "detail": cut(str(detail or ""), 90),
    })


def _utf8_bytes(s):
    if not s:
        return 0
    return len(str(s).encode("utf-8", errors="replace"))


def _oc_tool_out_text(p):
    state = _oc_tool_state(p)
    out = state.get("output")
    if isinstance(out, str):
        return out
    if out is not None and not isinstance(out, (dict, list)):
        return str(out)
    content = state.get("content")
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        chunks = []
        for item in content:
            if isinstance(item, dict) and isinstance(item.get("text"), str):
                chunks.append(item["text"])
            elif isinstance(item, str):
                chunks.append(item)
        if chunks:
            return "\n".join(chunks)
    meta = state.get("metadata")
    if isinstance(meta, dict):
        mo = meta.get("output")
        if isinstance(mo, str):
            return mo
    err = state.get("error")
    if err:
        return str(err)
    return ""


def _record_oc_io_part(io_aggs, p, seen_reads, io_events, meta):
    src = meta["source"]
    name = (getattr(p, "tool", None) or "").lower()
    state = _oc_tool_state(p)
    inp = state.get("input") if isinstance(state.get("input"), dict) else {}
    out_text = _oc_tool_out_text(p)
    out_bytes = _utf8_bytes(out_text)
    fp_raw = str(
        inp.get("filePath")
        or inp.get("file_path")
        or inp.get("path")
        or getattr(p, "file_path", None)
        or getattr(p, "path", None)
        or ""
    ).strip()
    fp_norm = agy.norm_path(fp_raw) if fp_raw else ""

    if name == "read":
        off = inp.get("offset")
        has_offset = off is not None and off != ""
        is_clipped = "[output-budget]" in out_text
        flags = []
        if not has_offset:
            flags.append("no_offset")
        if is_clipped:
            flags.append("clipped")
        if fp_norm:
            if fp_norm in seen_reads:
                flags.append("repeat")
                for k in (src, "all"):
                    io_aggs[k]["read_repeat"]["calls"] += 1
                    io_aggs[k]["read_repeat"]["bytes"] += out_bytes
            else:
                seen_reads.add(fp_norm)
        if out_bytes > 12_000:
            kind = "read_ranged_gt12k" if has_offset else "read_unbounded_gt12k"
        else:
            kind = "read_normal"
        _io_bump(io_aggs, src, kind, out_bytes)
        _io_push_event(io_events, meta, kind, name, out_bytes, flags, fp_raw or fp_norm or "read")
        return

    if name in ("shell", "bash", "grep"):
        cmd = str(inp.get("command") or inp.get("cmd") or inp.get("pattern") or getattr(p, "command", None) or name).strip()
        is_clipped = "[output-budget]" in out_text
        flags = ["clipped"] if is_clipped else []
        if is_clipped:
            kind = "shell_clipped"
        elif out_bytes > 12_000:
            kind = "shell_unclipped_gt12k"
        else:
            kind = "shell_normal"
        _io_bump(io_aggs, src, kind, out_bytes)
        _io_push_event(io_events, meta, kind, name, out_bytes, flags, cmd)
        return

    if name == "skill":
        sname = str(inp.get("name") or "skill")
        _io_bump(io_aggs, src, "skill_load", out_bytes)
        _io_push_event(io_events, meta, "skill_load", name, out_bytes, [], sname)
        return

    if name == "write":
        content_b = _utf8_bytes(inp.get("content") or "")
        kind = "write_gt8k" if content_b > 8_000 else "write_normal"
        _io_bump(io_aggs, src, kind, content_b)
        _io_push_event(io_events, meta, kind, name, content_b, [], fp_raw or "write")
        return

    if name in ("edit", "patch"):
        arg_b = _utf8_bytes(inp.get("oldString") or "") + _utf8_bytes(inp.get("newString") or "") + _utf8_bytes(inp.get("patchText") or "")
        if arg_b == 0:
            arg_b = _utf8_bytes(json.dumps(inp, ensure_ascii=False))
        _io_bump(io_aggs, src, "edit_args", arg_b)
        _io_push_event(io_events, meta, "edit_args", name, arg_b, [], fp_raw or name)
        return

    if name in ("subagent", "task"):
        prompt_b = _utf8_bytes(inp.get("prompt") or "")
        desc = str(inp.get("description") or inp.get("agent") or name)
        flags = []
        if prompt_b > 3_000:
            flags.append("gt3k")
            for k in (src, "all"):
                io_aggs[k]["subagent_prompt_gt3k"] += 1
        _io_bump(io_aggs, src, "subagent_prompt", prompt_b)
        _io_push_event(io_events, meta, "subagent_prompt", name, prompt_b, flags, desc)
        if out_bytes > 0:
            _io_bump(io_aggs, src, "subagent_return", out_bytes)
            _io_push_event(io_events, meta, "subagent_return", name, out_bytes, [], desc)
        return

    other_b = out_bytes + _utf8_bytes(json.dumps(inp, ensure_ascii=False))
    _io_bump(io_aggs, src, "other_tool", other_b)
    _io_push_event(io_events, meta, "other_tool", name or "tool", other_b, [], fp_raw or name or "tool")


def _record_agy_io_call(io_aggs, name, args_d, res_text, seen_reads, io_events, meta):
    src = meta["source"]
    rb, _ = agy.est_payload_bytes(res_text)
    fp_raw = str(args_d.get("Path") or args_d.get("path") or args_d.get("AbsolutePath") or "").strip()
    fp_norm = agy.norm_path(fp_raw) if fp_raw else ""

    if name in ("read_file", "view_file"):
        has_offset = args_d.get("StartLine") is not None or args_d.get("ByteOffset") is not None
        flags = [] if has_offset else ["no_offset"]
        if fp_norm:
            if fp_norm in seen_reads:
                flags.append("repeat")
                for k in (src, "all"):
                    io_aggs[k]["read_repeat"]["calls"] += 1
                    io_aggs[k]["read_repeat"]["bytes"] += rb
            else:
                seen_reads.add(fp_norm)
        kind = ("read_ranged_gt12k" if has_offset else "read_unbounded_gt12k") if rb > 12_000 else "read_normal"
        _io_bump(io_aggs, src, kind, rb)
        _io_push_event(io_events, meta, kind, name, rb, flags, fp_raw or name)
        return

    if name in AGY_SHELL_TOOLS:
        cmd = str(args_d.get("CommandLine") or args_d.get("command") or name).strip()
        kind = "shell_unclipped_gt12k" if rb > 12_000 else "shell_normal"
        _io_bump(io_aggs, src, kind, rb)
        _io_push_event(io_events, meta, kind, name, rb, [], cmd)
        return

    if name == "write_file":
        content_b = _utf8_bytes(args_d.get("Content") or "")
        kind = "write_gt8k" if content_b > 8_000 else "write_normal"
        _io_bump(io_aggs, src, kind, content_b)
        _io_push_event(io_events, meta, kind, name, content_b, [], fp_raw or name)
        return

    if name == "edit_file":
        edits = args_d.get("Edits")
        if isinstance(edits, list):
            arg_b = sum(_utf8_bytes(e.get("Target") or "") + _utf8_bytes(e.get("Replacement") or "") for e in edits if isinstance(e, dict))
        else:
            arg_b = _utf8_bytes(args_d.get("Target") or "") + _utf8_bytes(args_d.get("Replacement") or "")
        _io_bump(io_aggs, src, "edit_args", arg_b)
        _io_push_event(io_events, meta, "edit_args", name, arg_b, [], fp_raw or name)
        return

    if name in ("invoke_subagent", "send_message"):
        prompt_b = _utf8_bytes(args_d.get("Prompt") or args_d.get("Message") or "")
        desc = str(args_d.get("Role") or args_d.get("Recipient") or name)
        flags = []
        if prompt_b > 3_000:
            flags.append("gt3k")
            for k in (src, "all"):
                io_aggs[k]["subagent_prompt_gt3k"] += 1
        _io_bump(io_aggs, src, "subagent_prompt", prompt_b)
        _io_push_event(io_events, meta, "subagent_prompt", name, prompt_b, flags, desc)
        if rb > 0:
            _io_bump(io_aggs, src, "subagent_return", rb)
            _io_push_event(io_events, meta, "subagent_return", name, rb, [], desc)
        return

    ab = _utf8_bytes(json.dumps(args_d, ensure_ascii=False))
    _io_bump(io_aggs, src, "other_tool", ab + rb)
    _io_push_event(io_events, meta, "other_tool", name or "tool", ab + rb, [], fp_raw or name or "tool")


def _record_io_text(io_aggs, kind, text_str, io_events, meta):
    b = _utf8_bytes(text_str)
    if b <= 0:
        return
    src = meta["source"]
    flags = []
    if kind == "user_input" and b > 4_000:
        flags.append("gt4k")
        for k in (src, "all"):
            io_aggs[k]["user_input_gt4k"] += 1
    _io_bump(io_aggs, src, kind, b)
    _io_push_event(io_events, meta, kind, kind, b, flags, text_str)


def _finalize_io_stats(agg):
    tot = sum(v["bytes"] for v in agg["categories"].values())
    cats_out = {
        c: {
            "calls": agg["categories"][c]["calls"],
            "bytes": agg["categories"][c]["bytes"],
            "ratio": pct(agg["categories"][c]["bytes"], tot),
        }
        for c in IO_CATEGORIES
    }
    return {
        "total_bytes": tot,
        "categories": cats_out,
        "read_repeat": dict(agg["read_repeat"]),
        "subagent_prompt_gt3k": agg["subagent_prompt_gt3k"],
        "user_input_gt4k": agg["user_input_gt4k"],
    }


def _new_ctx_bucket():
    return {
        "sessions": 0,
        "sessions_with_ctx": 0,
        "ctx_firsts": [],
        "ctx_peaks": [],
        "ge_200k": 0,
        "ge_300k": 0,
        "turns": 0,
        "steps": 0,
        "net_gain": 0,
        "input_sum": 0,
        "cache_read_sum": 0,
        "cache_denom_sum": 0,
        "compact_count": 0,
        "total_reads": 0,
        "repeat_reads": 0,
    }


def _finalize_ctx_group(g):
    peaks = g["ctx_peaks"]
    firsts = g["ctx_firsts"]
    sc = g["sessions_with_ctx"]
    return {
        "sessions": g["sessions"],
        "sessions_with_ctx": sc,
        "ctx_first": {"median": median(firsts), "p90": p90(firsts), "max": max(firsts, default=0)},
        "ctx_peak": {"median": median(peaks), "p90": p90(peaks), "max": max(peaks, default=0)},
        "ge_200k": g["ge_200k"],
        "ge_200k_ratio": pct(g["ge_200k"], sc),
        "ge_300k": g["ge_300k"],
        "ge_300k_ratio": pct(g["ge_300k"], sc),
        "avg_net_gain_per_turn": round(g["net_gain"] / g["turns"], 1) if g["turns"] else 0.0,
        "avg_net_gain_per_step": round(g["net_gain"] / g["steps"], 1) if g["steps"] else 0.0,
        "cache_hit_ratio": pct(g["cache_read_sum"], g["cache_denom_sum"]),
        "compact_count": g["compact_count"],
        "total_reads": g["total_reads"],
        "repeat_reads": g["repeat_reads"],
        "repeat_read_ratio": pct(g["repeat_reads"], g["total_reads"]),
    }


def _record_ctx_session(ctx_groups, source, is_subagent, ctx_series, turns_n, inp_sum, cr_sum, denom_sum, net_gain, compacts, total_reads, repeat_reads):
    pop_keys = ("subagent" if is_subagent else "main", "all")
    for src_key in (source, "all"):
        for pk in pop_keys:
            g = ctx_groups[(src_key, pk)]
            g["sessions"] += 1
            if ctx_series:
                g["sessions_with_ctx"] += 1
                g["ctx_firsts"].append(ctx_series[0])
                peak = max(ctx_series)
                g["ctx_peaks"].append(peak)
                if peak >= 200_000:
                    g["ge_200k"] += 1
                if peak >= 300_000:
                    g["ge_300k"] += 1
            g["turns"] += turns_n
            g["steps"] += len(ctx_series)
            g["net_gain"] += net_gain
            g["input_sum"] += inp_sum
            g["cache_read_sum"] += cr_sum
            g["cache_denom_sum"] += denom_sum
            g["compact_count"] += compacts
            g["total_reads"] += total_reads
            g["repeat_reads"] += repeat_reads


def _load_oc_full_parts_by_msg(db, sid):
    """Best-effort full parts lookup for OpenCode payload byte attribution."""
    try:
        by_msg = defaultdict(list)
        if hasattr(db, "iter_parts"):
            for p in db.iter_parts(sid):
                by_msg[p.message_id].append(p)
        if by_msg:
            return by_msg
    except Exception:
        pass
    return None


def _analyze_turn_friction(ps, task_stats, category, doc_write, is_subagent, sess_id, title, t_idx, steps, tools, turn_start, edit_counts, read_counts, cmd_counts, turn_errors, user_text, friction_counts, friction_turns):
    max_edit = max(edit_counts.values(), default=0)
    max_read = max(read_counts.values(), default=0)
    max_cmd = max(cmd_counts.values(), default=0)
    signals = []
    pf = ps["friction"]
    if max_edit >= 5:
        signals.append("重复编辑")
        friction_counts["repeat_edit_turns"] += 1
        pf["repeat_edit_turns"] += 1
    if max_read >= 5:
        signals.append("重复读取")
        friction_counts["repeat_read_turns"] += 1
        pf["repeat_read_turns"] += 1
    if max_cmd >= 3:
        signals.append("重复命令")
        friction_counts["repeat_cmd_turns"] += 1
        pf["repeat_cmd_turns"] += 1
    if turn_errors >= 2:
        signals.append("工具错误")
        friction_counts["error_turns"] += 1
        pf["error_turns"] += 1
    if t_idx > 0 and CORRECTION_RE.search(user_text or ""):
        signals.append("疑似纠正")
        friction_counts["user_correction_turns"] += 1
        pf["user_correction_turns"] += 1
    if len(signals) >= 2:
        friction_counts["high_friction_turns"] += 1
        pf["high_friction_turns"] += 1
        if doc_write:
            friction_counts["doc_write_high_friction_turns"] += 1
            pf["doc_write_high_friction_turns"] += 1
        if steps < 20:
            pf["short_high_friction_turns"] += 1
            if not doc_write:
                pf["short_high_friction_non_doc_turns"] += 1
        else:
            pf["long_high_friction_turns"] += 1
        task_stats[category]["high_friction_turns"] += 1
        friction_turns.append(
            {
                "signals": signals,
                "signal_count": len(signals),
                "steps": steps,
                "tools": tools,
                "session_id": sess_id,
                "session": title,
                "turn": t_idx,
                "start": fmt_time(turn_start),
                "max_edit": max_edit,
                "max_read": max_read,
                "max_cmd": max_cmd,
                "errors": turn_errors,
                "user": cut(user_text, 120),
                "subagent": is_subagent,
                "doc_write": doc_write,
                "population": "subagent_doc_write" if doc_write else ("subagent_other" if is_subagent else "main"),
            }
        )
    return signals


def _record_session_bucket(max_steps, session_steps, n_turns, task_stats, category, ps, buckets):
    task_stats[category]["max_steps"].append(max_steps)
    long_turn_sess = 0
    dominant_sess = 0
    user20_sess = 0
    if max_steps >= 20:
        long_turn_sess = 1
        ps["long_turn_sessions"] += 1
        task_stats[category]["long_turn_sessions"] += 1
        if session_steps and max_steps / session_steps >= 0.5:
            dominant_sess = 1
            ps["dominant_sessions"] += 1
    if n_turns >= 20:
        user20_sess = 1
        ps["user20_sessions"] += 1
    if max_steps >= 100:
        b = "100+"
    elif max_steps >= 50:
        b = "50-99"
    elif max_steps >= 20:
        b = "20-49"
    elif max_steps >= 10:
        b = "10-19"
    else:
        b = "<10"
    buckets[b] += 1
    ps["buckets"][b] += 1
    return long_turn_sess, dominant_sess, user20_sess


def cmd_audit(args):
    now = datetime.now()
    only_sessions = set(args.session or [])
    if args.since:
        since = parse_day(args.since)
    elif only_sessions:
        since = 0
    else:
        since = int((now - timedelta(days=14)).timestamp() * 1000)
    if args.until:
        until = parse_day(args.until, end_of_day=True)
    else:
        today = now.replace(hour=0, minute=0, second=0, microsecond=0)
        until = int((today + timedelta(days=1)).timestamp() * 1000) - 1
    if until <= since:
        die("--until 必须晚于 --since", 2)

    source = args.source
    mode = args.mode
    do_ctx = mode in ("full", "ctx")
    exclude = set(args.exclude or [])
    top = max(1, args.top)
    source_notes = []
    source_counts = {"opencode": 0, "agy": 0}

    total_sessions = 0
    total_users = 0
    total_steps = 0
    total_tools = 0
    total_errors = 0
    long_turn_sessions = 0
    long_turns = 0
    long_steps = 0
    dominant_sessions = 0
    user20_sessions = 0
    buckets = Counter()
    top_turns = []
    repeated_files = []
    shell = Counter()
    friction_counts = Counter()
    friction_turns = []
    long_low_friction_turns = 0
    task_stats = {}
    pop_stats = {key: new_pop_stats() for key in POP_LABELS}

    ctx_groups = defaultdict(_new_ctx_bucket)
    bucket_totals = {src: {b: 0.0 for b in agy.BUCKETS} for src in ("opencode", "agy", "all")}
    delta_stats = {
        src: {"total_pos_delta": 0, "pos_steps": 0, "ge_5k_steps": 0, "ge_5k_sum": 0, "ge_10k_steps": 0, "ge_10k_sum": 0}
        for src in ("opencode", "agy", "all")
    }
    io_aggs = {src: _new_io_stats() for src in ("opencode", "agy", "all")}
    io_events = []
    spikes = []

    def _add_delta_stat(src, delta):
        for k in (src, "all"):
            ds = delta_stats[k]
            ds["total_pos_delta"] += delta
            ds["pos_steps"] += 1
            if delta >= 5_000:
                ds["ge_5k_steps"] += 1
                ds["ge_5k_sum"] += delta
            if delta >= 10_000:
                ds["ge_10k_steps"] += 1
                ds["ge_10k_sum"] += delta

    # ---- OpenCode ----
    if source in ("both", "opencode"):
        if os.path.exists(DB_PATH):
            db = open_db()
            oc_sessions = list(db.iter_sessions(since=since, until=until))
            if only_sessions:
                oc_sessions = [s for s in oc_sessions if s.id in only_sessions]
            if exclude:
                oc_sessions = [s for s in oc_sessions if s.id not in exclude]
            oc_sessions.sort(key=lambda s: s.time_updated, reverse=True)
            source_counts["opencode"] = len(oc_sessions)
            total_sessions += len(oc_sessions)

            for sess in oc_sessions:
                msgs = list(db.iter_messages(sess.id))
                parts = list(db.iter_part_summaries(sess.id))
                parts_by_msg = defaultdict(list)
                for p in parts:
                    parts_by_msg[p.message_id].append(p)
                full_parts_by_msg = _load_oc_full_parts_by_msg(db, sess.id) if do_ctx else None

                turns = []
                cur = None
                for m in msgs:
                    role = m.role or ""
                    if role == "user":
                        cur = {"index": len(turns), "user": m, "messages": [m], "start": m.time_created, "end": m.time_created}
                        turns.append(cur)
                    elif cur is not None and role == "assistant":
                        cur["messages"].append(m)
                        cur["end"] = m.time_created

                category, category_label = classify_task(sess.title, sess.directory)
                doc_write = is_doc_write_subagent(sess, turns, parts_by_msg)
                is_sub = bool(sess.parent_id)
                pop = "main" if not is_sub else ("subagent_doc_write" if doc_write else "subagent_other")
                ps = pop_stats[pop]
                ps["sessions"] += 1
                ts = task_stats.setdefault(category, {"label": category_label, "sessions": 0, "long_turn_sessions": 0, "high_friction_turns": 0, "max_steps": []})
                ts["sessions"] += 1

                session_steps = sum(1 for m in msgs if (m.role or "") == "assistant")
                session_tools = sum(1 for p in parts if p.type == "tool")
                total_users += len(turns)
                total_steps += session_steps
                total_tools += session_tools
                ps["user_turns"] += len(turns)
                ps["assistant_steps"] += session_steps
                ps["tool_calls"] += session_tools

                file_counts = Counter()
                session_errors = 0
                sess_shell = Counter()
                for p in parts:
                    if p.type != "tool":
                        continue
                    if (p.status or "").lower() in ("error", "failed"):
                        session_errors += 1
                    name = (p.tool or "").lower()
                    if name in ("read", "edit", "write", "patch"):
                        fp = p.file_path or p.path
                        if fp:
                            file_counts[("edit" if name in ("edit", "write") else name, fp)] += 1
                    if name in ("shell", "bash"):
                        sess_shell["total"] += 1
                        cmd = (p.command or "").strip()
                        if cmd.startswith("cd "):
                            sess_shell["cd"] += 1
                        if p.workdir:
                            sess_shell["workdir"] += 1
                        if re.search(r"(?:^|&&\s*)timeout\s", cmd):
                            sess_shell["timeout"] += 1
                        probe = re.sub(r"^cd\s+\S+\s*&&\s*", "", cmd)
                        if re.match(r"^(sed|grep|ls|cat|head|tail|find|git\s+(status|diff|log|show)|du|wc)\b", probe):
                            sess_shell["inspect"] += 1
                total_errors += session_errors
                shell.update(sess_shell)
                ps["errors"] += session_errors
                ps["shell"].update(sess_shell)
                for (action, fp), count in file_counts.items():
                    if count >= 5:
                        repeated_files.append({"count": count, "action": action, "file": fp, "session_id": sess.id, "session": sess.title or "(untitled)"})

                turn_steps = []
                for t in turns:
                    steps = sum(1 for m in t["messages"] if (m.role or "") == "assistant")
                    tools = 0
                    edit_counts = Counter()
                    read_counts = Counter()
                    cmd_counts = Counter()
                    turn_errors = 0
                    for m in t["messages"]:
                        if (m.role or "") != "assistant":
                            continue
                        for p in parts_by_msg.get(m.id, []):
                            if p.type != "tool":
                                continue
                            tools += 1
                            if (p.status or "").lower() in ("error", "failed"):
                                turn_errors += 1
                            name = (p.tool or "").lower()
                            if name in ("edit", "write", "patch"):
                                fp = p.file_path or p.path
                                if fp:
                                    edit_counts[fp] += 1
                            elif name == "read":
                                fp = p.file_path or p.path
                                if fp:
                                    read_counts[fp] += 1
                            elif name in ("shell", "bash"):
                                cmd = " ".join((p.command or "").split())
                                if cmd:
                                    cmd_counts[cmd] += 1
                    user_text = message_text(t["user"], parts_by_msg.get(t["user"].id, []))
                    signals = _analyze_turn_friction(
                        ps, task_stats, category, doc_write, is_sub, sess.id, sess.title or "(untitled)",
                        t["index"], steps, tools, t["start"], edit_counts, read_counts, cmd_counts,
                        turn_errors, user_text, friction_counts, friction_turns,
                    )
                    if steps >= 20 and not signals:
                        long_low_friction_turns += 1
                        ps["long_low_friction_turns"] += 1
                    turn_steps.append(steps)
                    if steps >= 20:
                        long_turns += 1
                        long_steps += steps
                        ps["long_turns"] += 1
                        ps["long_steps"] += steps
                        top_turns.append({
                            "steps": steps, "tools": tools, "session_id": sess.id,
                            "session": sess.title or "(untitled)", "turn": t["index"],
                            "start": fmt_time(t["start"]), "minutes": round((t["end"] - t["start"]) / 60000, 1),
                            "session_steps": session_steps, "user": cut(user_text, 120),
                        })

                lt_s, dom_s, u20_s = _record_session_bucket(max(turn_steps, default=0), session_steps, len(turns), task_stats, category, ps, buckets)
                long_turn_sessions += lt_s
                dominant_sessions += dom_s
                user20_sessions += u20_s

                if do_ctx:
                    ctx_series = []
                    inp_sum = cr_sum = denom_sum = net_gain = compacts = total_reads = repeat_reads = 0
                    seen_reads = set()
                    io_seen_reads = set()
                    prev_ctx = None
                    turn_of_msg = {}
                    for t in turns:
                        for m in t["messages"]:
                            turn_of_msg[m.id] = t["index"]
                        utxt = message_text(t["user"], (full_parts_by_msg or parts_by_msg).get(t["user"].id, parts_by_msg.get(t["user"].id, [])))
                        _record_io_text(io_aggs, "user_input", utxt, io_events, {
                            "source": "opencode", "session_id": sess.id, "turn": t["index"], "step": 0,
                        })
                    step_idx = 0
                    for m in msgs:
                        if (m.role or "") != "assistant":
                            continue
                        mparts = (full_parts_by_msg or parts_by_msg).get(m.id, parts_by_msg.get(m.id, []))
                        inp, cr, cw, ctx_val, summary_flag = _extract_oc_tokens(m, mparts)
                        has_compact_part = any(p.type == "compaction" for p in mparts)
                        if has_compact_part or summary_flag:
                            compacts += 1
                        if ctx_val <= 0:
                            continue
                        step_idx += 1
                        io_meta = {"source": "opencode", "session_id": sess.id, "turn": turn_of_msg.get(m.id, 0), "step": step_idx}
                        for p in mparts:
                            if p.type == "text":
                                _record_io_text(io_aggs, "assistant_text", getattr(p, "text", None) or "", io_events, io_meta)
                            elif p.type == "tool":
                                _record_oc_io_part(io_aggs, p, io_seen_reads, io_events, io_meta)
                        ctx_series.append(ctx_val)
                        inp_sum += inp
                        cr_sum += cr
                        denom_sum += ctx_val
                        tool_items = [p for p in mparts if p.type == "tool"]
                        step_buckets = defaultdict(float)
                        if prev_ctx is not None:
                            delta = ctx_val - prev_ctx
                            if delta < 0 and _is_compact_drop(prev_ctx, ctx_val) and not (has_compact_part or summary_flag):
                                compacts += 1
                            elif delta > 0:
                                net_gain += delta
                                _add_delta_stat("opencode", delta)
                                if not tool_items:
                                    step_buckets["model_user_overhead"] += delta
                                else:
                                    weighted = []
                                    for p in tool_items:
                                        b, target, read_fp = _classify_oc_tool_bucket(p)
                                        w = _oc_tool_payload_bytes(p)
                                        weighted.append((b, w, target, read_fp))
                                    tw = sum(w for _, w, _, _ in weighted) or 1
                                    for b, w, _, _ in weighted:
                                        step_buckets[b] += delta * (w / tw)
                                    top_item = max(weighted, key=lambda x: x[1])
                                    if delta >= 5_000:
                                        spikes.append({
                                            "source": "opencode", "session_id": sess.id,
                                            "turn": turn_of_msg.get(m.id, 0), "step": step_idx,
                                            "delta_ctx": delta, "ctx_after": ctx_val,
                                            "primary_bucket": top_item[0],
                                            "summary": cut(top_item[2], 90),
                                        })
                                for b, v in step_buckets.items():
                                    bucket_totals["opencode"][b] += v
                                    bucket_totals["all"][b] += v
                        for p in tool_items:
                            _, _, read_fp = _classify_oc_tool_bucket(p)
                            if read_fp:
                                total_reads += 1
                                if read_fp in seen_reads:
                                    repeat_reads += 1
                                else:
                                    seen_reads.add(read_fp)
                        prev_ctx = ctx_val
                    _record_ctx_session(ctx_groups, "opencode", is_sub, ctx_series, len(turns), inp_sum, cr_sum, denom_sum, net_gain, compacts, total_reads, repeat_reads)
        elif source == "opencode":
            die(f"找不到 opencode.db：{DB_PATH}", 2)
        else:
            source_notes.append(f"跳过 opencode（不存在）：{DB_PATH}")

    # ---- agy ----
    if source in ("both", "agy"):
        if agy.BRAIN_DIR.is_dir():
            agy_sessions = agy.iter_agy_sessions(since, until, exclude=exclude)
            if only_sessions:
                agy_sessions = [s for s in agy_sessions if s["id"] in only_sessions]
            source_counts["agy"] = len(agy_sessions)
            total_sessions += len(agy_sessions)

            for sess in agy_sessions:
                events = sess["events"]
                turns = sess["turns"]
                is_sub = sess["is_subagent"]
                doc_write = sess["doc_write"]
                pop = sess["population"]
                ps = pop_stats[pop]
                ps["sessions"] += 1
                category, category_label = classify_task(sess["title"], sess["directory"])
                ts = task_stats.setdefault(category, {"label": category_label, "sessions": 0, "long_turn_sessions": 0, "high_friction_turns": 0, "max_steps": []})
                ts["sessions"] += 1

                def _pair_calls(planner_idx):
                    pev = events[planner_idx]
                    tcs = [tc for tc in (pev.get("tool_calls") or []) if isinstance(tc, dict)]
                    results = []
                    j = planner_idx + 1
                    while j < len(events) and events[j].get("type") != "PLANNER_RESPONSE":
                        if events[j].get("type") not in ("USER_INPUT", "SYSTEM_MESSAGE"):
                            results.append(events[j])
                        j += 1
                    return [(tc, results[i] if i < len(results) else None) for i, tc in enumerate(tcs)]

                session_steps = sum(len(t["planner_indices"]) for t in turns)
                total_users += len(turns)
                total_steps += session_steps
                ps["user_turns"] += len(turns)
                ps["assistant_steps"] += session_steps

                file_counts = Counter()
                session_tools = session_errors = 0
                sess_shell = Counter()
                turn_steps = []
                for t in turns:
                    steps = len(t["planner_indices"])
                    tools = turn_errors = 0
                    edit_counts = Counter()
                    read_counts = Counter()
                    cmd_counts = Counter()
                    for p_idx in t["planner_indices"]:
                        for tc, res_ev in _pair_calls(p_idx):
                            tools += 1
                            session_tools += 1
                            name = str(tc.get("name") or "").lower()
                            args_d = agy.unwrap_args(tc.get("args") or {})
                            is_err = False
                            if name in AGY_SHELL_TOOLS:
                                is_err, _, _ = agy.is_shell_error(res_ev)
                                sess_shell["total"] += 1
                                cmd = str(args_d.get("CommandLine") or args_d.get("command") or "").strip()
                                if cmd.startswith("cd "):
                                    sess_shell["cd"] += 1
                                if re.search(r"(?:^|&&\s*)timeout\s", cmd):
                                    sess_shell["timeout"] += 1
                                probe = re.sub(r"^cd\s+\S+\s*&&\s*", "", cmd)
                                if re.match(r"^(sed|grep|ls|cat|head|tail|find|git\s+(status|diff|log|show)|du|wc)\b", probe):
                                    sess_shell["inspect"] += 1
                                flat = " ".join(cmd.split())
                                if flat:
                                    cmd_counts[flat] += 1
                            else:
                                if res_ev and res_ev.get("error"):
                                    is_err = True
                                fp = str(args_d.get("Path") or args_d.get("path") or args_d.get("AbsolutePath") or args_d.get("TargetFile") or "")
                                if name in ("read_file", "view_file") and fp:
                                    nfp = agy.norm_path(fp)
                                    read_counts[nfp] += 1
                                    file_counts[("read", nfp)] += 1
                                elif name in AGY_EDIT_TOOLS and fp:
                                    nfp = agy.norm_path(fp)
                                    edit_counts[nfp] += 1
                                    file_counts[("edit", nfp)] += 1
                            if is_err:
                                session_errors += 1
                                turn_errors += 1
                    signals = _analyze_turn_friction(
                        ps, task_stats, category, doc_write, is_sub, sess["id"], sess["title"],
                        t["index"], steps, tools, t["start_ms"], edit_counts, read_counts, cmd_counts,
                        turn_errors, t["user_text"], friction_counts, friction_turns,
                    )
                    if steps >= 20 and not signals:
                        long_low_friction_turns += 1
                        ps["long_low_friction_turns"] += 1
                    turn_steps.append(steps)
                    if steps >= 20:
                        long_turns += 1
                        long_steps += steps
                        ps["long_turns"] += 1
                        ps["long_steps"] += steps
                        top_turns.append({
                            "steps": steps, "tools": tools, "session_id": sess["id"],
                            "session": sess["title"], "turn": t["index"],
                            "start": fmt_time(t["start_ms"]),
                            "minutes": round((t["end_ms"] - t["start_ms"]) / 60000, 1),
                            "session_steps": session_steps, "user": cut(t["user_text"], 120),
                        })

                total_tools += session_tools
                total_errors += session_errors
                ps["tool_calls"] += session_tools
                ps["errors"] += session_errors
                shell.update(sess_shell)
                ps["shell"].update(sess_shell)
                for (action, fp), count in file_counts.items():
                    if count >= 5:
                        repeated_files.append({"count": count, "action": action, "file": fp, "session_id": sess["id"], "session": sess["title"]})

                lt_s, dom_s, u20_s = _record_session_bucket(max(turn_steps, default=0), session_steps, len(turns), task_stats, category, ps, buckets)
                long_turn_sessions += lt_s
                dominant_sessions += dom_s
                user20_sessions += u20_s

                if do_ctx:
                    planner_positions = []
                    inp_sum = cr_sum = denom_sum = compacts = total_reads = repeat_reads = net_gain = 0
                    for idx, ev in enumerate(events):
                        et = str(ev.get("type") or "").upper()
                        if "COMPACT" in et:
                            compacts += 1
                        if et != "PLANNER_RESPONSE":
                            continue
                        inp = int(ev.get("input_tokens") or 0)
                        cr = int(ev.get("cache_read_tokens") or 0)
                        if inp + cr <= 0:
                            continue
                        planner_positions.append(idx)
                        inp_sum += inp
                        cr_sum += cr
                        denom_sum += inp + cr
                    ctx_series = [
                        int(events[pos].get("input_tokens") or 0) + int(events[pos].get("cache_read_tokens") or 0)
                        for pos in planner_positions
                    ]
                    turn_of_pos = {}
                    for t in turns:
                        for p_idx in range(t["start_pos"], t["end_pos"] + 1):
                            turn_of_pos[p_idx] = t["index"]
                    seen_reads = set()
                    io_seen_reads = set()
                    for pair_idx in range(len(planner_positions) - 1):
                        p_idx = planner_positions[pair_idx]
                        c_idx = planner_positions[pair_idx + 1]
                        prev_ctx = ctx_series[pair_idx]
                        curr_ctx = ctx_series[pair_idx + 1]
                        delta = curr_ctx - prev_ctx
                        if delta < 0 and _is_compact_drop(prev_ctx, curr_ctx):
                            compacts += 1
                            continue
                        if delta <= 0:
                            continue
                        net_gain += delta
                        _add_delta_stat("agy", delta)
                        prev_ev = events[p_idx]
                        between = events[p_idx + 1 : c_idx]
                        tool_calls = [tc for tc in (prev_ev.get("tool_calls") or []) if isinstance(tc, dict)]
                        tool_results = [b for b in between if b.get("type") not in ("USER_INPUT", "SYSTEM_MESSAGE")]
                        io_meta = {
                            "source": "agy", "session_id": sess["id"],
                            "turn": turn_of_pos.get(c_idx, 0),
                            "step": events[c_idx].get("step_index", c_idx),
                        }
                        if prev_ev.get("content"):
                            _record_io_text(io_aggs, "assistant_text", str(prev_ev.get("content") or ""), io_events, io_meta)
                        non_tool_bytes = len(str(prev_ev.get("content") or "").encode("utf-8", errors="replace"))
                        for b in between:
                            if b.get("type") in ("USER_INPUT", "SYSTEM_MESSAGE"):
                                eb, _ = agy.est_payload_bytes(str(b.get("content") or ""))
                                non_tool_bytes += eb
                                _record_io_text(io_aggs, "user_input", str(b.get("content") or ""), io_events, io_meta)
                        items = []
                        for i, tc in enumerate(tool_calls):
                            res_ev = tool_results[i] if i < len(tool_results) else None
                            name = str(tc.get("name") or "").lower()
                            args_d = agy.unwrap_args(tc.get("args") or {})
                            _record_agy_io_call(io_aggs, name, args_d, str((res_ev or {}).get("content") or ""), io_seen_reads, io_events, io_meta)
                            ab = len(json.dumps(args_d, ensure_ascii=False).encode("utf-8", errors="replace"))
                            rb, _ = agy.est_payload_bytes(str((res_ev or {}).get("content") or ""))
                            w = max(1, ab + rb)
                            if name in AGY_SEARCH_TOOLS:
                                b, target = "session_or_search", str(args_d.get("query") or args_d.get("Url") or args_d.get("url") or "")
                            elif name in AGY_SHELL_TOOLS:
                                cmd = str(args_d.get("CommandLine") or args_d.get("command") or "")
                                is_err, _, sb = agy.is_shell_error(res_ev)
                                if is_err or sb:
                                    b = "shell_err_sandbox"
                                elif SESSION_CMD_RE.search(cmd):
                                    b = "session_or_search"
                                else:
                                    b = "shell_ok"
                                target = cmd
                            elif name in AGY_READ_TOOLS:
                                fp = str(args_d.get("Path") or args_d.get("path") or args_d.get("AbsolutePath") or args_d.get("DirectoryPath") or args_d.get("SearchPath") or "")
                                b = agy.classify_path_bucket(fp)
                                target = agy.norm_path(fp) if fp else name
                                if name in ("read_file", "view_file") and fp:
                                    total_reads += 1
                                    if target in seen_reads:
                                        repeat_reads += 1
                                    else:
                                        seen_reads.add(target)
                            else:
                                b = "model_user_overhead"
                                target = str(args_d.get("Path") or name)
                            items.append((b, w, target))
                        step_buckets = defaultdict(float)
                        if not items:
                            step_buckets["model_user_overhead"] += delta
                        else:
                            tw = sum(w for _, w, _ in items) + non_tool_bytes or 1
                            if non_tool_bytes > 0:
                                step_buckets["model_user_overhead"] += delta * (non_tool_bytes / tw)
                            for b, w, _ in items:
                                step_buckets[b] += delta * (w / tw)
                            top_item = max(items, key=lambda x: x[1])
                            if delta >= 5_000:
                                spikes.append({
                                    "source": "agy", "session_id": sess["id"],
                                    "turn": turn_of_pos.get(c_idx, 0),
                                    "step": events[c_idx].get("step_index", c_idx),
                                    "delta_ctx": delta, "ctx_after": curr_ctx,
                                    "primary_bucket": top_item[0],
                                    "summary": cut(top_item[2], 90),
                                })
                        for b, v in step_buckets.items():
                            bucket_totals["agy"][b] += v
                            bucket_totals["all"][b] += v
                    _record_ctx_session(ctx_groups, "agy", is_sub, ctx_series, len(turns), inp_sum, cr_sum, denom_sum, net_gain, compacts, total_reads, repeat_reads)
        elif source == "agy":
            die(f"找不到 agy 会话目录：{agy.BRAIN_DIR}", 2)
        else:
            source_notes.append(f"跳过 agy（不存在）：{agy.BRAIN_DIR}")

    top_turns.sort(key=lambda x: (-x["steps"], -x["tools"]))
    repeated_files.sort(key=lambda x: (-x["count"], x["file"]))
    friction_turns.sort(key=lambda x: (-x["signal_count"], -x["steps"], -x["tools"], x["session_id"], x["turn"]))
    spikes.sort(key=lambda x: -x["delta_ctx"])

    short_high_friction_turns = sum(1 for x in friction_turns if x["steps"] < 20)
    short_high_friction_non_doc_turns = sum(1 for x in friction_turns if x["steps"] < 20 and not x.get("doc_write"))
    long_high_friction_turns = sum(1 for x in friction_turns if x["steps"] >= 20)
    doc_write_high_friction_turns = friction_counts["doc_write_high_friction_turns"]
    high_friction_turns_total = friction_counts["high_friction_turns"]
    total_turns = total_users
    high_friction_ratio = pct(high_friction_turns_total, total_turns)

    task_out = {
        key: {
            "label": st["label"], "sessions": st["sessions"],
            "long_turn_sessions": st["long_turn_sessions"],
            "high_friction_turns": st["high_friction_turns"],
            "median_max_steps": median(st["max_steps"]),
            "p90_max_steps": p90(st["max_steps"]),
        }
        for key, st in task_stats.items()
    }
    populations_out = {}
    for key, label in POP_LABELS.items():
        ps = pop_stats[key]
        turns_n = ps["user_turns"]
        pop_shell_total = ps["shell"]["total"]
        pop_high = ps["friction"]["high_friction_turns"]
        populations_out[key] = {
            "label": label,
            "totals": {
                "sessions": ps["sessions"], "user_turns": turns_n,
                "assistant_steps": ps["assistant_steps"], "tool_calls": ps["tool_calls"],
                "errors": ps["errors"], "error_rate": round(ps["errors"] / ps["tool_calls"] * 100, 2) if ps["tool_calls"] else 0.0,
            },
            "buckets": {k: ps["buckets"].get(k, 0) for k in ("100+", "50-99", "20-49", "10-19", "<10")},
            "long_turns": {
                "sessions": ps["long_turn_sessions"], "sessions_ratio": pct(ps["long_turn_sessions"], ps["sessions"]),
                "turns": ps["long_turns"], "steps": ps["long_steps"],
                "step_share": pct(ps["long_steps"], ps["assistant_steps"]), "dominant_sessions": ps["dominant_sessions"],
            },
            "user_turns": {"sessions_ge_20": ps["user20_sessions"]},
            "friction": {
                "turns": turns_n, "high_friction_turns": pop_high, "high_friction_ratio": pct(pop_high, turns_n),
                "doc_write_high_friction_turns": ps["friction"]["doc_write_high_friction_turns"],
                "short_high_friction_turns": ps["friction"]["short_high_friction_turns"],
                "short_high_friction_non_doc_turns": ps["friction"]["short_high_friction_non_doc_turns"],
                "long_high_friction_turns": ps["friction"]["long_high_friction_turns"],
                "long_low_friction_turns": ps["long_low_friction_turns"],
                "repeat_edit_turns": ps["friction"]["repeat_edit_turns"],
                "repeat_read_turns": ps["friction"]["repeat_read_turns"],
                "repeat_cmd_turns": ps["friction"]["repeat_cmd_turns"],
                "error_turns": ps["friction"]["error_turns"],
                "user_correction_turns": ps["friction"]["user_correction_turns"],
            },
            "shell": {
                "total": pop_shell_total, "cd": ps["shell"]["cd"], "cd_ratio": pct(ps["shell"]["cd"], pop_shell_total),
                "workdir": ps["shell"]["workdir"], "workdir_ratio": pct(ps["shell"]["workdir"], pop_shell_total),
                "inspect": ps["shell"]["inspect"], "inspect_ratio": pct(ps["shell"]["inspect"], pop_shell_total),
                "timeout": ps["shell"]["timeout"],
            },
        }

    ctx_out = None
    if do_ctx:
        by_src_pop = {}
        for sk in ("opencode", "agy", "all"):
            by_src_pop[sk] = {pk: _finalize_ctx_group(ctx_groups[(sk, pk)]) for pk in ("main", "subagent", "all")}
        buckets_out = {}
        for sk in ("opencode", "agy", "all"):
            tot = sum(bucket_totals[sk].values())
            buckets_out[sk] = {
                b: {"tokens": round(bucket_totals[sk][b], 1), "ratio": pct(bucket_totals[sk][b], tot)}
                for b in agy.BUCKETS
            }
        delta_out = {}
        for sk in ("opencode", "agy", "all"):
            ds = delta_stats[sk]
            delta_out[sk] = {
                "total_pos_delta": ds["total_pos_delta"],
                "pos_steps": ds["pos_steps"],
                "ge_5k_steps": ds["ge_5k_steps"],
                "ge_5k_share": pct(ds["ge_5k_sum"], ds["total_pos_delta"]),
                "ge_10k_steps": ds["ge_10k_steps"],
                "ge_10k_share": pct(ds["ge_10k_sum"], ds["total_pos_delta"]),
            }
        io_events.sort(key=lambda e: e["bytes"], reverse=True)
        ctx_out = {
            "by_source_population": by_src_pop,
            "buckets_7": buckets_out,
            "delta_ctx": delta_out,
            "top_spikes": spikes[:top],
            "io_breakdown": {sk: _finalize_io_stats(io_aggs[sk]) for sk in ("opencode", "agy", "all")},
            "io_top_events": io_events[:top],
        }

    shell_total = shell["total"]
    error_pct = total_errors / total_tools * 100 if total_tools else 0.0
    long_share = pct(long_steps, total_steps)
    high_friction_ratio = pct(high_friction_turns_total, total_turns)

    data = {
        "source": source,
        "sources": source_counts,
        "source_notes": source_notes,
        "mode": mode,
        "window": {"since": fmt_date(since), "until": fmt_date(until), "since_ms": since, "until_ms": until},
        "totals": {
            "sessions": total_sessions, "user_turns": total_users,
            "assistant_steps": total_steps, "tool_calls": total_tools,
            "errors": total_errors, "error_rate": round(error_pct, 2),
        },
        "buckets": dict(buckets),
        "long_turns": {"sessions": long_turn_sessions, "turns": long_turns, "steps": long_steps, "step_share": long_share, "dominant_sessions": dominant_sessions},
        "user_turns": {"sessions_ge_20": user20_sessions},
        "friction": {
            "turns": total_turns, "high_friction_turns": high_friction_turns_total,
            "high_friction_ratio": high_friction_ratio,
            "doc_write_high_friction_turns": doc_write_high_friction_turns,
            "short_high_friction_turns": short_high_friction_turns,
            "short_high_friction_non_doc_turns": short_high_friction_non_doc_turns,
            "long_high_friction_turns": long_high_friction_turns,
            "long_low_friction_turns": long_low_friction_turns,
            "repeat_edit_turns": friction_counts["repeat_edit_turns"],
            "repeat_read_turns": friction_counts["repeat_read_turns"],
            "repeat_cmd_turns": friction_counts["repeat_cmd_turns"],
            "error_turns": friction_counts["error_turns"],
            "user_correction_turns": friction_counts["user_correction_turns"],
        },
        "task_types": task_out,
        "populations": populations_out,
        "top_turns": top_turns[:top],
        "repeated_files": repeated_files[:top],
        "friction_turns": friction_turns[:top],
        "short_friction_turns": [x for x in friction_turns if x["steps"] < 20][:top],
        "shell": {
            "total": shell_total, "cd": shell["cd"], "cd_ratio": pct(shell["cd"], shell_total),
            "workdir": shell["workdir"], "workdir_ratio": pct(shell["workdir"], shell_total),
            "inspect": shell["inspect"], "inspect_ratio": pct(shell["inspect"], shell_total),
            "timeout": shell["timeout"],
        },
    }
    if ctx_out is not None:
        data["ctx"] = ctx_out

    if args.json:
        print(json.dumps(data, ensure_ascii=False, indent=2))
        return
    print_markdown(data, mode)


def print_markdown(data, mode):
    w = data["window"]
    t = data["totals"]
    src = data["sources"]
    print(f"# 会话审计（{w['since']} → {w['until']}｜opencode {src['opencode']} / agy {src['agy']}｜mode={mode}）")
    for note in data.get("source_notes") or []:
        print(f"> {note}")
    print()

    if mode in ("full", "efficiency"):
        print("## 效率汇总（主会话 / 子 Agent）")
        print("| 口径 | 会话 | 用户轮次 | assistant 步 | 工具 | 错误率 | ≥20步会话 | 长轮步占比 | cd占比 | 高摩擦轮 |")
        print("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        for key in ("main", "subagent_doc_write", "subagent_other"):
            x = data["populations"][key]
            xt, lt = x["totals"], x["long_turns"]
            print(
                f"| {x['label']} | {xt['sessions']} | {xt['user_turns']} | {xt['assistant_steps']} | {xt['tool_calls']} | "
                f"{xt['error_rate']:.2f}% | {lt['sessions']}（{lt['sessions_ratio']:.1f}%） | {lt['step_share']:.1f}% | "
                f"{x['shell']['cd_ratio']:.1f}% | {x['friction']['high_friction_turns']}（{x['friction']['high_friction_ratio']:.1f}%） |"
            )
        lt = data["long_turns"]
        fr = data["friction"]
        print(
            f"| 全量 | {t['sessions']} | {t['user_turns']} | {t['assistant_steps']} | {t['tool_calls']} | "
            f"{t['error_rate']:.2f}% | {lt['sessions']}（{pct(lt['sessions'], t['sessions']):.1f}%） | {lt['step_share']:.1f}% | "
            f"{data['shell']['cd_ratio']:.1f}% | {fr['high_friction_turns']}（{fr['high_friction_ratio']:.1f}%） |"
        )
        print()

    if mode in ("full", "ctx") and data.get("ctx"):
        ctx = data["ctx"]
        print("## 上下文水位（ctx）汇总")
        print("| 源 | 口径 | 有效/总会话 | 首轮中位/p90/最大 | 峰值中位/p90/最大 | ≥200k | ≥300k | 轮均净增 | 缓存命中 | compact | 重复读 |")
        print("|---|---|---:|---|---|---:|---:|---:|---:|---:|---:|")
        for sk in ("opencode", "agy", "all"):
            for pk in ("main", "subagent", "all"):
                g = ctx["by_source_population"][sk][pk]
                if g["sessions"] == 0:
                    continue
                cf, cp = g["ctx_first"], g["ctx_peak"]
                print(
                    f"| {sk} | {pk} | {g['sessions_with_ctx']}/{g['sessions']} | "
                    f"{cf['median']:.0f}/{cf['p90']:.0f}/{cf['max']:.0f} | "
                    f"{cp['median']:.0f}/{cp['p90']:.0f}/{cp['max']:.0f} | "
                    f"{g['ge_200k']}（{g['ge_200k_ratio']:.1f}%） | {g['ge_300k']}（{g['ge_300k_ratio']:.1f}%） | "
                    f"{g['avg_net_gain_per_turn']:.0f} | {g['cache_hit_ratio']:.1f}% | {g['compact_count']} | {g['repeat_read_ratio']:.1f}% |"
                )
        print()

        print("## 7 桶 Δctx 净增量归因")
        print("| 桶 | 全量 token | 占比 | opencode | agy |")
        print("|---|---:|---:|---:|---:|")
        for b in agy.BUCKETS:
            ba = ctx["buckets_7"]["all"][b]
            bo = ctx["buckets_7"]["opencode"][b]
            bg = ctx["buckets_7"]["agy"][b]
            print(f"| `{b}` | {ba['tokens']:.0f} | {ba['ratio']:.1f}% | {bo['ratio']:.1f}% | {bg['ratio']:.1f}% |")
        print()

        print("## Δctx 暴涨统计与 Top-N")
        for sk in ("opencode", "agy", "all"):
            ds = ctx["delta_ctx"][sk]
            print(
                f"- **{sk}**：正 Δctx 净增 {ds['total_pos_delta']}（{ds['pos_steps']} 步）｜"
                f"≥5k：{ds['ge_5k_steps']} 步（占 {ds['ge_5k_share']:.1f}%）｜"
                f"≥10k：{ds['ge_10k_steps']} 步（占 {ds['ge_10k_share']:.1f}%）"
            )
        print()
        if ctx["top_spikes"]:
            print("| # | 源 | 会话 | 轮/步 | Δctx | ctx_after | 主桶 | 摘要 |")
            print("|---:|---|---|---|---:|---:|---|---|")
            for i, sp in enumerate(ctx["top_spikes"], 1):
                print(
                    f"| {i} | {sp['source']} | `{sp['session_id'][:12]}` | {sp['turn']}/{sp['step']} | "
                    f"{sp['delta_ctx']} | {sp['ctx_after']} | `{sp['primary_bucket']}` | {cell(sp['summary'], 50)} |"
                )
            print()

        io_bd = ctx.get("io_breakdown")
        if io_bd:
            print("## I/O 膨胀黑盒拆解（按字节）")
            print("> 解读口径：大字节 ≠ 违规；分析时须先区分「合理业务成本」（如新建源码、整篇审查、改多节的目标文档）与「非必要膨胀」（如无 offset 绕过 TOC、同文件重复读、手抄现成日志/原文、主替子手写大 prompt），只治理后者、不误拦前者。")
            print("| 类别 | 全量次数 | 全量字节 | 占比 | opencode | agy |")
            print("|---|---:|---:|---:|---:|---:|")
            for c in IO_CATEGORIES:
                ca = io_bd["all"]["categories"][c]
                co = io_bd["opencode"]["categories"][c]
                cg = io_bd["agy"]["categories"][c]
                if ca["calls"] == 0 and ca["bytes"] == 0:
                    continue
                print(
                    f"| `{c}` | {ca['calls']} | {ca['bytes']} | {ca['ratio']:.1f}% | {co['ratio']:.1f}% | {cg['ratio']:.1f}% |"
                )
            rr = io_bd["all"]["read_repeat"]
            print(
                f"\n- 同文件重复读：{rr['calls']} 次 / {rr['bytes']}B｜"
                f"subagent 大派单 >3KB：{io_bd['all']['subagent_prompt_gt3k']} 次｜"
                f"用户大粘贴 >4KB：{io_bd['all']['user_input_gt4k']} 次\n"
            )

        io_top = ctx.get("io_top_events") or []
        if io_top:
            print("## 单次 I/O 脉冲 Top-N（≥4KB）")
            print("| # | 源 | 会话 | 轮/步 | 类别 | 工具 | 字节 | 标记 | 对象 |")
            print("|---:|---|---|---|---|---|---:|---|---|")
            for i, ev in enumerate(io_top, 1):
                flags_s = ",".join(ev["flags"]) or "-"
                print(
                    f"| {i} | {ev['source']} | `{ev['session_id'][:12]}` | {ev['turn']}/{ev['step']} | "
                    f"`{ev['kind']}` | `{ev['tool']}` | {ev['bytes']} | {flags_s} | {cell(ev['detail'], 46)} |"
                )
            print()

    if mode in ("full", "efficiency"):
        print("## 高摩擦候选 Top")
        if not data["friction_turns"]:
            print("（无）")
        else:
            print("| # | 会话 | 类型 | 轮次 | 步 | 信号 | 最大编辑/读取/命令 | 错误 | 用户请求 |")
            print("|---:|---|---|---:|---:|---|---|---:|---|")
            for i, ft in enumerate(data["friction_turns"], 1):
                kind = "doc-write子Agent" if ft.get("doc_write") else ("子Agent" if ft.get("subagent") else "主会话")
                print(
                    f"| {i} | {cell(ft['session'], 28)} | {kind} | {ft['turn']} | {ft['steps']} | "
                    f"{'、'.join(ft['signals'])} | {ft['max_edit']}/{ft['max_read']}/{ft['max_cmd']} | "
                    f"{ft['errors']} | {cell(ft['user'], 44)} |"
                )


def main():
    ap = argparse.ArgumentParser(prog="session_audit.py", description="双源会话效率与 ctx 水位审计（OpenCode + agy）")
    ap.add_argument("--source", choices=("both", "opencode", "agy"), default="both", help="数据源（默认 both）")
    ap.add_argument("--mode", choices=("full", "efficiency", "ctx"), default="full", help="输出模式（默认 full）")
    ap.add_argument("--since", help="YYYY-MM-DD，默认 14 天前")
    ap.add_argument("--until", help="YYYY-MM-DD，默认今天")
    ap.add_argument("--top", type=int, default=10)
    ap.add_argument("--session", action="append", metavar="SESSION", help="仅审计指定会话 ID，可重复")
    ap.add_argument("--exclude", action="append", metavar="SESSION", help="排除会话，可重复")
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()
    try:
        cmd_audit(args)
    except BrokenPipeError:
        try:
            sys.stdout.close()
        finally:
            os._exit(0)


if __name__ == "__main__":
    main()
