#!/bin/bash
# ============================================================
# tidb-cluster.sh — TiDB 完整集群管理脚本
# ============================================================
#
# 用法:
#   ./tidb-cluster.sh up              # 启动完整集群（PD+TiKV+TiDB+TiFlash）
#   ./tidb-cluster.sh up tidb         # 启动指定组件
#   ./tidb-cluster.sh down            # 停止集群并清理数据
#   ./tidb-cluster.sh status          # 查看集群状态
#   ./tidb-cluster.sh logs <service>  # 查看服务日志
#
# 支持的组件: pd, tikv, tidb, tiflash
#
# 注意:
#   - 此脚本部署完整 TiDB 集群，资源限制约 6.5C/7.5G
#   - 如需轻量级单容器部署，使用 run-local skill：scripts/db.sh up tidb
#   - 数据卷未持久化，容器销毁后数据丢失
#
# 环境支持:
#   - Linux 服务器
#   - Windows WSL
#   - Git Bash (Windows)
#
# ============================================================

set -e

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
COMPOSE_FILE="$SCRIPT_DIR/docker-compose.yml"
INIT_SQL="$SCRIPT_DIR/init.tidb.sql"

# 所有 TiDB 集群组件
ALL_COMPONENTS="pd tikv tidb tiflash"

# 启动顺序（依赖链）
START_ORDER="pd tikv tidb tiflash"

# 颜色定义
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

# 日志函数
log_info() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

log_warn() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# 检查命令是否存在
check_command() {
    if ! command -v "$1" &> /dev/null; then
        log_error "$1 未安装，请先安装"
        exit 1
    fi
}

# 检查端口是否被占用
check_port() {
    local port=$1
    local port_name=$2

    # Linux: 使用 lsof 或 ss
    if command -v lsof &> /dev/null; then
        if lsof -Pi :$port -sTCP:LISTEN -t >/dev/null 2>&1; then
            log_error "端口 $port ($port_name) 已被占用"
            log_info "检查占用进程: lsof -i :$port"
            exit 1
        fi
    elif command -v ss &> /dev/null; then
        if ss -tuln 2>/dev/null | grep -q ":$port "; then
            log_error "端口 $port ($port_name) 已被占用"
            log_info "检查占用进程: ss -tuln | grep :$port"
            exit 1
        fi
    elif command -v netstat &> /dev/null; then
        # Windows Git Bash: netstat 输出到 stderr，使用 2>/dev/null 抑制
        # 使用 -a -n 避免 Unix 参数误解析
        if netstat -a -n 2>/dev/null | grep -q "LISTENING" && netstat -a -n 2>/dev/null | grep -q ":$port "; then
            log_error "端口 $port ($port_name) 已被占用"
            log_info "检查占用进程: netstat -a -n | grep :$port"
            exit 1
        fi
    fi
}

# 检测 Docker compose 命令
detect_compose_cmd() {
    if docker compose version &> /dev/null; then
        COMPOSE_CMD="docker compose"
    elif docker-compose version &> /dev/null; then
        COMPOSE_CMD="docker-compose"
    else
        log_error "Docker compose 未安装"
        exit 1
    fi
    export COMPOSE_CMD
}

# 等待服务健康
wait_healthy() {
    local service=$1
    local max_wait=${2:-180}
    local interval=${3:-5}
    local elapsed=0

    log_info "等待 $service 启动..."

    while [ $elapsed -lt $max_wait ]; do
        # 尝试多种容器名称格式
        local container_name=""
        for name_pattern in "tidb-${service}" "${service}" "${COMPOSE_PROJECT_NAME:-tidb}-${service}-1"; do
            if docker ps --format "{{.Names}}" | grep -q "^${name_pattern}$"; then
                container_name="$name_pattern"
                break
            fi
        done

        if [ -n "$container_name" ]; then
            local status=$(docker inspect --format='{{.State.Health.Status}}' "$container_name" 2>/dev/null || echo "unknown")
            if [ "$status" = "healthy" ]; then
                log_info "$service 已就绪 ✓ (等待 ${elapsed}s)"
                return 0
            fi
            printf "\r${YELLOW}[等待]${NC} $service 状态: $status (${elapsed}s/${max_wait}s)"
        else
            printf "\r${YELLOW}[等待]${NC} $service 启动中... (${elapsed}s/${max_wait}s)"
        fi

        sleep $interval
        elapsed=$((elapsed + interval))
    done

    echo ""
    log_error "$service 启动超时（${max_wait}s）"
    log_info "查看日志: $COMPOSE_CMD logs $service"
    return 1
}

