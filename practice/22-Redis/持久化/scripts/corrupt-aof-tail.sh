#!/bin/bash
# corrupt-aof-tail.sh — 损坏 AOF 文件尾部（模拟断电截断）
# 用法: bash corrupt-aof-tail.sh <aof-file-path> [truncate-bytes]
#   <aof-file-path>   AOF 文件绝对路径
#   [truncate-bytes]  截断字节数，默认 30
# 截断后自动恢复 Redis 容器用户 owner（UID 999）
#
# 示例:
#   bash corrupt-aof-tail.sh /userdata/local/redis/data/appendonlydir/appendonly.aof.7.incr.aof
#   bash corrupt-aof-tail.sh /userdata/local/redis/data/appendonlydir/appendonly.aof.7.incr.aof 50

set -euo pipefail

AOF_PATH="${1:-}"
TRUNC_BYTES="${2:-30}"

if [ -z "$AOF_PATH" ]; then
    echo "用法: bash corrupt-aof-tail.sh <aof-file-path> [truncate-bytes]"
    echo ""
    echo "  损坏 AOF 文件尾部，模拟断电截断场景（纯 shell，无 Docker 依赖）"
    echo ""
    echo "  <aof-file-path>    AOF 文件绝对路径"
    echo "  [truncate-bytes]   截断字节数（默认 30）"
    echo ""
    echo "  示例:"
    echo "    6.2.6: bash corrupt-aof-tail.sh /userdata/local/redis/data/appendonly.aof"
    echo "    7.4:   bash corrupt-aof-tail.sh /userdata/local/redis/data/appendonlydir/appendonly.aof.7.incr.aof"
    exit 1
fi

if [ ! -f "$AOF_PATH" ]; then
    echo "❌ 文件不存在: $AOF_PATH"
    exit 1
fi

ORIG_SIZE=$(stat -c %s "$AOF_PATH")
ORIG_OWNER=$(stat -c '%u:%g' "$AOF_PATH" 2>/dev/null || echo "?:?")

echo "=== AOF 尾部损坏 ==="
echo "  目标文件: $AOF_PATH"
echo "  原始大小: $ORIG_SIZE 字节"
echo "  截断字节: $TRUNC_BYTES"

head -c $((ORIG_SIZE - TRUNC_BYTES)) "$AOF_PATH" > /tmp/aof-trunc
mv /tmp/aof-trunc "$AOF_PATH"
chown "$ORIG_OWNER" "$AOF_PATH"

echo ""
echo "✅ 完成"
echo "  新大小: $(stat -c %s "$AOF_PATH") 字节（原 $ORIG_SIZE）"
echo "  owner: $(stat -c '%U:%G' "$AOF_PATH")"
echo ""
echo "  ⚠️  下一步:"
echo "    - 如果 aof-load-truncated=yes: Redis 会自动截断并正常启动"
echo "    - 如果 aof-load-truncated=no : Redis 会报错退出，需要手动 fix"