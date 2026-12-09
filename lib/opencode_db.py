"""opencode.db 只读访问层（V1 / V2 / 混合布局）。

职责：连接、布局探测、按 session 读取、把原始 JSON 归一化成
Session / Message / Part / ToolCall。

不负责：summary / turn / step 的呈现，审计指标，规则提案。
那些属于 local-session 与 tool-audit。

用法：
    from opencode_db import DB, ToolCall

    with DB() as db:
        for s in db.iter_sessions(repo="rbiotserver", since="2026-10-01"):
            for call in db.iter_tool_calls(s.id):
                ...
"""

from __future__ import annotations

import json
import os
import sqlite3
from dataclasses import asdict, dataclass, field
from datetime import datetime
from typing import Any, Iterator, Optional

DEFAULT_DB = os.path.expanduser("~/.local/share/opencode/opencode.db")
HARD_EXITS = {126, 127, 130, 137, 143}


# ---------- 数据模型 ----------


@dataclass
class Session:
    id: str
    parent_id: Optional[str]
    directory: str
    title: str
    version: str
    agent: Optional[str]
    model: Optional[str]
    time_created: int
    time_updated: int
    cost: float
    tokens_input: int
    tokens_output: int
    tokens_reasoning: int
    tokens_cache_read: int
    tokens_cache_write: int
    raw: dict = field(default_factory=dict, repr=False)


@dataclass
class Message:
    id: str
    session_id: str
    role: str
    time_created: int
    agent: Optional[str] = None
    model: Optional[str] = None
    raw: dict = field(default_factory=dict, repr=False)


@dataclass
class Part:
    id: str
    message_id: str
    session_id: str
    type: str
    tool: Optional[str]
    call_id: Optional[str]
    state: dict
    time_created: int
    time_start: Optional[int] = None
    time_end: Optional[int] = None
    raw: dict = field(default_factory=dict, repr=False)


@dataclass
class PartSummary:
    """轻量 part：只带 summary/turn 需要的字段，不解析工具输出。

    工具输出经常是几百 KB，summary 只需要名字/命令/文件，不需要正文。
    """

    message_id: str
    type: str
    tool: Optional[str]
    text: str
    command: str
    file_path: str
    path: str
    pattern: str
    status: str
    workdir: str


@dataclass
class ToolCall:
    session_id: str
    message_id: str
    part_id: str
    tool: str
    tool_norm: str
    call_id: Optional[str]
    status: Optional[str]
    input: dict
    output: str
    metadata: dict
    time_start: Optional[int]
    time_end: Optional[int]
    duration_ms: Optional[int]
    output_bytes: int
    exit_code: Optional[int]
    error_kind: Optional[str]
    raw: dict = field(default_factory=dict, repr=False)


@dataclass
class Layout:
    sessions_table: str
    messages_table: str
    parts_table: str
    session_message_parts: bool
    counts: dict


# ---------- 连接与探测 ----------


def _loads(text: str) -> tuple[dict, Optional[str]]:
    try:
        value = json.loads(text or "{}")
    except (TypeError, ValueError) as exc:
        return {}, str(exc)
    if not isinstance(value, dict):
        return {"value": value}, None
    return value, None


def _table_exists(con: sqlite3.Connection, table: str) -> bool:
    row = con.execute(
        "SELECT 1 FROM sqlite_master WHERE type='table' AND name=? LIMIT 1", (table,)
    ).fetchone()
    return row is not None


def _table_has_rows(con: sqlite3.Connection, table: str) -> bool:
    if not _table_exists(con, table):
        return False
    return con.execute(f"SELECT 1 FROM {table} LIMIT 1").fetchone() is not None


def _count(con: sqlite3.Connection, table: str) -> int:
    if not _table_exists(con, table):
        return 0
    return con.execute(f"SELECT COUNT(*) FROM {table}").fetchone()[0]


