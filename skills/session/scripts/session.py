#!/usr/bin/env python3
"""session: read one opencode session from the local SQLite DB.

Default flow is summary-first: locate a session, print its turn summary, then
drill into one turn, one step, a handoff digest, or one raw message on demand.
`audit` aggregates long turns / repeated file access / shell patterns for a date
window; it is read-only and does not write memory.

Data source
  sqlite  ~/.local/share/opencode/opencode.db  (default; no service required)
  viewer  optional, not used by default; workbench 7799 can serve rich request
          snapshots later, but summary/turn/step here are SQLite-only.
"""

import argparse
import json
import os
import re
import sqlite3
import sys
from collections import Counter, defaultdict
from datetime import datetime, timedelta

LIB_DIR = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", "..", "lib"))
if LIB_DIR not in sys.path:
    sys.path.insert(0, LIB_DIR)

from opencode_db import DB as OpenCodeDB  # noqa: E402

DB_PATH = os.environ.get("OPENCODE_DB", os.path.expanduser("~/.local/share/opencode/opencode.db"))


# ---------- formatting ----------
def fmt_tokens(n):
    n = int(n or 0)
    if n >= 1_000_000:
        return f"{n / 1_000_000:.1f}M"
    if n >= 1_000:
        return f"{n / 1_000:.1f}k"
    return str(n)


def fmt_bytes(n):
    n = int(n or 0)
    if n >= 1048576:
        return f"{n / 1048576:.1f}MB"
    if n >= 1024:
        return f"{n / 1024:.1f}KB"
    return f"{n}B"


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
    s = " ".join((s or "").split())
    return s if len(s) <= n else s[: n - 1] + "…"


def cut_block(s, n):
    s = (s or "").strip()
    return s if len(s) <= n else s[: n - 1] + "\n…（已截断）"


def cell(s, n):
    """One markdown table cell: collapse whitespace and escape pipes."""
    return cut((s or "").replace("|", "\\|"), n)


def die(msg, code=1):
    print(msg, file=sys.stderr)
    sys.exit(code)


# ---------- DB ----------
def open_db():
    if not os.path.exists(DB_PATH):
        die(f"找不到 opencode.db：{DB_PATH}", 2)
    try:
        return OpenCodeDB(DB_PATH)
    except Exception as exc:  # noqa: BLE001 - 只读入口，给出可操作错误
        die(f"打开 opencode.db 失败：{exc}", 2)


def message_count(db, sid):
    for table in ("session_message", "message"):
        try:
            n = db.con.execute(
                f"SELECT COUNT(*) FROM {table} WHERE session_id=?", (sid,)
            ).fetchone()[0]
            if n:
                return n
        except sqlite3.OperationalError:
            continue
    return 0


def load_parts(db, sid):
    parts = {}
    for p in db.iter_parts(sid):
        parts.setdefault(p.message_id, []).append(p)
    return parts


def load_part_summaries(db, sid):
    parts = {}
    for p in db.iter_part_summaries(sid):
        parts.setdefault(p.message_id, []).append(p)
    return parts


def load_session_data(db, sid, full=False):
    sess = db.get_session(sid)
    if not sess:
        die(f"找不到会话：{sid}", 2)
    msgs = list(db.iter_messages(sid))
    parts = load_parts(db, sid) if full else load_part_summaries(db, sid)
    return sess, msgs, parts


def build_turns(msgs, parts):
    turns = []
    cur = None
    for idx, m in enumerate(msgs):
        if (m.role or "") == "user":
            cur = {
                "number": len(turns),
                "index": idx,
                "user": m,
                "messages": [(idx, m)],
                "parts": list(parts.get(m.id, [])),
            }
            turns.append(cur)
        elif cur is not None and (m.role or "") == "assistant":
            cur["messages"].append((idx, m))
            cur["parts"].extend(parts.get(m.id, []))
    return turns


