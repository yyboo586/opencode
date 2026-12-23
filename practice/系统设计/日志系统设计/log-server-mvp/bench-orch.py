#!/usr/bin/env python3
"""bench-orch.py — log-server-mvp 压测编排 + 全程组件资源采样（入库工具）。

与 bench.sh 的区别：
  - 单进程多 client 注入（-clients N，共享进程内 nextID → 零跨实例碰撞，对账干净）
  - 每 2s 采样全部组件资源（MVP/bench/redis/openGauss 的 CPU+RSS+cgroup 内存）
  - 分 baseline / inject / drain 三阶段，阶段末输出平均/峰值汇总

用法：
  # 宿主进程跑（实验 A 等）
  python3 bench-orch.py --mvp host --consumers 4 --clients 16 --duration 60 --tag stepA-c4

  # 容器限资源跑（实验 B：1C+256M）
  python3 bench-orch.py --mvp container --container log-server-mvp-1c \
      --cpu-limit 1 --mem-limit 256m --consumers 4 --clients 16 --duration 60 --tag stepB-1c

输出：bench-results/<tag>-<ts>/（sampler.csv / redis-cmd.csv / bench-1.json / server-stdout.log / orchestrator.log）
"""
import argparse
import json
import os
import subprocess
import sys
import time

MVP_DIR = os.path.dirname(os.path.abspath(__file__))
MVP_BIN = os.path.join(MVP_DIR, "bin", "log-server-mvp")
BENCH = os.path.join(os.path.dirname(MVP_DIR), "rblogclient", "bin", "bench")
HTTP = "127.0.0.1:18008"
INTERVAL = 2.0
CLK = os.sysconf("SC_CLK_TCK")


def sleep_robust(s):
    end = time.monotonic() + s
    while True:
        r = end - time.monotonic()
        if r <= 0:
            return
        time.sleep(r)


def proc_ticks(pid):
    try:
        data = open(f"/proc/{pid}/stat").read()
        rest = data[data.rfind(")") + 2:].split()
        return int(rest[11]), int(rest[12])
    except Exception:
        return None


def rss_kb(pid):
    try:
        for line in open(f"/proc/{pid}/status"):
            if line.startswith("VmRSS"):
                return int(line.split()[1])
    except Exception:
        pass
    return -1


def cgroup_path(pid):
    try:
        for line in open(f"/proc/{pid}/cgroup"):
            return line.strip().split(":", 2)[2]
    except Exception:
        return None


def cgroup_usage_usec(pid):
    p = cgroup_path(pid)
    if not p:
        return None
    try:
        for line in open(f"/sys/fs/cgroup{p}/cpu.stat"):
            if line.startswith("usage_usec"):
                return int(line.split()[1])
    except Exception:
        pass
    return None


def cgroup_mem_kb(pid):
    p = cgroup_path(pid)
    if not p:
        return -1
    try:
        for line in open(f"/sys/fs/cgroup{p}/memory.current"):
            return int(line.strip()) // 1024
    except Exception:
        pass
    return -1


def sh(cmd, **kw):
    kw.setdefault("timeout", 15)
    try:
        return subprocess.run(cmd, capture_output=True, text=True, **kw).stdout
    except Exception as e:
        print(f"SH-FAIL {cmd[0]} {e}", flush=True)
        return ""


REDIS_CT = "redis-2"


def redis_cli(*args):
    return sh(["docker", "exec", REDIS_CT, "redis-cli", "-a", "Test@1234",
               "--no-auth-warning", *args])


def cmd_stats():
    res = {}
    out = redis_cli("INFO", "commandstats")
    for line in out.splitlines():
        for cmd in ("eval", "xreadgroup", "xadd"):
            pref = f"cmdstat_{cmd}:"
            if line.startswith(pref):
                kv = dict(p.split("=") for p in line[len(pref):].split(","))
                res[cmd] = (int(kv["calls"]), int(kv["usec"]))
    return res


def db_count(db_container):
    try:
        out = subprocess.run(
            ["docker", "exec", db_container, "bash", "-c",
             "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql "
             "-h localhost -U test_user -d test_db_pg -W Test@1234 -t -A -c 'SELECT count(*) FROM rb_log_event;'"],
            capture_output=True, text=True, timeout=10,
        ).stdout.strip()
        return int(out) if out.isdigit() else -1
    except Exception:
        return -1