def connect(path: str = DEFAULT_DB) -> sqlite3.Connection:
    if not os.path.exists(path):
        raise FileNotFoundError(f"opencode.db not found: {path}")
    con = sqlite3.connect(f"file:{path}?mode=ro", uri=True, timeout=10)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA query_only=ON")
    con.execute("PRAGMA busy_timeout=5000")
    return con


def detect_layout(con: sqlite3.Connection) -> Layout:
    parts_table = (
        "part"
        if _table_has_rows(con, "part")
        else "session_part"
        if _table_has_rows(con, "session_part")
        else "part"
    )
    messages_table = (
        "message"
        if _table_has_rows(con, "message")
        else "session_message"
        if _table_has_rows(con, "session_message")
        else "message"
    )
    sessions_table = (
        "session_v2" if _table_has_rows(con, "session_v2") else "session"
    )
    session_message_parts = False
    if parts_table == "part" and _table_has_rows(con, "session_message"):
        row = con.execute(
            "SELECT 1 FROM part p JOIN session_message sm ON p.message_id=sm.id LIMIT 1"
        ).fetchone()
        session_message_parts = row is not None
    counts = {
        name: _count(con, name)
        for name in (
            "session",
            "session_v2",
            "message",
            "session_message",
            "part",
            "session_part",
        )
    }
    return Layout(
        sessions_table=sessions_table,
        messages_table=messages_table,
        parts_table=parts_table,
        session_message_parts=session_message_parts,
        counts=counts,
    )


# ---------- DB ----------


