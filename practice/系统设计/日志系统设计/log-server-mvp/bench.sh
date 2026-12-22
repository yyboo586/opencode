#!/bin/bash
# bench.sh — log-server-mvp 版本化压测脚本
#
# 用法：
#   bash bench.sh <mode> <consumers> <进程数> <时长秒>
#     mode:      single（V1 逐条）| batch（V2/V3 批量）
#     consumers: consumer goroutine 数（batch 模式 >1 即 V3）
#     进程数:    并行 bench 进程数（各 8 workers 注入）
#     时长:      每轮秒数
#
# 例：
#   bash bench.sh single 1 2 60    # V1：逐条 + 单 consumer，2 进程注入
#   bash bench.sh batch 1 2 60     # V2：批量 + 单 consumer
#   bash bench.sh batch 4 3 60     # V3：批量 + 4 consumer，3 进程注入
#
# 输出：bench-results/<mode>-c<consumers>-<ts>/（summary + 对账）
set -uo pipefail

MODE=${1:-batch}
CONSUMERS=${2:-1}
PROCS=${3:-2}
DUR=${4:-60}

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
MVP="$SCRIPT_DIR/bin/log-server-mvp"
BENCH="$SCRIPT_DIR/../rblogclient/bin/bench"
RESULTS_BASE="$SCRIPT_DIR/bench-results"
RUN_ID="$(date +%Y%m%d-%H%M%S)"
RESULTS_DIR="$RESULTS_BASE/$MODE-c$CONSUMERS-$RUN_ID"
mkdir -p "$RESULTS_DIR"

HTTP_ADDR="127.0.0.1:18008"
ENDPOINT="http://$HTTP_ADDR"
DSN="postgres://test_user:Test@1234@127.0.0.1:5432/test_db_pg"

log() { echo "[$(date +%H:%M:%S)] $*" | tee -a "$RESULTS_DIR/orchestrator.log"; }

# ---------- 环境准备 ----------
log "=== 准备：mode=$MODE consumers=$CONSUMERS procs=$PROCS dur=${DUR}s ==="
# 停旧实例（先停再清 Stream，避免 DEL 删 consumer group 后 NOGROUP 停摆）
pkill -f "log-server-mvp" 2>/dev/null; sleep 1
docker exec redis-2 redis-cli -a Test@1234 --no-auth-warning DEL rb:logevent:stream rb:trace:stream >/dev/null 2>&1

# ---------- 启动 MVP ----------
log "=== 启动 log-server-mvp ==="
setsid "$MVP" -mode "$MODE" -consumers "$CONSUMERS" -addr "$HTTP_ADDR" \
  -dsn "$DSN" -truncate > "$RESULTS_DIR/server-stdout.log" 2>&1 < /dev/null &
SERVER_PID=$!
for i in $(seq 1 30); do
  if (exec 3<>/dev/tcp/127.0.0.1/18008) 2>/dev/null; then exec 3>&-; break; fi
  [ "$i" = 30 ] && { log "✗ 服务端 30s 未就绪"; kill $SERVER_PID 2>/dev/null; exit 1; }
  sleep 1
done
log "✓ 服务端就绪 (pid=$SERVER_PID)"

# ---------- 注入 ----------
log "=== 注入：${PROCS} 进程 × 8 workers × ${DUR}s ==="
for i in $(seq 1 $PROCS); do
  "$BENCH" -endpoint "$ENDPOINT" -rate 0 -concurrency 1 -workers 8 \
    -duration ${DUR}s -payload 512 > "$RESULTS_DIR/bench-$i.json" 2>&1 &
done
sleep $((DUR + 8))

# ---------- 收集 ----------
SENT=0
for i in $(seq 1 $PROCS); do
  S=$(grep -oE '"sent": [0-9]+' "$RESULTS_DIR/bench-$i.json" | grep -oE '[0-9]+')
  R=$(grep -oE '"real_rate_eps": [0-9.]+' "$RESULTS_DIR/bench-$i.json" | grep -oE '[0-9.]+')
  SENT=$(("$SENT" + "$S"))
  echo "proc$i: sent=$S rate=$R/s" | tee -a "$RESULTS_DIR/orchestrator.log"
done
echo "TOTAL sent=$SENT 注入=$((SENT / DUR))/s" | tee -a "$RESULTS_DIR/orchestrator.log"

# ---------- 追平积压（最多 5 分钟）----------
log "=== 等待积压追平 ==="
for i in $(seq 1 20); do
  sleep 15
  XLEN=$(docker exec redis-2 redis-cli -a Test@1234 --no-auth-warning XLEN rb:logevent:stream 2>/dev/null | tr -d '[:space:]')
  PEL=$(docker exec redis-2 redis-cli -a Test@1234 --no-auth-warning XPENDING rb:logevent:stream rb-log-server 2>/dev/null | head -1 | tr -d '[:space:]')
  [ "${XLEN:-x}" = "0" ] && [ "${PEL:-x}" = "0" ] && break
done
log "追平后 XLEN=$XLEN PEL=$PEL"

# ---------- 对账 ----------
DB=$(docker exec opengauss bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234' -t -A -c 'SELECT count(*) FROM rb_log_event;'" 2>/dev/null | tr -d '[:space:]')
DUP=$(grep -c "duplicate" "$RESULTS_DIR/server-stdout.log" 2>/dev/null || echo 0)
echo "=== 结果 ===" | tee -a "$RESULTS_DIR/orchestrator.log"
echo "sent=$SENT DB=$DB 差=$((SENT - DB))" | tee -a "$RESULTS_DIR/orchestrator.log"
echo "503: $(grep -c STREAM_FULL "$RESULTS_DIR/server-stdout.log" 2>/dev/null || echo 0)" | tee -a "$RESULTS_DIR/orchestrator.log"
echo "batchFailed: $(grep -c 'process failed' "$RESULTS_DIR/server-stdout.log" 2>/dev/null || echo 0)" | tee -a "$RESULTS_DIR/orchestrator.log"
echo "报告目录: $RESULTS_DIR"

# ---------- 收尾 ----------
kill $SERVER_PID 2>/dev/null
exit 0