# ---------- message helpers ----------
def token_stats(m):
    t = m.raw.get("tokens")
    if not isinstance(t, dict):
        t = {}
    cache = t.get("cache")
    if not isinstance(cache, dict):
        cache = {}
    inp = int(t.get("input") or 0)
    out = int(t.get("output") or 0)
    reasoning = int(t.get("reasoning") or 0)
    cache_read = int(cache.get("read") or t.get("cache_read") or 0)
    cache_write = int(cache.get("write") or t.get("cache_write") or 0)
    return {
        "input": inp,
        "output": out,
        "reasoning": reasoning,
        "cache_read": cache_read,
        "cache_write": cache_write,
        "ctx": inp + cache_read + cache_write,
        "billed": inp + out,
        "cost": float(m.raw.get("cost") or 0),
        "finish": m.raw.get("finish") or m.raw.get("rawFinish") or "",
    }


def part_text(p):
    if p.type not in ("text", "compaction"):
        return ""
    text = getattr(p, "text", None)  # PartSummary
    if isinstance(text, str):
        return text
    text = p.raw.get("text")  # Part
    return text if isinstance(text, str) else ""


def message_text(m, parts):
    if (m.role or "") == "user":
        text = m.raw.get("text")
        if isinstance(text, str) and text:
            return text
    texts = []
    for p in parts:
        text = part_text(p)
        if text:
            texts.append(text)
    if texts:
        return "\n".join(texts)
    # 少数旧会话把 text 放在 message.data.content[]
    content = m.raw.get("content")
    if isinstance(content, list):
        texts = [
            item.get("text") or ""
            for item in content
            if isinstance(item, dict) and item.get("type") == "text"
        ]
        return "\n".join(t for t in texts if t)
    return ""


def turn_user_text(turn):
    own = [p for p in turn["parts"] if p.message_id == turn["user"].id]
    return message_text(turn["user"], own)


def turn_final_text(turn):
    for _, m in reversed(turn["messages"]):
        if (m.role or "") != "assistant":
            continue
        texts = []
        for p in turn["parts"]:
            if p.message_id == m.id:
                text = part_text(p)
                if text:
                    texts.append(text)
        merged = "\n".join(texts)
        if merged.strip():
            return merged
    return ""


def turn_tool_parts(turn):
    return [p for p in turn["parts"] if p.type == "tool"]


def turn_tool_counts(turn):
    counts = Counter()
    for p in turn_tool_parts(turn):
        counts[(p.tool or getattr(p, "name", None) or "?").lower()] += 1
    return counts


def turn_ctx(turn):
    peak = 0
    for _, m in turn["messages"]:
        if (m.role or "") == "assistant":
            peak = max(peak, token_stats(m)["ctx"])
    return peak


def tool_input(p):
    if hasattr(p, "command"):  # PartSummary
        out = {}
        if p.command:
            out["command"] = p.command
        if p.file_path:
            out["filePath"] = p.file_path
        if p.path:
            out["path"] = p.path
        if p.pattern:
            out["pattern"] = p.pattern
        return out
    state = p.state or {}
    inp = state.get("input")
    return inp if isinstance(inp, dict) else {}


def tool_output(p):
    state = p.state or {}
    out = state.get("output")
    if isinstance(out, str):
        return out
    if out is not None:
        return json.dumps(out, ensure_ascii=False)
    content = state.get("content")
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return "\n".join(
            item.get("text", "")
            for item in content
            if isinstance(item, dict) and item.get("type") == "text"
        )
    return str(state.get("error") or "")


def tool_brief(p):
    inp = tool_input(p)
    for key in ("command", "filePath", "path", "pattern", "url", "description"):
        value = inp.get(key)
        if value:
            return str(value).replace("\n", " ")
    if inp:
        return json.dumps(inp, ensure_ascii=False)
    return ""


def turn_files(turn):
    files = []
    for p in turn_tool_parts(turn):
        name = (p.tool or "").lower()
        if name not in ("edit", "write", "patch"):
            continue
        if hasattr(p, "file_path"):  # PartSummary
            for value in (p.file_path, p.path):
                if value and value not in files:
                    files.append(value)
            continue
        inp = tool_input(p)
        for key in ("filePath", "path", "file"):
            value = inp.get(key)
            if isinstance(value, str) and value not in files:
                files.append(value)
        for value in inp.get("files") or []:
            if isinstance(value, str) and value not in files:
                files.append(value)
    return files


