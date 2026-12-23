#!/bin/bash
# iotrace.sh —— 进程级磁盘写入溯源（零依赖，读 /proc/<pid>/io 增量对比）
#
# 背景：monitor.sh 的 write_kb 是整盘计数，外部 I/O 风暴无法归因到进程/容器。
# 本工具通过 /proc/<pid>/io 的 write_bytes 增量，实时定位"谁在写磁盘"。
# docker 容器内进程在宿主 /proc 可见（如 mongodump 会以自身进程名出现）。
#
# 用法:
#   ./iotrace.sh top [窗口秒]    # 前台：采样窗口后输出 top 写入进程（默认 5s）
#   ./iotrace.sh log [间隔秒]    # 后台：每间隔秒记录 top5 到 DATA_ROOT/iotrace.log
#   ./iotrace.sh stop            # 停止后台
#   ./iotrace.sh status          # 后台状态 + 最近 5 行
#
# 数据目录（默认）: /userdata/monitor/（与 monitor.sh 共享，环境变量 DATA_ROOT 可覆盖）
#   iotrace.log   进程写入 top 记录（ts pid name bytes_delta）
#   iotrace.pid   后台 PID
set -u
DATA_ROOT=${DATA_ROOT:-/userdata/monitor}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)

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

# 对比 prev 快照，输出增量降序（前 10）
top_delta() {
  local prev=$1
  io_snapshot | awk '
    NR==FNR { if (NF>=3) { b[$1]=$3; n[$1]=$2 }; next }
    ($1 in b) { d=$3-b[$1]; if (d>0) print d, n[$1], $1 }
  ' "$prev" - | sort -k1 -rn | head -10
}

once() {
  local sec=${1:-5} prev
  prev=$(mktemp)
  io_snapshot > "$prev"
  echo "采集窗口 ${sec}s ..."
  sleep "$sec"
  top_delta "$prev" | awk '{printf "%12s  %s (pid %s)\n", $1, $2, $3}'
  rm -f "$prev"
}

start() {
  if [ -f "$DATA_ROOT/iotrace.pid" ] && kill -0 "$(cat "$DATA_ROOT/iotrace.pid")" 2>/dev/null; then
    echo "⚠️ iotrace 已在运行 (pid $(cat "$DATA_ROOT/iotrace.pid"))"
    exit 1
  fi
  mkdir -p "$DATA_ROOT" || { echo "❌ 无法创建 $DATA_ROOT"; exit 1; }
  nohup bash "$SCRIPT_DIR/iotrace.sh" run "${1:-5}" >/dev/null 2>&1 &
  echo $! > "$DATA_ROOT/iotrace.pid"
  echo "✅ iotrace 已启动 (pid $(cat "$DATA_ROOT/iotrace.pid")，间隔 ${1:-5}s) → $DATA_ROOT/iotrace.log"
}
stop() {
  if [ ! -f "$DATA_ROOT/iotrace.pid" ]; then
    echo "⚠️ 未在运行"
    exit 0
  fi
  kill "$(cat "$DATA_ROOT/iotrace.pid")" 2>/dev/null
  rm -f "$DATA_ROOT/iotrace.pid"
  echo "✅ iotrace 已停止"
}

status() {
  if [ -f "$DATA_ROOT/iotrace.pid" ] && kill -0 "$(cat "$DATA_ROOT/iotrace.pid")" 2>/dev/null; then
    echo "运行中 (pid $(cat "$DATA_ROOT/iotrace.pid"))"
  else
    echo "未运行"
  fi
  echo "--- 最近 5 行 ---"
  [ -f "$DATA_ROOT/iotrace.log" ] && tail -5 "$DATA_ROOT/iotrace.log" || echo "暂无数据"
}

run() {
  local sec=${1:-5} prev
  mkdir -p "$DATA_ROOT"
  prev="$DATA_ROOT/.prev"
  io_snapshot > "$prev"
  while true; do
    sleep "$sec"
    ts=$(date '+%F %T')
    top_delta "$prev" | awk -v ts="$ts" \
      '{printf "%s  %12s  %s (pid %s)\n", ts, $1, $2, $3}' \
      >> "$DATA_ROOT/iotrace.log"
    io_snapshot > "$prev"
  done
}

cmd=${1:-}
case "$cmd" in
  top)  once "${2:-5}" ;;
  log)  start "${2:-5}" ;;
  start) start "${2:-5}" ;;
  stop) stop ;;
  status) status ;;
  run)  run "${2:-5}" ;;
  *) echo "用法: $0 <top [秒] | log [间隔秒] | start [间隔秒] | stop | status>"; exit 1 ;;
esac
