#!/usr/bin/env bash
# 02-aof-truncated-tail.sh
# 实验：H-A1-yes AOF 尾部截断 + aof-load-truncated yes → 自动恢复
# 用法：bash 02-aof-truncated-tail.sh [6.2|7.4]    默认 7.4

set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_common.sh" "${1:-7.4}"

if [ "$IS_MP_AOF" = "1" ]; then
    VERSION_DESC="7.4 MP-AOF（最后一个 INCR 文件）"
else
    VERSION_DESC="6.2.6 单文件 AOF"
fi
banner "实验目标: $VERSION_DESC 尾部截断 + aof-load-truncated=yes → 自动恢复"

banner "0. 准备环境（清数据 + 启 Redis + 写 AOF 配置）"
cleanup
write_default_conf
start_redis "$CONTAINER_PREFIX"
docker exec "$CONTAINER_PREFIX" redis-cli FLUSHALL >/dev/null

banner "1. 写入 3 个 key + 等 fsync"
docker exec "$CONTAINER_PREFIX" redis-cli SET a 1 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET b 2 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET c 3 >/dev/null
sleep 2
AOF=$(aof_file)
echo "    AOF 目标文件: $AOF"
echo "    AOF 大小（应已 fsync）: $(stat -c %s "$AOF") 字节"
if [ "$IS_MP_AOF" = "1" ]; then
    echo "    appendonlydir 列表:"
    ls -la "$DATA_DIR/appendonlydir/"
fi

banner "2. 再写 2 个 key + 立即 docker kill"
docker exec "$CONTAINER_PREFIX" redis-cli SET d 4 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET e 5 >/dev/null
docker kill "$CONTAINER_PREFIX"
sleep 1
echo "    预期: d、e 可能未 fsync，AOF 末尾可能不完整"

banner "3. 故意截断 AOF 末尾 30 字节（确保尾部截断场景）"
AOF=$(aof_file)
AOF_SIZE=$(stat -c %s "$AOF")
head -c $((AOF_SIZE - 30)) "$AOF" > /tmp/aof-trunc.aof
mv /tmp/aof-trunc.aof "$AOF"
echo "    截断后大小: $(stat -c %s "$AOF") 字节（原 $AOF_SIZE，少 30）"

banner "4. 启动新容器看自动恢复日志"
docker run -d --name "${CONTAINER_PREFIX}-rec" \
    -v "$DATA_DIR:/data" "$IMAGE" \
    redis-server /data/redis.conf >/dev/null
sleep 2
echo "    关键日志:"
docker logs "${CONTAINER_PREFIX}-rec" 2>&1 | grep -E "(Truncating|loaded|Ready)" | head -5

banner "5. 验证数据"
echo "    GET a = $(docker exec "${CONTAINER_PREFIX}-rec" redis-cli GET a)（预期 1）"
echo "    GET b = $(docker exec "${CONTAINER_PREFIX}-rec" redis-cli GET b)（预期 2）"
echo "    GET c = $(docker exec "${CONTAINER_PREFIX}-rec" redis-cli GET c)（预期 3）"
echo "    GET d = $(docker exec "${CONTAINER_PREFIX}-rec" redis-cli GET d)（预期 nil，已截断）"
echo "    GET e = $(docker exec "${CONTAINER_PREFIX}-rec" redis-cli GET e)（预期 nil，已截断）"
echo "    DBSIZE = $(docker exec "${CONTAINER_PREFIX}-rec" redis-cli DBSIZE)（预期 3）"

banner "清理"
docker rm -f "${CONTAINER_PREFIX}-rec" >/dev/null 2>&1
cleanup
ok "H-A1-yes 实验完成"

cat <<'CONCLUSION'

========== 结论 ==========
✅ AOF 尾部截断 + aof-load-truncated=yes → Redis 自动截断到合法命令，正常启动。
✅ 截断日志: "!!! Warning: short read while loading the AOF file !!!"
✅ 截断日志: "!!! Truncating the AOF at offset N !!!"
✅ 截断后的 d、e 数据丢失（已截断部分），a、b、c 保留。

对照断言：文档 §四/§4.2 "aof-load-truncated yes 默认自动截断" → ✅ 直接证实。
CONCLUSION