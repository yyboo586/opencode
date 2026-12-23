#!/bin/bash
# ============================================================
# gsql.sh — openGauss gsql 连接助手
# ============================================================
#
# 职责:
#   在 openGauss 容器内执行 gsql 客户端
#   支持交互模式和单次查询（-c）模式
#
# 用法:
#   ./gsql.sh [容器名] [gsql 参数 ...]
#
# 参数（均可省略，有默认值）:
#   容器名   默认: opengauss
#   -d 库名  默认: postgres
#   -U 用户  默认: gaussdb
#   -W 密码  必填
#   -c SQL   传入则为非交互查询模式；省略则为交互模式
#
# 默认连接:
#   docker exec -it opengauss gsql -d postgres -U gaussdb -W <密码>
#
# 示例:
#   # 全部默认
#   ./gsql.sh -W 'Test@1234'
#
#   # 指定容器 + 库
#   ./gsql.sh my-container -d rb_log -W 'Test@1234'
#
#   # 一键查询
#   ./gsql.sh -W 'Test@1234' -c "SELECT version();"
#
# 依赖:
#   - 目标 openGauss 容器必须已运行（用 ./deploy.sh up 启动）
#   - 容器内 gsql 路径: /usr/local/opengauss/bin/gsql
#
# ============================================================

set -e

DEFAULT_CONTAINER="opengauss"
DEFAULT_DB="postgres"
DEFAULT_USER="gaussdb"
GSQL="/usr/local/opengauss/bin/gsql"
LIB="/usr/local/opengauss/lib"

usage() {
    echo "用法: $0 [容器名] [-d 库名] [-U 用户] -W 密码 [-c SQL]"
    echo "默认值: 容器=opengauss  库=postgres  用户=gaussdb"
    echo ""
    echo "示例:"
    echo "  $0 -W 'Test@1234'"
    echo "  $0 my-container -d rb_log -W 'Test@1234'"
    echo "  $0 -W 'Test@1234' -c 'SELECT version();'"
    exit 1
}

# 第一个非 - 开头的参数视为容器名
CONTAINER="$DEFAULT_CONTAINER"
if [ $# -gt 0 ] && [[ "$1" != -* ]]; then
    CONTAINER="$1"
    shift
fi
ARGS=("$@")

# -W 必填校验
HAS_W=0
for arg in "${ARGS[@]}"; do
    if [ "$arg" = "-W" ]; then
        HAS_W=1
        break
    fi
done
if [ "$HAS_W" -eq 0 ]; then
    echo "错误: 必须通过 -W 指定密码" >&2
    usage
fi

# 通用：判断 ARGS 中是否包含某个选项
has_opt() {
    local opt="$1"
    for arg in "${ARGS[@]}"; do
        if [ "$arg" = "$opt" ]; then
            return 0
        fi
    done
    return 1
}

# 补默认值: -d / -U
if ! has_opt "-d"; then
    ARGS+=("-d" "$DEFAULT_DB")
fi
if ! has_opt "-U"; then
    ARGS+=("-U" "$DEFAULT_USER")
fi

# TTY 模式判断
if has_opt "-c"; then
    TTY="-i"
else
    TTY="-it"
fi

# 构造命令（单引号包裹每个参数，处理含 @ 等特殊字符的密码）
CMD="LD_LIBRARY_PATH=$LIB $GSQL"
for arg in "${ARGS[@]}"; do
    CMD="$CMD '$arg'"
done

docker exec "$TTY" "$CONTAINER" bash -c "$CMD"
