#!/bin/bash
# monitor.sh —— openGauss 长期监控（固定 5s 采集）
#
# 目的：压测复现不了偶发超时，改为长期监控捕捉生产写入窗口现场。
# 每 5s 采集一行 CSV：探测 INSERT 耗时 + checkpoint 计数增量 + 磁盘 IO + 会话状态
# 事件：探测 INSERT >1s、或 io_ms >1000、或 write_kb >50MB/5s 任一命中时抓现场快照 → events.log
#
# 探测机制：双库事务探测（BEGIN; INSERT monitor_probe; ROLLBACK），零落数据；
# 任一库成功即探测健康（probe_ms=成功库最大耗时），全部失败 probe_ms=-1（哨兵）。
#
# 用法:
#   ./monitor.sh start     # nohup 后台启动
#   ./monitor.sh status    # 运行状态 + 探测健康 + 最近 5 行 + 事件数
#   ./monitor.sh stop      # 停止
#
# 数据目录（默认）: /userdata/monitor/
#   2026-08-04.csv    常规采集行（ts,probe_ms,timed_delta,req_delta,sync_ms_delta,buf_ckpt_delta,io_ms,write_kb,active,waiting）
#   events.log        探测 >1s 事件快照（pg_stat_activity + checkpoint 计数）
#   monitor.pid       后台 PID
#   monitor.log       脚本自身日志（探测状态翻转时记录）
#
# 可覆盖环境变量: GSQL_USER / GSQL_PASS / CONTAINER / OG_HOME / PROBE_DBS / DATA_ROOT
set -u
GSQL_USER=${GSQL_USER:-gaussdb}
GSQL_PASS=${GSQL_PASS:-Password@1234}
CONTAINER=${CONTAINER:-opengauss}
OG_HOME=${OG_HOME:-/usr/local/opengauss}
PROBE_DBS=${PROBE_DBS:-"rb_log rb_edge"}
PROBE_TABLE="public.monitor_probe"
DATA_ROOT=${DATA_ROOT:-/userdata/monitor}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)

gsql_exec() {
  timeout 10 docker exec -e LD_LIBRARY_PATH="$OG_HOME/lib" "$CONTAINER" "$OG_HOME/bin/gsql" "$@"
}

# 探测写入（事务内 INSERT + ROLLBACK，零落数据）。
# 结果写入全局变量：
#   PROBE_OK   1=至少一库成功 0=全部失败
#   PROBE_MS   成功库最大耗时(ms)；全部失败为 -1
#   PROBE_UP   / PROBE_DOWN  成功/失败库列表（空格分隔）
probe_insert() {
  PROBE_OK=1
  PROBE_MS=0
  PROBE_UP=""
  PROBE_DOWN=""
  local db rc t0 t1 ms err
  for db in $PROBE_DBS; do
    t0=$(date +%s%N)
    err=$(timeout 10 docker exec -e LD_LIBRARY_PATH="$OG_HOME/lib" "$CONTAINER" \
      "$OG_HOME/bin/gsql" -d "$db" -U "$GSQL_USER" -W "$GSQL_PASS" -t \
      -c "BEGIN; INSERT INTO $PROBE_TABLE (ts) VALUES (now()); ROLLBACK;" 2>&1)
    rc=$?
    t1=$(date +%s%N)
    ms=$(( (t1 - t0) / 1000000 ))
    if [ "$rc" -eq 0 ]; then
      PROBE_UP="$PROBE_UP $db"
      [ "$ms" -gt "$PROBE_MS" ] && PROBE_MS=$ms
    else
      PROBE_DOWN="$PROBE_DOWN $db"
    fi
  done
  if [ -z "$PROBE_UP" ]; then
    PROBE_OK=0
    PROBE_MS=-1
  fi
}

