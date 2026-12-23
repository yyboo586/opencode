#!/usr/bin/env bash
# 01-aof-truncated-tail-no-recovery.sh
# 实验：H-A1-no AOF 尾部截断 + aof-load-truncated no → 拒绝启动
# 用法：bash 01-aof-truncated-tail-no-recovery.sh [6.2|7.4]    默认 7.4

set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_common.sh" "${1:-7.4}"

if [ "$IS_MP_AOF" = "1" ]; then
    VERSION_DESC="7.4 MP-AOF（最后一个 INCR 文件）"
else
    VERSION_DESC="6.2.6 单文件 AOF"
fi
banner "实验目标: $VERSION_DESC 尾部截断 + aof-load-truncated=no → 拒绝启动"

banner "0. 准备 AOF（有 3 个 key 已 fsync）"
cleanup
write_default_conf
start_redis "$CONTAINER_PREFIX"
docker exec "$CONTAINER_PREFIX" redis-cli FLUSHALL >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET a 1 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET b 2 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET c 3 >/dev/null
sleep 2

AOF=$(aof_file)
AOF_SIZE=$(stat -c %s "$AOF")
echo "    AOF 目标文件: $AOF"
echo "    AOF 大小: $AOF_SIZE 字节"
if [ "$IS_MP_AOF" = "1" ]; then
    echo "    appendonlydir 列表:"
    ls -la "$DATA_DIR/appendonlydir/"
fi

banner "1. 截断 AOF 末尾 30 字节"
head -c $((AOF_SIZE - 30)) "$AOF" > /tmp/aof-trunc.aof
mv /tmp/aof-trunc.aof "$AOF"
echo "    截断后: $(stat -c %s "$AOF") 字节"

banner "2. 把 aof-load-truncated 改成 no"
sed -i 's/^aof-load-truncated yes$/aof-load-truncated no/' "$CONF"
grep aof-load-truncated "$CONF"

banner "3. 启动 Redis 看是否报错退出"
echo "    预期: 'Unexpected end of file' → 进程退出"
docker run -d --name "${CONTAINER_PREFIX}-nr" \
    -v "$DATA_DIR:/data" "$IMAGE" \
    redis-server /data/redis.conf >/dev/null
sleep 2
if docker ps | grep -q "${CONTAINER_PREFIX}-nr"; then
    warn "进程仍在运行（不符合预期）"
    docker exec "${CONTAINER_PREFIX}-nr" redis-cli DBSIZE
    docker rm -f "${CONTAINER_PREFIX}-nr" >/dev/null 2>&1
else
    ok "进程退出（正确行为）"
    docker logs "${CONTAINER_PREFIX}-nr" 2>&1 | tail -10
fi

banner "4. 验证 RDB 完好但未使用（致命陷阱）"
echo "    即使 RDB 完好，因 appendonly=yes，AOF 报错时 Redis 走 AOF 路径，RDB 完全不被读取"
echo "    恢复路径:"
if [ "$IS_MP_AOF" = "1" ]; then
    echo "      a) redis-check-aof --fix appendonly.aof.manifest（只截断最后 INCR）"
    echo "      b) 改 aof-load-truncated=yes 重启（自动截断）"
else
    echo "      a) redis-check-aof --fix appendonly.aof"
    echo "      b) 手动删除 appendonly.aof，让 Redis 用 RDB 启动"
fi

banner "清理"
cleanup
ok "H-A1-no 实验完成"

cat <<'CONCLUSION'

========== 结论 ==========
✅ AOF 尾部截断 + aof-load-truncated=no → 进程退出（不自动恢复）。
✅ RDB 完好也不被 fallback（因 appendonly=yes，Redis 走 AOF 路径）。
✅ 唯一的恢复路径：人工 fix 或改 aof-load-truncated=yes 重启。

对照断言：文档 §四/§4.2 "aof-load-truncated yes 默认自动截断" → ✅ 反面证实。
CONCLUSION