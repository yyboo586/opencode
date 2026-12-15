#!/bin/bash
# lib.sh — run-local 公共约定：宿主持久化根目录与容量上限
#
# 约定：
#   1. 容器需要持久化时，宿主目录一律放在 $LOCAL_ROOT/<组件>/ 下，
#      不允许散落在 ~/nacos-logs、/tmp/logs 等位置。
#   2. $LOCAL_ROOT 总占用上限 2G；部署脚本启动容器前检查，
#      超限拒绝启动并打印占用大头，提示用户清理。
#   3. ALLOW_OVER_QUOTA=1 仅供排障临时绕过，不改变 2G 约定。

LOCAL_ROOT="${LOCAL_ROOT:-$HOME/local}"
LOCAL_LIMIT_BYTES=$((2 * 1024 * 1024 * 1024))
export LOCAL_ROOT

local_usage_bytes() {
    local bytes=0
    if [ -d "$LOCAL_ROOT" ]; then
        # 用实际磁盘占用（block 大小），不用 du -b 的逻辑大小：
        # 大量小文件时两者能差 10 倍，按逻辑大小会低估配额。
        bytes=$(du -s --block-size=1 "$LOCAL_ROOT" 2>/dev/null | cut -f1) || bytes=0
    fi
    echo "${bytes:-0}"
}

local_usage_human() {
    local used
    used=$(local_usage_bytes)
    awk -v b="$used" 'BEGIN {
        if (b >= 1073741824) printf "%.2fG", b / 1073741824;
        else if (b >= 1048576) printf "%.1fM", b / 1048576;
        else printf "%.1fK", b / 1024;
    }'
}

# local_guard — 启动容器前调用；超过 2G 返回 1（调用方脚本 set -e 时会直接退出）。
local_guard() {
    local used
    used=$(local_usage_bytes)
    if [ "${used:-0}" -le "$LOCAL_LIMIT_BYTES" ]; then
        return 0
    fi

    echo "❌ $LOCAL_ROOT 已用 $(local_usage_human)，超过 2G 上限，拒绝启动。" >&2
    echo "   占用大头（Top 5）：" >&2
    du -h --max-depth=1 "$LOCAL_ROOT" 2>/dev/null | sort -rh | head -5 | sed 's/^/     /' >&2
    echo "   请先清理 $LOCAL_ROOT 后重试。" >&2
    echo "   仅排障可临时绕过：ALLOW_OVER_QUOTA=1 bash <脚本>" >&2

    if [ "${ALLOW_OVER_QUOTA:-0}" = "1" ]; then
        echo "⚠️  ALLOW_OVER_QUOTA=1，忽略 2G 上限继续。" >&2
        return 0
    fi
    return 1
}
