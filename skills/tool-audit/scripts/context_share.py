#!/usr/bin/env python3
"""Context-share audit for OpenCode sessions (read-only).

Reports how much of the visible conversation is tool output versus user and
assistant text, plus call counts, edit granularity, read discipline and cost.
It is intentionally read-only: it never writes the DB or memory tree.
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import statistics
import sys
from pathlib import Path

sys.dont_write_bytecode = True

ROOT = Path(__file__).resolve().parents[3]
if not (ROOT / "lib" / "opencode_db.py").exists():
    ROOT = Path.home() / ".config" / "opencode"
sys.path.insert(0, str(ROOT / "lib"))

from opencode_db import DB  # noqa: E402


def byte_len(value: object) -> int:
    if value is None:
        return 0
    if not isinstance(value, str):
        value = str(value)
    return len(value.encode("utf-8"))


def msg_text(message) -> str:
    raw = message.raw or {}
    if isinstance(raw.get("text"), str):
        return raw["text"]
    content = raw.get("content")
    if isinstance(content, list):
        return "".join(
            part.get("text", "")
            for part in content
            if isinstance(part, dict) and part.get("type") == "text"
        )
    if isinstance(content, str):
        return content
    return ""


def msg_reasoning(message) -> str:
    content = (message.raw or {}).get("content")
    if not isinstance(content, list):
        return ""
    return "".join(
        part.get("text", "")
        for part in content
        if isinstance(part, dict) and part.get("type") == "reasoning"
    )


def parse_since(value: str | None) -> int | None:
    if not value:
        return None
    parsed = dt.datetime.strptime(value, "%Y-%m-%d")
    return int(parsed.timestamp() * 1000)


def parse_until(value: str | None) -> int | None:
    if not value:
        return None
    parsed = dt.datetime.strptime(value, "%Y-%m-%d").replace(hour=23, minute=59, second=59)
    return int(parsed.timestamp() * 1000)


def is_shell_search(command: str) -> bool:
    low = command.lower()
    return any(token in low for token in ("git grep", "grep ", "rg ", " ag ", " ack "))


def build(limit: int, since: int | None, until: int | None) -> dict:
    sessions = []
    tool_bytes = {}
    with DB() as db:
        for session in db.iter_sessions(top=True, since=since, until=until, limit=limit):
            user_bytes = assistant_bytes = reasoning_bytes = 0
            user_messages = 0
            for message in db.iter_messages(session.id):
                if message.role == "user":
                    user_messages += 1
                    user_bytes += byte_len(msg_text(message))
                elif message.role == "assistant":
                    assistant_bytes += byte_len(msg_text(message))
                    reasoning_bytes += byte_len(msg_reasoning(message))

            calls = tool_out = tool_in = 0
            edit_calls = edit_fail = full_reads = read_calls = 0
            shell_calls = shell_search = native_grep = big_outputs = 0
            for call in db.iter_tool_calls(session.id):
                calls += 1
                call_input = call.input if isinstance(call.input, dict) else {}
                out = byte_len(call.output)
                tool_out += out
                tool_in += byte_len(json.dumps(call_input, ensure_ascii=False, default=str))
                tool_bytes[call.tool_norm] = tool_bytes.get(call.tool_norm, 0) + out
                if out >= 30 * 1024:
                    big_outputs += 1
                if call.tool_norm in ("edit", "patch"):
                    edit_calls += 1
                    if call.status == "error":
                        edit_fail += 1
                elif call.tool_norm == "read":
                    read_calls += 1
                    if not call_input.get("limit") and not call_input.get("offset"):
                        full_reads += 1
                elif call.tool_norm == "grep":
                    native_grep += 1
                elif call.tool_norm == "shell":
                    shell_calls += 1
                    if is_shell_search(str(call_input.get("command") or "")):
                        shell_search += 1

            visible = tool_out + user_bytes + assistant_bytes
            sessions.append(
                {
                    "date": dt.datetime.fromtimestamp(session.time_updated / 1000).strftime("%Y-%m-%d"),
                    "id": session.id,
                    "title": session.title,
                    "calls": calls,
                    "user_messages": user_messages,
                    "tool_out": tool_out,
                    "tool_in": tool_in,
                    "user": user_bytes,
                    "assistant": assistant_bytes,
                    "reasoning": reasoning_bytes,
                    "share": (tool_out / visible) if visible else 0.0,
                    "edit_calls": edit_calls,
                    "edit_fail": edit_fail,
                    "read_calls": read_calls,
                    "full_reads": full_reads,
                    "shell_calls": shell_calls,
                    "shell_search": shell_search,
                    "native_grep": native_grep,
                    "big_outputs": big_outputs,
                    "cache_read": session.tokens_cache_read,
                    "cost": session.cost,
                }
            )

    calls = [s["calls"] for s in sessions]
    shares = [s["share"] for s in sessions]
    summary = {
        "sessions": len(sessions),
        "start": sessions[-1]["date"] if sessions else "",
        "end": sessions[0]["date"] if sessions else "",
        "calls_total": sum(calls),
        "calls_avg": statistics.mean(calls) if calls else 0,
        "calls_median": statistics.median(calls) if calls else 0,
        "calls_p90": sorted(calls)[int(len(calls) * 0.9)] if calls else 0,
        "calls_max": max(calls) if calls else 0,
        "tool_out": sum(s["tool_out"] for s in sessions),
        "tool_in": sum(s["tool_in"] for s in sessions),
        "user": sum(s["user"] for s in sessions),
        "assistant": sum(s["assistant"] for s in sessions),
        "reasoning": sum(s["reasoning"] for s in sessions),
        "share_avg": statistics.mean(shares) if shares else 0,
        "share_median": statistics.median(shares) if shares else 0,
        "share_p90": sorted(shares)[int(len(shares) * 0.9)] if shares else 0,
        "sessions_over_80": sum(1 for share in shares if share > 0.8),
        "edit_calls": sum(s["edit_calls"] for s in sessions),
        "edit_fail": sum(s["edit_fail"] for s in sessions),
        "full_reads": sum(s["full_reads"] for s in sessions),
        "read_calls": sum(s["read_calls"] for s in sessions),
        "shell_calls": sum(s["shell_calls"] for s in sessions),
        "shell_search": sum(s["shell_search"] for s in sessions),
        "native_grep": sum(s["native_grep"] for s in sessions),
        "big_outputs": sum(s["big_outputs"] for s in sessions),
        "cache_read": sum(s["cache_read"] for s in sessions),
        "cost": sum(s["cost"] for s in sessions),
    }
    return {"summary": summary, "sessions": sessions, "tools": tool_bytes}


def print_human(data: dict, top: int) -> None:
    s = data["summary"]
    m = 1_000_000
    print(f"sessions: {s['sessions']}  ({s['start']} -> {s['end']})")
    print(
        "calls: total {calls_total}  avg {calls_avg:.1f}  median {calls_median:.0f}  "
        "p90 {calls_p90}  max {calls_max}".format(**s)
    )
    print(
        "tool out {:.2f}MB | tool in {:.2f}MB | user {:.2f}MB | assistant {:.2f}MB | "
        "reasoning {:.2f}MB".format(
            s["tool_out"] / m, s["tool_in"] / m, s["user"] / m, s["assistant"] / m, s["reasoning"] / m
        )
    )
    print(
        "tool share: avg {:.1%}  median {:.1%}  p90 {:.1%}  sessions>80%: {}/{}".format(
            s["share_avg"], s["share_median"], s["share_p90"], s["sessions_over_80"], s["sessions"]
        )
    )
    print(
        "edit: {} calls  {} failed  |  read: {} calls  {} full ({:.1%})".format(
            s["edit_calls"],
            s["edit_fail"],
            s["read_calls"],
            s["full_reads"],
            (s["full_reads"] / s["read_calls"]) if s["read_calls"] else 0,
        )
    )
    print(
        "shell: {} calls  {} search  |  native grep: {}  |  outputs>=30KB: {}  |  cache read: {}  |  cost: ${:.2f}".format(
            s["shell_calls"],
            s["shell_search"],
            s["native_grep"],
            s["big_outputs"],
            s["cache_read"],
            s["cost"],
        )
    )
    print("\ntop sessions by calls:")
    for row in sorted(data["sessions"], key=lambda x: x["calls"], reverse=True)[:top]:
        print(
            "{date}  {calls:>4}  {share:>5.1%}  out={out:>7.1f}KB  {title}".format(
                date=row["date"],
                calls=row["calls"],
                share=row["share"],
                out=row["tool_out"] / 1024,
                title=row["title"][:56],
            )
        )
    print("\ntop tools by output:")
    for name, size in sorted(data["tools"].items(), key=lambda kv: kv[1], reverse=True)[:top]:
        print(f"{name:<10} {size / m:>7.2f}MB")


def main() -> int:
    parser = argparse.ArgumentParser(description="Audit tool-output share across OpenCode sessions (read-only)")
    parser.add_argument("--limit", type=int, default=50, help="number of top-level sessions (default 50)")
    parser.add_argument("--since", help="start date YYYY-MM-DD")
    parser.add_argument("--until", help="end date YYYY-MM-DD (inclusive)")
    parser.add_argument("--top", type=int, default=10, help="rows in top lists (default 10)")
    parser.add_argument("--json", action="store_true", help="emit JSON instead of text")
    args = parser.parse_args()

    try:
        data = build(args.limit, parse_since(args.since), parse_until(args.until))
    except Exception as exc:  # noqa: BLE001 - CLI should fail with one clear line
        print(f"context_share: {exc}", file=sys.stderr)
        return 2

    if args.json:
        print(json.dumps(data, ensure_ascii=False, indent=2))
    else:
        print_human(data, args.top)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