# 等待 TiDB 可连接
wait_for_tidb_connection() {
    local max_wait=${1:-60}
    local interval=${2:-3}
    local elapsed=0

    log_info "等待 TiDB 接受连接..."

    while [ $elapsed -lt $max_wait ]; do
        if mysql -h 127.0.0.1 -P 4000 -u root -e "SELECT 1" >/dev/null 2>&1; then
            log_info "TiDB 已接受连接 ✓"
            return 0
        fi
        sleep $interval
        elapsed=$((elapsed + interval))
        printf "\r${YELLOW}[等待]${NC} TiDB 接受连接... (${elapsed}s/${max_wait}s)"
    done

    echo ""
    log_error "TiDB 连接超时（${max_wait}s）"
    return 1
}

# 启动单个组件
start_component() {
    local component=$1
    log_info "启动 $component..."
    cd "$SCRIPT_DIR"
    $COMPOSE_CMD up -d "$component"
}

# 启动完整集群
start_cluster() {
    log_info "=========================================="
    log_info "  启动 TiDB 完整集群"
    log_info "=========================================="

    # 前置检查
    log_info "检查前置条件..."
    check_command "docker"
    detect_compose_cmd

    log_info "检查端口占用..."
    check_port 2379 "PD"
    check_port 4000 "TiDB"
    check_port 3930 "TiFlash"

    # 检查是否有运行中的容器
    cd "$SCRIPT_DIR"
    local running=$($COMPOSE_CMD ps --services --filter "status=running" 2>/dev/null || true)
    if [ -n "$running" ]; then
        log_warn "发现运行中的容器: $running"
        log_info "如需重置环境，先执行: $0 down"
    fi

    # 启动容器
    log_info "启动 Docker 容器..."
    $COMPOSE_CMD up -d

    # 按依赖顺序等待健康
    log_info "等待集群组件就绪..."
    echo ""

    wait_healthy pd 60 5 || exit 1
    wait_healthy tikv 120 5 || exit 1
    wait_healthy tidb 120 5 || exit 1
    wait_healthy tiflash 180 5 || exit 1

    echo ""

    # 等待 TiDB 可连接
    wait_for_tidb_connection 60 3 || exit 1

    # 执行初始化 SQL
    log_info "执行初始化 SQL..."
    if [ -f "$INIT_SQL" ]; then
        mysql -h 127.0.0.1 -P 4000 -u root < "$INIT_SQL" 2>&1
        log_info "初始化 SQL 执行成功 ✓"
    else
        log_error "init.tidb.sql 文件不存在: $INIT_SQL"
        exit 1
    fi

    # 验证初始化结果
    log_info "验证初始化结果..."
    if mysql -h 127.0.0.1 -P 4000 -u test_user -pTest@1234 -e "SELECT 1 AS test" 2>/dev/null | grep -q "test"; then
        log_info "数据库初始化成功 ✓"
    else
        log_error "数据库初始化失败"
        exit 1
    fi

    # 显示连接信息
    show_connection_info
}

# 停止集群
stop_cluster() {
    log_info "停止 TiDB 集群..."

    cd "$SCRIPT_DIR"

    # 检查是否有运行中的容器
    local containers=$($COMPOSE_CMD ps -q 2>/dev/null || true)
    if [ -z "$containers" ]; then
        log_info "集群未运行"
        exit 0
    fi

    # 确认删除
    log_warn "此操作将删除所有数据！"
    read -p "确认停止并清理集群？(y/N): " -n 1 -r
    echo
    if [[ ! $REPLY =~ ^[Yy]$ ]]; then
        log_info "操作已取消"
        exit 0
    fi

    # 停止并清理
    log_info "停止容器..."
    $COMPOSE_CMD down -v --remove-orphans

    log_info "集群已停止并清理 ✓"
    echo ""
    echo "重新启动："
    echo "  $0 up"
}

