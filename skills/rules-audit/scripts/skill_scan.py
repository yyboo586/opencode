#!/usr/bin/env python3
"""skill_scan: mechanical skill-usage scan across OpenCode and agy sessions.

Reads local opencode SQLite DB and/or Antigravity CLI (agy) transcript.jsonl
logs (strictly read-only), builds skill -> session index, and computes
deterministic per-session friction / error / shell signals. Method and
deep-review policy live in `references/skill-audit.md`.

Usage:
    python3 skill_scan.py [--source {both,opencode,agy}]
                          [--since YYYY-MM-DD] [--until YYYY-MM-DD]
                          [--exclude SESSION ...] [--low-max 10] [--mid-max 30]
                          [--json]

Exit code: 0 = ok; 2 = usage/IO error.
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

import _agy_reader as agy  # noqa: E402
import session_audit as sa  # noqa: E402

EXCLUDED_SKILLS = {"archify", "grill-me", "web-tools-guide"}
GLOBAL_SKILLS_DIR = os.path.abspath(os.path.join(SCRIPT_DIR, "..", ".."))
HEREDOC_RE = re.compile(r"<<-?\s*[\w'\"]")


def list_installed_global_skills(skills_dir=GLOBAL_SKILLS_DIR):
    if not os.path.isdir(skills_dir):
        return []
    names = []
    for entry in sorted(os.listdir(skills_dir)):
        if entry.lower() in EXCLUDED_SKILLS:
            continue
        full = os.path.join(skills_dir, entry)
        if os.path.isdir(full) and os.path.isfile(os.path.join(full, "SKILL.md")):
            names.append(entry)
    return names
AGY_READ_TOOLS = {"read_file", "view_file"}
AGY_EDIT_TOOLS = {"edit_file", "write_file", "replace_file_content", "multi_replace_file_content", "write_to_file"}
AGY_SHELL_TOOLS = {"run_command", "bash", "execute_command"}


def skill_name(call):
    inp = call.input if isinstance(call.input, dict) else {}
    name = inp.get("id") or inp.get("name") or "(unknown)"
    return str(name).strip() or "(unknown)"


def analyze_session(db, sess):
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
            }
            turns.append(cur)
        elif cur is not None and role == "assistant":
            cur["messages"].append(m)

    doc_write = sa.is_doc_write_subagent(sess, turns, parts_by_msg)
    population = "main" if not sess.parent_id else (
        "subagent_doc_write" if doc_write else "subagent_other"
    )

    tool_calls = 0
    tool_errors = 0
    shell_total = 0
    shell_cd = 0
    shell_timeout = 0
    shell_heredoc = 0
    for p in parts:
        if p.type != "tool":
            continue
        tool_calls += 1
        if (p.status or "").lower() in ("error", "failed"):
            tool_errors += 1
        name = (p.tool or "").lower()
        if name in ("shell", "bash"):
            shell_total += 1
            cmd = (p.command or "").strip()
            if cmd.startswith("cd "):
                shell_cd += 1
            if re.search(r"(?:^|&&\s*)timeout\s", cmd):
                shell_timeout += 1
            if HEREDOC_RE.search(cmd):
                shell_heredoc += 1

    skill_invocations = Counter()
    skill_errors = 0
    for call in db.iter_tool_calls(sess.id):
        if (call.tool or "").lower() != "skill":
            continue
        name = skill_name(call)
        skill_invocations[name] += 1
        if (call.status or "").lower() in ("error", "failed"):
            skill_errors += 1

    correction_turns = 0
    high_friction_turns = 0
    repeat_edit_turns = 0
    repeat_read_turns = 0
    repeat_cmd_turns = 0
    error_turns = 0
    friction_details = []
    for t in turns:
        steps = sum(1 for m in t["messages"] if (m.role or "") == "assistant")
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
        user_text = sa.message_text(t["user"], parts_by_msg.get(t["user"].id, []))
        signals = []
        if max_edit >= 5:
            signals.append("重复编辑")
            repeat_edit_turns += 1
        if max_read >= 5:
            signals.append("重复读取")
            repeat_read_turns += 1
        if max_cmd >= 3:
            signals.append("重复命令")
            repeat_cmd_turns += 1
        if turn_errors >= 2:
            signals.append("工具错误")
            error_turns += 1
        if t["index"] > 0 and sa.CORRECTION_RE.search(user_text or ""):
            signals.append("疑似纠正")
            correction_turns += 1
        if len(signals) >= 2:
            high_friction_turns += 1
            friction_details.append(
                {
                    "turn": t["index"],
                    "steps": steps,
                    "signals": signals,
                    "user": sa.cut(user_text, 120),
                }
            )

    signals = []
    deep_reasons = []
    if high_friction_turns:
        signals.append(f"高摩擦轮 {high_friction_turns}")
        deep_reasons.append(f"高摩擦轮 {high_friction_turns}")
    if correction_turns:
        signals.append(f"疑似纠正 {correction_turns}")
        deep_reasons.append(f"疑似纠正 {correction_turns}")
    if tool_errors >= 2:
        signals.append(f"工具错误 {tool_errors}")
    if shell_heredoc:
        signals.append(f"heredoc {shell_heredoc}")
    if skill_errors:
        signals.append(f"skill 调用失败 {skill_errors}")
        deep_reasons.append(f"skill 调用失败 {skill_errors}")

    info = {
        "session_id": sess.id,
        "source": "opencode",
        "title": sess.title or "(untitled)",
        "directory": sess.directory or "",
        "parent_id": sess.parent_id,
        "population": population,
        "updated": sa.fmt_time(sess.time_updated),
        "tool_calls": tool_calls,
        "tool_errors": tool_errors,
        "skill_calls": sum(skill_invocations.values()),
        "shell_total": shell_total,
        "shell_cd": shell_cd,
        "shell_timeout": shell_timeout,
        "shell_heredoc": shell_heredoc,
        "high_friction_turns": high_friction_turns,
        "user_correction_turns": correction_turns,
        "repeat_edit_turns": repeat_edit_turns,
        "repeat_read_turns": repeat_read_turns,
        "repeat_cmd_turns": repeat_cmd_turns,
        "error_turns": error_turns,
        "skill_errors": skill_errors,
        "friction_details": friction_details,
        "signals": signals,
        "deep_reasons": deep_reasons,
    }
    return info, skill_invocations


def analyze_agy_session(sess):
    events = sess["events"]
    turns = sess["turns"]
    tool_calls = 0
    tool_errors = 0
    shell_total = 0
    shell_cd = 0
    shell_timeout = 0
    shell_heredoc = 0
    skill_invocations = Counter()
    skill_errors = 0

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

    correction_turns = 0
    high_friction_turns = 0
    repeat_edit_turns = 0
    repeat_read_turns = 0
    repeat_cmd_turns = 0
    error_turns = 0
    friction_details = []

    for t in turns:
        edit_counts = Counter()
        read_counts = Counter()
        cmd_counts = Counter()
        turn_errors = 0
        steps = len(t["planner_indices"])
        for p_idx in t["planner_indices"]:
            for tc, res_ev in _pair_calls(p_idx):
                tool_calls += 1
                name = str(tc.get("name") or "").lower()
                args = agy.unwrap_args(tc.get("args") or {})
                is_err = False
                if name in AGY_SHELL_TOOLS:
                    is_err, _, _ = agy.is_shell_error(res_ev)
                    shell_total += 1
                    cmd = str(args.get("CommandLine") or args.get("command") or "").strip()
                    if cmd.startswith("cd "):
                        shell_cd += 1
                    if re.search(r"(?:^|&&\s*)timeout\s", cmd):
                        shell_timeout += 1
                    if HEREDOC_RE.search(cmd):
                        shell_heredoc += 1
                    flat = " ".join(cmd.split())
                    if flat:
                        cmd_counts[flat] += 1
                else:
                    if res_ev and res_ev.get("error"):
                        is_err = True
                    fp = str(args.get("Path") or args.get("path") or args.get("AbsolutePath") or args.get("TargetFile") or "")
                    if name in AGY_READ_TOOLS and fp:
                        norm_fp = agy.norm_path(fp)
                        read_counts[norm_fp] += 1
                        sname = agy.extract_skill_name(norm_fp)
                        if sname:
                            skill_invocations[sname] += 1
                            if is_err:
                                skill_errors += 1
                    elif name in AGY_EDIT_TOOLS and fp:
                        edit_counts[agy.norm_path(fp)] += 1
                if is_err:
                    tool_errors += 1
                    turn_errors += 1

        max_edit = max(edit_counts.values(), default=0)
        max_read = max(read_counts.values(), default=0)
        max_cmd = max(cmd_counts.values(), default=0)
        user_text = t["user_text"] or ""
        t_signals = []
        if max_edit >= 5:
            t_signals.append("重复编辑")
            repeat_edit_turns += 1
        if max_read >= 5:
            t_signals.append("重复读取")
            repeat_read_turns += 1
        if max_cmd >= 3:
            t_signals.append("重复命令")
            repeat_cmd_turns += 1
        if turn_errors >= 2:
            t_signals.append("工具错误")
            error_turns += 1
        if t["index"] > 0 and sa.CORRECTION_RE.search(user_text):
            t_signals.append("疑似纠正")
            correction_turns += 1
        if len(t_signals) >= 2:
            high_friction_turns += 1
            friction_details.append(
                {
                    "turn": t["index"],
                    "steps": steps,
                    "signals": t_signals,
                    "user": agy.cut(user_text, 120),
                }
            )

    signals = []
    deep_reasons = []
    if high_friction_turns:
        signals.append(f"高摩擦轮 {high_friction_turns}")
        deep_reasons.append(f"高摩擦轮 {high_friction_turns}")
    if correction_turns:
        signals.append(f"疑似纠正 {correction_turns}")
        deep_reasons.append(f"疑似纠正 {correction_turns}")
    if tool_errors >= 2:
        signals.append(f"工具错误 {tool_errors}")
    if shell_heredoc:
        signals.append(f"heredoc {shell_heredoc}")
    if skill_errors:
        signals.append(f"skill 调用失败 {skill_errors}")
        deep_reasons.append(f"skill 调用失败 {skill_errors}")

    info = {
        "session_id": sess["id"],
        "source": "agy",
        "title": sess["title"],
        "directory": sess["directory"],
        "parent_id": sess["parent_id"],
        "population": sess["population"],
        "updated": sa.fmt_time(sess["updated_ms"]),
        "tool_calls": tool_calls,
        "tool_errors": tool_errors,
        "skill_calls": sum(skill_invocations.values()),
        "shell_total": shell_total,
        "shell_cd": shell_cd,
        "shell_timeout": shell_timeout,
        "shell_heredoc": shell_heredoc,
        "high_friction_turns": high_friction_turns,
        "user_correction_turns": correction_turns,
        "repeat_edit_turns": repeat_edit_turns,
        "repeat_read_turns": repeat_read_turns,
        "repeat_cmd_turns": repeat_cmd_turns,
        "error_turns": error_turns,
        "skill_errors": skill_errors,
        "friction_details": friction_details,
        "signals": signals,
        "deep_reasons": deep_reasons,
    }
    return info, skill_invocations


def build(args):
    now = datetime.now()
    since = sa.parse_day(args.since) if args.since else int((now - timedelta(days=14)).timestamp() * 1000)
    if args.until:
        until = sa.parse_day(args.until, end_of_day=True)
    else:
        today = now.replace(hour=0, minute=0, second=0, microsecond=0)
        until = int((today + timedelta(days=1)).timestamp() * 1000) - 1
    if until <= since:
        sa.die("--until 必须晚于 --since", 2)
    if args.mid_max < args.low_max:
        sa.die("--mid-max 不能小于 --low-max", 2)

    exclude = set(args.exclude or [])
    source = args.source
    want_oc = source in ("both", "opencode")
    want_agy = source in ("both", "agy")
    source_notes = []
    source_counts = {"opencode": 0, "agy": 0}

    session_info = {}
    skill_sessions = defaultdict(dict)
    excluded_seen = set()

    if want_oc:
        if os.path.exists(sa.DB_PATH):
            db = sa.open_db()
            oc_sessions = list(db.iter_sessions(since=since, until=until))
            if exclude:
                oc_sessions = [s for s in oc_sessions if s.id not in exclude]
            oc_sessions.sort(key=lambda s: s.time_updated, reverse=True)
            source_counts["opencode"] = len(oc_sessions)
            for sess in oc_sessions:
                info, calls = analyze_session(db, sess)
                session_info[sess.id] = info
                for name, count in calls.items():
                    if name.strip().lower() in EXCLUDED_SKILLS:
                        excluded_seen.add(name)
                        continue
                    skill_sessions[name][sess.id] = skill_sessions[name].get(sess.id, 0) + count
        elif source == "opencode":
            sa.die(f"找不到 opencode.db：{sa.DB_PATH}", 2)
        else:
            source_notes.append(f"跳过 opencode（不存在）：{sa.DB_PATH}")

    if want_agy:
        if agy.BRAIN_DIR.is_dir():
            agy_sessions = agy.iter_agy_sessions(since, until, exclude=exclude)
            source_counts["agy"] = len(agy_sessions)
            for sess in agy_sessions:
                info, calls = analyze_agy_session(sess)
                session_info[sess["id"]] = info
                for name, count in calls.items():
                    if name.strip().lower() in EXCLUDED_SKILLS:
                        excluded_seen.add(name)
                        continue
                    skill_sessions[name][sess["id"]] = skill_sessions[name].get(sess["id"], 0) + count
        elif source == "agy":
            sa.die(f"找不到 agy 会话目录：{agy.BRAIN_DIR}", 2)
        else:
            source_notes.append(f"跳过 agy（不存在）：{agy.BRAIN_DIR}")

    total_sessions = source_counts["opencode"] + source_counts["agy"]

    skills_out = {}
    for name in sorted(
        skill_sessions,
        key=lambda n: (-len(skill_sessions[n]), n.lower()),
    ):
        session_entries = []
        for sid, invocations in skill_sessions[name].items():
            s = session_info[sid]
            entry = dict(s)
            entry["invocations"] = invocations
            entry["deep_reasons"] = list(s["deep_reasons"])
            if name.strip().lower() == "field-ops" and s["shell_heredoc"]:
                entry["deep_reasons"].append(f"heredoc {s['shell_heredoc']}")
            entry["flagged"] = bool(entry["deep_reasons"])
            session_entries.append(entry)
        session_entries.sort(
            key=lambda e: (len(e["deep_reasons"]), len(e["signals"]), e["updated"]),
            reverse=True,
        )
        loaded = len(session_entries)
        if loaded <= args.low_max:
            tier = "low"
            deep_review = "all"
        elif loaded <= args.mid_max:
            tier = "medium"
            deep_review = "flagged_only"
        else:
            tier = "high"
            deep_review = "flagged_only"
        flagged = [e for e in session_entries if e["flagged"]]
        if deep_review == "all":
            required = [e["session_id"] for e in session_entries]
        else:
            required = [e["session_id"] for e in flagged]
        skills_out[name] = {
            "loaded_sessions": loaded,
            "invocations": sum(e["invocations"] for e in session_entries),
            "main_sessions": sum(1 for e in session_entries if e["population"] == "main"),
            "subagent_sessions": sum(1 for e in session_entries if e["population"] != "main"),
            "tier": tier,
            "deep_review": deep_review,
            "required_deep_sessions": required,
            "flagged_sessions": len(flagged),
            "signal_sessions": sum(1 for e in session_entries if e["signals"]),
            "signal_counts": {
                "high_friction_sessions": sum(1 for e in session_entries if e["high_friction_turns"] > 0),
                "correction_sessions": sum(1 for e in session_entries if e["user_correction_turns"] > 0),
                "tool_error_sessions": sum(1 for e in session_entries if e["tool_errors"] >= 2),
                "heredoc_sessions": sum(1 for e in session_entries if e["shell_heredoc"] > 0),
                "skill_error_sessions": sum(1 for e in session_entries if e["skill_errors"] > 0),
            },
            "sessions": session_entries,
        }

    installed_skills = list_installed_global_skills()
    seen_lower = {k.strip().lower() for k in skills_out}
    zero_sample_skills = [n for n in installed_skills if n.lower() not in seen_lower]

    return {
        "generated_at": now.strftime("%Y-%m-%d %H:%M:%S"),
        "window": {
            "since": sa.fmt_date(since),
            "until": sa.fmt_date(until),
            "since_ms": since,
            "until_ms": until,
        },
        "source": source,
        "sources": source_counts,
        "source_notes": source_notes,
        "excluded_sessions": sorted(exclude),
        "excluded_skills": sorted(EXCLUDED_SKILLS),
        "installed_global_skills": installed_skills,
        "zero_sample_skills": zero_sample_skills,
        "thresholds": {"low_max": args.low_max, "mid_max": args.mid_max},
        "totals": {
            "sessions": total_sessions,
            "sessions_with_skill_calls": sum(
                1 for i in session_info.values() if i["skill_calls"] > 0
            ),
            "sources": source_counts,
        },
        "skills": skills_out,
    }


def main():
    ap = argparse.ArgumentParser(
        prog="skill_scan.py",
        description="skill 使用机械扫描（OpenCode + agy）：skill→会话索引、摩擦/错误/heredoc 信号与深读清单",
    )
    ap.add_argument("--source", choices=("both", "opencode", "agy"), default="both", help="数据源（默认 both）")
    ap.add_argument("--since", help="YYYY-MM-DD，默认 14 天前")
    ap.add_argument("--until", help="YYYY-MM-DD，默认今天")
    ap.add_argument("--exclude", action="append", metavar="SESSION", help="排除会话，可重复")
    ap.add_argument("--low-max", type=int, default=10, help="低频档上限（默认 10）")
    ap.add_argument("--mid-max", type=int, default=30, help="中频档上限（默认 30）")
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()
    try:
        data = build(args)
        if args.json:
            print(json.dumps(data, ensure_ascii=False, indent=2))
            return
        print_markdown(data)
    except BrokenPipeError:
        try:
            sys.stdout.close()
        finally:
            os._exit(0)


def print_markdown(data):
    window = data["window"]
    totals = data["totals"]
    tiers = {"low": "低频", "medium": "中频", "high": "高频"}
    print(f"# Skill 使用机械扫描（{window['since']} → {window['until']}）")
    print()
    print("> 仅机械信号，不代表语义结论；深读规则见 `references/skill-audit.md`。")
    print()
    print("## 总览")
    print("| 指标 | 值 |")
    print("|---|---:|")
    print(f"| 会话 | {totals['sessions']}（opencode {data['sources']['opencode']} / agy {data['sources']['agy']}） |")
    print(f"| 有 skill 调用的会话 | {totals['sessions_with_skill_calls']} |")
    zero_samples = data.get("zero_sample_skills") or []
    print(f"| skill 数（未排除） | {len(data['skills'])} |")
    print(f"| 0 样本全局 skill | {len(zero_samples)}（{', '.join(zero_samples) or '无'}） |")
    print(f"| 排除 skill | {', '.join(data['excluded_skills']) or '（无）'} |")
    print(f"| 排除会话 | {', '.join(data['excluded_sessions']) or '（无）'} |")
    for note in data.get("source_notes") or []:
        print(f"\n> {note}")
    print()
    print("## 各 skill")
    print("| Skill | 加载会话 | 调用 | 主/子 | 档位 | 深读策略 | 需深读 | 信号会话 |")
    print("|---|---:|---:|---|---|---|---:|---:|")
    for name, s in data["skills"].items():
        policy = "全量深读" if s["deep_review"] == "all" else "异常全读"
        print(
            f"| {name} | {s['loaded_sessions']} | {s['invocations']} | "
            f"{s['main_sessions']}/{s['subagent_sessions']} | {tiers[s['tier']]} | {policy} | "
            f"{len(s['required_deep_sessions'])} | {s['signal_sessions']} |"
        )
    print()
    print("## 需深读会话")
    print("| # | 源 | Skill | 会话 | 会话 id | 类型 | 原因/信号 |")
    print("|---:|---|---|---|---|---|---|")
    i = 0
    for name, s in data["skills"].items():
        by_id = {e["session_id"]: e for e in s["sessions"]}
        for sid in s["required_deep_sessions"]:
            e = by_id[sid]
            i += 1
            reason = "、".join(e["deep_reasons"]) if e["deep_reasons"] else "低频全读"
            pop = {"main": "主会话", "subagent_doc_write": "doc-write子Agent", "subagent_other": "子Agent"}[e["population"]]
            print(
                f"| {i} | {e.get('source', 'opencode')} | {name} | {sa.cell(e['title'], 30)} | `{sid}` | {pop} | {sa.cell(reason, 50)} |"
            )
    if not i:
        print("（无）")


if __name__ == "__main__":
    main()
