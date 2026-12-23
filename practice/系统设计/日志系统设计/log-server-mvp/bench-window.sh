#!/bin/bash
# bench-window.sh — 无丢失窗口扫描：阶梯注入速率，找"客户端 channel 不丢 + Stream 不丢"的最大速率
#
# 用法：bash bench-window.sh <mode> <consumers> [速率列表]
# 例：bash bench-window.sh batch 4 "500 1000 2000 3000 4000 4500 4800 5000"
#
# 每档 30s，记录：dropped_overflow（客户端 channel 满）、503（Stream 满）、XLEN 增长（Stream 积压）
# 判定：全零 = 无丢失窗口内；出现任一 = 越过窗口
set -uo pipefail

MODE=${1:-batch}
CONSUMERS=${2:-4}
RATES=${3:-"500 1000 2000 3000 4000 4500 4800 5000"}

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
MVP="$SCRIPT_DIR/bin/log-server-mvp"
BENCH="$SCRIPT_DIR/../rblogclient/bin/bench"
RESULTS_BASE="$SCRIPT_DIR/bench-results"
RUN_ID="$(date +%Y%m%d-%H%M%S)"
RESULTS_DIR="$RESULTS_BASE/window-$MODE-c$CONSUMERS-$RUN_ID"
mkdir -p "$RESULTS_DIR"

HTTP_ADDR="127.0.0.1:18008"
ENDPOINT="http://$HTTP_ADDR"
DSN="postgres://test_user:Test@1234@127.0.0.1:5432/test_db_pg"
DUR=30

log() { echo "[$(date +%H:%M:%S)] $*" | tee -a "$RESULTS_DIR/orchestrator.log"; }

# ---------- 环境准备 ----------
log "=== 无丢失窗口扫描：mode=$MODE consumers=$CONSUMERS ==="
pkill -f "log-server-mvp" 2>/dev/null; sleep 1
docker exec redis-2 redis-cli -a Test@1234 --no-auth-warning DEL rb:logevent:stream rb:trace:stream >/dev/null 2>&1

setsid "$MVP" -mode "$MODE" -consumers "$CONSUMERS" -addr "$HTTP_ADDR" \
  -dsn "$DSN" -truncate > "$RESULTS_DIR/server-stdout.log" 2>&1 < /dev/null &
SERVER_PID=$!
for i in $(seq 1 30); do
  if (exec 3<>/dev/tcp/127.0.0.1/18008) 2>/dev/null; then exec 3>&-; break; fi
  [ "$i" = 30 ] && { log "✗ 服务端未就绪"; exit 1; }
  sleep 1
done
log "✓ 服务端就绪"

# ---------- 阶梯扫描 ----------
echo "rate,sent,overflow,failed,503,xlen_growth,db_growth" > "$RESULTS_DIR/summary.csv"
for RATE in $RATES; do
  # 清 Stream（先停消费会丢 group？不——MVP 消费端在跑，DEL 后 group 没了会 NOGROUP）
  # 正确做法：每档之间等追平，不清 Stream，只记录增量
  XLEN_BEFORE=$(docker exec redis-2 redis-cli -a Test@1234 --no-auth-warning XLEN rb:logevent:stream 2>/dev/null | tr -d '[:space:]')
  DB_BEFORE=$(docker exec opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234' -t -A -c 'SELECT count(*) FROM rb_log_event;'" 2>/dev/null | tr -d '[:space:]')

  log "--- rate=$RATE/s (30s) ---"
  "$BENCH" -endpoint "$ENDPOINT" -rate "$RATE" -concurrency 1 -workers 8 \
    -duration ${DUR}s -payload 512 > "$RESULTS_DIR/rate-$RATE.json" 2>&1

  SENT=$(grep -oE '"sent": [0-9]+' "$RESULTS_DIR/rate-$RATE.json" | grep -oE '[0-9]+')
  OVF=$(grep -oE '"dropped_overflow": [0-9]+' "$RESULTS_DIR/rate-$RATE.json" | grep -oE '[0-9]+')
  FAIL=$(grep -oE '"dropped_failed": [0-9]+' "$RESULTS_DIR/rate-$RATE.json" | grep -oE '[0-9]+')

  # 等 10s 让消费追平，再测 XLEN 增量
  sleep 10
  XLEN_AFTER=$(docker exec redis-2 redis-cli -a Test@1234 --no-auth-warning XLEN rb:logevent:stream 2>/dev/null | tr -d '[:space:]')
  DB_AFTER=$(docker exec opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234' -t -A -c 'SELECT count(*) FROM rb_log_event;'" 2>/dev/null | tr -d '[:space:]')
  XLEN_GROWTH=$((XLEN_AFTER - XLEN_BEFORE))
  DB_GROWTH=$((DB_AFTER - DB_BEFORE))
  S503=$(grep -c STREAM_FULL "$RESULTS_DIR/server-stdout.log")

  echo "$RATE,$SENT,$OVF,$FAIL,$S503,$XLEN_GROWTH,$DB_GROWTH" >> "$RESULTS_DIR/summary.csv"
  log "rate=$RATE: sent=$SENT overflow=$OVF failed=$FAIL 503=$S503 xlen_growth=$XLEN_GROWTH db_growth=$DB_GROWTH"
done

# ---------- 汇总 ----------
log "=== 扫描完成 ==="
column -t -s',' "$RESULTS_DIR/summary.csv"
echo
echo "报告目录: $RESULTS_DIR"
kill $SERVER_PID 2>/dev/null
exit 0
