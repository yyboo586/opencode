#!/bin/bash
# status.sh — 测试环境组件状态查询（自包含）
# 数据库状态走 assets/database/docker-compose.yml；其余组件直接 docker ps -a（含已停止实例）

set -euo pipefail

START_TS=$(date '+%F %T'); START_EPOCH=$(date +%s); echo "START=$START_TS"
_on_exit() {
    local rc=$?
    echo "END=$(date '+%F %T') ELAPSED=$(($(date +%s) - START_EPOCH))s"
    exit "$rc"
}
trap _on_exit EXIT

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "$SCRIPT_DIR/lib.sh"
DB_COMPOSE="$SCRIPT_DIR/../assets/database/docker-compose.yml"

print_container_status() {
    local name="$1" label="$2" found
    found=$(docker ps -a --filter "name=^${name}$" --format '{{.Names}}  {{.Status}}  {{.Ports}}' 2>/dev/null || true)
    if [ -n "$found" ]; then
        echo "$found"
    else
        echo "  无 ${label} 容器"
    fi
}

echo "=== 数据库（compose: mysql/opengauss/tidb）==="
DB_OUT=$(docker compose -f "$DB_COMPOSE" ps -a 2>/dev/null || true)
if [ -n "$DB_OUT" ]; then
    printf '%s\n' "$DB_OUT"
else
    echo "  无数据库容器"
fi

echo ""
echo "=== TXSQL（tdsql 内核替身）==="
print_container_status txsql TXSQL

echo ""
echo "=== Redis ==="
print_container_status redis Redis

echo ""
echo "=== Nacos ==="
print_container_status nacos Nacos

echo ""
echo "=== Mongo ==="
print_container_status mongo Mongo

echo ""
echo "=== EMQX ==="
print_container_status emqx EMQX

echo ""
echo "=== Jaeger ==="
print_container_status jaeger Jaeger

echo ""
echo "=== Mock（endpoint/http/device-sim/gateway-sim）==="
for n in mock-endpoint mock-http mock-device-sim mock-gateway-sim; do
    found=$(docker ps -a --filter "name=^${n}$" --format '{{.Names}}  {{.Status}}' 2>/dev/null || true)
    if [ -n "$found" ]; then
        echo "$found"
    else
        echo "  $n  未部署"
    fi
done

echo ""
echo "=== ~/local 占用（宿主持久化上限 2G）==="
LOCAL_BYTES=$(local_usage_bytes)
if [ "${LOCAL_BYTES:-0}" -gt "$LOCAL_LIMIT_BYTES" ]; then
    echo "  $LOCAL_ROOT  已用 $(local_usage_human) / 2G —— 超过上限，部署脚本会拒绝启动，请清理"
else
    echo "  $LOCAL_ROOT  已用 $(local_usage_human) / 2G"
fi
