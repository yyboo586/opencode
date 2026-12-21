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
from datetime import datetime
from pathlib import Path

HOME = Path.home()
BRAIN_DIR = Path(
    os.environ.get("AGY_BRAIN_DIR", str(HOME / ".gemini" / "antigravity-cli" / "brain"))
)
OPENCODE_SESSION_PY = HOME / ".config" / "opencode" / "skills" / "session" / "scripts" / "session.py"

SECRET_RE = re.compile(
    r"(?i)(password|passwd|pwd|secret|token|api[_-]?key|authorization)\s*[:=]\s*(['\"]?)([^\s'\",;}{]+)\2"
)


def redact(text: str) -> str:
    return SECRET_RE.sub(r"\1=\2***\2", text)


def cut(text: str, limit: int = 120) -> str:
    flat = " ".join((text or "").split())
    flat = redact(flat)
    return flat if len(flat) <= limit else flat[: limit - 1] + "…"


def fmt_ctx(tokens: int | None) -> str:
    if not tokens:
        return "—"
    if tokens >= 1000:
        return f"{tokens / 1000:.1f}k"
    return str(tokens)


def parse_iso_date(ts: str) -> str:
    if not ts:
        return ""
    return ts[:10]


def transcript_path(cid: str, full: bool = False) -> Path | None:
    name = "transcript_full.jsonl" if full else "transcript.jsonl"
    direct = BRAIN_DIR / cid / ".system_generated" / "logs" / name
    if direct.is_file():
        return direct
    if full:
        fallback = BRAIN_DIR / cid / ".system_generated" / "logs" / "transcript.jsonl"
        if fallback.is_file():
            return fallback
    # Prefix match
    if BRAIN_DIR.is_dir():
        matches = [
            p / ".system_generated" / "logs" / name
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


def group_turns(events: list[dict]) -> list[dict]:
    turns: list[dict] = []
    cur: dict | None = None
    for ev in events:
        etype = ev.get("type")
        if etype == "USER_INPUT":
            cur = {"index": len(turns), "user": ev, "events": [ev]}
            turns.append(cur)
        elif cur is not None:
            cur["events"].append(ev)
    return turns


def session_meta(path: Path) -> dict:
    cid = path.parents[2].name
    first_user = ""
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
                first_user = cut(str(ev.get("content") or ""), 80)
        elif ev.get("type") == "PLANNER_RESPONSE":
            if ev.get("model"):
                model = str(ev["model"])
            inp = int(ev.get("input_tokens") or 0) + int(ev.get("cache_read_tokens") or 0)
            if inp > 0:
                last_ctx = inp
    mtime = datetime.fromtimestamp(path.stat().st_mtime).strftime("%Y-%m-%d %H:%M")
    return {
        "cid": cid,
        "date": parse_iso_date(last_ts) or mtime[:10],
        "updated": last_ts[:16].replace("T", " ") if last_ts else mtime,
        "turns": turns,
        "model": model or "—",
        "ctx": last_ctx,
        "title": first_user or "(empty)",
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
            day = parse_iso_date(str(ev.get("created_at") or ""))
            if day and not date_in_range(day, None, args.since, args.until):
                continue
            blob = str(ev.get("content") or "")
            if kw in blob.lower():
                print(
                    f"- `{cid}` turn #{max(turn_idx, 0)} step #{ev.get('step_index')} "
                    f"[{ev.get('type')}] ({day}): {cut(blob, 140)}"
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
        u_txt = cut(str(t["user"].get("content") or ""), 60)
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
    print(f"## Turn #{args.turn} (step #{t['user'].get('step_index')})")
    print(f"**USER**: {redact(str(t['user'].get('content') or ''))[:limit]}\n")
    for ev in t["events"][1:]:
        etype = ev.get("type")
        step = ev.get("step_index")
        if etype == "PLANNER_RESPONSE":
            tcs = [tc.get("name", "?") for tc in (ev.get("tool_calls") or []) if isinstance(tc, dict)]
            if tcs:
                print(f"- step #{step} [TOOLS]: {', '.join(tcs)}")
            content = str(ev.get("content") or "").strip()
            if content:
                print(f"- step #{step} [ASSISTANT]: {redact(content)[:limit]}")
        elif ev.get("error"):
            print(f"- step #{step} [ERROR]: {cut(str(ev.get('error')), 200)}")
    return 0


def cmd_context(args: argparse.Namespace) -> int:
    path = transcript_path(args.session_id)
    if not path:
        print(f"未找到 agy 会话：{args.session_id}", file=sys.stderr)
        return 1
    turns = group_turns(list(iter_events(path)))
    recent = turns[-args.recent :] if args.recent > 0 else turns
    print(f"Conversation `{path.parents[2].name}` — 最近 {len(recent)}/{len(turns)} 轮接手摘要：\n")
    for t in recent:
        u = cut(str(t["user"].get("content") or ""), 120)
        reply = ""
        for ev in t["events"]:
            if ev.get("type") == "PLANNER_RESPONSE" and ev.get("content"):
                reply = cut(str(ev["content"]), 240)
        print(f"- Turn #{t['index']}: 用户={u}")
        if reply:
            print(f"  结论={reply}")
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
                text = text[:4000] + "\n... (truncated; pass --full for complete output)"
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
    # Auto-delegate explicit --source opencode or ses_... session IDs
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
