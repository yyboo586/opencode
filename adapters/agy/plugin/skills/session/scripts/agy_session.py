#!/usr/bin/env python3
"""Read-only session reader for Antigravity CLI transcripts (+ OpenCode passthrough).

Data sources:
- agy (default): ~/.gemini/antigravity-cli/brain/<cid>/.system_generated/logs/transcript.jsonl
                 (with transcript_full.jsonl only on --full for specific step/turn)
- opencode:      delegates to ~/.config/opencode/skills/session/scripts/session.py
"""

from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
from collections import Counter
from datetime import datetime
from pathlib import Path
from typing import Any

HOME = Path.home()
BRAIN_DIR = Path(
    os.environ.get("AGY_BRAIN_DIR", str(HOME / ".gemini" / "antigravity-cli" / "brain"))
)
OPENCODE_SESSION_PY = HOME / ".config" / "opencode" / "skills" / "session" / "scripts" / "session.py"

SECRET_RE = re.compile(
    r"(?i)(password|passwd|pwd|secret|token|api[_-]?key|authorization)\s*[:=]\s*(['\"]?)([^\s'\",;}{]+)\2"
)
USER_REQ_RE = re.compile(r"<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>", re.DOTALL)
META_BLOCK_RE = re.compile(r"<ADDITIONAL_METADATA>.*?</ADDITIONAL_METADATA>", re.DOTALL)
EXIT_CODE_RE = re.compile(r"Command exited with code\s+(-?\d+)")

EDIT_TOOLS = {"edit_file", "write_file", "multi_replace_file_content", "replace_file_content"}
SHELL_TOOLS = {"run_command", "bash", "shell"}


def redact(text: str) -> str:
    return SECRET_RE.sub(r"\1=\2***\2", text or "")


def strip_user_wrapper(text: str) -> str:
    raw = text or ""
    m = USER_REQ_RE.search(raw)
    if m:
        return m.group(1).strip()
    cleaned = META_BLOCK_RE.sub("", raw).strip()
    return cleaned


def cut(text: str, limit: int = 120) -> str:
    flat = " ".join((text or "").split())
    flat = redact(flat)
    return flat if len(flat) <= limit else flat[: max(1, limit - 1)] + "…"


def cut_block(text: str, limit: int = 800, full: bool = False) -> str:
    cleaned = redact((text or "").strip())
    if full or len(cleaned) <= limit:
        return cleaned
    return f"{cleaned[: max(1, limit - 1)]}\n…[已截断，原长 {len(cleaned)} 字，加 --full 查看]"


def fmt_ctx(tokens: int | None) -> str:
    if not tokens:
        return "—"
    if tokens >= 1000:
        return f"{tokens / 1000:.1f}k"
    return str(tokens)


def parse_iso_local(ts: str) -> tuple[str, str]:
    """Return (YYYY-MM-DD, YYYY-MM-DD HH:MM) in local timezone."""
    if not ts:
        return "", ""
    try:
        dt = datetime.fromisoformat(ts.replace("Z", "+00:00"))
        if dt.tzinfo is not None:
            dt = dt.astimezone()
        return dt.strftime("%Y-%m-%d"), dt.strftime("%Y-%m-%d %H:%M")
    except ValueError:
        return ts[:10], ts[:16].replace("T", " ")


def unwrap_arg(val: Any) -> Any:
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


def tool_brief(name: str, raw_args: Any) -> str:
    args = unwrap_args(raw_args)
    low = (name or "").lower()
    if low in SHELL_TOOLS:
        cmd = str(args.get("CommandLine") or args.get("command") or "")
        return cut(cmd, 120)
    for key in ("Path", "path", "AbsolutePath", "TargetFile", "filePath", "query", "Role", "Recipient"):
        val = args.get(key)
        if val:
            return cut(str(val), 120)
    if low == "ask_question" and isinstance(args.get("questions"), list):
        qs = [q.get("question", "") for q in args["questions"] if isinstance(q, dict)]
        return cut(" | ".join(q for q in qs if q), 120)
    if args:
        return cut(json.dumps(args, ensure_ascii=False), 100)
    return ""


