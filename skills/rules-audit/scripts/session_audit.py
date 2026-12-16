#!/usr/bin/env python3
"""session_audit: read-only session efficiency audit for a date window.

Aggregates long turns / repeated file access / shell command patterns from the
local opencode SQLite DB. Method and thresholds live in
`skills/rules-audit/references/audit/README.md`.

Data source: ~/.local/share/opencode/opencode.db (read-only).
"""

import argparse
import json
import os
import re
import sys
from collections import Counter, defaultdict
from datetime import datetime, timedelta

LIB_DIR = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", "..", "..", "lib"))
if LIB_DIR not in sys.path:
    sys.path.insert(0, LIB_DIR)

from opencode_db import DB as OpenCodeDB  # noqa: E402

DB_PATH = os.environ.get("OPENCODE_DB", os.path.expanduser("~/.local/share/opencode/opencode.db"))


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
    content = m.raw.get("content")
    if isinstance(content, list):
        texts = [
            item.get("text") or ""
            for item in content
            if isinstance(item, dict) and item.get("type") == "text"
        ]
        return "\n".join(t for t in texts if t)
    return ""


# 只抓明确纠正语境，避免“恢复/回退/不行/有问题”等业务词误报。
CORRECTION_RE = re.compile(
    r"(不对[，。,.!！\s]|说错了|理解错了|你错了|(?<!出)错了[，。,.!！\s]|不是这样|重来|重新做|撤销|发错|漏了|没解决|还是不行|改错|修错)"
)

POP_LABELS = {
    "main": "主会话",
    "subagent_doc_write": "子 Agent（doc-write）",
    "subagent_other": "子 Agent（其他）",
}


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

DOC_WRITE_MARKERS = ("只写文档", "文档写入", "只落字", "不改脚本", "不改脚本/配置", "只改文档", "subagent spawned")


def is_doc_write_subagent(sess, turns, parts_by_msg):
    """Best-effort tag for doc-write subagents (subagent multi-section edits are expected)."""
    if not sess.parent_id:
        return False
    title = sess.title or ""
    first_text = ""
    if turns:
        first_text = message_text(turns[0]["user"], parts_by_msg.get(turns[0]["user"].id, []))
    hay = f"{title} {first_text}".lower()
    return any(m in hay for m in DOC_WRITE_MARKERS)

TASK_CATEGORIES = [
    ("rules-skill", "规则/skill/会话", ("规则", "skill", "agents", "claude", "rules-audit", "write-doc", "会话", "审计", "复盘", "memory")),
    ("docs", "文档/台账", ("文档", "台账", "记录", "site_records", "site_infos", "收口", "迁移", "整理", "readme", "收口")),
    ("release-deploy", "发版/部署/升级", ("nacos", "升级", "发版", "发布", "补丁", "patch", "镜像", "安装", "部署", "刷机", "firmware", "tmpfs", "端口")),
    ("troubleshoot", "排障/验证", ("异常", "排查", "报错", "失败", "回执", "修复", "定位", "验证", "卡死", "退出", "占用", "慢")),
    ("code-review", "代码/审核", ("审核", "review", "代码", "diff", "拆分", "实现", "提交", ".go", "函数")),
]


def classify_task(title, directory):
    """Coarse task category from title/directory (heuristic, for grouping only)."""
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


