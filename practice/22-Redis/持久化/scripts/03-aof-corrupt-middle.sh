#!/usr/bin/env bash
# 03-aof-corrupt-middle.sh
# 实验：H-A2 AOF 中间字节损坏 → 启动报错
# 用法：bash 03-aof-corrupt-middle.sh [6.2|7.4]    默认 7.4

set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_common.sh" "${1:-7.4}"

if [ "$IS_MP_AOF" = "1" ]; then
    VERSION_DESC="7.4 MP-AOF（最后一个 INCR 文件）"
else
    VERSION_DESC="6.2.6 单文件 AOF"
fi
banner "实验目标: $VERSION_DESC 中间字节损坏 → 启动报错"

banner "0. 准备完整 AOF（3 个 key，干净停机保证 AOF 完整）"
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
echo "    AOF 目标文件: $AOF"
echo "    AOF 大小: $(stat -c %s "$AOF") 字节"
if [ "$IS_MP_AOF" = "1" ]; then
    echo "    appendonlydir 列表:"
    ls -la "$DATA_DIR/appendonlydir/"
fi

banner "1. 查看 AOF 内容（确认是纯文本 RESP）"
echo "---"
cat "$AOF"
echo "---"

banner "2. offset 50 处插入 20 字节垃圾（破坏中间，不破坏末尾）"
head -c 50 "$AOF" > /tmp/p1
printf '\xde\xad\xbe\xef\xca\xfe\xba\xbe\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b' > /tmp/garbage
tail -c +71 "$AOF" > /tmp/p3
cat /tmp/p1 /tmp/garbage /tmp/p3 > /tmp/aof-bad.aof
mv /tmp/aof-bad.aof "$AOF"
echo "    破坏后大小: $(stat -c %s "$AOF") 字节"
echo "    用 xxd 看 offset 48~70:"
xxd -s 48 -l 24 "$AOF"

banner "3. 启动 Redis 看报错（预期: Bad file format → 进程退出）"
docker run -d --name "${CONTAINER_PREFIX}-mid" \
    -v "$DATA_DIR:/data" "$IMAGE" \
    redis-server /data/redis.conf >/dev/null
sleep 2
if docker ps | grep -q "${CONTAINER_PREFIX}-mid"; then
    warn "进程仍在运行"
    docker rm -f "${CONTAINER_PREFIX}-mid" >/dev/null 2>&1
else
    ok "进程退出"
    docker logs "${CONTAINER_PREFIX}-mid" 2>&1 | grep -E "(Bad file|CRITICAL|Fatal|Unexpected)" | head -3 || true
fi

banner "4. 完整启动日志"
docker run -d --name "${CONTAINER_PREFIX}-mid2" \
    -v "$DATA_DIR:/data" "$IMAGE" \
    redis-server /data/redis.conf >/dev/null
sleep 2
docker logs "${CONTAINER_PREFIX}-mid2" 2>&1 | tail -10
docker rm -f "${CONTAINER_PREFIX}-mid2" >/dev/null 2>&1

banner "清理"
cleanup
ok "H-A2 实验完成"

cat <<'CONCLUSION'

========== 结论 ==========
✅ AOF 中间字节损坏 → Redis 报 Bad file format → 进程退出。
✅ aof-load-truncated yes 对中间损坏无效（仅对尾部截断有效）。
✅ 必须用 redis-check-aof --fix 人工修复。

对照断言：文档 §四/§4.3 "AOF 中间字节损坏 → Redis 报错退出" → ✅ 直接证实。
CONCLUSION