def tool_searchable_text(ev: dict) -> str:
    tcs = ev.get("tool_calls") or []
    parts: list[str] = []
    for tc in tcs:
        if not isinstance(tc, dict):
            continue
        args = unwrap_args(tc.get("args") or {})
        for key in ("Path", "path", "AbsolutePath", "TargetFile", "filePath", "CommandLine", "command", "query", "Prompt"):
            val = args.get(key)
            if val:
                parts.append(str(val))
    return "\n".join(parts)


def result_error_info(tool_name: str, res_ev: dict | None) -> tuple[bool, str]:
    if not res_ev:
        return False, ""
    err = res_ev.get("error")
    if err:
        return True, f"error: {cut(str(err), 180)}"
    content = str(res_ev.get("content") or "")
    low_name = (tool_name or "").lower()
    if low_name in SHELL_TOOLS:
        m = EXIT_CODE_RE.search(content)
        if m and int(m.group(1)) != 0:
            return True, f"rc={m.group(1)} | {cut(content, 180)}"
    if "Encountered error in tool" in content:
        return True, cut(content, 180)
    return False, ""


def pair_turn_tool_results(events: list[dict]) -> dict[int, list[tuple[dict, dict | None]]]:
    """Map each PLANNER_RESPONSE index inside events -> list of (tool_call, paired GENERIC result)."""
    paired: dict[int, list[tuple[dict, dict | None]]] = {}
    i = 0
    n = len(events)
    while i < n:
        ev = events[i]
        if ev.get("type") == "PLANNER_RESPONSE" and ev.get("tool_calls"):
            tcs = [tc for tc in (ev.get("tool_calls") or []) if isinstance(tc, dict)]
            results: list[dict] = []
            j = i + 1
            while j < n and events[j].get("type") == "GENERIC" and len(results) < len(tcs):
                results.append(events[j])
                j += 1
            paired[i] = [(tc, results[k] if k < len(results) else None) for k, tc in enumerate(tcs)]
        i += 1
    return paired


def transcript_path(cid: str, full: bool = False) -> Path | None:
    name = "transcript_full.jsonl" if full else "transcript.jsonl"
    direct = BRAIN_DIR / cid / ".system_generated/logs" / name
    if direct.is_file():
        return direct
    if full:
        fallback = BRAIN_DIR / cid / ".system_generated/logs" / "transcript.jsonl"
        if fallback.is_file():
            return fallback
    if BRAIN_DIR.is_dir():
        matches = [
            p / ".system_generated/logs" / name
            for p in sorted(BRAIN_DIR.iterdir())
            if p.is_dir() and p.name.startswith(cid)
        ]
        matches = [m for m in matches if m.is_file()]
        if len(matches) == 1:
            return matches[0]
    return None


def iter_events(path: Path):
    with path.open("r", encoding="utf-8", errors="replace") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                yield json.loads(line)
            except json.JSONDecodeError:
                continue


def _subagent_label(ev: dict) -> str:
    content = str(ev.get("content") or "")
    m = re.search(r"sender=([^\s]+)", content)
    sender = m.group(1) if m else ""
    prefix = f"[subagent:{sender}] " if sender else "[subagent] "
    return prefix + cut(content, 60)


def group_turns(events: list[dict]) -> list[dict]:
    turns: list[dict] = []
    cur: dict | None = None
    for ev in events:
        etype = ev.get("type")
        if etype == "USER_INPUT":
            cur = {"index": len(turns), "user": ev, "events": [ev], "is_subagent": False}
            turns.append(cur)
        elif cur is not None:
            cur["events"].append(ev)
    if not turns:
        for i, ev in enumerate(events):
            if ev.get("type") == "SYSTEM_MESSAGE":
                turns.append({"index": 0, "user": ev, "events": events[i:], "is_subagent": True})
                break
    return turns


def turn_user_text(t: dict) -> str:
    if t.get("is_subagent"):
        return _subagent_label(t["user"])
    return strip_user_wrapper(str(t["user"].get("content") or ""))


