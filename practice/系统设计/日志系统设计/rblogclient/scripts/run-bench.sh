#!/usr/bin/env bash
# run-bench.sh — 日志客户端 v1 阶梯压测编排脚本
#
# 职责：
#   1. 依赖检测（docker: opengauss/redis/nacos；Nacos run.yaml 存在）
#   2. 构建 rblogserver + bench，启动服务端（子进程）
#   3. 清理 Redis Stream / openGauss 基线（保证行数计数从 0 开始）
#   4. 阶梯压测：L1 基线 → L2 10x → L3 100x+大payload（可用 -levels 覆盖）
#   5. 数据收集：每级 JSON 摘要 + CSV 吞吐曲线 + 服务端日志 + DB 行数/Redis XLEN 快照
#   6. 落报告目录 bench-results/<ts>/，末尾打印汇总表
#
# 用法：
#   bash run-bench.sh                      # 默认 L1,L2,L3
#   bash run-bench.sh -levels "L1:115:60:1:512"
#   bash run-bench.sh -keep-server         # 压测后不杀服务端（调试用）
set -uo pipefail

# ---------- 路径 ----------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RBLOGSERVER="${RBLOGSERVER:-/mnt/d/platform/rblogserver}"
RBLOGCLIENT="${RBLOGCLIENT:-$(cd "$SCRIPT_DIR/.." && pwd)}"
RESULTS_BASE="$SCRIPT_DIR/bench-results"
RUN_ID="$(date +%Y%m%d-%H%M%S)"
RESULTS_DIR="$RESULTS_BASE/$RUN_ID"
mkdir -p "$RESULTS_DIR"

# ---------- 参数 ----------
LEVELS="L1:115:60:1:512 L2:1150:60:1:512 L3:11500:60:1:512"  # name:rate:duration_s:concurrency:payload_bytes
KEEP_SERVER=0
while [ $# -gt 0 ]; do
  case "$1" in
    -levels) LEVELS="$2"; shift 2 ;;
    -keep-server) KEEP_SERVER=1; shift ;;
    *) echo "未知参数: $1"; exit 1 ;;
  esac
done

HTTP_ADDR="127.0.0.1:18008"
ENDPOINT="http://$HTTP_ADDR"
NACOS_URL="http://localhost:8848/nacos/v1/cs/configs?dataId=run.yaml&group=log_server&tenant=public"

log() { echo "[$(date +%H:%M:%S)] $*" | tee -a "$RESULTS_DIR/orchestrator.log"; }

# ---------- Step 1: 依赖检测 ----------
log "=== Step 1 依赖检测 ==="
FAIL=0
# 容器名自动探测（run-local 部署规则：同名已存在时换名换端口，如 redis-2/nacos-3）
REDIS_CONTAINER="$(docker ps --format '{{.Names}}' | grep -E '^redis(-[0-9]+)?$' | head -1)"
NACOS_CONTAINER="$(docker ps --format '{{.Names}}' | grep -E '^nacos(-[0-9]+)?$' | head -1)"
for c in opengauss "$REDIS_CONTAINER" "$NACOS_CONTAINER"; do
  if docker ps --format '{{.Names}}' | grep -qx "$c"; then
    log "  ✓ 容器 $c 运行中"
  fi
done
docker ps --format '{{.Names}}' | grep -qE '^(opengauss|opengauss-2)$' || { log "  ✗ opengauss 未运行"; FAIL=1; }
[ -n "$REDIS_CONTAINER" ] || { log "  ✗ redis 未运行"; FAIL=1; }
[ -n "$NACOS_CONTAINER" ] || { log "  ✗ nacos 未运行"; FAIL=1; }
NACOS_CONF="$(curl -sf "$NACOS_URL")" || { log "  ✗ Nacos run.yaml 不存在"; FAIL=1; }
[ -n "$NACOS_CONF" ] || { log "  ✗ Nacos run.yaml 为空"; FAIL=1; }
if [ "$FAIL" = 1 ]; then
  log "依赖缺失。启动：bash ~/.config/opencode/skills/run-local/scripts/db.sh up opengauss && bash .../redis.sh && bash .../nacos.sh"
  exit 1
fi
echo "$NACOS_CONF" > "$RESULTS_DIR/nacos-run.yaml"

# 从 run.yaml 提取 DB DSN（pgx source）供行数快照
PG_SOURCE="$(echo "$NACOS_CONF" | grep -A0 'source: postgres://' | head -1 | sed 's/.*source: *//')"
log "  ✓ DB source: $PG_SOURCE"

# ---------- Step 2: 构建 + 起服务端 ----------
log "=== Step 2 构建 ==="
( cd "$RBLOGCLIENT" && go build -o bin/bench ./cmd/bench ) || exit 1
log "  ✓ bench 构建完成"
( cd "$RBLOGSERVER" && go build -o bin/rblogserver-bench ./cmd/rblogserver ) || exit 1
log "  ✓ rblogserver 构建完成"

# 清理 Redis Stream（与 e2e cleanupStreams 同逻辑）
cleanup_streams() {
  docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning DEL rb:trace:stream rb:logevent:stream >/dev/null
  docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning XGROUP DESTROY rb:trace:stream rb-log-server >/dev/null 2>&1
  docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning XGROUP DESTROY rb:logevent:stream rb-log-server >/dev/null 2>&1
}

# openGauss 行数快照（经容器内 gsql）
db_count() {
  docker exec opengauss bash -c \
    "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234' -t -A -c 'SELECT count(*) FROM rb_log_event;'" 2>/dev/null | tr -d '[:space:]'
}
db_truncate() {
  docker exec opengauss bash -c \
    "LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U test_user -d test_db_pg -W 'Test@1234' -c 'TRUNCATE rb_log_event;'"
}