def turn_commands(turn):
    cmds = []
    for p in turn_tool_parts(turn):
        if (p.tool or "").lower() not in ("shell", "bash"):
            continue
        cmd = p.command if hasattr(p, "command") else tool_input(p).get("command")
        if isinstance(cmd, str) and cmd.strip():
            one = cut(cmd, 100)
            if one not in cmds:
                cmds.append(one)
    return cmds


def model_label(sess, msgs):
    value = sess.model
    if isinstance(value, str):
        try:
            value = json.loads(value)
        except ValueError:
            pass
    if isinstance(value, dict):
        ident = value.get("id") or value.get("modelID")
        provider = value.get("providerID") or value.get("provider")
        if ident:
            return f"{ident}@{provider}" if provider else str(ident)
    if isinstance(value, str) and value:
        return value
    for m in msgs:
        if (m.role or "") == "assistant":
            v = m.raw.get("model")
            if isinstance(v, dict) and v.get("id"):
                pid = v.get("providerID")
                return f"{v['id']}@{pid}" if pid else str(v["id"])
    return "?"


def agent_label(sess, msgs):
    if sess.agent:
        return str(sess.agent)
    for m in msgs:
        if (m.role or "") == "assistant" and m.raw.get("agent"):
            return str(m.raw["agent"])
    return "?"


def render_tool(p, trunc=160, full=False):
    name = p.tool or getattr(p, "name", None) or "?"
    if hasattr(p, "command"):  # PartSummary：不加载工具输出
        return [f"- tool `{name}`: {cut(tool_brief(p), 120) or '—'}"]
    inp = cut(tool_brief(p), 100)
    out = tool_output(p)
    suffix = f" → {fmt_bytes(len(out.encode()))}"
    lines = [f"- tool `{name}`: {inp}{suffix}"]
    if out and (full or trunc > 0):
        if full:
            lines.append(f"  ```\n{out}\n  ```")
        else:
            lines.append(f"  ```\n  {cut(out, trunc)}\n  ```")
    return lines


def print_part(p, full=False, max_text=4000, max_tool=2000, max_reason=300):
    if p.type in ("text", "compaction"):
        text = part_text(p)
        if text:
            print(cut_block(text, max_text if not full else len(text)))
            print()
    elif p.type == "reasoning":
        text = p.raw.get("text") or ""
        if text:
            print(f"thinking: {cut_block(text, max_reason if not full else len(text))}")
            print()
    elif p.type == "tool":
        state = p.state or {}
        out = tool_output(p)
        print(f"### tool `{p.tool or p.raw.get('name') or '?'}`")
        print(f"input: {tool_brief(p) or '—'}")
        print(f"output ({fmt_bytes(len(out.encode()))}):")
        print(out if full else cut(out, max_tool))
        print()
    elif p.type == "patch":
        files = p.raw.get("files") or []
        print(f"### patch {', '.join(files)}")
        print()


# ---------- commands ----------
def cmd_list(args):
    db = open_db()
    items = []
    for s in db.iter_sessions():
        if args.query:
            hay = f"{s.title} {s.id} {s.directory}".lower()
            if args.query.lower() not in hay:
                continue
        day = fmt_date(s.time_updated)
        if args.date and day != args.date:
            continue
        if args.since and day < args.since:
            continue
        if args.until and day > args.until:
            continue
        items.append(s)
        if len(items) >= args.limit:
            break

    if not items:
        print("（没有匹配的会话）")
        return

    print("| updated | title | id | msgs | directory |")
    print("|---|---|---|---|---|")
    for s in items:
        print(
            f"| {fmt_time(s.time_updated)} | {cell(s.title or '(untitled)', 60)} | "
            f"`{s.id}` | {message_count(db, s.id)} | {s.directory} |"
        )