def turn_modified_files(events: list[dict]) -> list[str]:
    files: list[str] = []
    for ev in events:
        if ev.get("type") != "PLANNER_RESPONSE":
            continue
        for tc in ev.get("tool_calls") or []:
            if not isinstance(tc, dict):
                continue
            if str(tc.get("name") or "").lower() not in EDIT_TOOLS:
                continue
            args = unwrap_args(tc.get("args") or {})
            for key in ("Path", "path", "TargetFile", "filePath"):
                val = args.get(key)
                if isinstance(val, str) and val and val not in files:
                    files.append(val)
    return files


def turn_commands(events: list[dict]) -> list[str]:
    cmds: list[str] = []
    for ev in events:
        if ev.get("type") != "PLANNER_RESPONSE":
            continue
        for tc in ev.get("tool_calls") or []:
            if not isinstance(tc, dict):
                continue
            if str(tc.get("name") or "").lower() not in SHELL_TOOLS:
                continue
            args = unwrap_args(tc.get("args") or {})
            cmd = str(args.get("CommandLine") or args.get("command") or "").strip()
            if cmd:
                one = cut(cmd, 100)
                if one not in cmds:
                    cmds.append(one)
    return cmds


def turn_final_reply(events: list[dict]) -> str:
    for ev in reversed(events):
        if ev.get("type") == "PLANNER_RESPONSE":
            content = str(ev.get("content") or "").strip()
            if content:
                return content
    return ""


def session_meta(path: Path) -> dict:
    cid = path.parents[2].name
    first_user = ""
    first_sys = ""
    first_ts = ""
    last_ts = ""
    turns = 0
    model = ""
    last_ctx = 0
    for ev in iter_events(path):
        ts = str(ev.get("created_at") or "")
        if ts:
            if not first_ts:
                first_ts = ts
            last_ts = ts
        if ev.get("type") == "USER_INPUT":
            turns += 1
            if not first_user:
                first_user = cut(strip_user_wrapper(str(ev.get("content") or "")), 80)
        elif ev.get("type") == "SYSTEM_MESSAGE" and not first_sys:
            first_sys = _subagent_label(ev)
        elif ev.get("type") == "PLANNER_RESPONSE":
            if ev.get("model"):
                model = str(ev["model"])
            inp = int(ev.get("input_tokens") or 0) + int(ev.get("cache_read_tokens") or 0)
            if inp > 0:
                last_ctx = inp
    if turns == 0 and first_sys:
        turns = 1
        title = first_sys
    else:
        title = first_user or "(empty)"
    day, updated_str = parse_iso_local(last_ts)
    if not day:
        mtime = datetime.fromtimestamp(path.stat().st_mtime)
        day, updated_str = mtime.strftime("%Y-%m-%d"), mtime.strftime("%Y-%m-%d %H:%M")
    return {
        "cid": cid,
        "date": day,
        "updated": updated_str,
        "turns": turns,
        "model": model or "—",
        "ctx": last_ctx,
        "title": title,
    }


def date_in_range(day: str, exact: str | None, since: str | None, until: str | None) -> bool:
    if exact and day != exact:
        return False
    if since and day < since:
        return False
    if until and day > until:
        return False
    return True


def cmd_list(args: argparse.Namespace) -> int:
    if not BRAIN_DIR.is_dir():
        print(f"未找到 agy 会话目录：{BRAIN_DIR}", file=sys.stderr)
        return 1
    files = sorted(
        BRAIN_DIR.glob("*/.system_generated/logs/transcript.jsonl"),
        key=lambda p: p.stat().st_mtime,
        reverse=True,
    )
    rows = []
    kw = (args.keyword or "").lower()
    for p in files:
        meta = session_meta(p)
        if not date_in_range(meta["date"], args.date, args.since, args.until):
            continue
        if kw and kw not in meta["title"].lower() and kw not in meta["cid"].lower():
            continue
        rows.append(meta)
        if len(rows) >= args.limit:
            break
    if not rows:
        print("无匹配的 agy 会话。")
        return 0
    print("| conversation_id | 更新时间 | 轮次 | ctx | 首条请求 |")
    print("|---|---|---:|---:|---|")
    for r in rows:
        print(f"| `{r['cid']}` | {r['updated']} | {r['turns']} | {fmt_ctx(r['ctx'])} | {r['title']} |")
    return 0