def http_ready(timeout=30):
    import socket
    t0 = time.time()
    while time.time() - t0 < timeout:
        try:
            host, port = HTTP.split(":")
            s = socket.create_connection((host, int(port)), 1)
            s.close()
            return True
        except Exception:
            time.sleep(1)
    return False


class Sampler:
    """每 INTERVAL 采样：目标进程 CPU%(差分) / RSS / cgroup cpu / cgroup mem + xlen/db + cmdstats。"""

    def __init__(self, outdir, bench_procs, mvp_pid, redis_pid, og_pid, db_container, log):
        self.outdir = outdir
        self.bench_procs = bench_procs
        self.mvp_pid = mvp_pid
        self.redis_pid = redis_pid
        self.og_pid = og_pid
        self.db_container = db_container
        self.log = log
        self.prev = {}
        self.cgrp_prev = {}
        self.cmd_prev = {}
        self.t0 = time.time()
        nbench = len(bench_procs)
        bcols = ",".join(f"b{i}_cpu,b{i}_rss" for i in range(1, nbench + 1))
        self.sfile = open(f"{outdir}/sampler.csv", "w", buffering=1)
        self.sfile.write(
            f"ts,dt,phase,mvp_cpu,mvp_rss_mb,redis_cpu,redis_cgrp_cpu,redis_mem_mb,og_cpu,og_cgrp_cpu,og_mem_mb,{bcols},xlen,db\n")
        self.first_t = None
        self.cfile = open(f"{outdir}/redis-cmd.csv", "w", buffering=1)
        self.cfile.write("ts,phase,eval_delta,eval_avg_us,read_delta\n")

    def cpu_of(self, pid, key):
        t = time.time()
        ticks = proc_ticks(pid)
        if ticks is None:
            return -1.0
        s = sum(ticks)
        if key in self.prev:
            ps, pt = self.prev[key]
            dt = t - pt
            v = (s - ps) / CLK / dt * 100 if dt > 0 else -1.0
        else:
            v = -1.0
        self.prev[key] = (s, t)
        return v

    def cgrp_cpu_of(self, pid, key):
        t = time.time()
        u = cgroup_usage_usec(pid)
        if u is None:
            return -1.0
        if key in self.cgrp_prev:
            pu, pt = self.cgrp_prev[key]
            dt = t - pt
            v = (u - pu) / 1e6 / dt * 100 if dt > 0 else -1.0
        else:
            v = -1.0
        self.cgrp_prev[key] = (u, t)
        return v

    def tick(self, phase):
        now = time.time()
        ts = now - self.t0
        if self.first_t is None:
            self.first_t = now
        dt_col = now - self.first_t if self.first_t else 0
        self.first_t = now
        mvpc = self.cpu_of(self.mvp_pid, "mvp")
        mvprss = rss_kb(self.mvp_pid) / 1024 if os.path.exists(f"/proc/{self.mvp_pid}") else -1
        rc = self.cpu_of(self.redis_pid, "r")
        rrc = self.cgrp_cpu_of(self.redis_pid, "cr")
        oc = self.cpu_of(self.og_pid, "o")
        orc = self.cgrp_cpu_of(self.og_pid, "co")
        bp = []
        for i, bp_ in enumerate(self.bench_procs):
            if bp_.poll() is not None:
                bp.extend(["-1", "-1"])
                continue
            k = f"b{bp_.pid}"
            bp.append(f"{self.cpu_of(bp_.pid, k):.1f}")
            bp.append(f"{rss_kb(bp_.pid) / 1024:.0f}")
        xlen = redis_cli("XLEN", "rb:logevent:stream").strip()
        db = db_count(self.db_container)
        self.sfile.write(
            f"{ts:.1f},{dt_col:.1f},{phase},{mvpc:.1f},{mvprss:.0f},{rc:.1f},{rrc:.1f},"
            f"{cgroup_mem_kb(self.redis_pid) / 1024:.0f},{oc:.1f},{orc:.1f},"
            f"{cgroup_mem_kb(self.og_pid) / 1024:.0f}," + ",".join(bp) + f",{xlen},{db}\n")
        st = cmd_stats()
        line = [f"{ts:.1f}", phase]
        for cmd in ("eval", "xreadgroup"):
            c, u = st.get(cmd, (0, 0))
            pc, pu = self.cmd_prev.get(cmd, (0, 0))
            dc, du = c - pc, u - pu
            self.cmd_prev[cmd] = (c, u)
            line.append(f"{dc}:{du / dc if dc > 0 else -1:.0f}" if cmd == "eval" else str(dc))
        self.cfile.write(",".join(line) + "\n")

    def close(self):
        self.sfile.close()
        self.cfile.close()