precheck() {
  gsql_exec -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" -t \
    -c "SELECT waiting,enqueue FROM pg_stat_activity LIMIT 1;" >/dev/null 2>&1 \
    || { echo "❌ pg_stat_activity 的 waiting/enqueue 列异常，先确认列名: SELECT * FROM pg_stat_activity LIMIT 1;" >&2; exit 1; }
  gsql_exec -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" -t \
    -c "SELECT checkpoints_timed,checkpoints_req,checkpoint_sync_time,buffers_checkpoint FROM pg_stat_bgwriter;" >/dev/null 2>&1 \
    || { echo "❌ pg_stat_bgwriter 列异常" >&2; exit 1; }
  local db
  for db in $PROBE_DBS; do
    gsql_exec -d "$db" -U "$GSQL_USER" -W "$GSQL_PASS" -t \
      -c "CREATE TABLE IF NOT EXISTS $PROBE_TABLE (id bigserial PRIMARY KEY, ts timestamptz NOT NULL DEFAULT now());" >/dev/null 2>&1 \
      && echo "✅ 探测表 $PROBE_TABLE 就绪: $db" \
      || echo "⚠️ 探测库不可用（跳过）: $db" >&2
  done
}

start() {
  if [ -f "$DATA_ROOT/monitor.pid" ] && kill -0 "$(cat "$DATA_ROOT/monitor.pid")" 2>/dev/null; then
    echo "⚠️ 监控已在运行 (pid $(cat "$DATA_ROOT/monitor.pid"))"
    exit 1
  fi
  mkdir -p "$DATA_ROOT" || { echo "❌ 无法创建 $DATA_ROOT"; exit 1; }
  rm -f "$DATA_ROOT/io_snapshot.prev"
  precheck
  nohup bash "$SCRIPT_DIR/monitor.sh" run >/dev/null 2>&1 &
  echo $! > "$DATA_ROOT/monitor.pid"
  echo "✅ 监控已启动 (pid $(cat "$DATA_ROOT/monitor.pid"))，数据 → $DATA_ROOT"
}

stop() {
  if [ ! -f "$DATA_ROOT/monitor.pid" ]; then
    echo "⚠️ 未在运行"
    exit 0
  fi
  kill "$(cat "$DATA_ROOT/monitor.pid")" 2>/dev/null
  rm -f "$DATA_ROOT/monitor.pid"
  echo "✅ 监控已停止"
}

status() {
  echo "--- 运行状态 ---"
  if [ -f "$DATA_ROOT/monitor.pid" ] && kill -0 "$(cat "$DATA_ROOT/monitor.pid")" 2>/dev/null; then
    echo "运行中 (pid $(cat "$DATA_ROOT/monitor.pid"))"
  else
    echo "未运行"
  fi
  echo "--- 探测健康 ---"
  today=$(date +%Y-%m-%d)
  if [ -f "$DATA_ROOT/$today.csv" ]; then
    last=$(grep -v '^#' "$DATA_ROOT/$today.csv" | tail -1)
    n_fail=$(grep -v '^#' "$DATA_ROOT/$today.csv" | tail -100 | awk -F',' '$2==-1{n++} END{print n+0}')
    echo "最近采集: $last"
    echo "近 100 行探测失败数: $n_fail"
    case "$last" in
      *",-1,"*) echo "⚠️ 探测全部失败（probe_ms=-1），事件机制失效" ;;
    esac
  else
    echo "今日暂无数据"
  fi
  echo "--- 事件数 ---"
  [ -f "$DATA_ROOT/events.log" ] && grep -c "===" "$DATA_ROOT/events.log" || echo 0
  echo "--- 最近 5 行采集 ---"
  if [ -f "$DATA_ROOT/$today.csv" ]; then
    tail -5 "$DATA_ROOT/$today.csv"
  else
    echo "今日暂无数据"
  fi
}