def cmd_search(args: argparse.Namespace) -> int:
    if not BRAIN_DIR.is_dir():
        print(f"未找到 agy 会话目录：{BRAIN_DIR}", file=sys.stderr)
        return 1
    kw = args.keyword.lower()
    files = sorted(
        BRAIN_DIR.glob("*/.system_generated/logs/transcript.jsonl"),
        key=lambda p: p.stat().st_mtime,
        reverse=True,
    )
    hits = 0
    for p in files:
        cid = p.parents[2].name
        turn_idx = -1
        for ev in iter_events(p):
            if ev.get("type") == "USER_INPUT":
                turn_idx += 1
            day, _ = parse_iso_local(str(ev.get("created_at") or ""))
            if day and not date_in_range(day, None, args.since, args.until):
                continue
            blob = str(ev.get("content") or "")
            tool_blob = tool_searchable_text(ev) if ev.get("type") == "PLANNER_RESPONSE" else ""
            matched_text = ""
            if kw in blob.lower():
                matched_text = strip_user_wrapper(blob) if ev.get("type") == "USER_INPUT" else blob
            elif tool_blob and kw in tool_blob.lower():
                matched_text = f"[tool_args] {tool_blob}"
            if matched_text:
                print(
                    f"- `{cid}` turn #{max(turn_idx, 0)} step #{ev.get('step_index')} "
                    f"[{ev.get('type')}] ({day}): {cut(matched_text, 140)}"
                )
                hits += 1
                if hits >= args.limit:
                    return 0
    if hits == 0:
        print("无匹配内容。")
    return 0


def cmd_summary(args: argparse.Namespace) -> int:
    path = transcript_path(args.session_id)
    if not path:
        print(f"未找到 agy 会话：{args.session_id}", file=sys.stderr)
        return 1
    events = list(iter_events(path))
    turns = group_turns(events)
    cid = path.parents[2].name
    print(f"Conversation: `{cid}`  (events={len(events)}, turns={len(turns)})")
    print("| # | 起始 step | 模型 | 工具数 | ctx | 用户请求 | 末段回复 |")
    print("|---:|---:|---|---:|---:|---|---|")
    for t in turns:
        start_step = t["user"].get("step_index", 0)
        u_txt = cut(turn_user_text(t), 60)
        model = "—"
        tool_cnt = 0
        ctx = 0
        reply = ""
        for ev in t["events"]:
            if ev.get("type") == "PLANNER_RESPONSE":
                if ev.get("model"):
                    model = str(ev["model"])
                tcs = ev.get("tool_calls") or []
                tool_cnt += len(tcs)
                inp = int(ev.get("input_tokens") or 0) + int(ev.get("cache_read_tokens") or 0)
                if inp > 0:
                    ctx = inp
                if ev.get("content"):
                    reply = cut(str(ev["content"]), 70)
        print(f"| {t['index']} | #{start_step} | {model} | {tool_cnt} | {fmt_ctx(ctx)} | {u_txt} | {reply} |")
    return 0


