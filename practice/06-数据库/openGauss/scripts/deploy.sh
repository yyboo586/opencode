#!/bin/bash
# ============================================================
# deploy.sh — openGauss 部署脚本（Windows WSL）
# ============================================================
#
# 职责:
#   openGauss 容器的生命周期管理：up / down / status
#   启动后通过 gsql 探活确认数据库可用
#
# 用法:
#   ./deploy.sh up      # 启动容器，等待就绪
#   ./deploy.sh down    # 停止容器（数据卷保留）
#   ./deploy.sh status  # 查看容器状态
#
# 依赖:
#   - docker compose
#   - docker-compose.yml（同目录，使用 opengauss:7.0.0 镜像）
#   - .env（可选，up 成功后会打印其中的连接变量）
#   - 命名卷 opengauss_data（首次 up 自动创建，down 后保留）
#
# 连接数据库:
#   本脚本不提供连接入口，请使用 ./gsql.sh
#
# 清理数据卷（慎用，会丢数据）:
#   docker compose -f docker-compose.yml down -v
#
# ============================================================

set -e
SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
COMPOSE_FILE="docker-compose.yml"

usage() {
    echo "用法: $0 {up|down|status}"
    exit 1
}
[ $# -lt 1 ] && usage
action=$1

case $action in
    up)
        cd "$SCRIPT_DIR"
        docker compose -f "$COMPOSE_FILE" up -d
        echo "[等待] openGauss 初始化..."
        sleep 10

        for i in {1..30}; do
            if docker compose -f "$COMPOSE_FILE" exec -T opengauss \
                bash -c "LD_LIBRARY_PATH=/usr/local/opengauss/lib \
                         /usr/local/opengauss/bin/gsql \
                         -h localhost -U gaussdb -d postgres -W 'Test@1234' -c 'SELECT 1;'" \
                >/dev/null 2>&1; then
                echo "[OK] openGauss 已就绪"
                if [ -f .env ]; then
                    echo "[连接信息]"
                    grep -E "^(POSTGRES|OPENGAUSS)_" .env | sed 's/^/  /'
                fi
                exit 0
            fi
            sleep 2
        done

        echo "[失败] 启动超时，查看日志：" >&2
        docker compose -f "$COMPOSE_FILE" logs --tail=50
        exit 1
        ;;
    down)
        cd "$SCRIPT_DIR"
        docker compose -f "$COMPOSE_FILE" down
        echo "[OK] 已停止（数据卷保留；彻底清理用: docker compose -f $COMPOSE_FILE down -v）"
        ;;
    status)
        cd "$SCRIPT_DIR"
        docker compose -f "$COMPOSE_FILE" ps
        ;;
    *)
        usage
        ;;
esac
