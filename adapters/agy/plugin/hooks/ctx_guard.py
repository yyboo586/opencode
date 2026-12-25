#!/usr/bin/env python3
"""Antigravity lifecycle hook for context-window protection (pure stdlib).

Modes:
  pre-read   (PreToolUse on read_file):
             - Small files (<16KB), binary files, nonexistent files, and calls
               with explicit StartLine/EndLine/ByteOffset pass through.
             - Large .md/.markdown/.mdx files with >=2 headings (ignoring fenced
               code blocks) return decision="deny" with an exact L<start>-L<end>
               TOC so the model reads only the needed section(s).
             - Large non-md text files or heading-poor .md files return
               decision="allow" with overwrite={StartLine: 1, EndLine: N},
               where N is dynamically computed from the first ~10KB of bytes.
  pre-invoke (PreInvocation):
             - Fires only on invocationNum == 0.
             - Reads the last PLANNER_RESPONSE ctx (input_tokens + cache_read_tokens)
               from transcriptPath (tail-first).
             - Emits zero-model-token metadata.user_markdown /compact hints when
               crossing 150k / 250k thresholds, debounced per conversationId and
               auto-resetting if ctx drops back below 100k (after compaction).
"""

from __future__ import annotations

import json
import os
import re
import sys
from pathlib import Path

DEFAULT_READ_MAX_BYTES = 16_384
DEFAULT_SAFE_BYTES = 10_240
MAX_TOC_SCAN_BYTES = 524_288
MAX_TOC_ENTRIES = 40
MIN_OVERWRITE_LINES = 20
MAX_OVERWRITE_LINES = 200
THRESHOLDS = (150_000, 250_000)
RESET_BELOW = 100_000

BINARY_EXTS = frozenset(
    {
        ".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".heif", ".bmp", ".ico",
        ".pdf", ".docx", ".doc", ".pptx", ".ppt", ".odt", ".odp",
        ".xlsx", ".xls", ".ods",
        ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".opus", ".flac",
        ".mp4", ".webm", ".mov", ".avi",
        ".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".img", ".iso",
        ".bin", ".so", ".a", ".exe", ".dll", ".woff", ".woff2", ".ttf", ".otf",
        ".db", ".sqlite", ".sqlite3",
    }
)
MD_EXTS = frozenset({".md", ".markdown", ".mdx"})
FENCE_RE = re.compile(r"^\s*(`{3,}|~{3,})")
HEADING_RE = re.compile(r"^(#{1,4})\s+(.+?)\s*$")


def _env_int(name: str, default: int) -> int:
    raw = os.environ.get(name, "").strip()
    if not raw:
        return default
    try:
        val = int(raw)
        return val if val > 0 else default
    except ValueError:
        return default


def _fmt_size(num_bytes: int) -> str:
    return f"{num_bytes / 1024:.1f}KB" if num_bytes >= 1024 else f"{num_bytes}B"


def _is_binary_sample(path: Path) -> bool:
    try:
        with path.open("rb") as f:
            chunk = f.read(4096)
        return b"\x00" in chunk
    except OSError:
        return True


def _extract_md_toc(data: bytes) -> list[dict]:
    text = data.decode("utf-8", errors="replace")
    lines = text.splitlines()
    headings: list[tuple[int, int, str]] = []
    in_fence = False
    fence_char = ""

    for idx, line in enumerate(lines):
        m_fence = FENCE_RE.match(line)
        if m_fence:
            ch = m_fence.group(1)[0]
            if not in_fence:
                in_fence = True
                fence_char = ch
            elif ch == fence_char:
                in_fence = False
                fence_char = ""
            continue
        if in_fence:
            continue
        m_h = HEADING_RE.match(line)
        if m_h:
            level = len(m_h.group(1))
            headings.append((idx, level, f"{m_h.group(1)} {m_h.group(2).strip()}"))

    line_bytes = [len(l.encode("utf-8", errors="replace")) + 1 for l in lines]
    prefix = [0] * (len(lines) + 1)
    for i, b in enumerate(line_bytes):
        prefix[i + 1] = prefix[i] + b

    entries: list[dict] = []
    for i, (idx, level, heading) in enumerate(headings):
        end_idx = len(lines)
        for j in range(i + 1, len(headings)):
            if headings[j][1] <= level:
                end_idx = headings[j][0]
                break
        start_line = idx + 1
        end_line = max(start_line, end_idx)
        entries.append(
            {
                "level": level,
                "heading": heading,
                "start": start_line,
                "end": end_line,
                "lines": end_line - start_line + 1,
                "bytes": max(0, prefix[end_idx] - prefix[idx]),
            }
        )
    return entries


def _compute_safe_end_line(path: Path, safe_bytes: int) -> int:
    try:
        with path.open("rb") as f:
            data = f.read(max(safe_bytes * 2, 65_536))
    except OSError:
        return MIN_OVERWRITE_LINES

    total_bytes = 0
    lines_seen = 0
    for line in data.splitlines(keepends=True):
        lines_seen += 1
        total_bytes += len(line)
        if total_bytes >= safe_bytes:
            break
    return max(MIN_OVERWRITE_LINES, min(MAX_OVERWRITE_LINES, lines_seen))