# 查看集群状态
show_status() {
    log_info "集群状态："
    cd "$SCRIPT_DIR"
    $COMPOSE_CMD ps

    echo ""
    log_info "组件健康检查："
    for component in $ALL_COMPONENTS; do
        local container_name="tidb-${component}"
        if docker ps --format "{{.Names}}" | grep -q "^${container_name}$"; then
            local status=$(docker inspect --format='{{.State.Health.Status}}' "$container_name" 2>/dev/null || echo "unknown")
            local color=""
            case $status in
                healthy) color="$GREEN" ;;
                starting) color="$YELLOW" ;;
                unhealthy) color="$RED" ;;
                *) color="$NC" ;;
            esac
            echo -e "  $component: ${color}$status${NC}"
        else
            echo -e "  $component: ${RED}未运行${NC}"
        fi
    done

    echo ""
    log_info "连接测试："
    if mysql -h 127.0.0.1 -P 4000 -u root -e "SELECT 1" >/dev/null 2>&1; then
        log_info "TiDB 连接正常 ✓"
        mysql -h 127.0.0.1 -P 4000 -u root -e "SHOW CONFIG WHERE name LIKE '%store%';" 2>/dev/null || true
    else
        log_warn "TiDB 无法连接"
    fi
}

# 显示连接信息
show_connection_info() {
    echo ""
    log_info "=========================================="
    log_info "  TiDB 集群启动成功！"
    log_info "=========================================="
    echo ""
    echo "连接信息："
    echo "  主机: 127.0.0.1"
    echo "  端口: 4000"
    echo "  用户: root (无密码)"
    echo "  用户: test_user (密码: Test@1234)"
    echo "  数据库: test_db"
    echo ""
    echo "连接命令："
    echo "  mysql -h 127.0.0.1 -P 4000 -u root"
    echo "  mysql -h 127.0.0.1 -P 4000 -u test_user -pTest@1234 test_db"
    echo ""
    echo "查看状态："
    echo "  $0 status"
    echo ""
    echo "停止集群："
    echo "  $0 down"
    echo ""
}

# 查看服务日志
show_logs() {
    local service=$1
    if [ -z "$service" ]; then
        log_error "请指定服务名: pd|tikv|tidb|tiflash"
        exit 1
    fi
    cd "$SCRIPT_DIR"
    $COMPOSE_CMD logs "$service"
}

# 使用说明
usage() {
    echo "用法:"
    echo "  $0 up              # 启动完整集群"
    echo "  $0 up <component>  # 启动指定组件 (pd|tikv|tidb|tiflash)"
    echo "  $0 down            # 停止集群并清理数据"
    echo "  $0 status          # 查看集群状态"
    echo "  $0 logs <service>  # 查看服务日志"
    echo ""
    echo "组件列表: $ALL_COMPONENTS"
    echo ""
    echo "示例:"
    echo "  $0 up              # 启动完整集群"
    echo "  $0 up tidb         # 只启动 TiDB（依赖 PD 和 TiKV）"
    echo "  $0 status          # 查看各组件健康状态"
    echo "  $0 logs pd         # 查看 PD 日志"
    exit 1
}

# 参数解析
if [ $# -lt 1 ]; then
    usage
fi

action=$1

case $action in
    up)
        cd "$SCRIPT_DIR"
        detect_compose_cmd
        if [ $# -eq 1 ]; then
            start_cluster
        else
            component=$2
            if [[ ! " $ALL_COMPONENTS " =~ " $component " ]]; then
                log_error "不支持的组件: $component"
                log_info "支持的组件: $ALL_COMPONENTS"
                exit 1
            fi
            log_info "=========================================="
            log_info "  启动 $component"
            log_info "=========================================="
            start_component "$component"
            wait_healthy "$component" 180 5
        fi
        ;;
    down)
        detect_compose_cmd
        stop_cluster
        ;;
    status)
        detect_compose_cmd
        show_status
        ;;
    logs)
        detect_compose_cmd
        show_logs "$2"
        ;;
    *)
        usage
        ;;
esac