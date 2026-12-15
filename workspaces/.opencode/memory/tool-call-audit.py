#!/usr/bin/env python3
"""opencode 工具调用审计：全量聚合 + 会话级深挖素材。

数据源：本机 session-viewer API（VIEWER_URL，默认 http://127.0.0.1:7788）。
只读；不修改 opencode 配置，不安装任何工具。

用法：
  python3 tool-call-audit.py --out /tmp/opencode/audit.json
  python3 tool-call-audit.py --no-child          # 只跑主会话
  python3 tool-call-audit.py --max 20            # 调试：只跑前 20 个主会话

产物：
  audit.json         全量聚合 + 会话画像 + 深挖会话的调用明细
  audit_summary.md   可直接引用的 Markdown 表格/案例素材
"""

from __future__ import annotations

import argparse
import collections
import concurrent.futures
import datetime as dt
import json
import math
import os
import re
import shlex
import statistics
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

BASE = os.environ.get("VIEWER_URL", "http://127.0.0.1:7788").rstrip("/")
CURRENT = "ses_e984f4733ffeA0LMPK5c19Ws6U"
MEMORY_DIR = Path(__file__).resolve().parent
REPORTS = sorted(p for p in MEMORY_DIR.glob("会话复盘-2026-10*.md") if "总索引" not in p.name)

HARD_EXITS = {126, 127, 130, 137, 143}
LATENCY_EXCLUDE = {"question", "task", "subagent", "websearch", "webfetch"}
WRAPPERS = {
    "sudo", "nohup", "env", "time", "stdbuf", "command", "exec", "nice",
    "ionice", "watch", "unbuffer", "chronic", "xargs",
}
CAT_PRIO = [
    "test", "build", "format", "lint", "docker", "service", "db", "git",
    "http", "search", "find", "read_range", "read", "json", "textproc",
    "fsmeta", "fileops", "editfile", "script", "process", "remote", "crypto",
    "pkg", "sysinfo", "echo", "sleep", "other",
]
CAT_SHORT = {
    "search": "grep/rg", "find": "find/fd", "read": "cat/head/tail",
    "read_range": "sed -n 区间", "fsmeta": "ls/stat/du",
    "textproc": "sed/awk/sort", "json": "jq/yq", "git": "git",
    "build": "构建", "test": "测试", "format": "格式化", "lint": "lint",
    "docker": "docker", "http": "curl/wget", "db": "数据库 CLI",
    "service": "服务管理", "process": "进程/端口", "script": "脚本内联",
    "fileops": "文件操作", "editfile": "sed -i 改文件", "remote": "ssh/scp",
    "echo": "echo/printf", "sysinfo": "系统信息", "crypto": "校验和",
    "pkg": "包管理", "sleep": "sleep", "other": "其他", "cd": "cd",
}


# ---------------------------------------------------------------------------
# 取数
# ---------------------------------------------------------------------------
def get_json(path: str, retries: int = 3) -> dict:
    last = None
    for attempt in range(retries):
        try:
            req = urllib.request.Request(BASE + path, headers={"Accept": "application/json"})
            with urllib.request.urlopen(req, timeout=180) as r:
                return json.loads(r.read().decode("utf-8"))
        except Exception as exc:  # noqa: BLE001 - 取数失败要保留上下文
            last = exc
            if attempt < retries - 1:
                time.sleep(0.4 * (attempt + 1))
    raise RuntimeError(f"GET {path} failed: {last}")


def list_sessions(top: int) -> list[dict]:
    out: list[dict] = []
    offset = 0
    total = None
    while total is None or offset < total:
        d = get_json(f"/api/sessions?top={top}&limit=200&offset={offset}")
        items = d.get("items") or []
        total = d.get("total", len(items))
        out.extend(items)
        if not items:
            break
        offset += len(items)
    return out


def fetch_messages(sid: str) -> list[dict]:
    out: list[dict] = []
    offset = 0
    total = None
    while total is None or offset < total:
        d = get_json(f"/api/sessions/{sid}/messages?limit=200&offset={offset}")
        items = d.get("items") or []
        total = d.get("total", len(items))
        out.extend(items)
        if not items:
            break
        offset += len(items)
    return out


def fetch_timeline(sid: str) -> dict:
    try:
        return (get_json(f"/api/sessions/{sid}/timeline") or {}).get("totals") or {}
    except Exception:
        return {}


# ---------------------------------------------------------------------------
# 脱敏
# ---------------------------------------------------------------------------
IP_RE = re.compile(
    r"\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|"
    r"172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b"
)


def redact(s: str | None) -> str:
    if not isinstance(s, str):
        return ""
    s = re.sub(
        r"(?i)\b(mongo|mongosh|mysql|gsql|psql)([^\n;|]*?)\s-p\s+('[^']*'|\"[^\"]*\"|\S+)",
        lambda m: f"{m.group(1)}{m.group(2)} -p '***'",
        s,
    )
    s = re.sub(r"(--password[= ]+)(\S+)", r"\1***", s)
    s = re.sub(r"(?i)\b(password|passwd|pwd|token|secret|access_key|secret_key)=([^\s'\";]+)", r"\1=***", s)
    s = re.sub(r"(://[^:/\s]+:)[^@\s]+@", r"\1***@", s)
    s = re.sub(r"(\b[\w.-]+:)[^@\s]+@tcp\(", r"\1***@tcp(", s)
    s = re.sub(r"\b[0-9a-fA-F]{32,}\b", "<hex>", s)
    s = IP_RE.sub("<ip>", s)
    return s


def norm_cmd(cmd: str) -> str:
    return re.sub(r"\s+", " ", (cmd or "").strip())


def clip(s: str, n: int = 140) -> str:
    s = re.sub(r"\s+", " ", (s or "").strip())
    return s if len(s) <= n else s[: n - 1] + "…"