def cmd_summary(args):
    db = open_db()
    sess, msgs, parts = load_session_data(db, args.session)
    turns = build_turns(msgs, parts)

    total_steps = sum(
        1 for m in msgs if (m.role or "") == "assistant"
    )
    total_tools = sum(1 for p in parts.values() for x in p if x.type == "tool")
    peak = max((turn_ctx(t) for t in turns), default=0)
    billed = 0
    cost = 0.0
    for m in msgs:
        if (m.role or "") == "assistant":
            st = token_stats(m)
            billed += st["billed"]
            cost += st["cost"]

    print(f"## {sess.title or '(untitled)'}")
    print(
        f"`{sess.id}` · {sess.directory} · {model_label(sess, msgs)} · "
        f"{agent_label(sess, msgs)} · {fmt_time(sess.time_created)} → {fmt_time(sess.time_updated)}"
    )
    print()
    print(
        f"**总览**：{len(turns)} 问 / {total_steps} 步 / {total_tools} 次工具 · "
        f"峰值 {fmt_tokens(peak)} tokens · 账单 {fmt_tokens(billed)} tokens · ${cost:.4f}"
    )
    print()
    print("| # | 问题 | 步 | 工具 | 结论 | ctx | 起始消息 |")
    print("|---|---|---|---|---|---|---|")

    if not turns:
        print(f"| — | （没有用户消息，共 {len(msgs)} 条） | — | — | — | — | — |")
    for t in turns:
        counts = turn_tool_counts(t)
        tools = " ".join(f"{n}×{c}" for n, c in sorted(counts.items(), key=lambda x: -x[1])[:3]) or "—"
        steps = sum(1 for _, m in t["messages"] if (m.role or "") == "assistant")
        answer = turn_final_text(t)
        print(
            f"| {t['number']} | {cell(turn_user_text(t), 40)} | {steps} | {tools} | "
            f"{cell(answer, 60) or '（无文字回复）'} | "
            f"{fmt_tokens(turn_ctx(t)) if turn_ctx(t) else '—'} | "
            f"`{t['user'].id}` (#{t['index']}) |"
        )
    print()
    print("下钻：`turn <session> <#>` 看一轮 · `step <session> <消息序号>` 看一步 · `context <session>` 看接手摘要 · `raw <session> <消息ID>` 看原文")


