#!/bin/bash
# status.sh — 测试环境组件状态查询（自包含）
# 数据库状态走 assets/database/docker-compose.yml；其余组件直接 docker ps

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "$SCRIPT_DIR/lib.sh"
DB_COMPOSE="$SCRIPT_DIR/../assets/database/docker-compose.yml"

echo "=== 数据库（compose: mysql/opengauss/tidb/mongo）==="
docker compose -f "$DB_COMPOSE" ps 2>/dev/null || echo "  无运行中的数据库"

echo ""
echo "=== TXSQL（tdsql 内核替身）==="
docker ps -a --filter "name=^txsql$" --format "{{.Names}}  {{.Status}}  {{.Ports}}" 2>/dev/null || echo "  无 txsql 容器"

echo ""
echo "=== Redis ==="
docker ps --filter "name=^redis$" --format "{{.Names}}  {{.Status}}  {{.Ports}}" 2>/dev/null || echo "  无运行中的 Redis"

echo ""
echo "=== Nacos ==="
docker ps --filter "name=^nacos$" --format "{{.Names}}  {{.Status}}  {{.Ports}}" 2>/dev/null || echo "  无运行中的 Nacos"

echo ""
echo "=== Mongo ==="
docker ps --filter "name=^mongo$" --format "{{.Names}}  {{.Status}}  {{.Ports}}" 2>/dev/null || echo "  无运行中的 Mongo"

echo ""
echo "=== EMQX ==="
docker ps --filter "name=^emqx$" --format "{{.Names}}  {{.Status}}  {{.Ports}}" 2>/dev/null || echo "  无运行中的 EMQX"

echo ""
echo "=== Jaeger ==="
docker ps --filter "name=^jaeger$" --format "{{.Names}}  {{.Status}}  {{.Ports}}" 2>/dev/null || echo "  无运行中的 Jaeger"

echo ""
echo "=== Mock（endpoint/http/device-sim）==="
for n in mock-endpoint mock-http mock-device-sim; do
    docker ps --filter "name=^$n$" --format "{{.Names}}  {{.Status}}" 2>/dev/null || true
done

echo ""
echo "=== ~/local 占用（宿主持久化上限 2G）==="
LOCAL_BYTES=$(local_usage_bytes)
if [ "${LOCAL_BYTES:-0}" -gt "$LOCAL_LIMIT_BYTES" ]; then
    echo "  $LOCAL_ROOT  已用 $(local_usage_human) / 2G —— 超过上限，部署脚本会拒绝启动，请清理"
else
    echo "  $LOCAL_ROOT  已用 $(local_usage_human) / 2G"
fi
