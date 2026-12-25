#!/usr/bin/env python3
"""Read-only Antigravity CLI (agy) transcript reader and shared 7-bucket classifier.

Shared internal helper for `skill_scan.py` and `session_audit.py`.
Strictly read-only; pure Python standard library.
"""

from __future__ import annotations

import json
import os
import re
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

BRAIN_DIR = Path(
    os.environ.get("AGY_BRAIN_DIR", str(Path.home() / ".gemini" / "antigravity-cli" / "brain"))
)

BUCKETS = (
    "rules_memory",
    "skills_refs",
    "code_docs",
    "shell_ok",
    "shell_err_sandbox",
    "session_or_search",
    "model_user_overhead",
)

TRUNCATED_RE = re.compile(r"<truncated\s+(\d+)\s+bytes>")
UUID_RE = re.compile(r"\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b")
SECRET_RE = re.compile(
    r"(?i)(password|passwd|pwd|secret|token|api[_-]?key|authorization)\s*[:=]\s*(['\"]?)([^\s'\",;}{]+)\2"
)
EXIT_CODE_RE = re.compile(r"Command exited with code\s+(-?\d+)")
SKILL_FILE_RE = re.compile(
    r"(?:/\.config/opencode/skills|/adapters/agy/plugin/skills|/\.opencode/skills)/([^/]+)/SKILL\.md$"
)
CONVERSATION_ID_RE = re.compile(r"conversationId[\"']?\s*[:=]\s*[\"']?([0-9a-f-]{36})")
USER_REQ_RE = re.compile(r"<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>", re.DOTALL)
DOC_WRITE_MARKERS = (
    "只写文档",
    "文档写入",
    "只落字",
    "不改脚本",
    "不改脚本/配置",
    "只改文档",
    "subagent spawned",
)


def redact(text: str) -> str:
    return SECRET_RE.sub(r"\1=\2***\2", text or "")


def cut(text: str, limit: int = 120) -> str:
    flat = " ".join((text or "").split())
    flat = redact(flat)
    return flat if len(flat) <= limit else flat[: max(1, limit - 1)] + "…"


def unwrap_arg(val: Any) -> Any:
    """Unwrap JSON-encoded string arguments stored inside agy transcript.jsonl."""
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


def norm_path(p: str) -> str:
    if not p:
        return ""
    s = str(p).strip().strip('"').strip("'")
    if s.startswith("~/"):
        s = str(Path.home()) + s[1:]
    try:
        return os.path.normpath(s)
    except Exception:
        return s


def est_payload_bytes(content: str) -> tuple[int, int]:
    """Return (estimated_full_bytes, truncated_bytes)."""
    if not content:
        return 0, 0
    base = len(content.encode("utf-8", errors="replace"))
    trunc = sum(int(m.group(1)) for m in TRUNCATED_RE.finditer(content))
    return base + trunc, trunc


def extract_skill_name(path: str) -> str | None:
    if not path:
        return None
    norm = norm_path(path)
    if "/builtin/skills/" in norm:
        return None
    m = SKILL_FILE_RE.search(norm)
    return m.group(1) if m else None


def is_session_path(path: str) -> bool:
    if not path:
        return False
    low = norm_path(path).lower()
    if "transcript" in os.path.basename(low) and low.endswith(".jsonl"):
        return True
    return "/.system_generated/logs/" in low or low.endswith("opencode.db")


def is_skills_refs_path(path: str) -> bool:
    if not path:
        return False
    p = norm_path(path)
    base = os.path.basename(p)
    if base == "SKILL.md":
        return True
    return "/skills/" in p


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


def classify_path_bucket(path: str) -> str:
    """Classify a file path into one of the 7 buckets.

    Order matters: `/skills/` MUST take priority over `/memory/` so legacy
    `skills/memory/*` paths map to `skills_refs`, not `rules_memory`.
    """
    if not path:
        return "code_docs"
    if is_session_path(path):
        return "session_or_search"
    if is_skills_refs_path(path):
        return "skills_refs"
    if is_rules_memory_path(path):
        return "rules_memory"
    return "code_docs"


def is_sandbox_error(res_ev: dict[str, Any] | None) -> bool:
    if not res_ev:
        return False
    blob = f"{res_ev.get('content') or ''}\n{res_ev.get('error') or ''}".lower()
    if "sandbox errors" in blob or "bypasssandbox" in blob:
        return True
    return "operation not permitted" in blob and "sandbox" in blob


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
    m = EXIT_CODE_RE.search(str(res_ev.get("content") or "")[:500])
    if m:
        ec_int = int(m.group(1))
        if ec_int != 0:
            return True, ec_int, sb
    if sb:
        return True, ec if isinstance(ec, int) else None, True
    return False, 0 if ec == 0 else None, False


def _parse_iso_ms(ts: Any) -> int | None:
    if not ts or not isinstance(ts, str):
        return None
    s = ts.strip()
    if s.endswith("Z"):
        s = s[:-1] + "+00:00"
    try:
        dt = datetime.fromisoformat(s)
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return int(dt.timestamp() * 1000)


def _read_events(path: Path) -> list[dict[str, Any]]:
    evs: list[dict[str, Any]] = []
    with path.open("r", encoding="utf-8", errors="replace") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                obj = json.loads(line)
                if isinstance(obj, dict):
                    evs.append(obj)
            except json.JSONDecodeError:
                continue
    return evs