def cmd_audit(args):
    db = open_db()
    now = datetime.now()
    since = parse_day(args.since) if args.since else int((now - timedelta(days=14)).timestamp() * 1000)
    until = parse_day(args.until, end_of_day=True) if args.until else int(now.timestamp() * 1000) + 86400000
    if until <= since:
        die("--until 必须晚于 --since", 2)

    sessions = list(db.iter_sessions(since=since, until=until))
    exclude = set(args.exclude or [])
    if exclude:
        sessions = [s for s in sessions if s.id not in exclude]
    sessions.sort(key=lambda s: s.time_updated, reverse=True)
    top = max(1, args.top)

    total_sessions = len(sessions)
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

    for sess in sessions:
        msgs = list(db.iter_messages(sess.id))
        parts = list(db.iter_part_summaries(sess.id))
        parts_by_msg = defaultdict(list)
        for p in parts:
            parts_by_msg[p.message_id].append(p)

        turns = []
        cur = None
        for m in msgs:
            role = m.role or ""
            if role == "user":
                cur = {
                    "index": len(turns),
                    "user": m,
                    "messages": [m],
                    "start": m.time_created,
                    "end": m.time_created,
                }
                turns.append(cur)
            elif cur is not None and role == "assistant":
                cur["messages"].append(m)
                cur["end"] = m.time_created

        session_steps = sum(1 for m in msgs if (m.role or "") == "assistant")
        session_tools = sum(1 for p in parts if p.type == "tool")
        total_users += len(turns)
        total_steps += session_steps
        total_tools += session_tools

        file_counts = Counter()
        for p in parts:
            if p.type != "tool":
                continue
            if (p.status or "").lower() in ("error", "failed"):
                total_errors += 1
            name = (p.tool or "").lower()
            if name in ("read", "edit", "write", "patch"):
                fp = p.file_path or p.path
                if fp:
                    action = "edit" if name in ("edit", "write") else name
                    file_counts[(action, fp)] += 1
            if name in ("shell", "bash"):
                shell["total"] += 1
                cmd = (p.command or "").strip()
                if cmd.startswith("cd "):
                    shell["cd"] += 1
                if p.workdir:
                    shell["workdir"] += 1
                if re.search(r"(?:^|&&\s*)timeout\s", cmd):
                    shell["timeout"] += 1
                probe = re.sub(r"^cd\s+\S+\s*&&\s*", "", cmd)
                if re.match(r"^(sed|grep|ls|cat|head|tail|find|git\s+(status|diff|log|show)|du|wc)\b", probe):
                    shell["inspect"] += 1

        for (action, fp), count in file_counts.items():
            if count >= 5:
                repeated_files.append(
                    {
                        "count": count,
                        "action": action,
                        "file": fp,
                        "session_id": sess.id,
                        "session": sess.title or "(untitled)",
                    }
                )

        turn_steps = []
        for t in turns:
            steps = sum(1 for m in t["messages"] if (m.role or "") == "assistant")
            tools = 0
            for m in t["messages"]:
                if (m.role or "") == "assistant":
                    tools += sum(1 for p in parts_by_msg.get(m.id, []) if p.type == "tool")
            turn_steps.append(steps)
            if steps >= 20:
                long_turns += 1
                long_steps += steps
                top_turns.append(
                    {
                        "steps": steps,
                        "tools": tools,
                        "session_id": sess.id,
                        "session": sess.title or "(untitled)",
                        "turn": t["index"],
                        "start": fmt_time(t["start"]),
                        "minutes": round((t["end"] - t["start"]) / 60000, 1),
                        "session_steps": session_steps,
                        "user": cut(message_text(t["user"], parts_by_msg.get(t["user"].id, [])), 120),
                    }
                )

        max_steps = max(turn_steps, default=0)
        if max_steps >= 20:
            long_turn_sessions += 1
            if session_steps and max_steps / session_steps >= 0.5:
                dominant_sessions += 1
        if len(turns) >= 20:
            user20_sessions += 1
        if max_steps >= 100:
            buckets["100+"] += 1
        elif max_steps >= 50:
            buckets["50-99"] += 1
        elif max_steps >= 20:
            buckets["20-49"] += 1
        elif max_steps >= 10:
            buckets["10-19"] += 1
        else:
            buckets["<10"] += 1

    top_turns.sort(key=lambda x: (-x["steps"], -x["tools"]))
    repeated_files.sort(key=lambda x: (-x["count"], x["file"]))
    top_turns = top_turns[:top]
    repeated_files = repeated_files[:top]

    shell_total = shell["total"]
    shell_pct = lambda n: f"{n / shell_total * 100:.1f}%" if shell_total else "0.0%"
    error_pct = total_errors / total_tools * 100 if total_tools else 0.0
    long_share = long_steps / total_steps * 100 if total_steps else 0.0

    if args.json:
        data = {
            "window": {
                "since": fmt_date(since),
                "until": fmt_date(until),
                "since_ms": since,
                "until_ms": until,
            },
            "totals": {
                "sessions": total_sessions,
                "user_turns": total_users,
                "assistant_steps": total_steps,
                "tool_calls": total_tools,
                "errors": total_errors,
                "error_rate": round(error_pct, 2),
            },
            "buckets": dict(buckets),
            "long_turns": {
                "sessions": long_turn_sessions,
                "turns": long_turns,
                "steps": long_steps,
                "step_share": round(long_share, 1),
                "dominant_sessions": dominant_sessions,
            },
            "user_turns": {
                "sessions_ge_20": user20_sessions,
            },
            "top_turns": top_turns,
            "repeated_files": repeated_files,
            "shell": {
                "total": shell_total,
                "cd": shell["cd"],
                "cd_ratio": round(shell["cd"] / shell_total * 100, 1) if shell_total else 0.0,
                "workdir": shell["workdir"],
                "workdir_ratio": round(shell["workdir"] / shell_total * 100, 1) if shell_total else 0.0,
                "inspect": shell["inspect"],
                "inspect_ratio": round(shell["inspect"] / shell_total * 100, 1) if shell_total else 0.0,
                "timeout": shell["timeout"],
            },
        }
        print(json.dumps(data, ensure_ascii=False, indent=2))
        return

    print(f"# 会话效率审计（{fmt_date(since)} → {fmt_date(until)}）")
    print()
    print("## 总览")
    print("| 指标 | 值 |")
    print("|---|---:|")
    print(f"| 会话 | {total_sessions} |")
    print(f"| 用户轮次 | {total_users} |")
    print(f"| assistant 步数 | {total_steps} |")
    print(f"| 工具调用 | {total_tools} |")
    print(f"| 工具错误 | {total_errors}（{error_pct:.2f}%） |")
    print()
    print("## 长轮")
    print(f"- 有 ≥20 步长轮的会话：**{long_turn_sessions}/{total_sessions}**")
    print(f"- ≥20 步轮次：**{long_turns}**，占全部步数 **{long_share:.1f}%**")
    print(f"- 主导长轮（最大单轮 ≥20 步且占会话 ≥50%）：**{dominant_sessions}**")
    print(f"- ≥20 用户轮次的会话：**{user20_sessions}**")
    print()
    print("| 单轮最大步数 | 会话数 |")
    print("|---|---:|")
    for key in ("100+", "50-99", "20-49", "10-19", "<10"):
        print(f"| {key} | {buckets.get(key, 0)} |")
    print()
    print("## 长轮 Top")
    print("| # | 会话 | 最大单轮 | 该轮工具 | 会话步数 | 开始 | 用户请求 |")
    print("|---|---|---:|---:|---:|---|---|")
    for i, t in enumerate(top_turns, 1):
        print(
            f"| {i} | {cell(t['session'], 36)} | {t['steps']} | {t['tools']} | "
            f"{t.get('session_steps', '—')} | {t['start']} | {cell(t['user'], 60)} |"
        )
    print()
    print("## 重复文件")
    print("| 次数 | 操作 | 文件 | 会话 |")
    print("|---:|---|---|---|")
    for r in repeated_files:
        print(f"| {r['count']} | {r['action']} | {cell(r['file'], 80)} | {cell(r['session'], 30)} |")
    print()
    print("## shell 模式")
    print("| 指标 | 次数 | 占比 |")
    print("|---|---:|---:|")
    print(f"| total | {shell_total} | 100% |")
    print(f"| cd 开头 | {shell['cd']} | {shell_pct(shell['cd'])} |")
    print(f"| workdir | {shell['workdir']} | {shell_pct(shell['workdir'])} |")
    print(f"| 检查类命令 | {shell['inspect']} | {shell_pct(shell['inspect'])} |")
    print(f"| timeout | {shell['timeout']} | {shell_pct(shell['timeout'])} |")