# ---------------------------------------------------------------------------
# shell 分类
# ---------------------------------------------------------------------------
def split_cmd(cmd: str) -> list[str]:
    out: list[str] = []
    cur = ""
    quote = None
    i = 0
    while i < len(cmd):
        ch = cmd[i]
        if quote:
            cur += ch
            if ch == quote:
                quote = None
            i += 1
            continue
        if ch in "'\"":
            quote = ch
            cur += ch
            i += 1
            continue
        if cmd.startswith("&&", i) or cmd.startswith("||", i):
            out.append(cur)
            cur = ""
            i += 2
            continue
        if ch in ";\n":
            out.append(cur)
            cur = ""
            i += 1
            continue
        if ch == "|":
            out.append(cur)
            cur = ""
            i += 1
            continue
        cur += ch
        i += 1
    out.append(cur)
    return [x.strip() for x in out if x.strip()]


def toks(s: str) -> list[str]:
    try:
        return shlex.split(s, comments=False)
    except Exception:
        return s.split()


def strip_wrap(t: list[str]) -> list[str]:
    while t and re.match(r"^[A-Za-z_]\w*=", t[0]):
        t = t[1:]
    while t and t[0] in WRAPPERS:
        w = t.pop(0)
        if w in ("timeout", "nice", "ionice") and t and re.match(r"^-?\d+$", t[0]):
            t.pop(0)
        if w in ("stdbuf", "nice", "ionice") and t and t[0].startswith("-"):
            t.pop(0)
    return t


def docker_exec_inner(t: list[str]) -> list[str] | None:
    args = t[1:]
    if not args:
        return None
    if args[0] == "exec":
        i = 1
        while i < len(args):
            a = args[i]
            if a in ("-e", "--env", "-u", "--user", "-w", "--workdir", "--env-file"):
                i += 2
                continue
            if a.startswith("-"):
                i += 1
                continue
            break
        if i + 1 < len(args):
            return args[i + 1:]
        return None
    if args[0] == "compose" and len(args) >= 3 and args[1] == "exec":
        i = 3
        while i < len(args) and args[i].startswith("-"):
            i += 1
        if i + 1 < len(args):
            return args[i + 1:]
    return None


def classify(cmd: str, depth: int = 0) -> tuple[str, bool, dict, list[str]]:
    """返回 primary, simple, ctx, cats。"""
    cats: list[str] = []
    container = False
    remote = False
    has_pipe = "|" in cmd
    has_redir = bool(re.search(r"(?<![0-9&])>{1,2}(?!\s*&)", cmd))
    has_heredoc = "<<" in cmd

    for seg in split_cmd(cmd):
        t = strip_wrap(toks(seg))
        if not t:
            continue
        c = t[0].rsplit("/", 1)[-1]

        # bash -c / sh -c
        if c in ("bash", "sh", "zsh") and depth < 3:
            idx = next((i for i, a in enumerate(t[1:], 1) if a.startswith("-") and "c" in a), None)
            if idx is not None and idx + 1 < len(t):
                inner = " ".join(t[idx + 1:])
                pc, _ps, ic, _icats = classify(inner, depth + 1)
                cats.append(pc)
                container |= ic.get("container", False)
                remote |= ic.get("remote", False)
                continue

        if c in ("docker", "podman", "docker-compose", "nerdctl"):
            inner = docker_exec_inner(t) if depth < 3 else None
            if inner:
                container = True
                pc, _ps, _ic, _icats = classify(" ".join(inner), depth + 1)
                cats.append(pc)
                continue
            cats.append("docker")
            continue

        if c in ("ssh", "scp", "sftp"):
            remote = True
            cats.append("remote")
            continue

        if c == "cd":
            continue
        if c == "git":
            cats.append("git")
            continue
        if c in ("grep", "ag", "ack"):
            cats.append("search")
            continue
        if c in ("rg", "ripgrep"):
            cats.append("find" if "--files" in t else "search")
            continue
        if c in ("find", "fd", "fdfind"):
            cats.append("find")
            continue
        if c == "sed":
            if "-i" in t:
                cats.append("editfile")
            elif "-n" in t and any(a.endswith("p") for a in t[1:]):
                cats.append("read_range")
            else:
                cats.append("textproc")
            continue
        if c in ("cat", "head", "tail", "bat", "less", "more", "nl"):
            cats.append("read")
            continue
        if c in ("awk", "cut", "sort", "uniq", "tr", "wc", "column", "paste", "join", "comm", "split"):
            cats.append("textproc")
            continue
        if c in ("ls", "stat", "file", "du", "df", "tree", "readlink", "realpath"):
            cats.append("fsmeta")
            continue
        if c in ("cp", "mv", "mkdir", "rmdir", "rm", "chmod", "chown", "ln", "tar", "unzip", "zip", "rsync", "install", "touch"):
            cats.append("fileops")
            continue
        if c in ("go", "cargo"):
            sub = t[1] if len(t) > 1 else ""
            if sub == "test":
                cats.append("test")
            elif sub in ("vet", "fmt"):
                cats.append("lint")
            elif sub in ("build", "install", "run", "generate", "mod", "get"):
                cats.append("build")
            else:
                cats.append("build")
            continue
        if c in ("make", "cmake", "ninja", "mvn", "gradle"):
            if any("test" in a for a in t):
                cats.append("test")
            elif any("lint" in a or "vet" in a for a in t):
                cats.append("lint")
            else:
                cats.append("build")
            continue
        if c in ("npm", "pnpm", "yarn", "bun"):
            if any("test" in a for a in t):
                cats.append("test")
            elif any("lint" in a for a in t):
                cats.append("lint")
            else:
                cats.append("build")
            continue
        if c in ("pytest", "gotestsum"):
            cats.append("test")
            continue
        if c in ("golangci-lint", "staticcheck", "eslint"):
            cats.append("lint")
            continue
        if c in ("gofmt", "gofumpt", "goimports", "prettier"):
            cats.append("format")
            continue
        if c in ("curl", "wget", "http", "xh", "https", "nc", "telnet"):
            cats.append("http")
            continue
        if c in ("jq", "yq", "dasel"):
            cats.append("json")
            continue
        if c in ("ps", "top", "htop", "ss", "netstat", "lsof", "kill", "killall", "pkill", "pidof", "fuser", "pgrep", "vmstat", "iostat", "free", "uptime"):
            cats.append("process")
            continue
        if c in ("mysql", "gsql", "psql", "redis-cli", "mongo", "mongosh", "sqlite3", "clickhouse-client"):
            cats.append("db")
            continue
        if c in ("systemctl", "service", "supervisorctl", "rc-service", "journalctl"):
            cats.append("service")
            continue
        if c in ("python", "python3", "node", "perl", "ruby", "php", "bash", "sh", "zsh"):
            cats.append("script")
            continue
        if c in ("echo", "printf", "true", "false", "test", "[", "seq"):
            cats.append("echo")
            continue
        if c in ("date", "uname", "whoami", "id", "pwd", "which", "type", "hostname", "nproc", "lscpu", "lsblk", "mount", "dmesg"):
            cats.append("sysinfo")
            continue
        if c in ("sleep", "wait"):
            cats.append("sleep")
            continue
        if c in ("md5sum", "sha1sum", "sha256sum", "openssl", "base64"):
            cats.append("crypto")
            continue
        if c in ("apt", "apt-get", "yum", "dnf", "apk", "brew", "snap"):
            cats.append("pkg")
            continue
        cats.append("other")

    cats = [c for c in cats if c != "cd"]
    prim = min(cats, key=lambda c: CAT_PRIO.index(c)) if cats else "cd"
    simple = (
        len(cats) == 1 and not has_pipe and not has_redir and not has_heredoc
        and not container and not remote
    )
    ctx = {
        "container": container,
        "remote": remote,
        "pipe": has_pipe,
        "redir": has_redir,
        "heredoc": has_heredoc,
    }
    return prim, simple, ctx, cats


