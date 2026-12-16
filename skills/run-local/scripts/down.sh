#!/bin/bash
# down.sh — 停止并清理 run-local 部署的测试容器（自包含）
# 只停本 skill 部署的实例（固定名集合，含旧规则遗留的 -2/-3 后缀实例），不碰用户已有容器；
# 删除容器时一并清理其匿名数据卷（compose 由 db.sh down -v 清理）。

set -euo pipefail

START_TS=$(date '+%F %T'); START_EPOCH=$(date +%s); echo "START=$START_TS"
_on_exit() {
    local rc=$?
    echo "END=$(date '+%F %T') ELAPSED=$(($(date +%s) - START_EPOCH))s"
    exit "$rc"
}
trap _on_exit EXIT

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"

remove_containers() {
    local label="$1" pattern="$2" names
    echo "停止 ${label}（含后缀实例）..."
    names=$(docker ps -a --format '{{.Names}}' | grep -E "$pattern" || true)
    if [ -n "$names" ]; then
        printf '%s\n' "$names" | xargs -r docker rm -v -f
    else
        echo "  无 ${label} 容器"
    fi
}

echo "停止数据库（compose: mysql/opengauss/tidb）..."
bash "$SCRIPT_DIR/db.sh" down

remove_containers "TXSQL" '^txsql(-[0-9]+)?$'
remove_containers "Redis" '^redis(-[0-9]+)?$'
remove_containers "Nacos" '^nacos(-[0-9]+)?$'
remove_containers "EMQX" '^emqx(-[0-9]+)?$'
remove_containers "Mongo" '^mongo(-[0-9]+)?$'
remove_containers "Jaeger" '^jaeger(-[0-9]+)?$'
remove_containers "Mock" '^mock-(endpoint|http|device-sim)$'

echo ""
echo "所有 run-local 容器已停止"