def cmd_turn(args: argparse.Namespace) -> int:
    path = transcript_path(args.session_id, full=args.full)
    if not path:
        print(f"未找到 agy 会话：{args.session_id}", file=sys.stderr)
        return 1
    turns = group_turns(list(iter_events(path)))
    if args.turn < 0 or args.turn >= len(turns):
        print(f"轮次越界：有效范围 0..{max(len(turns) - 1, 0)}", file=sys.stderr)
        return 1
    t = turns[args.turn]
    limit = 20000 if args.full else 800
    events = t["events"]
    paired = pair_turn_tool_results(events)

    print(f"## Turn #{args.turn} (step #{t['user'].get('step_index')})")
    files = turn_modified_files(events)
    if files:
        print(f"改过：{', '.join(files)}")
    cmds = turn_commands(events)
    if cmds:
        shown = " | ".join(cmds[:3])
        more = f" …(+{len(cmds) - 3})" if len(cmds) > 3 else ""
        print(f"命令：{shown}{more}")
    print(f"**USER**: {cut_block(turn_user_text(t), limit, full=args.full)}\n")

    for idx, ev in enumerate(events[1:], start=1):
        etype = ev.get("type")
        step = ev.get("step_index")
        if etype == "PLANNER_RESPONSE":
            for tc, res_ev in paired.get(idx, []):
                tname = str(tc.get("name") or "?")
                brief = tool_brief(tname, tc.get("args"))
                is_err, err_msg = result_error_info(tname, res_ev)
                line = f"- step #{step} [TOOL `{tname}`]: {brief}" if brief else f"- step #{step} [TOOL `{tname}`]"
                if is_err:
                    line += f"  **[ERR] {err_msg}**"
                elif tname.lower() == "ask_question" and res_ev and res_ev.get("content"):
                    line += f"  → {cut(str(res_ev['content']), 140)}"
                elif args.full and res_ev and res_ev.get("content"):
                    line += f"\n  output: {cut_block(str(res_ev['content']), 2000, full=False)}"
                print(line)
            content = str(ev.get("content") or "").strip()
            if content:
                print(f"- step #{step} [ASSISTANT]: {cut_block(content, limit, full=args.full)}")
        elif etype == "SYSTEM_MESSAGE":
            content = str(ev.get("content") or "").strip()
            if content:
                print(f"- step #{step} [SYSTEM]: {cut_block(content, 400 if not args.full else limit, full=args.full)}")
        elif ev.get("error"):
            print(f"- step #{step} [ERROR]: {cut(str(ev.get('error')), 200)}")
    return 0


def cmd_context(args: argparse.Namespace) -> int:
    path = transcript_path(args.session_id)
    if not path:
        print(f"未找到 agy 会话：{args.session_id}", file=sys.stderr)
        return 1
    events = list(iter_events(path))
    turns = group_turns(events)
    cid = path.parents[2].name
    hard_limit = max(2000, args.max_bytes)
    max_bytes = max(2000, hard_limit - 180)
    lines: list[str] = []
    used = 0

    def add(text: str, truncate: bool = False) -> bool:
        nonlocal used
        raw = text.encode("utf-8")
        remain = max_bytes - used
        if len(raw) > remain:
            if not truncate or remain < 200:
                return False
            text = raw[: remain - 24].decode("utf-8", "ignore") + "\n…[已截断]"
            raw = text.encode("utf-8")
        lines.append(text)
        used += len(raw)
        return True

    planner_steps = 0
    tool_counts: Counter = Counter()
    last_ctx = 0
    model = "—"
    first_time = last_time = ""
    for ev in events:
        _, lt = parse_iso_local(str(ev.get("created_at") or ""))
        if lt:
            if not first_time:
                first_time = lt
            last_time = lt
        if ev.get("type") == "PLANNER_RESPONSE":
            planner_steps += 1
            if ev.get("model"):
                model = str(ev["model"])
            inp = int(ev.get("input_tokens") or 0) + int(ev.get("cache_read_tokens") or 0)
            if inp > 0:
                last_ctx = inp
            for tc in ev.get("tool_calls") or []:
                if isinstance(tc, dict) and tc.get("name"):
                    tool_counts[str(tc["name"])] += 1

    add(f"# agy 会话接手摘要：`{cid}`")
    add(f"{model} · {first_time or '—'} → {last_time or '—'} · 末轮 ctx {fmt_ctx(last_ctx)}")
    add(f"**总览**：{len(turns)} 轮 / {planner_steps} 步 / {sum(tool_counts.values())} 次工具")
    add("")

    last_answer = ""
    for t in reversed(turns):
        ans = turn_final_reply(t["events"])
        if ans:
            last_answer = ans
            break
    add("## 最后结论")
    add(cut_block(last_answer, 4000) if last_answer else "（无 assistant 文字回复）", truncate=True)
    add("")

    add("## 用户请求脉络")
    for t in turns:
        u = turn_user_text(t) or "（空）"
        if not add(f"- Turn #{t['index']}: {cut(u, 300)}", truncate=True):
            break
    add("")

    all_files = turn_modified_files(events)
    add("## 改过文件")
    if all_files:
        for f in all_files[:30]:
            if not add(f"- {f}"):
                break
        if len(all_files) > 30:
            add(f"- …（共 {len(all_files)} 个）")
    else:
        add("（无 edit_file/write_file 记录）")
    add("")

    add("## 工具统计")
    if tool_counts:
        add(" · ".join(f"{n}×{c}" for n, c in tool_counts.most_common(12)))
    else:
        add("（无工具调用）")
    add("")

    recent = turns[-args.recent :] if args.recent > 0 else turns
    add(f"## 最近 {len(recent)}/{len(turns)} 轮")
    for t in recent:
        u = cut(turn_user_text(t), 120)
        reply = cut(turn_final_reply(t["events"]), 300)
        cmds = turn_commands(t["events"])
        add(f"- Turn #{t['index']}: 用户={u}", truncate=True)
        if reply:
            add(f"  结论={reply}", truncate=True)
        if cmds:
            add(f"  首条命令={cmds[0]}", truncate=True)

    if used >= max_bytes - 100:
        lines.append(f"\n…（已按 {hard_limit} 字节截断；完整内容用 summary/turn）")
    lines.append("\n> 接手摘要，非审计；关键结论请用 summary / turn 核对。")
    print("\n".join(lines))
    return 0