def cmd_turn(args):
    db = open_db()
    _, msgs, parts = load_session_data(db, args.session, full=args.full)
    turns = build_turns(msgs, parts)
    if not (0 <= args.turn < len(turns)):
        die(f"turn 超出范围：0..{len(turns) - 1}", 2)
    t = turns[args.turn]

    print(f"## Turn {args.turn} · {cut(turn_user_text(t), 60)}")
    print(
        f"用户消息 `{t['user'].id}` (#{t['index']}) · "
        f"{sum(1 for _, m in t['messages'] if (m.role or '') == 'assistant')} 步 · "
        f"ctx {fmt_tokens(turn_ctx(t))} · {fmt_time(t['user'].time_created)}"
    )
    files = turn_files(t)
    if files:
        print(f"改过：{', '.join(files)}")
    commands = turn_commands(t)
    if commands:
        shown = " | ".join(commands[:3])
        more = f" …(+{len(commands) - 3})" if len(commands) > 3 else ""
        print(f"命令：{shown}{more}")
    print()

    for idx, m in t["messages"]:
        role = m.role or "?"
        print(f"### #{idx} {role}")
        if role == "user":
            print(cut_block(message_text(m, parts.get(m.id, [])), 4000 if not args.full else 100000))
        else:
            text = message_text(m, parts.get(m.id, []))
            if text:
                print(cut_block(text, 800 if not args.full else 100000))
            for p in parts.get(m.id, []):
                if p.type == "tool":
                    for line in render_tool(p, trunc=120, full=args.full):
                        print(line)
            if not text and not any(p.type == "tool" for p in parts.get(m.id, [])):
                print("（无文字/工具）")
        print()


def resolve_message(msgs, value):
    if value.startswith("msg_"):
        for idx, m in enumerate(msgs):
            if m.id == value:
                return idx, m
        die(f"消息不存在：{value}", 2)
    try:
        idx = int(value)
    except ValueError:
        die(f"消息序号必须是整数或 msg_ id：{value}", 2)
    if not (0 <= idx < len(msgs)):
        die(f"消息序号超出范围：0..{len(msgs) - 1}", 2)
    return idx, msgs[idx]