class DB:
    """一个只读连接 + 一次布局探测。支持 with。"""

    def __init__(self, path: str = DEFAULT_DB):
        self.path = path
        self.con = connect(path)
        self.layout = detect_layout(self.con)
        self.parse_errors = 0

    def close(self) -> None:
        self.con.close()

    def __enter__(self) -> "DB":
        return self

    def __exit__(self, *_: Any) -> None:
        self.close()

    # ---- sessions ----

    def _session_rows(self, table: str, **filters: Any) -> list[dict]:
        sql = f"SELECT * FROM {table} WHERE 1=1"
        params: list[Any] = []
        repo = filters.get("repo")
        directory = filters.get("directory")
        since = filters.get("since")
        until = filters.get("until")
        top = filters.get("top")
        if repo:
            esc = str(repo).replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_")
            sql += r" AND directory LIKE ? ESCAPE '\'"
            params.append(f"%/{esc}")
        if directory:
            sql += " AND directory = ?"
            params.append(directory)
        if since:
            sql += " AND time_updated >= ?"
            params.append(int(since))
        if until:
            sql += " AND time_updated <= ?"
            params.append(int(until))
        if top is True:
            sql += " AND parent_id IS NULL"
        elif top is False:
            sql += " AND parent_id IS NOT NULL"
        sql += " ORDER BY time_updated DESC"
        return [dict(row) for row in self.con.execute(sql, params)]

    def iter_sessions(
        self,
        repo: Optional[str] = None,
        directory: Optional[str] = None,
        since: Optional[int] = None,
        until: Optional[int] = None,
        top: Optional[bool] = None,
        limit: Optional[int] = None,
    ) -> Iterator[Session]:
        filters = dict(repo=repo, directory=directory, since=since, until=until, top=top)
        rows = self._session_rows(self.layout.sessions_table, **filters)
        if self.layout.sessions_table == "session_v2" and _table_exists(
            self.con, "session"
        ):
            seen = {row["id"] for row in rows}
            for row in self._session_rows("session", **filters):
                if row["id"] not in seen:
                    rows.append(row)
        rows.sort(key=lambda row: row["time_updated"], reverse=True)
        if limit:
            rows = rows[:limit]
        for row in rows:
            yield self._session_from_row(row)

    def get_session(self, session_id: str) -> Optional[Session]:
        """按 id 取单个会话；V2 / V1 两边都找，避免调用方自己拼表名。"""
        tables = [self.layout.sessions_table]
        for table in ("session_v2", "session"):
            if table not in tables:
                tables.append(table)
        for table in tables:
            if not _table_exists(self.con, table):
                continue
            row = self.con.execute(
                f"SELECT * FROM {table} WHERE id=? LIMIT 1", (session_id,)
            ).fetchone()
            if row:
                return self._session_from_row(dict(row))
        return None

    @staticmethod
    def _session_from_row(row: dict) -> Session:
        return Session(
            id=row.get("id", ""),
            parent_id=row.get("parent_id"),
            directory=row.get("directory", ""),
            title=row.get("title", ""),
            version=row.get("version", ""),
            agent=row.get("agent"),
            model=row.get("model"),
            time_created=int(row.get("time_created") or 0),
            time_updated=int(row.get("time_updated") or 0),
            cost=float(row.get("cost") or 0),
            tokens_input=int(row.get("tokens_input") or 0),
            tokens_output=int(row.get("tokens_output") or 0),
            tokens_reasoning=int(row.get("tokens_reasoning") or 0),
            tokens_cache_read=int(row.get("tokens_cache_read") or 0),
            tokens_cache_write=int(row.get("tokens_cache_write") or 0),
            raw=row,
        )

    # ---- messages ----

    def iter_messages(
        self, session_id: str, limit: Optional[int] = None
    ) -> Iterator[Message]:
        rows = self._message_rows(self.layout.messages_table, session_id, limit)
        if (
            not rows
            and self.layout.messages_table != "session_message"
            and _table_exists(self.con, "session_message")
        ):
            rows = self._message_rows("session_message", session_id, limit)
        for row in rows:
            data, err = _loads(row.get("data") or "{}")
            if err:
                self.parse_errors += 1
            yield Message(
                id=row.get("id", ""),
                session_id=row.get("session_id", session_id),
                role=data.get("role") or row.get("type") or "",
                time_created=int(row.get("time_created") or 0),
                agent=data.get("agent"),
                model=data.get("model"),
                raw={**data, **({"_parse_error": err} if err else {})},
            )

    def _message_rows(
        self, table: str, session_id: str, limit: Optional[int]
    ) -> list[dict]:
        order = "seq" if table == "session_message" else "time_created, id"
        sql = f"SELECT * FROM {table} WHERE session_id=? ORDER BY {order}"
        if limit:
            sql += f" LIMIT {int(limit)}"
        return [dict(row) for row in self.con.execute(sql, (session_id,))]

    # ---- parts / tool calls ----

    def iter_parts(
        self,
        session_id: str,
        type: Optional[str] = None,
        limit: Optional[int] = None,
    ) -> Iterator[Part]:
        count = 0
        for table in self._part_sources():
            if not _table_exists(self.con, table):
                continue
            had_rows = False
            for row in self._iter_part_rows(table, session_id):
                had_rows = True
                part = self._part_from_row(row, session_id)
                if type and part.type != type:
                    continue
                yield part
                count += 1
                if limit and count >= limit:
                    return
            if had_rows:
                return
        # V2 近期会话：parts 内联在 session_message.data.content[]
        if _table_exists(self.con, "session_message"):
            for part in self._iter_inline_parts(session_id):
                if type and part.type != type:
                    continue
                yield part
                count += 1
                if limit and count >= limit:
                    return

    def iter_part_summaries(self, session_id: str) -> Iterator[PartSummary]:
        """轻量读取 part，不把工具输出解析进 Python。

        summary/turn/context 只需要 type、tool、text、命令和文件路径；
        工具输出留给 step/raw 按 message_id 单条读取。
        兼容三种存储：part、session_part、session_message.data.content。
        """
        sql = """
            SELECT message_id,
                   json_extract(data, '$.type') AS ptype,
                   COALESCE(
                       json_extract(data, '$.tool'),
                       json_extract(data, '$.name')
                   ) AS ptool,
                   substr(json_extract(data, '$.text'), 1, 8000) AS ptext,
                   json_extract(data, '$.state.input.command') AS pcommand,
                   json_extract(data, '$.state.input.filePath') AS pfile,
                   json_extract(data, '$.state.input.path') AS ppath,
                   json_extract(data, '$.state.input.pattern') AS ppattern,
                   json_extract(data, '$.state.status') AS pstatus,
                   json_extract(data, '$.state.input.workdir') AS pworkdir
            FROM {table}
            WHERE session_id=?
            ORDER BY {order}
        """
        seen = set()
        for table in self._part_sources():
            if not _table_exists(self.con, table):
                continue
            order = "ordinal" if table == "session_part" else "time_created, id"
            rows = self.con.execute(sql.format(table=table, order=order), (session_id,)).fetchall()
            for row in rows:
                summary = PartSummary(
                    message_id=row["message_id"],
                    type=row["ptype"] or "",
                    tool=row["ptool"],
                    text=row["ptext"] or "",
                    command=row["pcommand"] or "",
                    file_path=row["pfile"] or "",
                    path=row["ppath"] or "",
                    pattern=row["ppattern"] or "",
                    status=row["pstatus"] or "",
                    workdir=row["pworkdir"] or "",
                )
                summary_key = self._part_summary_key(summary)
                if summary_key in seen:
                    continue
                seen.add(summary_key)
                yield summary

        # 同一会话可能一边落 session_part、一边落内联 content；
        # 按 part 级 key 去重，不能按 message 跳过（否则会丢同消息里的 tool）。
        if _table_exists(self.con, "session_message"):
            for part in self._iter_inline_part_summaries(session_id, seen):
                yield part

    @staticmethod
    def _part_summary_key(part: PartSummary) -> tuple:
        return (
            part.message_id,
            part.type,
            part.tool or "",
            part.text,
            part.command,
            part.file_path,
            part.path,
            part.pattern,
            part.status,
            part.workdir,
        )

    def _iter_inline_part_summaries(
        self, session_id: str, skip_keys: set[tuple]
    ) -> Iterator[PartSummary]:
        sql = """
            SELECT m.id AS message_id,
                   json_extract(j.value, '$.type') AS ptype,
                   COALESCE(
                       json_extract(j.value, '$.tool'),
                       json_extract(j.value, '$.name')
                   ) AS ptool,
                   substr(json_extract(j.value, '$.text'), 1, 8000) AS ptext,
                   json_extract(j.value, '$.state.input.command') AS pcommand,
                   json_extract(j.value, '$.state.input.filePath') AS pfile,
                   json_extract(j.value, '$.state.input.path') AS ppath,
                   json_extract(j.value, '$.state.input.pattern') AS ppattern,
                   json_extract(j.value, '$.state.status') AS pstatus,
                   json_extract(j.value, '$.state.input.workdir') AS pworkdir
            FROM session_message m, json_each(m.data, '$.content') j
            WHERE m.session_id=? AND m.type='assistant'
            ORDER BY m.seq
        """
        for row in self.con.execute(sql, (session_id,)):
            summary = PartSummary(
                message_id=row["message_id"],
                type=row["ptype"] or "",
                tool=row["ptool"],
                text=row["ptext"] or "",
                command=row["pcommand"] or "",
                file_path=row["pfile"] or "",
                path=row["ppath"] or "",
                pattern=row["ppattern"] or "",
                status=row["pstatus"] or "",
                workdir=row["pworkdir"] or "",
            )
            if self._part_summary_key(summary) in skip_keys:
                continue
            yield summary

    def iter_message_parts(self, message_id: str) -> Iterator[Part]:
        """单个消息的完整 parts；step/raw 用，避免扫整场。"""
        for table in self._part_sources():
            if not _table_exists(self.con, table):
                continue
            order = "ordinal" if table == "session_part" else "time_created, id"
            rows = self.con.execute(
                f"SELECT * FROM {table} WHERE message_id=? ORDER BY {order}", (message_id,)
            ).fetchall()
            if not rows:
                continue
            for row in rows:
                yield self._part_from_row(dict(row), row["session_id"])
            return

        # 内联 parts：session_message.data.content[]
        row = self.con.execute(
            "SELECT id, session_id, time_created, data FROM session_message WHERE id=?",
            (message_id,),
        ).fetchone()
        if not row:
            return
        data, err = _loads(row["data"] or "{}")
        if err:
            self.parse_errors += 1
        content = data.get("content")
        if not isinstance(content, list):
            return
        for index, item in enumerate(content):
            if isinstance(item, dict):
                yield self._part_from_inline_item(dict(row), item, index)

    def _part_sources(self) -> tuple[str, ...]:
        if self.layout.parts_table == "part":
            return ("part", "session_part")
        return ("session_part", "part")

    def _part_from_row(self, row: dict, session_id: str) -> Part:
        data, err = _loads(row.get("data") or "{}")
        if err:
            self.parse_errors += 1
        state = data.get("state") or {}
        if not isinstance(state, dict):
            state = {}
        time_info = state.get("time") or {}
        if not isinstance(time_info, dict):
            time_info = {}
        return Part(
            id=row.get("id") or f"{row.get('message_id')}:{row.get('ordinal')}",
            message_id=row.get("message_id", ""),
            session_id=row.get("session_id", session_id),
            type=data.get("type") or row.get("type") or "",
            # V2 的 tool part 把工具名放在 name，call id 放在 id；
            # V1 则用 tool / callID。两种布局都要认。
            tool=data.get("tool") or data.get("name"),
            call_id=data.get("callID") or data.get("id") or row.get("call_id"),
            state=state,
            time_created=int(row.get("time_created") or 0),
            time_start=int(time_info["start"]) if time_info.get("start") else None,
            time_end=int(time_info["end"]) if time_info.get("end") else None,
            raw={**data, **({"_parse_error": err} if err else {})},
        )

    def _part_from_inline_item(self, row: dict, item: dict, index: int) -> Part:
        item_type = item.get("type") or ""
        state = item.get("state") or {}
        item_time = item.get("time") or {}
        if not isinstance(state, dict):
            state = {}
        if not isinstance(item_time, dict):
            item_time = {}
        state_time = state.get("time") or {}
        if not isinstance(state_time, dict):
            state_time = {}
        start = state_time.get("start") or item_time.get("created")
        end = (
            state_time.get("end")
            or item_time.get("completed")
            or item_time.get("streamed")
        )
        return Part(
            id=item.get("id") or f"{row.get('id')}:{index}",
            message_id=row.get("id", ""),
            session_id=row.get("session_id", ""),
            type=item_type,
            tool=item.get("name") if item_type == "tool" else None,
            call_id=item.get("id") if item_type == "tool" else None,
            state=state,
            time_created=int(item_time.get("created") or row.get("time_created") or 0),
            time_start=int(start) if start else None,
            time_end=int(end) if end else None,
            raw=item,
        )

    def _iter_inline_parts(self, session_id: str) -> Iterator[Part]:
        sql = (
            "SELECT id, session_id, type, time_created, data "
            "FROM session_message WHERE session_id=? ORDER BY seq"
        )
        for raw_row in self.con.execute(sql, (session_id,)):
            row = dict(raw_row)
            data, err = _loads(row.get("data") or "{}")
            if err:
                self.parse_errors += 1
                continue
            content = data.get("content")
            if not isinstance(content, list):
                continue
            for index, item in enumerate(content):
                if isinstance(item, dict):
                    yield self._part_from_inline_item(row, item, index)

    def _iter_part_rows(self, table: str, session_id: str) -> Iterator[dict]:
        order = "ordinal" if table == "session_part" else "time_created, id"
        sql = f"SELECT * FROM {table} WHERE session_id=? ORDER BY {order}"
        for row in self.con.execute(sql, (session_id,)):
            yield dict(row)

    def iter_tool_calls(
        self, session_id: str, limit: Optional[int] = None
    ) -> Iterator[ToolCall]:
        count = 0
        for part in self.iter_parts(session_id, type="tool"):
            call = self._tool_call(part)
            if call is None:
                continue
            yield call
            count += 1
            if limit and count >= limit:
                return

    @staticmethod
    def _tool_call(part: Part) -> Optional[ToolCall]:
        tool = part.tool or ""
        if not tool:
            return None
        state = part.state or {}
        status = state.get("status")
        raw_input = state.get("input")
        if isinstance(raw_input, dict):
            input_data = raw_input
        elif raw_input is None:
            input_data = {}
        else:
            input_data = {"value": raw_input}
        metadata = state.get("metadata") or {}
        if not isinstance(metadata, dict):
            metadata = {"value": metadata}
        output = state.get("output")
        if not output and isinstance(state.get("content"), list):
            output = "\n".join(
                str(item.get("text") or "")
                for item in state["content"]
                if isinstance(item, dict)
            )
        if not output:
            output = metadata.get("output") or state.get("error") or ""
        if not isinstance(output, str):
            output = json.dumps(output, ensure_ascii=False)
        error = state.get("error") or ""
        if not isinstance(error, str):
            error = str(error)
        time_info = state.get("time") or {}
        if not isinstance(time_info, dict):
            time_info = {}
        start = time_info.get("start") or part.time_start
        end = time_info.get("end") or part.time_end
        duration = int(end - start) if start and end else None
        exit_code = metadata.get("exit")
        try:
            exit_code = int(exit_code) if exit_code is not None else None
        except (TypeError, ValueError):
            exit_code = None
        return ToolCall(
            session_id=part.session_id,
            message_id=part.message_id,
            part_id=part.id,
            tool=tool,
            tool_norm="shell" if tool in ("bash", "shell") else tool,
            call_id=part.call_id,
            status=status,
            input=input_data,
            output=output,
            metadata=metadata,
            time_start=int(start) if start else None,
            time_end=int(end) if end else None,
            duration_ms=duration,
            output_bytes=len(output.encode("utf-8")),
            exit_code=exit_code,
            error_kind=classify_error(tool, status, exit_code, output, error),
            raw=part.raw,
        )

    # ---- 便捷 ----

    def session(self, session_id: str) -> Optional[Session]:
        for table in (self.layout.sessions_table, "session"):
            if not _table_exists(self.con, table):
                continue
            row = self.con.execute(
                f"SELECT * FROM {table} WHERE id=? LIMIT 1", (session_id,)
            ).fetchone()
            if row:
                return self._session_from_row(dict(row))
        return None


# ---------- 分类与工具 ----------


def classify_error(
    tool: str,
    status: Optional[str],
    exit_code: Optional[int],
    output: str,
    error: str,
) -> Optional[str]:
    text = f"{error}\n{output}".lower()
    if status == "running":
        return "running"
    if status == "error":
        if "permission denied" in text or "not found" in text or "no such file" in text:
            return "environment"
        if tool == "edit":
            return "edit_interface"
        if tool == "webfetch":
            return "web"
        return "tool_error"
    if exit_code is not None and exit_code != 0:
        return "hard_exit" if exit_code in HARD_EXITS else "shell_nonzero"
    return None


def parse_time(value: Optional[str]) -> Optional[int]:
    """2026-10-01 / 2026-10-01T10:00:00 / epoch ms -> epoch ms."""
    if not value:
        return None
    value = value.strip()
    if value.isdigit():
        return int(value)
    dt = datetime.fromisoformat(value)
    return int(dt.timestamp() * 1000)


def to_dict(obj: Any, include_raw: bool = False) -> dict:
    data = asdict(obj)
    if not include_raw:
        data.pop("raw", None)
    return data