def summary(outdir, procs, label=""):
    import csv
    all_rows = list(csv.DictReader(open(f"{outdir}/sampler.csv")))
    # 坏样本：dt 缺失或 < 1s（采样周期被信号中断/exec 抖动导致差分窗口失真）
    rows = [r for r in all_rows if r.get("dt", "0") not in ("", "-1") and float(r.get("dt", "0")) >= 1.0]
    cpu_cols = ["mvp_cpu", "redis_cpu", "redis_cgrp_cpu", "og_cpu", "og_cgrp_cpu"] + \
               [f"b{i}_cpu" for i in range(1, procs + 1)]
    mem_cols = ["mvp_rss_mb", "redis_mem_mb", "og_mem_mb"] + \
               [f"b{i}_rss" for i in range(1, procs + 1)]
    lines = []
    for phase in ("baseline", "inject", "drain"):
        rs = [r for r in rows if r["phase"] == phase]
        if not rs:
            continue
        out = []
        for col in cpu_cols + mem_cols:
            vs = []
            for r in rs:
                try:
                    v = float(r[col])
                    if v >= 0:
                        vs.append(v)
                except (ValueError, KeyError):
                    pass
            if not vs:
                out.append(f"{col}=x")
                continue
            avg = sum(vs) / len(vs)
            unit = "mb" if "rss" in col or "mem" in col else "%"
            out.append(f"{col}={avg:.0f}{unit}")
        lines.append(f"[{phase} n={len(rs)}] " + " ".join(out))
    print("\n".join(lines))