def cmd_step(args):
    db = open_db()
    _, msgs, _ = load_session_data(db, args.session)
    idx, m = resolve_message(msgs, args.index)
    st = token_stats(m)

    print(f"## Step #{idx} · {m.role or '?'}")
    print(f"`{m.id}` · {fmt_time(m.time_created)}")
    print(
        f"tokens: in {st['input']:,} · cache {st['cache_read'] + st['cache_write']:,} · "
        f"out {st['output']:,} · reasoning {st['reasoning']:,} · "
        f"finish `{st['finish'] or '—'}` · ${st['cost']:.4f}"
    )
    print()

    mparts = list(db.iter_message_parts(m.id))
    if (m.role or "") == "user":
        text = message_text(m, mparts)
        if text and not any(p.type in ("text", "compaction") for p in mparts):
            print(text)
    elif not mparts:
        text = message_text(m, [])
        if text:
            print(text)
    for p in mparts:
        print_part(p, full=args.full)

    if args.system:
        print("\n（SQLite 模式：请求系统提示快照不可用；需要时用 workbench 7799，本命令未接入）")


def cmd_context(args):
    db = open_db()
    sess, msgs, parts = load_session_data(db, args.session)
    turns = build_turns(msgs, parts)
    hard_limit = max(2000, args.max_bytes)
    max_bytes = max(2000, hard_limit - 160)  # 给末尾截断提示留空间
    lines = []
    used = 0

    def add(text, truncate=False):
        nonlocal used
        if text is None:
            return True
        raw = text.encode("utf-8")
        remain = max_bytes - used
        if len(raw) > remain:
            if not truncate or remain < 200:
                return False
            text = raw[: remain - 20].decode("utf-8", "ignore") + "\n…（截断）"
            raw = text.encode("utf-8")
        lines.append(text)
        used += len(raw)
        return True

    total_steps = sum(1 for m in msgs if (m.role or "") == "assistant")
    total_tools = sum(1 for ps in parts.values() for p in ps if p.type == "tool")
    add(f"# 会话接手摘要：{sess.title or '(untitled)'}")
    add(
        f"`{sess.id}` · {sess.directory} · {model_label(sess, msgs)} · "
        f"{agent_label(sess, msgs)} · {fmt_time(sess.time_created)} → {fmt_time(sess.time_updated)}"
    )
    add(f"**总览**：{len(turns)} 问 / {total_steps} 步 / {total_tools} 次工具")
    add("")

    last_answer = ""
    for t in reversed(turns):
        last_answer = turn_final_text(t)
        if last_answer.strip():
            break
    add("## 最后结论")
    if last_answer.strip():
        add(cut_block(last_answer, 4000), truncate=True)
    else:
        add("（没有 assistant 文字回复）")
    add("")

    add("## 用户请求（按时间）")
    for t in turns:
        text = turn_user_text(t).strip() or "（空）"
        add(f"### Turn {t['number']} · {cut(text, 80)}")
        add(cut_block(text, 600), truncate=True)
        add("")

    add("## 改过文件")
    all_files = []
    for t in turns:
        for f in turn_files(t):
            if f not in all_files:
                all_files.append(f)
    if all_files:
        for f in all_files[:30]:
            if not add(f"- {f}"):
                break
        if len(all_files) > 30:
            add(f"- …（共 {len(all_files)} 个）")
    else:
        add("（没有 edit/write/patch 记录）")
    add("")

    add("## 工具统计")
    counts = Counter()
    for ps in parts.values():
        for p in ps:
            if p.type == "tool":
                counts[(p.tool or getattr(p, "name", None) or "?").lower()] += 1
    if counts:
        add(" · ".join(f"{n}×{c}" for n, c in counts.most_common(12)))
    else:
        add("（没有工具调用）")
    add("")

    recent = max(1, args.recent)
    add(f"## 最近 {min(recent, len(turns))} 轮")
    for t in turns[-recent:]:
        text = turn_user_text(t).strip() or "（空）"
        add(f"### Turn {t['number']} · {cut(text, 60)}")
        answer = turn_final_text(t)
        add(f"AI：{cut(answer, 300) if answer else '（无文字回复）'}", truncate=True)
        cmds = turn_commands(t)
        if cmds:
            add(f"命令：{cmds[0]}", truncate=True)
        add("")

    if used >= max_bytes - 100:
        lines.append(f"\n…（已按 {hard_limit} 字节截断；完整内容用 summary/turn）")
    lines.append("\n> 接手摘要，不是审计；关键结论请用 summary / turn 核对。")
    print("\n".join(lines))