def replaceability(prim: str, simple: bool, ctx: dict, cats: list[str], cmd: str) -> str:
    """direct / pipeline / partial / no。"""
    if ctx.get("container") or ctx.get("remote"):
        return "no"
    allowed = {"search", "find", "read", "read_range", "fsmeta", "echo"}

    if prim == "search":
        if re.search(r"(^|\s)(-c|-l|-o|--count|--files-with-matches|--only-matching)(\s|$)", cmd):
            return "partial"
        if re.search(r"\|\s*(awk|sort|uniq|wc|cut|tr)\b", cmd):
            return "partial"
        if simple:
            return "direct"
        return "pipeline" if all(c in allowed for c in cats) else "partial"

    if prim == "read_range":
        if simple:
            return "direct"
        return "pipeline" if all(c in allowed for c in cats) else "partial"

    if prim == "read":
        if re.search(r"\btail\s+-[fF]\b", cmd) or re.search(r"\bcat\s*>", cmd) or re.search(r"\btee\b", cmd):
            return "no"
        if simple:
            return "direct"
        return "pipeline" if all(c in allowed for c in cats) else "partial"

    if prim == "fsmeta":
        if re.match(r"^\s*ls\b", cmd) and not re.search(r"\s-(l|R|t|S|h|a|i|s)\b", cmd):
            return "direct" if simple else "partial"
        return "partial"

    if prim == "find":
        if re.search(r"\s-(exec|execdir|mtime|mmin|size|delete|perm|user|group)\b", cmd):
            return "no"
        if simple:
            return "direct"
        return "pipeline" if all(c in allowed for c in cats) else "partial"

    if prim == "json":
        return "direct" if simple else "partial"
    return "no"


# ---------------------------------------------------------------------------
# 任务类型 / 未闭环索引
# ---------------------------------------------------------------------------
def task_type(title: str, first_user: str) -> str:
    t = f"{title} {first_user}".lower()
    if any(k in t for k in ("审核", "review", "评审", "双审")):
        return "审核"
    if any(k in t for k in ("迁移", "mongo", "opengauss", "txsql", "etl", "回放")):
        return "迁移"
    if any(k in t for k in ("部署", "安装", "发布", "升级", "上线", "发版", "镜像", "1.7.", "1.6.")):
        return "部署"
    if any(k in t for k in ("排障", "定位", "卡死", "超时", "失败", "异常", "根因", "排查", "问题")):
        return "排障"
    if any(k in t for k in ("复盘", "整理", "文档", "报告", "总结", "索引")):
        return "文档"
    if any(k in t for k in ("测试", "验证", "回归", "压测", "benchmark")):
        return "测试"
    if any(k in t for k in ("实现", "开发", "修复", "新增", "重构", "改造", "接入")):
        return "开发"
    return "问答"


def load_open_priorities(ids: list[str]) -> dict[str, str]:
    by_prefix = {i[4:12].lower(): i for i in ids}
    found: dict[str, str] = {}
    rank = {"P0": 0, "P1": 1, "P2": 2, "P3": 3}
    for path in REPORTS:
        sec = False
        for line in path.read_text(encoding="utf-8").splitlines():
            if line.startswith("**未闭环**"):
                sec = True
                continue
            if line.startswith("**") and sec:
                sec = False
            if not sec or not line.startswith("|"):
                continue
            m = re.search(r"\|\s*(P[0-3])\s*\|", line)
            if not m:
                continue
            p = m.group(1)
            for raw in set(re.findall(r"`([0-9a-f]{8})`", line)):
                sid = by_prefix.get(raw.lower())
                if sid and (sid not in found or rank[p] < rank[found[sid]]):
                    found[sid] = p
            for sid in set(re.findall(r"`(ses_[A-Za-z0-9]+)`", line)):
                if sid in ids and (sid not in found or rank[p] < rank[found[sid]]):
                    found[sid] = p
    return found


# ---------------------------------------------------------------------------
# 解析单个会话
# ---------------------------------------------------------------------------
def first_user_text(msgs: list[dict]) -> str:
    for m in msgs:
        if m.get("role") != "user":
            continue
        chunks = []
        for p in m.get("parts") or []:
            if p.get("type") == "text" and p.get("text"):
                chunks.append(p["text"])
        if chunks:
            return clip(" ".join(chunks), 300)
    return ""