def _extract_user_text(ev: dict[str, Any]) -> str:
    content = str(ev.get("content") or "")
    m = USER_REQ_RE.search(content)
    return m.group(1).strip() if m else content.strip()


def _extract_title(text: str) -> str:
    raw = (text or "").strip()
    if raw.startswith("The following is a <SYSTEM_MESSAGE>") or "<SYSTEM_MESSAGE>" in raw[:200]:
        m_content = re.search(r"\[Message\][^\n]*?\bcontent=(.+)", raw, re.DOTALL)
        if m_content:
            raw = m_content.group(1).strip()
        else:
            cleaned_lines = [
                ln.strip()
                for ln in raw.splitlines()
                if ln.strip()
                and not ln.strip().startswith(("The following is a <SYSTEM_MESSAGE>", "It is provided by the system", "<SYSTEM_MESSAGE>", "</SYSTEM_MESSAGE>"))
            ]
            raw = " ".join(cleaned_lines) or raw
    return cut(raw, 48) or "(untitled)"


def iter_agy_sessions(
    since_ms: int,
    until_ms: int,
    exclude: set[str] | None = None,
    brain_dir: Path | None = None,
) -> list[dict[str, Any]]:
    """Load agy sessions updated within [since_ms, until_ms] with parent-child links."""
    root = brain_dir or BRAIN_DIR
    if not root.is_dir():
        return []
    excluded = set(exclude or ())
    paths = sorted(root.glob("*/.system_generated/logs/transcript.jsonl"))

    loaded: list[tuple[str, Path, list[dict[str, Any]]]] = []
    parent_map: dict[str, str] = {}
    for p in paths:
        cid = p.parts[-4]
        try:
            evs = _read_events(p)
        except OSError:
            continue
        if not evs:
            continue
        loaded.append((cid, p, evs))
        # Scan invoke_subagent responses to map child_cid -> parent_cid.
        for i, ev in enumerate(evs):
            if ev.get("type") != "PLANNER_RESPONSE":
                continue
            tcs = ev.get("tool_calls") or []
            if not any(isinstance(tc, dict) and tc.get("name") == "invoke_subagent" for tc in tcs):
                continue
            for j in range(i + 1, min(i + 1 + len(tcs) + 4, len(evs))):
                bev = evs[j]
                if bev.get("type") == "PLANNER_RESPONSE":
                    break
                blob = str(bev.get("content") or "")
                for m in CONVERSATION_ID_RE.finditer(blob):
                    child_id = m.group(1)
                    if child_id != cid:
                        parent_map[child_id] = cid

    sessions: list[dict[str, Any]] = []
    for cid, p, evs in loaded:
        if cid in excluded:
            continue
        first_ms = None
        last_ms = None
        for ev in evs:
            ms = _parse_iso_ms(ev.get("created_at"))
            if ms is not None:
                if first_ms is None:
                    first_ms = ms
                last_ms = ms
        mtime_ms = int(p.stat().st_mtime * 1000)
        created_ms = first_ms if first_ms is not None else mtime_ms
        updated_ms = last_ms if last_ms is not None else mtime_ms
        if updated_ms < since_ms or updated_ms > until_ms:
            continue

        first_ev = evs[0]
        first_content = str(first_ev.get("content") or "")
        parent_id = parent_map.get(cid)
        is_subagent = bool(parent_id) or (
            first_ev.get("type") == "SYSTEM_MESSAGE"
            or first_ev.get("source") == "SYSTEM"
            or ("[Message]" in first_content and "sender=" in first_content)
            or "You are running as a subagent" in first_content
        )

        turns: list[dict[str, Any]] = []
        cur: dict[str, Any] | None = None
        for idx, ev in enumerate(evs):
            et = ev.get("type")
            if et == "USER_INPUT" or (is_subagent and et == "SYSTEM_MESSAGE" and cur is None):
                ut = _extract_user_text(ev)
                ms = _parse_iso_ms(ev.get("created_at")) or created_ms
                cur = {
                    "index": len(turns),
                    "start_pos": idx,
                    "end_pos": idx,
                    "start_ms": ms,
                    "end_ms": ms,
                    "user_text": ut,
                    "planner_indices": [],
                }
                turns.append(cur)
            elif cur is not None:
                cur["end_pos"] = idx
                ms = _parse_iso_ms(ev.get("created_at"))
                if ms is not None:
                    cur["end_ms"] = ms
                if et == "PLANNER_RESPONSE":
                    cur["planner_indices"].append(idx)

        first_user = turns[0]["user_text"] if turns else first_content
        title = _extract_title(first_user)
        doc_write = is_subagent and any(m in first_user.lower() for m in DOC_WRITE_MARKERS)
        population = (
            "main"
            if not is_subagent
            else ("subagent_doc_write" if doc_write else "subagent_other")
        )
        sessions.append(
            {
                "id": cid,
                "source": "agy",
                "title": title,
                "directory": "",
                "parent_id": parent_id,
                "is_subagent": is_subagent,
                "doc_write": doc_write,
                "population": population,
                "created_ms": created_ms,
                "updated_ms": updated_ms,
                "turns": turns,
                "events": evs,
            }
        )

    sessions.sort(key=lambda s: s["updated_ms"], reverse=True)
    return sessions