# 进程级写入快照：每行 "pid name write_bytes"（零依赖，读 /proc/<pid>/io）
io_snapshot() {
  local p pid w name
  for p in /proc/[0-9]*; do
    pid=${p##*/}
    w=$(awk '/^write_bytes:/{print $2}' "$p/io" 2>/dev/null)
    [ -n "$w" ] || continue
    name=$(tr -d '\0' < "$p/comm" 2>/dev/null)
    echo "$pid ${name:-?} $w"
  done
}

# pid → 容器名（cgroup 解析 docker 容器 ID；未命中返回 -）
container_of() {
  local pid=$1 cg cid
  cg=$(tr '\0' ' ' < /proc/$pid/cgroup 2>/dev/null)
  cid=$(echo "$cg" | grep -oE '[0-9a-f]{64}' | head -1)
  if [ -n "$cid" ]; then
    docker inspect --format '{{.Name}}' "$cid" 2>/dev/null || echo "cid:$cid"
  else
    echo "-"
  fi
}

# 磁盘设备自动探测（lsblk → /sys/block 兜底）
detect_disk() {
  local dev
  dev=$(lsblk -dnpo NAME,TYPE 2>/dev/null | awk '$2=="disk"{print $1; exit}' | sed 's|/dev/||')
  if [ -z "$dev" ]; then
    for d in mmcblk0 sda vda nvme0n1; do
      [ -e "/sys/block/$d" ] && { dev=$d; break; }
    done
  fi
  echo "${dev:-mmcblk0}"
}

run() {
  mkdir -p "$DATA_ROOT"
  log() { echo "[$(date '+%F %T')] $*" >> "$DATA_ROOT/monitor.log"; }
  trap 'log "监控停止"' EXIT
  log "监控启动"

  dev=$(detect_disk)
  log "磁盘设备: $dev"
  log "探测库: $PROBE_DBS（事务探测，零落数据）"

  # 基线（首次采集只记录，不产生增量行）
  prev_timed=; prev_req=; prev_sync=; prev_buf=; prev_io=; prev_wkb=; prev_w_ms=; prev_wio=
  prev_probe_state=""

  while true; do
    ts=$(date '+%F %T')
    today=$(date +%Y-%m-%d)

    # ① openGauss 状态（一条 SQL：checkpoint 计数 + 会话数）
    row=$(gsql_exec -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" -t -A -F' ' \
      -c "SELECT checkpoints_timed,checkpoints_req,checkpoint_sync_time,buffers_checkpoint,(SELECT count(*) FROM pg_stat_activity WHERE state<>'idle'),(SELECT count(*) FROM pg_stat_activity WHERE waiting) FROM pg_stat_bgwriter;" 2>/dev/null)
    if [ -z "$row" ]; then
      echo "$ts,ERROR,-,-,-,-,-,-,-,-" >> "$DATA_ROOT/$today.csv"
      sleep 5
      continue
    fi
    read -r timed req sync buf active waiting <<< "$row"

    # ② 磁盘 IO（/proc/diskstats 字段：$11=time_writing $12=io_in_progress $13=io_ticks $14=weighted_io_ticks）
    cur_io=$(grep " $dev " /proc/diskstats | awk '{print $13}')
    cur_wkb=$(grep " $dev " /proc/diskstats | awk '{print $10}')
    cur_w_ms=$(grep " $dev " /proc/diskstats | awk '{print $11}')
    cur_io_act=$(grep " $dev " /proc/diskstats | awk '{print $12}')
    cur_wio=$(grep " $dev " /proc/diskstats | awk '{print $14}')
    cur_dirty=$(awk '/^nr_dirty /{print $2}' /proc/vmstat)
    if [ -z "$prev_io" ]; then
      io_ms=0; wkb=0; w_ms=0; wio_ticks=0
    else
      io_ms=$((cur_io - prev_io))
      wkb=$(( (cur_wkb - prev_wkb) / 2 ))
      w_ms=$((cur_w_ms - prev_w_ms))
      wio_ticks=$((cur_wio - prev_wio))
    fi
    io_active=${cur_io_act:-0}
    dirty=${cur_dirty:-0}
    prev_io=$cur_io; prev_wkb=$cur_wkb; prev_w_ms=$cur_w_ms; prev_wio=$cur_wio

    # ③ 探测（双库事务 INSERT，任一成功即健康；全失败 probe_ms=-1）
    probe_insert

    # 探测状态翻转时记录（防每 5s 刷屏）
    state="UP"; [ "$PROBE_OK" -eq 0 ] && state="DOWN"
    if [ "$state" != "$prev_probe_state" ]; then
      log "探测状态: $state${PROBE_UP:+ UP:${PROBE_UP}}${PROBE_DOWN:+ DOWN:${PROBE_DOWN}}"
      prev_probe_state=$state
    fi

    # ④ 增量计算 + 写 CSV
    if [ -z "$prev_timed" ]; then
      echo "# $ts baseline: timed=$timed req=$req sync_ms=$sync buf=$buf" >> "$DATA_ROOT/$today.csv"
      timed_delta=0; req_delta=0; sync_delta=0; buf_delta=0
    else
      timed_delta=$((timed - prev_timed)); req_delta=$((req - prev_req))
      sync_delta=$((sync - prev_sync));    buf_delta=$((buf - prev_buf))
    fi
    prev_timed=$timed; prev_req=$req; prev_sync=$sync; prev_buf=$buf

    echo "$ts,$PROBE_MS,$timed_delta,$req_delta,$sync_delta,$buf_delta,$io_ms,$wkb,$active,$waiting,$w_ms,$io_active,$wio_ticks,$dirty" >> "$DATA_ROOT/$today.csv"

    # ⑤ 事件快照（触发条件：探测 >1s，或 io_ms >1000，或 write_kb >50MB/5s —— 任一命中。
    #    probe>1s 对"提交路径排队事故"完全盲（probe 走 ROLLBACK 无 COMMIT fsync，08-17 09:43 实证）；
    #    io_ms/write_kb 条件覆盖外部写风暴（08-18 11:56 实证：probe 全程 <100ms 但 io_ms 4-5k 三次超限）。
    #    探测失败不触发，防全挂刷屏）
    reason=""
    [ "$PROBE_OK" -eq 1 ] && [ "$PROBE_MS" -gt 1000 ] && reason="探测慢 ${PROBE_MS}ms"
    [ "$PROBE_OK" -eq 1 ] && [ "$io_ms" -gt 1000 ] && reason="${reason:+$reason, }io_ms=${io_ms}ms"
    [ "$PROBE_OK" -eq 1 ] && [ "$wkb" -gt 50000 ] && reason="${reason:+$reason, }write_kb=${wkb}KB"
    if [ -n "$reason" ]; then
      {
        echo "=== $ts 事件: $reason ==="
        gsql_exec -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" \
          -c "SELECT pid,usename,state,waiting,enqueue,query_start,left(query,80) AS query FROM pg_stat_activity ORDER BY pid;"
        gsql_exec -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" -t -A \
          -c "SELECT 'timed='||checkpoints_timed||' req='||checkpoints_req||' sync_ms='||checkpoint_sync_time||' buf_ckpt='||buffers_checkpoint FROM pg_stat_bgwriter;"
        # ⑤b WAL 位置（判别库内大事务 vs 外部写风暴：WAL 跳变=大事务，与后一事件对比区间增量）
        gsql_exec -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" -t -A \
          -c "SELECT 'wal_loc='||pg_current_xlog_location();"
        # ⑥ 进程级写入溯源（5s 增量 top10，write_bytes；/proc/<pid>/io 零依赖）
        if [ -f "$DATA_ROOT/io_snapshot.prev" ]; then
          echo "--- 进程写入溯源（5s 增量 top10, write_bytes）---"
          io_snapshot | awk '
            NR==FNR { if (NF>=3) { b[$1]=$3; n[$1]=$2 }; next }
            ($1 in b) { d=$3-b[$1]; if (d>0) print d, n[$1], $1 }
          ' "$DATA_ROOT/io_snapshot.prev" - | sort -k1 -rn | head -10 | while read -r d name pid; do
            printf "%12s  %-20s pid=%s 容器: %s\n" "$d" "$name" "$pid" "$(container_of "$pid")"
          done
          if command -v iotop >/dev/null 2>&1; then
            echo "--- iotop 现场（3s）---"
            timeout 3 iotop -b -n 1 -o -P 2>/dev/null | head -20
          fi
        fi
        # ⑦ 盘级 I/O 状态（/proc/diskstats 全字段 + vmstat 脏页；SSD GC/回写判读用）
        echo "--- 盘级 I/O 状态（$dev）---"
        grep " $dev " /proc/diskstats
        awk '/^(nr_dirty|nr_writeback) /' /proc/vmstat
      } >> "$DATA_ROOT/events.log"
      log "事件: $reason"
    fi

    # 每轮更新进程写入快照（供下一轮事件对比）
    io_snapshot > "$DATA_ROOT/io_snapshot.prev"

    sleep 5
  done
}

cmd=${1:-}
case "$cmd" in
  start)  start ;;
  stop)   stop ;;
  status) status ;;
  run)    run ;;
  *) echo "用法: $0 <start|stop|status>"; exit 1 ;;
esac
