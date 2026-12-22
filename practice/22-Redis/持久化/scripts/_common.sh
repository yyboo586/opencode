#!/usr/bin/env bash
# 公共变量与函数（被各实验脚本 source）
# 用法: source _common.sh [6.2|7.4]    默认 7.4
# 工作目录约束：必须 cd 到 22-Redis/持久化/ 再执行实验脚本

LAB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

REDIS_VERSION="${1:-7.4}"

RED='\033[0;31m'; GRN='\033[0;32m'; YEL='\033[1;33m'; CYAN='\033[0;36m'; NC='\033[0m'

banner() { echo -e "${YEL}=== $* ===${NC}"; }
step()   { echo -e "${CYAN}--- $* ---${NC}"; }
ok()     { echo -e "${GRN}[OK] $*${NC}"; }
warn()   { echo -e "${RED}[!!] $*${NC}"; }

case "$REDIS_VERSION" in
    6.2|6.2.6)
        IMAGE="redis:6.2.6-alpine"
        CONTAINER_PREFIX="redis-6.2"
        DATA_DIR="$LAB_DIR/data-6.2"
        CONF="$DATA_DIR/redis.conf"
        IS_MP_AOF=0
        ;;
    7.4)
        IMAGE="redis:7.4-alpine"
        CONTAINER_PREFIX="redis-7.4"
        DATA_DIR="$LAB_DIR/data-7.4"
        CONF="$DATA_DIR/redis.conf"
        IS_MP_AOF=1
        ;;
    *)
        echo "未知版本: $REDIS_VERSION（支持 6.2 / 7.4）"
        return 1
        ;;
esac

# 获取当前版本 AOF 文件路径
# 6.2.6: 单文件 appendonly.aof
# 7.4:   最后一个 INCR 文件
aof_file() {
    if [ "$IS_MP_AOF" = "1" ]; then
        ls "$DATA_DIR"/appendonlydir/appendonly.aof.*.incr.aof 2>/dev/null | sort -t. -k4 -n | tail -1
    else
        echo "$DATA_DIR/appendonly.aof"
    fi
}

# 写默认 redis.conf（含 AOF）
write_default_conf() {
    if [ "$IS_MP_AOF" = "1" ]; then
        cat > "$CONF" <<'EOF'
bind 127.0.0.1 -::1
port 6379
daemonize no
loglevel notice
dir /data
dbfilename dump.rdb
save ""
appendonly yes
appendfsync everysec
aof-use-rdb-preamble no
appenddirname appendonlydir
aof-load-truncated yes
EOF
    else
        cat > "$CONF" <<'EOF'
bind 127.0.0.1 -::1
port 6379
daemonize no
loglevel notice
dir /data
dbfilename dump.rdb
save ""
appendonly yes
appendfsync everysec
aof-use-rdb-preamble no
aof-load-truncated yes
EOF
    fi
}

# 写关 AOF 配置（用于强制走 RDB 路径的实验）
write_no_aof_conf() {
    cat > "$CONF" <<'EOF'
bind 127.0.0.1 -::1
port 6379
daemonize no
loglevel notice
dir /data
dbfilename dump.rdb
save ""
appendonly no
EOF
}

# redis-check-aof --fix 命令（两版本路径不同）
# 用法: fix_cmd <容器内路径前缀>  →  echo "redis-check-aof --fix /data/xxx"
fix_cmd() {
    if [ "$IS_MP_AOF" = "1" ]; then
        echo "redis-check-aof --fix /data/appendonlydir/appendonly.aof.manifest"
    else
        echo "redis-check-aof --fix /data/appendonly.aof"
    fi
}

# 启动 Redis 容器（统一接口）
# 用法: start_redis <容器名>
start_redis() {
    local name="$1"
    docker run -d --name "$name" \
        -v "$DATA_DIR:/data" "$IMAGE" \
        redis-server /data/redis.conf >/dev/null
    sleep 2
}

# 清理所有 redis 容器 + 数据卷文件（双版本通用）
cleanup() {
    for c in $(docker ps -a | awk -v p="$CONTAINER_PREFIX" '$0 ~ p {print $1}'); do
        docker rm -f "$c" >/dev/null 2>&1
    done
    rm -f "$DATA_DIR/dump.rdb" "$DATA_DIR/appendonly.aof"
    rm -rf "$DATA_DIR/appendonlydir"
}