def parse_session(meta: dict, msgs: list[dict], open_prio: dict[str, str],
                  keep_detail: bool = True) -> dict:
    sid = meta["id"]
    title = meta.get("title") or ""
    directory = meta.get("directory") or ""
    repo = directory.rstrip("/").split("/")[-1] if directory else ""
    if repo == "Deployment2":
        repo = "Deployment2"
    if directory in ("/mnt/d/platform", "/home/yyboo/platform"):
        repo = "root"

    tool_counts = collections.Counter()
    cats = collections.Counter()
    replace = collections.Counter()
    tool_stats = collections.defaultdict(lambda: {
        "n": 0, "bytes": 0, "trunc": 0, "tool_errors": 0, "hard_fails": 0, "durs": [],
    })
    cat_stats = collections.defaultdict(lambda: {
        "n": 0, "exit_fails": 0, "bytes": 0, "direct": 0, "pipeline": 0, "partial": 0, "no": 0,
    })
    errors = collections.Counter()
    failures = []
    calls_detail = []
    cmd_counts = collections.Counter()
    prev_fail: dict[str, str] = {}
    durations: list[int] = []
    output_bytes = 0
    truncated = 0
    tool_errors = 0
    hard_fails = 0
    exit_fails = 0
    retries = 0
    read_partial = 0
    read_full_big = 0
    read_gt50k = 0
    search_flags = collections.Counter()
    shell_search = 0
    native_grep = 0
    edit_fail_kind = collections.Counter()
    has_bash = False
    has_shell = False
    turn = -1
    first_user = first_user_text(msgs)

    for mi, m in enumerate(msgs):
        if m.get("role") == "user":
            turn += 1
            continue
        for p in m.get("parts") or []:
            if p.get("type") != "tool":
                continue
            raw_name = p.get("name") or "?"
            if raw_name == "bash":
                has_bash = True
            elif raw_name == "shell":
                has_shell = True
            name = "shell" if raw_name == "bash" else raw_name
            st = p.get("state") or {}
            inp = st.get("input") or {}
            meta_t = st.get("metadata") or {}
            status = st.get("status") or ""
            ok = status == "completed"
            content = st.get("content") or []
            text = "".join(i.get("text") or "" for i in content if isinstance(i, dict))
            nbytes = len(text.encode("utf-8"))
            if not nbytes:
                nbytes = len((meta_t.get("output") or "").encode("utf-8"))
            output_bytes += nbytes
            is_trunc = bool(meta_t.get("truncated"))
            truncated += int(is_trunc)

            t = p.get("time") or {}
            ms = None
            if t.get("ran") and t.get("completed"):
                ms = max(0, t["completed"] - t["ran"])
            elif t.get("created") and t.get("completed"):
                ms = max(0, t["completed"] - t["created"])
            if ms is not None:
                durations.append(ms)

            tool_counts[name] += 1
            ts = tool_stats[name]
            ts["n"] += 1
            ts["bytes"] += nbytes
            ts["trunc"] += int(is_trunc)
            if ms is not None:
                ts["durs"].append(ms)
            if not ok:
                ts["tool_errors"] += 1
            if name == "grep":
                native_grep += 1

            exit_code = meta_t.get("exit") if isinstance(meta_t.get("exit"), int) else None
            if exit_code in HARD_EXITS:
                ts["hard_fails"] += 1
            cmd = redact(norm_cmd(inp.get("command") or ""))
            path = inp.get("path") or inp.get("filePath") or inp.get("file_path") or ""
            err = ""
            if not ok:
                tool_errors += 1
                err = redact((st.get("error") or {}).get("message") or "")
                errors[(name, clip(err, 90))] += 1
                if len(failures) < 8:
                    failures.append({
                        "tool": name, "status": status, "ms": ms, "bytes": nbytes,
                        "cmd": clip(redact(cmd), 160), "path": clip(redact(path), 160),
                        "err": clip(err, 140), "turn": turn,
                    })
                if name == "edit":
                    low = err.lower()
                    if "oldstring" in low and "multiple" in low:
                        edit_fail_kind["multiple"] += 1
                    elif "oldstring" in low:
                        edit_fail_kind["oldString"] += 1
                    if "identical" in low:
                        edit_fail_kind["identical"] += 1

            if name == "shell":
                shell_search += int(bool(re.search(r"(^|[|;&]\s*)(grep|rg)\b", cmd) or cmd.startswith(("grep", "rg"))))
                prim, simple, ctx, seg_cats = classify(cmd)
                cats[prim] += 1
                kind = replaceability(prim, simple, ctx, seg_cats, cmd)
                replace[kind] += 1
                cs = cat_stats[prim]
                cs["n"] += 1
                cs["bytes"] += nbytes
                cs["exit_fails"] += int(exit_code not in (0, None))
                cs[kind] += 1
                key = cmd
                cmd_counts[key] += 1
                if key in prev_fail:
                    retries += 1
                if not ok or (exit_code not in (0, None)):
                    exit_fails += int(exit_code not in (0, None))
                    if exit_code in HARD_EXITS:
                        hard_fails += 1
                    prev_fail[key] = err or f"exit={exit_code}"
                if prim == "search":
                    if "--include" in cmd:
                        search_flags["--include"] += 1
                    if re.search(r"\s-[ABC]\s", cmd):
                        search_flags["-A/-B/-C"] += 1
                    for tok in toks(cmd):
                        if re.match(r"^-[A-Za-z]+$", tok):
                            for ch in tok[1:]:
                                if ch in "rcliEoP":
                                    search_flags[f"-{ch}"] += 1
                    if re.search(r"\|\s*head\b", cmd):
                        search_flags["pipe head"] += 1
                    if re.search(r"\|\s*(awk|sort|uniq|wc|cut|tr)\b", cmd):
                        search_flags["pipe textproc"] += 1
                    if "&&" in cmd or ";" in cmd:
                        search_flags["chain"] += 1
            elif name == "read":
                if inp.get("offset") or inp.get("limit"):
                    read_partial += 1
                else:
                    if nbytes > 30000:
                        read_full_big += 1
                if nbytes > 50000:
                    read_gt50k += 1

            if keep_detail:
                calls_detail.append({
                    "i": mi, "turn": turn, "tool": name,
                    "status": status, "ms": ms, "bytes": nbytes,
                    "exit": exit_code, "trunc": is_trunc,
                    "cmd": clip(redact(cmd), 180),
                    "path": clip(redact(path), 180),
                    "out": clip(redact(text), 120),
                    "err": clip(err, 140),
                })

    duplicate_groups = [(c, n) for c, n in cmd_counts.most_common(8) if n > 1]
    duplicate_extra = sum(n - 1 for _c, n in cmd_counts.items() if n > 1)
    ds = sorted(durations)
    p50 = ds[len(ds) // 2] if ds else 0
    p95 = ds[int(len(ds) * 0.95)] if ds else 0

    gen = "mixed" if (has_bash and has_shell) else ("v1" if has_bash else ("v2" if has_shell else "none"))
    return {
        "id": sid, "title": title, "directory": directory, "repo": repo, "gen": gen,
        "agent": meta.get("agent") or "", "model": meta.get("model_id") or "",
        "cost": meta.get("cost") or 0, "tokens_input": meta.get("tokens_input") or 0,
        "tokens_output": meta.get("tokens_output") or 0,
        "time_created": meta.get("time_created") or 0,
        "message_count": meta.get("message_count") or 0,
        "task_type": task_type(title, first_user),
        "open_priority": open_prio.get(sid),
        "calls": sum(tool_counts.values()),
        "shell": tool_counts.get("shell", 0),
        "shell_share": (tool_counts.get("shell", 0) / max(sum(tool_counts.values()), 1)),
        "tool_counts": dict(tool_counts),
        "tool_stats": dict(tool_stats),
        "cats": dict(cats),
        "cat_stats": dict(cat_stats),
        "replace": dict(replace),
        "top_commands": cmd_counts.most_common(12),
        "error_counts": [[k[0], k[1], v] for k, v in errors.items()],
        "output_bytes": output_bytes,
        "truncated": truncated,
        "tool_errors": tool_errors,
        "hard_fails": hard_fails,
        "exit_fails": exit_fails,
        "retries": retries,
        "duplicate_extra": duplicate_extra,
        "duplicate_groups": duplicate_groups,
        "p50_ms": p50, "p95_ms": p95,
        "read_partial": read_partial,
        "read_full_big": read_full_big,
        "read_gt50k": read_gt50k,
        "search_flags": dict(search_flags),
        "shell_search": shell_search,
        "native_grep": native_grep,
        "edit_fail_kind": dict(edit_fail_kind),
        "failures": failures,
        "calls_detail": calls_detail if keep_detail else [],
    }


# ---------------------------------------------------------------------------
# 深挖选择 / 案例
# ---------------------------------------------------------------------------
def pick_representatives(sessions: list[dict], exclude: set[str]) -> list[dict]:
    by_repo: dict[str, list[dict]] = collections.defaultdict(list)
    for s in sessions:
        by_repo[s["repo"]].append(s)
    out: list[dict] = []
    for repo, group in sorted(by_repo.items()):
        cand = [s for s in group if s["id"] not in exclude and s["calls"] >= 5]
        if not cand:
            continue
        cand.sort(key=lambda s: (-s["calls"], -s["time_created"]))
        first = cand[0]
        out.append(first)
        exclude.add(first["id"])
        rest = [s for s in cand[1:] if (s["tool_counts"].get("edit", 0) + s["tool_counts"].get("write", 0)) > 0 and s["calls"] >= 20]
        if rest:
            rest.sort(key=lambda s: -s["time_created"])
            second = rest[0]
        else:
            second = cand[1] if len(cand) > 1 else None
        if second:
            out.append(second)
            exclude.add(second["id"])
    return out


def pick_cases(sessions: list[dict]) -> list[tuple[str, dict]]:
    defs = [
        ("重复轮询最多", lambda s: s["duplicate_extra"]),
        ("shell 检索最多", lambda s: s["cats"].get("search", 0)),
        ("sed -n 区间读最多", lambda s: s["cats"].get("read_range", 0)),
        ("ls/find 枚举最多", lambda s: s["cats"].get("fsmeta", 0) + s["cats"].get("find", 0)),
        ("edit 失败最多", lambda s: sum(s["edit_fail_kind"].values())),
        ("输出字节最多", lambda s: s["output_bytes"]),
        ("go build 最多", lambda s: s["cats"].get("build", 0)),
        ("DB CLI 最多", lambda s: s["cats"].get("db", 0)),
    ]
    out = []
    used = set()
    for label, fn in defs:
        cand = [s for s in sessions if s["id"] not in used and fn(s) > 0]
        if not cand:
            continue
        best = max(cand, key=fn)
        used.add(best["id"])
        out.append((label, best))
    return out


def key_steps(s: dict, limit: int = 12) -> list[dict]:
    calls = s.get("calls_detail") or []
    if not calls:
        return []
    picked: dict[int, dict] = {}
    for c in calls:
        if c["status"] != "completed" or c["exit"] not in (0, None):
            picked[c["i"]] = c
    for c in sorted(calls, key=lambda x: -(x["ms"] or 0))[:3]:
        picked[c["i"]] = c
    for c in sorted(calls, key=lambda x: -x["bytes"])[:3]:
        picked[c["i"]] = c
    for c in calls:
        if c["cmd"] and any(c["cmd"] == g[0] for g in s.get("duplicate_groups") or []):
            picked.setdefault(c["i"], c)
            break
    if calls:
        picked[calls[0]["i"]] = calls[0]
        picked[calls[-1]["i"]] = calls[-1]
    return sorted(picked.values(), key=lambda x: x["i"])[:limit]


# ---------------------------------------------------------------------------
# 表格输出
# ---------------------------------------------------------------------------
def esc(x) -> str:
    return str(x).replace("|", "\\|").replace("\n", " ")


def pct(n: int, d: int) -> str:
    return f"{n / d * 100:.1f}%" if d else "0.0%"


def kb(n: int) -> str:
    return f"{n / 1024:.0f}KB"


def render_summary(meta: dict, sessions: list[dict], global_agg: dict,
                   top30: list[dict], p01: list[dict], reps: list[dict],
                   cases: list[tuple[str, dict]], child: dict) -> str:
    L: list[str] = []
    L.append("# 工具调用审计素材\n")
    L.append(f"- 生成时间：{meta['generated_at']}")
    L.append(f"- 主会话：{meta['main_sessions']}；消息：{meta['messages']}；工具调用：{meta['calls']}")
    L.append(f"- 子会话：{meta['child_sessions']}；子会话调用：{meta['child_calls']}")
    L.append("")

    L.append("## 1. 工具总表\n")
    L.append("| 工具 | 次数 | 占比 | 状态失败 | 硬失败 | p50 | p95 | 输出 | 截断率 |")
    L.append("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
    for name, v in sorted(global_agg["tools"].items(), key=lambda kv: -kv[1]["n"]):
        L.append(
            f"| {name} | {v['n']} | {pct(v['n'], meta['calls'])} | {v['tool_errors']} | "
            f"{v['hard_fails']} | {v['p50']}ms | {v['p95']}ms | {kb(v['bytes'])} | {pct(v['trunc'], v['n'])} |"
        )
    L.append("")

    L.append("## 2. shell 分类\n")
    L.append("| 分类 | 次数 | 占 shell | exit≠0 | 输出 | direct | pipeline | partial | 不替代 |")
    L.append("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
    for k, v in sorted(global_agg["cats"].items(), key=lambda kv: -kv[1]["n"]):
        L.append(
            f"| {CAT_SHORT.get(k, k)} | {v['n']} | {pct(v['n'], meta['shell'])} | {v['exit_fails']} | "
            f"{kb(v['bytes'])} | {v['direct']} | {v['pipeline']} | {v['partial']} | {v['no']} |"
        )
    L.append("")

    L.append("## 3. 效率信号\n")
    L.append("| 指标 | 数值 |")
    L.append("|---|---:|")
    for k, v in global_agg["signals"].items():
        L.append(f"| {k} | {v} |")
    L.append("")

    L.append("### 3.1 高频命令（全量 shell，脱敏）\n")
    L.append("| 次数 | 命令 |")
    L.append("|---:|---|")
    for cmd, n in (global_agg.get("top_commands") or [])[:25]:
        L.append(f"| {n} | `{esc(clip(cmd, 150))}` |")
    L.append("")

    L.append("### 3.2 错误文本 top 20\n")
    L.append("| 次数 | 工具 | 错误 |")
    L.append("|---:|---|---|")
    for (tool, err), n in (global_agg.get("errors") or [])[:20]:
        L.append(f"| {n} | {tool} | {esc(clip(err, 110))} |")
    L.append("")

    L.append("## 4. 按仓\n")
    L.append("| 仓 | 会话 | 调用 | shell | shell 占比 | 检索占 shell | 严格可替代 | 宽松可替代 |")
    L.append("|---|---:|---:|---:|---:|---:|---:|---:|")
    for k, v in sorted(global_agg["repos"].items(), key=lambda kv: -kv[1]["calls"]):
        L.append(
            f"| {k} | {v['sessions']} | {v['calls']} | {v['shell']} | {pct(v['shell'], v['calls'])} | "
            f"{pct(v['search'], v['shell'])} | {pct(v['direct'], v['shell'])} | {pct(v['direct'] + v['pipeline'], v['shell'])} |"
        )
    L.append("")

    L.append("## 5. Top 30 shell 会话\n")
    L.append("| # | 会话 | 仓 | 任务 | 调用 | shell | 检索 | 严格替代 | 重复 | edit 失败 | 输出 | 未闭环 | 标题 |")
    L.append("|---:|---|---|---|---:|---:|---:|---:|---:|---:|---:|---|---|")
    for i, s in enumerate(top30, 1):
        L.append(
            f"| {i} | {s['id'][:16]} | {s['repo']} | {s['task_type']} | {s['calls']} | {pct(s['shell'], s['calls'])} | "
            f"{s['cats'].get('search', 0)} | {pct(s['replace'].get('direct', 0), s['shell'])} | {s['duplicate_extra']} | "
            f"{sum(s['edit_fail_kind'].values())} | {kb(s['output_bytes'])} | {s['open_priority'] or '-'} | {esc(clip(s['title'], 34))} |"
        )
    L.append("")

    L.append("## 6. P0/P1 相关会话\n")
    L.append("| 优先级 | 会话 | 仓 | 任务 | 调用 | shell | 检索 | 严格替代 | 重复 | 输出 | 标题 |")
    L.append("|---|---|---|---|---:|---:|---:|---:|---:|---:|---|")
    for s in sorted(p01, key=lambda x: (x["open_priority"] or "P9", -x["shell"])):
        L.append(
            f"| {s['open_priority'] or '-'} | {s['id'][:16]} | {s['repo']} | {s['task_type']} | {s['calls']} | "
            f"{pct(s['shell'], s['calls'])} | {s['cats'].get('search', 0)} | {pct(s['replace'].get('direct', 0), s['shell'])} | "
            f"{s['duplicate_extra']} | {kb(s['output_bytes'])} | {esc(clip(s['title'], 36))} |"
        )
    L.append("")

    L.append("## 7. 每仓代表任务\n")
    L.append("| 会话 | 仓 | 任务 | 调用 | shell | 工具序列（前 8） | 标题 |")
    L.append("|---|---|---|---:|---:|---|---|")
    for s in reps:
        seq = " → ".join(f"{k}×{v}" for k, v in sorted(s["tool_counts"].items(), key=lambda kv: -kv[1])[:8])
        L.append(f"| {s['id'][:16]} | {s['repo']} | {s['task_type']} | {s['calls']} | {pct(s['shell'], s['calls'])} | {esc(seq)} | {esc(clip(s['title'], 34))} |")
    L.append("")

    L.append("## 8. 案例\n")
    for i, (label, s) in enumerate(cases, 1):
        L.append(f"### 案例 {i}：{label} — {s['id']}")
        L.append("")
        L.append(f"- 仓库 / 任务 / agent：{s['repo']} / {s['task_type']} / {s['agent']}")
        L.append(f"- 调用 {s['calls']}；shell {s['shell']}（{pct(s['shell'], s['calls'])}）；检索 {s['cats'].get('search', 0)}；严格可替代 {pct(s['replace'].get('direct', 0), s['shell'])}；重复 {s['duplicate_extra']}；输出 {kb(s['output_bytes'])}；未闭环 {s['open_priority'] or '-'}")
        L.append(f"- 标题：{esc(s['title'])}")
        if s.get("duplicate_groups"):
            L.append("- 重复命令：" + "；".join(f"`{esc(clip(c, 90))}` ×{n}" for c, n in s["duplicate_groups"][:3]))
        if s.get("failures"):
            L.append("- 失败样本：" + "；".join(f"{f['tool']} {esc(clip(f['err'], 60))}" for f in s["failures"][:3]))
        L.append("")
        L.append("| # | 轮 | 工具 | 状态 | 耗时 | 输出 | 结果 |")
        L.append("|---:|---:|---|---|---:|---:|---|")
        for c in key_steps(s):
            result = c.get("cmd") or c.get("path") or ""
            if c.get("out"):
                result = f"{result} → {c['out']}"
            if c.get("err"):
                result = f"{result} !! {c['err']}"
            L.append(
                f"| {c['i']} | {c['turn']} | {c['tool']} | {c['status']}{'/' + str(c['exit']) if c.get('exit') not in (0, None) else ''} | "
                f"{c.get('ms') if c.get('ms') is not None else '-'}ms | {kb(c['bytes'])} | {esc(clip(result, 150))} |"
            )
        L.append("")

    L.append("## 9. 子会话\n")
    L.append(f"- 会话 {meta['child_sessions']}；调用 {meta['child_calls']}；shell 占比 {pct(child.get('shell', 0), meta['child_calls'])}")
    L.append("")
    L.append("| 工具 | 次数 | 占子会话调用 |")
    L.append("|---|---:|---:|")
    for k, v in sorted(child.get("tools", {}).items(), key=lambda kv: -kv[1])[:12]:
        L.append(f"| {k} | {v} | {pct(v, meta['child_calls'])} |")
    L.append("")
    L.append("| 子会话 | 调用 | shell | 标题 |")
    L.append("|---|---:|---:|---|")
    for s in child.get("top", [])[:15]:
        L.append(f"| {s['id'][:16]} | {s['calls']} | {s['shell']} | {esc(clip(s['title'], 40))} |")
    L.append("")

    return "\n".join(L)


# ---------------------------------------------------------------------------
# main
# ---------------------------------------------------------------------------
def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default="/tmp/opencode/audit.json")
    ap.add_argument("--summary", default="/tmp/opencode/audit_summary.md")
    ap.add_argument("--no-child", action="store_true")
    ap.add_argument("--max", type=int, default=0)
    ap.add_argument("--workers", type=int, default=16)
    args = ap.parse_args()

    t0 = time.time()
    print("[1/4] 拉会话列表", flush=True)
    main_list = [x for x in list_sessions(1) if x["id"] != CURRENT]
    main_ids = {x["id"] for x in main_list}
    if args.max:
        main_list = main_list[: args.max]
        main_ids = {x["id"] for x in main_list}
    print(f"  主会话 {len(main_list)}", flush=True)

    open_prio = load_open_priorities(list(main_ids))
    print(f"  未闭环索引命中 {len(open_prio)}（P0 {sum(1 for v in open_prio.values() if v == 'P0')} / P1 {sum(1 for v in open_prio.values() if v == 'P1')}）", flush=True)

    print("[2/4] 拉主会话消息 + timeline", flush=True)
    sessions: list[dict] = []
    done = 0

    def work(meta: dict) -> tuple[dict, dict]:
        msgs = fetch_messages(meta["id"])
        s = parse_session(meta, msgs, open_prio, keep_detail=True)
        tl = fetch_timeline(meta["id"])
        return s, tl

    with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as ex:
        futs = {ex.submit(work, x): x for x in main_list}
        for fut in concurrent.futures.as_completed(futs):
            meta = futs[fut]
            try:
                s, tl = fut.result()
            except Exception as exc:  # noqa: BLE001
                print(f"  !! {meta['id']}: {exc}", file=sys.stderr, flush=True)
                continue
            s["peak_context"] = tl.get("peak_context") or 0
            s["timeline_bytes"] = tl.get("tool_output_bytes") or 0
            s["turns_tl"] = tl.get("turns") or 0
            s["billed_tokens"] = tl.get("billed_tokens") or 0
            sessions.append(s)
            done += 1
            if done % 100 == 0:
                print(f"  {done}/{len(main_list)}  {time.time() - t0:.1f}s", flush=True)

    sessions.sort(key=lambda s: s["time_created"], reverse=True)
    print(f"  完成 {len(sessions)} 会话，{time.time() - t0:.1f}s", flush=True)

    print("[3/4] 聚合", flush=True)
    tools: dict[str, dict] = collections.defaultdict(lambda: {
        "n": 0, "tool_errors": 0, "hard_fails": 0, "bytes": 0, "trunc": 0, "durs": [],
    })
    cats: dict[str, dict] = collections.defaultdict(lambda: {
        "n": 0, "exit_fails": 0, "bytes": 0, "direct": 0, "pipeline": 0, "partial": 0, "no": 0,
    })
    repos: dict[str, dict] = collections.defaultdict(lambda: {
        "sessions": 0, "calls": 0, "shell": 0, "search": 0, "direct": 0, "pipeline": 0,
    })
    error_texts = collections.Counter()
    all_commands = collections.Counter()
    all_errors = collections.Counter()
    signals = collections.Counter()

    for s in sessions:
        for name, v in s["tool_stats"].items():
            rec = tools[name]
            rec["n"] += v["n"]
            rec["bytes"] += v["bytes"]
            rec["trunc"] += v["trunc"]
            rec["tool_errors"] += v["tool_errors"]
            rec["hard_fails"] += v["hard_fails"]
            rec["durs"].extend(v["durs"])
        for k, v in s["cat_stats"].items():
            rec = cats[k]
            for key in ("n", "exit_fails", "bytes", "direct", "pipeline", "partial", "no"):
                rec[key] += v.get(key, 0)
        r = repos[s["repo"]]
        r["sessions"] += 1
        r["calls"] += s["calls"]
        r["shell"] += s["shell"]
        r["search"] += s["cats"].get("search", 0)
        r["direct"] += s["replace"].get("direct", 0)
        r["pipeline"] += s["replace"].get("pipeline", 0)
        signals["duplicate_extra"] += s["duplicate_extra"]
        signals["retries"] += s["retries"]
        signals["edit_oldString"] += s["edit_fail_kind"].get("oldString", 0)
        signals["edit_identical"] += s["edit_fail_kind"].get("identical", 0)
        signals["edit_multiple"] += s["edit_fail_kind"].get("multiple", 0)
        signals["read_full_big"] += s["read_full_big"]
        signals["read_gt50k"] += s["read_gt50k"]
        signals["tool_errors"] += s["tool_errors"]
        signals["hard_fails"] += s["hard_fails"]
        signals["exit_fails"] += s["exit_fails"]
        signals["output_bytes"] += s["output_bytes"]
        signals["truncated"] += s["truncated"]
        for cmd, n in s.get("top_commands") or []:
            all_commands[cmd] += n
        for tool, err, n in s.get("error_counts") or []:
            all_errors[(tool, err)] += n
        for f in s["failures"]:
            error_texts[(f["tool"], f["err"])] += 1

    for name, rec in tools.items():
        ds = sorted(rec.pop("durs", []))
        rec["p50"] = ds[len(ds) // 2] if ds else 0
        rec["p95"] = ds[int(len(ds) * 0.95)] if ds else 0

    top30 = sorted(sessions, key=lambda s: -s["shell"])[:30]
    p01 = [s for s in sessions if s.get("open_priority") in ("P0", "P1")]
    exclude = {s["id"] for s in top30} | {s["id"] for s in p01}
    reps = pick_representatives(sessions, exclude)
    cases = pick_cases(sessions)
    deep_ids = (
        {s["id"] for s in top30}
        | {s["id"] for s in p01}
        | {s["id"] for s in reps}
        | {s["id"] for _label, s in cases}
    )

    # 裁剪明细：只保留深挖会话
    for s in sessions:
        if s["id"] not in deep_ids:
            s["calls_detail"] = []

    # 全局信号补充
    signals["sessions"] = len(sessions)
    signals["calls"] = sum(s["calls"] for s in sessions)
    signals["shell"] = sum(s["shell"] for s in sessions)
    signals["replace_direct"] = sum(s["replace"].get("direct", 0) for s in sessions)
    signals["replace_pipeline"] = sum(s["replace"].get("pipeline", 0) for s in sessions)
    signals["replace_partial"] = sum(s["replace"].get("partial", 0) for s in sessions)
    signals["search_shell"] = sum(s["cats"].get("search", 0) for s in sessions)
    signals["native_grep"] = sum(s["native_grep"] for s in sessions)

    # 子会话
    child = {"sessions": 0, "calls": 0, "shell": 0, "tools": {}, "cats": {}, "top": []}
    child_calls = 0
    if not args.no_child:
        print("[4/4] 子会话", flush=True)
        all_list = [x for x in list_sessions(0) if x["id"] != CURRENT]
        child_list = [x for x in all_list if x["id"] not in main_ids]
        print(f"  子会话 {len(child_list)}", flush=True)
        child_sessions: list[dict] = []
        done = 0

        def work_child(meta: dict) -> dict:
            msgs = fetch_messages(meta["id"])
            return parse_session(meta, msgs, {}, keep_detail=False)

        with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as ex:
            futs = {ex.submit(work_child, x): x for x in child_list}
            for fut in concurrent.futures.as_completed(futs):
                meta = futs[fut]
                try:
                    s = fut.result()
                except Exception as exc:  # noqa: BLE001
                    print(f"  !! child {meta['id']}: {exc}", file=sys.stderr, flush=True)
                    continue
                child_sessions.append(s)
                done += 1
                if done % 100 == 0:
                    print(f"  child {done}/{len(child_list)}  {time.time() - t0:.1f}s", flush=True)

        child["sessions"] = len(child_sessions)
        child["calls"] = sum(s["calls"] for s in child_sessions)
        child["shell"] = sum(s["shell"] for s in child_sessions)
        for s in child_sessions:
            for k, v in s["tool_counts"].items():
                child["tools"][k] = child["tools"].get(k, 0) + v
            for k, v in s["cats"].items():
                child["cats"][k] = child["cats"].get(k, 0) + v
        child["top"] = [
            {"id": s["id"], "calls": s["calls"], "shell": s["shell"], "title": s["title"]}
            for s in sorted(child_sessions, key=lambda s: -s["calls"])[:15]
        ]
        child_calls = child["calls"]

    meta = {
        "generated_at": dt.datetime.now().strftime("%Y-%m-%d %H:%M:%S"),
        "viewer": BASE,
        "main_sessions": len(sessions),
        "messages": sum(s["message_count"] for s in sessions),
        "calls": sum(s["calls"] for s in sessions),
        "shell": sum(s["shell"] for s in sessions),
        "child_sessions": child["sessions"],
        "child_calls": child_calls,
        "elapsed_sec": round(time.time() - t0, 1),
    }

    out = {
        "meta": meta, "sessions": sessions,
        "global": {
            "tools": dict(tools), "cats": dict(cats), "repos": dict(repos),
            "signals": dict(signals), "errors": all_errors.most_common(120),
            "top_commands": all_commands.most_common(80),
        },
        "child": child,
    }
    Path(args.out).parent.mkdir(parents=True, exist_ok=True)
    Path(args.out).write_text(json.dumps(out, ensure_ascii=False, indent=1), encoding="utf-8")
    summary = render_summary(meta, sessions, out["global"], top30, p01, reps, cases, child)
    Path(args.summary).write_text(summary, encoding="utf-8")
    print(f"写出 {args.out} / {args.summary}，{time.time() - t0:.1f}s", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