def cmd_raw(args: argparse.Namespace) -> int:
    path = transcript_path(args.session_id, full=args.full)
    if not path:
        print(f"未找到 agy 会话：{args.session_id}", file=sys.stderr)
        return 1
    for ev in iter_events(path):
        if ev.get("step_index") == args.step:
            text = json.dumps(ev, ensure_ascii=False, indent=2)
            text = redact(text)
            if not args.full and len(text) > 4000:
                text = f"{text[:4000]}\n…[已截断，原长 {len(text)} 字，加 --full 查看]"
            print(text)
            return 0
    print(f"未找到 step_index={args.step}", file=sys.stderr)
    return 1


def delegate_opencode(argv: list[str]) -> int:
    if not OPENCODE_SESSION_PY.is_file():
        print(f"未找到 OpenCode session.py：{OPENCODE_SESSION_PY}", file=sys.stderr)
        return 1
    proc = subprocess.run([sys.executable, str(OPENCODE_SESSION_PY), *argv], check=False)
    return proc.returncode


def main() -> int:
    raw_argv = sys.argv[1:]
    if "--source" in raw_argv:
        idx = raw_argv.index("--source")
        if idx + 1 < len(raw_argv) and raw_argv[idx + 1] == "opencode":
            cleaned = raw_argv[:idx] + raw_argv[idx + 2 :]
            return delegate_opencode(cleaned)
    for tok in raw_argv:
        if tok.startswith("ses_"):
            return delegate_opencode(raw_argv)

    parser = argparse.ArgumentParser(description="Read-only Antigravity CLI session inspector")
    parser.add_argument("--source", choices=["agy", "opencode"], default="agy")
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_list = sub.add_parser("list")
    p_list.add_argument("keyword", nargs="?", default="")
    p_list.add_argument("--date")
    p_list.add_argument("--since")
    p_list.add_argument("--until")
    p_list.add_argument("--limit", type=int, default=10)
    p_list.set_defaults(func=cmd_list)

    p_search = sub.add_parser("search")
    p_search.add_argument("keyword")
    p_search.add_argument("--since")
    p_search.add_argument("--until")
    p_search.add_argument("--limit", type=int, default=10)
    p_search.set_defaults(func=cmd_search)

    p_sum = sub.add_parser("summary")
    p_sum.add_argument("session_id")
    p_sum.set_defaults(func=cmd_summary)

    p_turn = sub.add_parser("turn")
    p_turn.add_argument("session_id")
    p_turn.add_argument("turn", type=int)
    p_turn.add_argument("--full", action="store_true")
    p_turn.set_defaults(func=cmd_turn)

    p_ctx = sub.add_parser("context")
    p_ctx.add_argument("session_id")
    p_ctx.add_argument("--recent", type=int, default=3)
    p_ctx.add_argument("--max-bytes", type=int, default=12000)
    p_ctx.set_defaults(func=cmd_context)

    p_raw = sub.add_parser("raw")
    p_raw.add_argument("session_id")
    p_raw.add_argument("step", type=int)
    p_raw.add_argument("--full", action="store_true")
    p_raw.set_defaults(func=cmd_raw)

    args = parser.parse_args(raw_argv)
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