# Redis Stream 深度
xlen_logevent() { docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning XLEN rb:logevent:stream 2>/dev/null | tr -d '[:space:]'; }
xlen_pending()  { docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning XPENDING rb:logevent:stream rb-log-server 2>/dev/null | head -1 | tr -d '[:space:]'; }

# ---------- Step 3: 启动服务端 ----------
log "=== Step 3 启动 rblogserver ==="
cleanup_streams
db_truncate 2>/dev/null || log "  (rb_log_event 不存在——服务端首启会建表)"

cd "$RBLOGSERVER"   # 服务端按相对路径写 ./logs/app.log，且 -conf 默认相对路径
"$RBLOGSERVER/bin/rblogserver-bench" -conf "$RBLOGSERVER/configs" > "$RESULTS_DIR/server-stdout.log" 2>&1 &
SERVER_PID=$!
cd "$SCRIPT_DIR"

# 等 TCP 就绪（同 e2e waitServer 语义）
# 注意：bash /dev/tcp 必须用斜杠形式 host/port（冒号形式会被当作文件名，探测永远失败）
for i in $(seq 1 60); do
  if (exec 3<>/dev/tcp/127.0.0.1/18008) 2>/dev/null; then exec 3>&-; break; fi
  [ "$i" = 60 ] && { log "  ✗ 服务端 60s 未就绪"; kill $SERVER_PID 2>/dev/null; exit 1; }
  sleep 1
done
log "  ✓ 服务端就绪: $ENDPOINT (pid=$SERVER_PID)"

trap '[ "$KEEP_SERVER" = 1 ] || kill $SERVER_PID 2>/dev/null' EXIT

# 等建表完成（首启时 schema 初始化）：探测 rb_log_event 可查
for i in $(seq 1 30); do
  C="$(db_count)"; [ -n "$C" ] && break; sleep 1
done
log "  ✓ 建表就绪，当前 rb_log_event 行数: ${C:-N/A}"

snapshot() {  # 阶段名 → 追加快照行
  echo "$(date +%H:%M:%S),$1,$(db_count),$(xlen_logevent),$(xlen_pending)" >> "$RESULTS_DIR/snapshots.csv"
}
echo "time,phase,db_rows,xlen_logevent,xlen_pending" > "$RESULTS_DIR/snapshots.csv"
snapshot "start"

# ---------- Step 4/5: 阶梯压测 + 收集 ----------
log "=== Step 4 阶梯压测 ==="
echo "level,target,sent,dropped_overflow,dropped_failed,dropped_closed,real_rate_eps,duration_s" > "$RESULTS_DIR/summary.csv"

for LV in $LEVELS; do
  IFS=':' read -r NAME RATE DUR CONC PAYLOAD <<< "$LV"
  log "--- $NAME: rate=$RATE/s conc=$CONC payload=${PAYLOAD}B dur=${DUR}s ---"
  db_before="$(db_count)"
  snapshot "${NAME}-before"

  "$RBLOGCLIENT/bin/bench" \
    -endpoint "$ENDPOINT" -rate "$RATE" -concurrency "$CONC" \
    -duration "${DUR}s" -payload "$PAYLOAD" \
    -out "$RESULTS_DIR/bench-$NAME.json" -samples "$RESULTS_DIR/samples-$NAME.csv" \
    > "$RESULTS_DIR/bench-$NAME.out" 2>&1
  log "  bench 退出码 $?（详见 bench-$NAME.out）"

  # 等 consumer 追平（最多 30s：xlen 回落到 <100 且 PEL=0）
  for i in $(seq 1 30); do
    XL="$(xlen_logevent)"; P="$(xlen_pending)"
    [ "${XL:-99999}" -lt 100 ] && [ "${P:-1}" = "0" ] && break
    sleep 1
  done
  sleep 2
  db_after="$(db_count)"
  snapshot "$NAME-end"
  DB_INS=$((db_after - db_before))
  log "  DB 行数: $db_before → $db_after (写入 $DB_INS)"

  # 从 bench JSON 摘要提取追加到 summary.csv
  python3 - "$NAME" "$RESULTS_DIR/bench-$NAME.out" >> "$RESULTS_DIR/summary.csv" <<'PY'
import json, sys
name, path = sys.argv[1], sys.argv[2]
d = json.load(open(path))
print(f"{name},{d['target_events']},{d['sent']},{d['dropped_overflow']},{d['dropped_failed']},{d['dropped_closed']},{d['real_rate_eps']:.2f},{d['duration_sec']:.2f}")
PY
done

# ---------- Step 5: 收尾数据 ----------
snapshot "final"
cp "$RBLOGSERVER/logs/app.log" "$RESULTS_DIR/server-app.log" 2>/dev/null || log "  (无服务端 app.log)"
docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning XLEN rb:logevent:stream > "$RESULTS_DIR/xlen-final.txt" 2>/dev/null
docker exec "$REDIS_CONTAINER" redis-cli -a Test@1234 --no-auth-warning XPENDING rb:logevent:stream rb-log-server > "$RESULTS_DIR/xpending-final.txt" 2>/dev/null

log "=== 压测完成 ==="
echo
column -t -s',' "$RESULTS_DIR/summary.csv" 2>/dev/null || cat "$RESULTS_DIR/summary.csv"
echo
echo "报告目录: $RESULTS_DIR"
[ "$KEEP_SERVER" = 1 ] && log "服务端保留运行（pid=$SERVER_PID），手动停止: kill $SERVER_PID"
exit 0