def cmd_audit(args):
    db = open_db()
    now = datetime.now()
    since = parse_day(args.since) if args.since else int((now - timedelta(days=14)).timestamp() * 1000)
    if args.until:
        until = parse_day(args.until, end_of_day=True)
    else:
        today = now.replace(hour=0, minute=0, second=0, microsecond=0)
        until = int((today + timedelta(days=1)).timestamp() * 1000) - 1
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
    total_turns = 0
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

        category, category_label = classify_task(sess.title, sess.directory)
        doc_write = is_doc_write_subagent(sess, turns, parts_by_msg)
        pop = "main" if not sess.parent_id else ("subagent_doc_write" if doc_write else "subagent_other")
        ps = pop_stats[pop]
        ps["sessions"] += 1
        ts = task_stats.setdefault(
            category,
            {
                "label": category_label,
                "sessions": 0,
                "long_turn_sessions": 0,
                "high_friction_turns": 0,
                "max_steps": [],
            },
        )
        ts["sessions"] += 1
        total_turns += len(turns)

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
                    action = "edit" if name in ("edit", "write") else name
                    file_counts[(action, fp)] += 1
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
            max_edit = max(edit_counts.values(), default=0)
            max_read = max(read_counts.values(), default=0)
            max_cmd = max(cmd_counts.values(), default=0)
            user_text = message_text(t["user"], parts_by_msg.get(t["user"].id, []))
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
            if t["index"] > 0 and CORRECTION_RE.search(user_text or ""):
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
                        "session_id": sess.id,
                        "session": sess.title or "(untitled)",
                        "turn": t["index"],
                        "start": fmt_time(t["start"]),
                        "max_edit": max_edit,
                        "max_read": max_read,
                        "max_cmd": max_cmd,
                        "errors": turn_errors,
                        "user": cut(user_text, 120),
                        "subagent": bool(sess.parent_id),
                        "doc_write": doc_write,
                        "population": pop,
                    }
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
                        "user": cut(user_text, 120),
                    }
                )

        max_steps = max(turn_steps, default=0)
        task_stats[category]["max_steps"].append(max_steps)
        if max_steps >= 20:
            long_turn_sessions += 1
            ps["long_turn_sessions"] += 1
            task_stats[category]["long_turn_sessions"] += 1
            if session_steps and max_steps / session_steps >= 0.5:
                dominant_sessions += 1
                ps["dominant_sessions"] += 1
        if len(turns) >= 20:
            user20_sessions += 1
            ps["user20_sessions"] += 1
        if max_steps >= 100:
            bucket = "100+"
        elif max_steps >= 50:
            bucket = "50-99"
        elif max_steps >= 20:
            bucket = "20-49"
        elif max_steps >= 10:
            bucket = "10-19"
        else:
            bucket = "<10"
        buckets[bucket] += 1
        ps["buckets"][bucket] += 1

    top_turns.sort(key=lambda x: (-x["steps"], -x["tools"]))
    repeated_files.sort(key=lambda x: (-x["count"], x["file"]))
    friction_turns.sort(key=lambda x: (-x["signal_count"], -x["steps"], -x["tools"], x["session_id"], x["turn"]))
    short_high_friction_turns = sum(1 for x in friction_turns if x["steps"] < 20)
    short_high_friction_non_doc_turns = sum(1 for x in friction_turns if x["steps"] < 20 and not x.get("doc_write"))
    long_high_friction_turns = sum(1 for x in friction_turns if x["steps"] >= 20)
    doc_write_high_friction_turns = friction_counts["doc_write_high_friction_turns"]
    high_friction_turns_total = friction_counts["high_friction_turns"]
    high_friction_ratio = high_friction_turns_total / total_turns * 100 if total_turns else 0.0
    task_out = {}
    for key, st in task_stats.items():
        task_out[key] = {
            "label": st["label"],
            "sessions": st["sessions"],
            "long_turn_sessions": st["long_turn_sessions"],
            "high_friction_turns": st["high_friction_turns"],
            "median_max_steps": median(st["max_steps"]),
            "p90_max_steps": p90(st["max_steps"]),
        }
    top_friction = friction_turns[:top]
    top_turns = top_turns[:top]
    repeated_files = repeated_files[:top]

    populations_out = {}
    for key, label in POP_LABELS.items():
        ps = pop_stats[key]
        turns_n = ps["user_turns"]
        pop_shell_total = ps["shell"]["total"]
        pop_high = ps["friction"]["high_friction_turns"]
        pop_long_share = ps["long_steps"] / ps["assistant_steps"] * 100 if ps["assistant_steps"] else 0.0
        pop_error_rate = ps["errors"] / ps["tool_calls"] * 100 if ps["tool_calls"] else 0.0
        pct = lambda n, d: round(n / d * 100, 1) if d else 0.0
        populations_out[key] = {
            "label": label,
            "totals": {
                "sessions": ps["sessions"],
                "user_turns": turns_n,
                "assistant_steps": ps["assistant_steps"],
                "tool_calls": ps["tool_calls"],
                "errors": ps["errors"],
                "error_rate": round(pop_error_rate, 2),
            },
            "buckets": {k: ps["buckets"].get(k, 0) for k in ("100+", "50-99", "20-49", "10-19", "<10")},
            "long_turns": {
                "sessions": ps["long_turn_sessions"],
                "sessions_ratio": pct(ps["long_turn_sessions"], ps["sessions"]),
                "turns": ps["long_turns"],
                "steps": ps["long_steps"],
                "step_share": round(pop_long_share, 1),
                "dominant_sessions": ps["dominant_sessions"],
            },
            "user_turns": {
                "sessions_ge_20": ps["user20_sessions"],
            },
            "friction": {
                "turns": turns_n,
                "high_friction_turns": pop_high,
                "high_friction_ratio": pct(pop_high, turns_n),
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
                "total": pop_shell_total,
                "cd": ps["shell"]["cd"],
                "cd_ratio": pct(ps["shell"]["cd"], pop_shell_total),
                "workdir": ps["shell"]["workdir"],
                "workdir_ratio": pct(ps["shell"]["workdir"], pop_shell_total),
                "inspect": ps["shell"]["inspect"],
                "inspect_ratio": pct(ps["shell"]["inspect"], pop_shell_total),
                "timeout": ps["shell"]["timeout"],
            },
        }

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
            "friction": {
                "turns": total_turns,
                "high_friction_turns": high_friction_turns_total,
                "high_friction_ratio": round(high_friction_ratio, 1),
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
            "top_turns": top_turns,
            "repeated_files": repeated_files,
            "friction_turns": top_friction,
            "short_friction_turns": [x for x in friction_turns if x["steps"] < 20][:top],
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
    print("> 步数仅用于筛查候选；效率判断需结合摩擦信号、任务类型与结果复核（见 references/audit/README.md）。")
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
    print("## 分层汇总（主会话 / 子 Agent）")
    print()
    print("> 趋势对比只用同口径（主会话对主会话，或全量对全量）；不要把主会话基线直接对比含子 Agent 的全量复测。")
    print()
    print("| 口径 | 会话 | 用户轮次 | assistant 步数 | 工具调用 | 工具错误率 | 有 ≥20 步长轮会话 | 长轮步数占比 | cd 占比 | 高摩擦轮 |")
    print("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for key in ("main", "subagent_doc_write", "subagent_other"):
        x = populations_out[key]
        t = x["totals"]
        lt = x["long_turns"]
        print(
            f"| {x['label']} | {t['sessions']} | {t['user_turns']} | {t['assistant_steps']} | {t['tool_calls']} | "
            f"{t['error_rate']:.2f}% | {lt['sessions']}（{lt['sessions_ratio']:.1f}%） | {lt['step_share']:.1f}% | "
            f"{x['shell']['cd_ratio']:.1f}% | {x['friction']['high_friction_turns']}（{x['friction']['high_friction_ratio']:.1f}%） |"
        )
    print(
        f"| 全量 | {total_sessions} | {total_users} | {total_steps} | {total_tools} | {error_pct:.2f}% | "
        f"{long_turn_sessions}（{long_turn_sessions / total_sessions * 100 if total_sessions else 0:.1f}%） | "
        f"{long_share:.1f}% | {shell_pct(shell['cd'])} | {high_friction_turns_total}（{high_friction_ratio:.1f}%） |"
    )
    print()
    print("## 步数筛查（参考线，不等同效率判定）")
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
    print("## 摩擦信号")
    print("| 指标 | 值 |")
    print("|---|---:|")
    print(f"| 用户轮次（总） | {total_turns} |")
    print(f"| 高摩擦轮（≥2 项信号） | {high_friction_turns_total}（{high_friction_ratio:.1f}%） |")
    print(f"| 其中 doc-write 子 Agent | {doc_write_high_friction_turns} |")
    print(f"| 其中短轮高摩擦（<20 步） | {short_high_friction_turns}（非 doc-write：{short_high_friction_non_doc_turns}） |")
    print(f"| 其中长轮高摩擦（≥20 步） | {long_high_friction_turns} |")
    print(f"| 长轮无摩擦信号（≥20 步，0 项） | {long_low_friction_turns} |")
    print(f"| 重复编辑轮（同文件 ≥5 次） | {friction_counts['repeat_edit_turns']} |")
    print(f"| 重复读取轮（同文件 ≥5 次） | {friction_counts['repeat_read_turns']} |")
    print(f"| 重复命令轮（同命令 ≥3 次） | {friction_counts['repeat_cmd_turns']} |")
    print(f"| 工具错误轮（≥2 次错误） | {friction_counts['error_turns']} |")
    print(f"| 疑似用户纠正轮（启发式） | {friction_counts['user_correction_turns']} |")
    print(f"| 工具错误率 | {total_errors} / {total_tools}（{error_pct:.2f}%） |")
    print()
    print("## 任务类型（自动粗分，供参考）")
    print("| 类型 | 会话 | 有 ≥20 步长轮会话 | 高摩擦轮 | 最大单轮中位数 | P90 |")
    print("|---|---:|---:|---:|---:|---:|")
    for key in ("rules-skill", "docs", "release-deploy", "troubleshoot", "code-review", "other"):
        if key in task_out:
            x = task_out[key]
            print(
                f"| {x['label']} | {x['sessions']} | {x['long_turn_sessions']} | "
                f"{x['high_friction_turns']} | {x['median_max_steps']} | {x['p90_max_steps']} |"
            )
    print()
    print("## 短轮高摩擦候选（<20 步且 ≥2 项信号；doc-write 子 Agent 单列）")
    short_rows = [x for x in friction_turns if x["steps"] < 20][:top]
    if not short_rows:
        print("（无）")
    else:
        print("| # | 会话 | 类型 | 轮次 | 步 | 信号 | 最大编辑/读取/命令 | 错误 | 用户请求 |")
        print("|---|---|---|---:|---:|---|---|---:|---|")
        for i, t in enumerate(short_rows, 1):
            kind = "doc-write子Agent" if t.get("doc_write") else ("子Agent" if t.get("subagent") else "主会话")
            print(
                f"| {i} | {cell(t['session'], 30)} | {kind} | {t['turn']} | {t['steps']} | "
                f"{'、'.join(t['signals'])} | {t['max_edit']}/{t['max_read']}/{t['max_cmd']} | "
                f"{t['errors']} | {cell(t['user'], 50)} |"
            )
    print()
    print("## 高摩擦候选 Top")
    print("| # | 会话 | 类型 | 轮次 | 步 | 工具 | 信号 | 最大编辑/读取/命令 | 错误 | 用户请求 |")
    print("|---|---|---|---:|---:|---:|---|---|---:|---|")
    for i, t in enumerate(top_friction, 1):
        kind = "doc-write子Agent" if t.get("doc_write") else ("子Agent" if t.get("subagent") else "主会话")
        print(
            f"| {i} | {cell(t['session'], 30)} | {kind} | {t['turn']} | {t['steps']} | {t['tools']} | "
            f"{'、'.join(t['signals'])} | {t['max_edit']}/{t['max_read']}/{t['max_cmd']} | "
            f"{t['errors']} | {cell(t['user'], 50)} |"
        )
    print()
    print("## 长轮筛查 Top（仅按步数排序，不等于异常）")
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


def main():
    ap = argparse.ArgumentParser(prog="session_audit.py", description="会话效率审计：长轮 / 重复文件 / shell 模式")
    ap.add_argument("--since", help="YYYY-MM-DD，默认 14 天前")
    ap.add_argument("--until", help="YYYY-MM-DD，默认今天")
    ap.add_argument("--top", type=int, default=10)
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
