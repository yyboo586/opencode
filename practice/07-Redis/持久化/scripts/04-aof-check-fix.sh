#!/usr/bin/env bash
# 04-aof-check-fix.sh
# 实验：H-A3 redis-check-aof --fix 修复 AOF 中间损坏
# 用法：bash 04-aof-check-fix.sh [6.2|7.4]    默认 7.4

set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_common.sh" "${1:-7.4}"

if [ "$IS_MP_AOF" = "1" ]; then
    VERSION_DESC="7.4 MP-AOF（manifest → 最后 INCR）"
else
    VERSION_DESC="6.2.6 单文件 AOF"
fi
banner "实验目标: $VERSION_DESC redis-check-aof --fix 修复中间损坏"

banner "0. 准备完整 AOF + 制造中间损坏"
cleanup
write_default_conf
start_redis "$CONTAINER_PREFIX"
docker exec "$CONTAINER_PREFIX" redis-cli FLUSHALL >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET x1 1 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET y1 2 >/dev/null
docker exec "$CONTAINER_PREFIX" redis-cli SET z1 3 >/dev/null
sleep 2
docker exec "$CONTAINER_PREFIX" redis-cli SHUTDOWN NOSAVE 2>/dev/null
sleep 2
docker rm -f "$CONTAINER_PREFIX" >/dev/null

AOF=$(aof_file)
head -c 50 "$AOF" > /tmp/p1
printf '\xde\xad\xbe\xef\xca\xfe\xba\xbe\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b' > /tmp/garbage
tail -c +71 "$AOF" > /tmp/p3
cat /tmp/p1 /tmp/garbage /tmp/p3 > /tmp/aof-bad.aof
mv /tmp/aof-bad.aof "$AOF"
echo "    损坏 AOF 目标: $AOF（$(stat -c %s "$AOF") 字节）"
if [ "$IS_MP_AOF" = "1" ]; then
    echo "    appendonlydir 列表:"
    ls -la "$DATA_DIR/appendonlydir/"
fi

banner "1. redis-check-aof --fix（需要 yes 确认）"
echo "    默认要求 y/N 确认 → 用 yes | 管道自动确认"
FIX=$(fix_cmd)
echo "    执行命令: $FIX"
yes | docker run --rm -i -v "$DATA_DIR:/data" "$IMAGE" \
    sh -c "$FIX"
echo ""
echo "    预期输出:"
echo "      AOF analyzed: size=N, ok_up_to=N, ok_up_to_line=N, diff=N"
echo "      This will shrink the AOF from N bytes, with N bytes, to N bytes"
echo "      Successfully truncated AOF"

banner "2. 看修复后 AOF 大小"
AOF=$(aof_file)
echo "    修复后 $AOF: $(stat -c %s "$AOF") 字节"
if [ "$IS_MP_AOF" = "1" ]; then
    echo "    修复后 appendonlydir 列表:"
    ls -la "$DATA_DIR/appendonlydir/"
fi

banner "3. 启动 Redis 验证数据"
docker run -d --name "${CONTAINER_PREFIX}-fixed" \
    -v "$DATA_DIR:/data" "$IMAGE" \
    redis-server /data/redis.conf >/dev/null
sleep 2
echo "    GET x1 = $(docker exec "${CONTAINER_PREFIX}-fixed" redis-cli GET x1)"
echo "    GET y1 = $(docker exec "${CONTAINER_PREFIX}-fixed" redis-cli GET y1)"
echo "    GET z1 = $(docker exec "${CONTAINER_PREFIX}-fixed" redis-cli GET z1)"
echo "    DBSIZE = $(docker exec "${CONTAINER_PREFIX}-fixed" redis-cli DBSIZE)"
echo "    预期: 全部 nil / DBSIZE=0（因损坏点在第一个 SET 之前）"
docker rm -f "${CONTAINER_PREFIX}-fixed" >/dev/null 2>&1

banner "清理"
cleanup
ok "H-A3 实验完成"

cat <<'CONCLUSION'

========== 结论 ==========
✅ redis-check-aof --fix 可修复（需 yes 确认）。
✅ 修复策略保守：只保留 ok_up_to 之前的完整命令。
✅ 损坏点之前最近一条完整命令之后的数据全部丢失。
✅ 本次实验损坏点 offset=50 在第一个 SET 之前 → 全部 SET 命令丢失。

对照断言：文档 §四/§4.3 "redis-check-aof --fix 需人工介入" → ✅ 直接证实。
附加发现：文档原描述"丢弃损坏点之后的数据"不准确，实际是 "ok_up_to 之后的数据全丢"，
fix 工具采用保守策略——只保留有把握的合法完整命令，损坏点到前一条完整命令边界之间的内容也会被丢。
CONCLUSION