def main():
    global REDIS_CT
    ap = argparse.ArgumentParser()
    ap.add_argument("--mvp", choices=["host", "container"], default="host")
    ap.add_argument("--container", default="log-server-mvp-1c", help="container 态容器名")
    ap.add_argument("--cpu-limit", default=None, help="container 态 --cpus 配额，如 1")
    ap.add_argument("--mem-limit", default=None, help="container 态 --memory 配额，如 256m")
    ap.add_argument("--consumers", type=int, default=4)
    ap.add_argument("--clients", type=int, default=16, help="bench 单进程 client 实例数")
    ap.add_argument("--workers", type=int, default=8, help="每 client 发送 worker 数")
    ap.add_argument("--duration", type=int, default=60, help="注入秒数")
    ap.add_argument("--drain-max", type=int, default=240, help="排水等待上限秒数")
    ap.add_argument("--tag", default="run")
    ap.add_argument("--redis-addr", default="127.0.0.1:6379", help="MVP 连接的 Redis 地址")
    ap.add_argument("--redis-container", default="redis-2", help="采样用的 Redis 容器（与 --redis-addr 配套的独立实例）")
    ap.add_argument("--db-container", default="opengauss-diag")
    ap.add_argument("--dsn", default="postgres://test_user:Test@1234@127.0.0.1:5433/test_db_pg?sslmode=disable")
    args = ap.parse_args()
    REDIS_CT = args.redis_container

    outdir = os.path.join(MVP_DIR, "bench-results", f"{args.tag}-{time.strftime('%Y%m%d-%H%M%S')}")
    os.makedirs(outdir, exist_ok=True)
    logf = open(f"{outdir}/orchestrator.log", "w", buffering=1)

    def log(msg):
        print(f"[{time.strftime('%H:%M:%S')}] {msg}", file=logf)
        print(msg, flush=True)

    # ---- prep ----
    log(f"=== bench-orch: mvp={args.mvp} consumers={args.consumers} clients={args.clients} "
        f"dur={args.duration}s tag={args.tag} ===")
    if args.mvp == "container":
        sh(["docker", "rm", "-f", args.container])
    else:
        sh(["pkill", "-x", "log-server-mvp"])
    time.sleep(1)
    redis_cli("DEL", "rb:logevent:stream", "rb:trace:stream")

    # ---- start MVP ----
    log("=== start MVP ===")
    srv = None
    container_id = None
    if args.mvp == "container":
        cmd = ["docker", "run", "-d", "--name", args.container, "--network=host"]
        if args.cpu_limit:
            cmd += ["--cpus", args.cpu_limit]
        if args.mem_limit:
            cmd += ["--memory", args.mem_limit]
        cmd += [f"{args.container}:latest",
                "-mode", "batch", "-consumers", str(args.consumers), "-addr", HTTP,
                "-dsn", args.dsn, "-redis", args.redis_addr, "-redis-pass", "Test@1234",
                "-truncate"]
        container_id = sh(cmd).strip()
        log(f"container {container_id}")
        mvp_pid = None
    else:
        srv_log = open(f"{outdir}/server-stdout.log", "w", buffering=1)
        srv = subprocess.Popen(
            [MVP_BIN, "-mode", "batch", "-consumers", str(args.consumers), "-addr", HTTP,
             "-dsn", args.dsn, "-redis", args.redis_addr, "-redis-pass", "Test@1234",
             "-truncate"],
            stdout=srv_log, stderr=subprocess.STDOUT, start_new_session=True)
        mvp_pid = srv.pid
    if not http_ready():
        log("FAIL: MVP not ready in 30s")
        if srv:
            srv.kill()
        return
    if args.mvp == "container":
        mvp_pid = int(sh(["docker", "inspect", "-f", "{{.State.Pid}}", args.container]).strip())
    log(f"MVP up pid={mvp_pid}")

    # ---- bench procs ----
    bench_files = []
    bench_procs = []
    log(f"=== inject: -clients {args.clients} x {args.workers} workers x {args.duration}s ===")
    bf = open(f"{outdir}/bench-1.json", "w")
    bench_files.append(bf)
    bench_procs.append(subprocess.Popen(
        [BENCH, "-endpoint", f"http://{HTTP}", "-rate", "0", "-clients", str(args.clients),
         "-concurrency", "1", "-workers", str(args.workers), "-duration", f"{args.duration}s",
         "-payload", "512"],
        stdout=bf, stderr=subprocess.STDOUT, start_new_session=True))

    redis_pid = int(sh(["docker", "inspect", "-f", "{{.State.Pid}}", args.redis_container]).strip())
    og_pid = int(sh(["docker", "inspect", "-f", "{{.State.Pid}}", args.db_container]).strip())
    sampler = Sampler(outdir, bench_procs, mvp_pid, redis_pid, og_pid, args.db_container, log)

    # ---- baseline (6s, MVP idle) ----
    log("=== baseline (MVP up, no load) ===")
    t_end = time.time() + 6
    while time.time() < t_end:
        sampler.tick("baseline")
        sleep_robust(INTERVAL)

    # ---- inject ----
    phase0 = time.time()
    end = phase0 + args.duration + 2
    tick = 0
    while time.time() < end:
        sampler.tick("inject")
        tick += 1
        if tick % 10 == 0:
            log(f"sample t={time.time() - phase0:.0f}s")
        sleep_robust(INTERVAL)
    log(f"inject done t={time.time() - phase0:.0f}s")

    # ---- drain ----
    log("=== drain (XLEN/PEL -> 0) ===")
    xlen, pel = "-1", []
    d0 = time.time()
    while time.time() - d0 < args.drain_max:
        xlen = redis_cli("XLEN", "rb:logevent:stream").strip()
        pel = redis_cli("XPENDING", "rb:logevent:stream", "rb-log-server").split()
        if xlen == "0" and pel and pel[0] == "0":
            break
        sampler.tick("drain")
        sleep_robust(INTERVAL)
    log(f"drain end t={time.time() - d0:.0f}s xlen={xlen} pel={pel[0] if pel else '?'}")

    # ---- bench result ----
    for p in bench_procs:
        p.wait(timeout=10)
    for f in bench_files:
        f.close()
    j = json.load(open(f"{outdir}/bench-1.json"))
    log(f"sent={j['sent']} rate={j['real_rate_eps']:.0f}/s overflow={j['dropped_overflow']} "
        f"failed={j['dropped_failed']}")

    # ---- reconcile ----
    db = db_count(args.db_container)
    log(f"DB={db} 差={j['sent'] - db}")  # 表在 -truncate 后只增本档，差=丢/碰撞
    sampler.close()

    # ---- teardown ----
    if args.mvp == "container":
        sh(["docker", "logs", args.container], timeout=5)
        subprocess.run(["docker", "logs", args.container], stdout=open(f"{outdir}/server-stdout.log", "w"), timeout=10)
        sh(["docker", "rm", "-f", args.container])
    else:
        if srv is not None:
            srv.terminate()
            srv.wait(timeout=10)
    log("=== done ===")
    print(f"报告目录: {outdir}")
    summary(outdir, 1, args.tag)


if __name__ == "__main__":
    main()
