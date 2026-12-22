#!/bin/bash
# ============================================================
# env.sh — MySQL 测试环境管理（快速验证用途）
# ============================================================
#
# 用法:
#   ./env.sh up              # 启动容器并等待健康
#   ./env.sh down            # 停止容器并清理数据卷
#   ./env.sh status          # 查看容器状态
#
# 说明:
#   - 拆分自原 06-数据库/scripts/db-env.sh 的 mysql 部分
#   - 仅用于快速功能验证，不推荐用于性能基准测试
#
# 产物:
#   数据库: test_db
#   用户: test_user
#   密码: Test@1234
#
# ============================================================

set -e

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
COMPOSE_CMD="docker compose"

usage() {
    echo "用法:"
    echo "  $0 up              # 启动 MySQL"
    echo "  $0 down            # 停止 MySQL 并清理数据卷"
    echo "  $0 status          # 查看 MySQL 状态"
    exit 1
}

wait_healthy() {
    local max_wait=$1
    local elapsed=0
    echo "[等待] 检查 mysql 健康状态..."
    while [ $elapsed -lt $max_wait ]; do
        local cid
        cid=$($COMPOSE_CMD ps -q mysql 2>/dev/null | head -1)
        status=$(docker inspect --format='{{.State.Health.Status}}' "$cid" 2>/dev/null || echo "unknown")
        if [ "$status" = "healthy" ]; then
            echo "[OK] mysql 已就绪 (等待 ${elapsed}s)"
            return 0
        fi
        sleep 5
        elapsed=$((elapsed + 5))
        echo "[等待] mysql 状态: $status (${elapsed}s/${max_wait}s)"
    done
    echo "[警告] mysql 未在 ${max_wait}s 内就绪"
    return 1
}

cd "$SCRIPT_DIR"

case "${1:-}" in
    up)
        $COMPOSE_CMD up -d mysql
        wait_healthy 60
        echo ""
        echo "init.sql 产物："
        echo "  库: test_db"
        echo "  用户: test_user"
        echo "  密码: Test@1234"
        ;;
    down)
        echo "[停止] 停止 MySQL 容器并清理数据卷..."
        $COMPOSE_CMD down -v --remove-orphans
        echo "[OK] 已清理"
        ;;
    status)
        $COMPOSE_CMD ps
        ;;
    *)
        usage
        ;;
esac