def handle_pre_read(payload: dict) -> dict:
    tool_call = payload.get("toolCall") or {}
    args = tool_call.get("args") or {}
    if not isinstance(args, dict):
        return {"decision": "allow"}

    # Respect explicit range reads.
    if (
        args.get("StartLine") is not None
        or args.get("EndLine") is not None
        or args.get("ByteOffset") is not None
    ):
        return {"decision": "allow"}

    raw_path = str(args.get("Path") or args.get("path") or "").strip()
    if not raw_path:
        return {"decision": "allow"}

    path = Path(raw_path)
    if path.suffix.lower() in BINARY_EXTS:
        return {"decision": "allow"}

    try:
        st = path.stat()
    except OSError:
        return {"decision": "allow"}

    if not path.is_file():
        return {"decision": "allow"}

    max_bytes = _env_int("CTX_GUARD_READ_MAX_BYTES", DEFAULT_READ_MAX_BYTES)
    if st.st_size <= max_bytes:
        return {"decision": "allow"}

    if _is_binary_sample(path):
        return {"decision": "allow"}

    if path.suffix.lower() in MD_EXTS:
        try:
            with path.open("rb") as f:
                scan_data = f.read(MAX_TOC_SCAN_BYTES)
        except OSError:
            return {"decision": "allow"}
        toc = _extract_md_toc(scan_data)
        if len(toc) >= 2:
            truncated_note = " (scanned first 512KB)" if st.st_size > MAX_TOC_SCAN_BYTES else ""
            shown = toc[:MAX_TOC_ENTRIES]
            lines = [
                f"[ctx-guard] 大 Markdown 文件（{_fmt_size(st.st_size)}{truncated_note}），已拦截整文件读取。请使用 StartLine/EndLine 只读所需章节：",
            ]
            for e in shown:
                indent = "  " if e["level"] >= 3 else ""
                heading = e["heading"][:100]
                lines.append(
                    f"- L{e['start']}-L{e['end']}  {indent}{heading} ({e['lines']}L, {_fmt_size(e['bytes'])})"
                )
            if len(toc) > len(shown):
                lines.append(f"- ...（另省略 {len(toc) - len(shown)} 个标题）")
            return {"decision": "deny", "reason": "\n".join(lines)}

    safe_bytes = _env_int("CTX_GUARD_SAFE_BYTES", DEFAULT_SAFE_BYTES)
    end_line = _compute_safe_end_line(path, safe_bytes)
    return {
        "decision": "allow",
        "overwrite": {"StartLine": 1, "EndLine": end_line},
    }


def _last_ctx_tokens(transcript_path: str) -> int:
    if not transcript_path:
        return 0
    tp = Path(transcript_path)
    if not tp.is_file():
        return 0
    try:
        with tp.open("rb") as f:
            f.seek(0, os.SEEK_END)
            size = f.tell()
            read_len = min(size, 262_144)
            f.seek(size - read_len)
            tail = f.read(read_len).decode("utf-8", errors="replace")
    except OSError:
        return 0

    for line in reversed(tail.splitlines()):
        line = line.strip()
        if not line:
            continue
        if "PLANNER_RESPONSE" not in line:
            continue
        try:
            ev = json.loads(line)
        except json.JSONDecodeError:
            continue
        if str(ev.get("type") or "").upper() != "PLANNER_RESPONSE":
            continue
        inp = int(ev.get("input_tokens") or 0)
        cr = int(ev.get("cache_read_tokens") or 0)
        total = inp + cr
        if total > 0:
            return total
    return 0


def _state_file_for(payload: dict) -> Path | None:
    art = str(payload.get("artifactDirectoryPath") or "").strip()
    if not art:
        return None
    return Path(art) / "scratch" / ".ctx_guard_state.json"


def _load_state(path: Path) -> dict:
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except (OSError, json.JSONDecodeError):
        return {}


def _save_state(path: Path, state: dict) -> None:
    try:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps(state, ensure_ascii=False), encoding="utf-8")
    except OSError:
        pass


def handle_pre_invoke(payload: dict) -> dict:
    if payload.get("invocationNum", 0) != 0:
        return {}

    ctx_tokens = _last_ctx_tokens(str(payload.get("transcriptPath") or ""))
    if ctx_tokens <= 0:
        return {}

    cid = str(payload.get("conversationId") or "").strip()
    state_path = _state_file_for(payload)
    state = _load_state(state_path) if state_path else {}
    last_bucket = int(state.get(cid) or 0) if cid else 0

    if ctx_tokens < RESET_BELOW:
        if state_path and cid and last_bucket != 0:
            state.pop(cid, None)
            _save_state(state_path, state)
        return {}

    bucket = 0
    for th in THRESHOLDS:
        if ctx_tokens >= th:
            bucket = th

    if bucket == 0 or bucket <= last_bucket:
        return {}

    if state_path and cid:
        state[cid] = bucket
        _save_state(state_path, state)

    level = "高水位" if bucket >= 250_000 else "提醒"
    msg = (
        f"> **[ctx-guard {level}]** 当前上下文约 **{ctx_tokens / 1000:.1f}k** tokens"
        f"（已过 {bucket // 1000}k），建议阶段收口后执行 `/compact` 降水位。"
    )
    return {
        "injectSteps": [
            {
                "systemMessage": {
                    "systemMessage": "",
                    "metadata": {"user_markdown": msg},
                }
            }
        ],
        "terminationBehavior": "",
    }


def main(argv: list[str]) -> int:
    mode = argv[1] if len(argv) > 1 else ""
    raw = sys.stdin.read().strip()
    if not raw:
        sys.stdout.write('{"decision":"allow"}\n' if mode == "pre-read" else "{}\n")
        return 0
    try:
        payload = json.loads(raw)
    except json.JSONDecodeError:
        sys.stdout.write('{"decision":"allow"}\n' if mode == "pre-read" else "{}\n")
        return 0

    if mode == "pre-read":
        out = handle_pre_read(payload)
    elif mode == "pre-invoke":
        out = handle_pre_invoke(payload)
    else:
        out = {}

    sys.stdout.write(json.dumps(out, ensure_ascii=False) + "\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