def cmd_raw(args):
    db = open_db()
    _, msgs, _ = load_session_data(db, args.session)
    idx, m = resolve_message(msgs, args.message)
    st = token_stats(m)

    print(f"## {m.role or '?'} · #{idx}")
    print(f"`{m.id}` · session `{args.session}` · {fmt_time(m.time_created)}")
    if (m.role or "") == "assistant":
        print(
            f"tokens: in {st['input']:,} · cache {st['cache_read'] + st['cache_write']:,} · "
            f"out {st['output']:,} · finish `{st['finish'] or '—'}` · ${st['cost']:.4f}"
        )
    print()

    mparts = list(db.iter_message_parts(m.id))
    if (m.role or "") == "user":
        text = message_text(m, mparts)
        if text and not any(p.type in ("text", "compaction") for p in mparts):
            print(text)
            print()
    elif not mparts:
        text = message_text(m, [])
        if text:
            print(text)
            print()
    for p in mparts:
        print_part(p, full=args.full)


def main():
    ap = argparse.ArgumentParser(prog="session.py", description="读取本机 opencode 会话（SQLite 优先）")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("list", help="按标题/日期找会话")
    p.add_argument("query", nargs="?", default="")
    p.add_argument("--date", help="YYYY-MM-DD")
    p.add_argument("--since", help="YYYY-MM-DD，更新时间下限（含）")
    p.add_argument("--until", help="YYYY-MM-DD，更新时间上限（含）")
    p.add_argument("--limit", type=int, default=10)
    p.set_defaults(func=cmd_list)

    p = sub.add_parser("summary", help="整场会话摘要（默认）")
    p.add_argument("session")
    p.set_defaults(func=cmd_summary)

    p = sub.add_parser("turn", help="某一轮的对话")
    p.add_argument("session")
    p.add_argument("turn", type=int)
    p.add_argument("--full", action="store_true", help="不截断文字和工具输出")
    p.set_defaults(func=cmd_turn)

    p = sub.add_parser("step", help="某一步的 tokens + parts")
    p.add_argument("session")
    p.add_argument("index", help="消息序号（summary 里的 #N）或 msg_ id")
    p.add_argument("--system", action="store_true", help="保留参数；SQLite 模式无请求快照")
    p.add_argument("--full", action="store_true", help="工具输出不截断")
    p.set_defaults(func=cmd_step)

    p = sub.add_parser("context", help="接手摘要：最后结论 + 用户请求 + 改过文件")
    p.add_argument("session")
    p.add_argument("--max-bytes", type=int, default=12000)
    p.add_argument("--recent", type=int, default=3)
    p.set_defaults(func=cmd_context)

    p = sub.add_parser("audit", help="会话效率审计：长轮 / 重复文件 / shell 模式")
    p.add_argument("--since", help="YYYY-MM-DD，默认 14 天前")
    p.add_argument("--until", help="YYYY-MM-DD，默认今天")
    p.add_argument("--top", type=int, default=10)
    p.add_argument("--exclude", action="append", metavar="SESSION", help="排除会话，可重复")
    p.add_argument("--json", action="store_true")
    p.set_defaults(func=cmd_audit)

    p = sub.add_parser("raw", help="单条消息原文")
    p.add_argument("session")
    p.add_argument("message", help="消息序号或 msg_ id")
    p.add_argument("--full", action="store_true")
    p.set_defaults(func=cmd_raw)

    args = ap.parse_args()
    try:
        args.func(args)
    except BrokenPipeError:
        # 管道给 head/less 时提前关闭；不要打 traceback。
        try:
            sys.stdout.close()
        finally:
            os._exit(0)


if __name__ == "__main__":
    main()
