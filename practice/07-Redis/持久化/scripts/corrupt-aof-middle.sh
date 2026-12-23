#!/bin/bash
# corrupt-aof-middle.sh — 在 AOF 文件中间插入垃圾字节（模拟 torn write）
# 用法: bash corrupt-aof-middle.sh <aof-file-path> [offset]
#   <aof-file-path>  AOF 文件绝对路径
#   [offset]          插入垃圾字节的偏移量，默认 50
# 损坏后自动恢复 Redis 容器用户 owner（UID 999）
#
# 示例:
#   bash corrupt-aof-middle.sh /userdata/local/redis/data/appendonlydir/appendonly.aof.7.incr.aof
#   bash corrupt-aof-middle.sh /tmp/data/appendonly.aof 80

set -euo pipefail

AOF_PATH="${1:-}"
OFFSET="${2:-50}"
GARBAGE_LEN=20

if [ -z "$AOF_PATH" ]; then
    echo "用法: bash corrupt-aof-middle.sh <aof-file-path> [offset]"
    echo ""
    echo "  在 AOF 文件中间插入垃圾字节，模拟 torn write 场景（纯 shell，无 Docker 依赖）"
    echo ""
    echo "  <aof-file-path>  AOF 文件绝对路径"
    echo "  [offset]          插入垃圾字节的偏移量（默认 50）"
    echo "                    offset 过小可能破坏全部命令"
    echo ""
    echo "  示例:"
    echo "    6.2.6: bash corrupt-aof-middle.sh /userdata/local/redis/data/appendonly.aof"
    echo "    7.4:   bash corrupt-aof-middle.sh /userdata/local/redis/data/appendonlydir/appendonly.aof.7.incr.aof 80"
    exit 1
fi

if [ ! -f "$AOF_PATH" ]; then
    echo "❌ 文件不存在: $AOF_PATH"
    exit 1
fi

ORIG_SIZE=$(stat -c %s "$AOF_PATH")
ORIG_OWNER=$(stat -c '%u:%g' "$AOF_PATH" 2>/dev/null || echo "?:?")

echo "=== AOF 中部损坏 ==="
echo "  目标文件: $AOF_PATH"
echo "  原始大小: $ORIG_SIZE 字节"
echo "  插入位置: offset $OFFSET（+ $GARBAGE_LEN 字节垃圾）"

head -c "$OFFSET" "$AOF_PATH" > /tmp/p1
printf '\xde\xad\xbe\xef\xca\xfe\xba\xbe\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b' > /tmp/garbage
tail -c +$((OFFSET + 1)) "$AOF_PATH" > /tmp/p3
cat /tmp/p1 /tmp/garbage /tmp/p3 > /tmp/aof-bad
mv /tmp/aof-bad "$AOF_PATH"
chown "$ORIG_OWNER" "$AOF_PATH"

echo ""
echo "✅ 完成"
echo "  新大小: $(stat -c %s "$AOF_PATH") 字节"
echo "  owner:  $(stat -c '%U:%G' "$AOF_PATH")"
echo ""
echo "  ⚠️  下一步:"
echo "    - 直接启动 Redis → 报 'Bad file format' 退出"
echo "    - 修复: redis-check-aof --fix <manifest>（7.4）或 <appendonly.aof>（6.2.6）"
echo "    - 也可以让 entrypoint.sh 自动修复（需要 logfile 配置）"