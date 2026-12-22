#!/bin/bash
# ============================================================
# env.sh — TiDB unistore 测试环境管理（快速验证用途）
# ============================================================
#
# 用法:
#   ./env.sh up              # 启动容器并等待健康，然后执行 init.tidb.sql
#   ./env.sh down            # 停止容器并清理数据卷
#   ./env.sh status          # 查看容器状态
#
# 说明:
#   - 拆分自原 06-数据库/scripts/db-env.sh 的 tidb 部分
#   - unistore 单容器模式，快速验证用途；完整集群用 ./tidb-cluster.sh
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
COMPOSE_FILE="docker-compose.unistore.yml"
COMPOSE_CMD="docker compose"

usage() {
    echo "用法:"
    echo "  $0 up              # 启动 TiDB unistore"
    echo "  $0 down            # 停止 TiDB 并清理数据卷"
    echo "  $0 status          # 查看 TiDB 状态"
    exit 1
}

wait_healthy() {
    local max_wait=$1
    local elapsed=0
    echo "[等待] 检查 tidb 健康状态..."
    while [ $elapsed -lt $max_wait ]; do
        local cid
        cid=$($COMPOSE_CMD -f "$COMPOSE_FILE" ps -q tidb 2>/dev/null | head -1)
        status=$(docker inspect --format='{{.State.Health.Status}}' "$cid" 2>/dev/null || echo "unknown")
        if [ "$status" = "healthy" ]; then
            echo "[OK] tidb 已就绪 (等待 ${elapsed}s)"
            return 0
        fi
        sleep 5
        elapsed=$((elapsed + 5))
        echo "[等待] tidb 状态: $status (${elapsed}s/${max_wait}s)"
    done
    echo "[警告] tidb 未在 ${max_wait}s 内就绪"
    return 1
}

cd "$SCRIPT_DIR"

case "${1:-}" in
    up)
        $COMPOSE_CMD -f "$COMPOSE_FILE" up -d tidb
        wait_healthy 60
        # TiDB 初始化（不支持 docker-entrypoint-initdb.d）
        echo "[init] TiDB schema 初始化..."
        if command -v mysql &>/dev/null; then
            mysql -h 127.0.0.1 -P 4000 -u root < "$SCRIPT_DIR/init.tidb.sql" 2>&1 || echo "[warn] TiDB init 失败，测试侧 initCLogSchema 会兜底建表"
        else
            echo "[warn] mysql CLI 未安装，跳过 TiDB init（测试侧 initCLogSchema 会兜底建表）"
        fi
        echo ""
        echo "init.sql 产物："
        echo "  库: test_db"
        echo "  用户: test_user"
        echo "  密码: Test@1234"
        ;;
    down)
        echo "[停止] 停止 TiDB 容器并清理数据卷..."
        $COMPOSE_CMD -f "$COMPOSE_FILE" down -v --remove-orphans
        echo "[OK] 已清理"
        ;;
    status)
        $COMPOSE_CMD -f "$COMPOSE_FILE" ps
        ;;
    *)
        usage
        ;;
esac
