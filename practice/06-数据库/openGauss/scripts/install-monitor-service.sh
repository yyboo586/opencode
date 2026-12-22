#!/bin/bash
# install-monitor-service.sh —— 部署 openGauss 写入超时监控（nohup 后台进程）
#
# 在 openGauss 所在主机（宿主 root），脚本所在目录执行：
#   ./install-monitor-service.sh [iotrace间隔秒]
#   例: ./install-monitor-service.sh 30
#   （iotrace 默认 30s 间隔，可第 1 参数覆盖）
#
# 动作：
#   1. chmod +x 本目录脚本
#   2. 停止旧实例（同目录同名脚本）
#   3. nohup 后台启动 monitor.sh + iotrace.sh
#
# 完成后：
#   ps -ef | grep -E "monitor.sh|iotrace.sh"   # 进程
#   ls /userdata/monitor/                       # 数据（CSV/events.log/iotrace.log）
# 机器重启后恢复：重新执行本脚本即可
# 停止：pkill -f "<本目录>/monitor.sh" && pkill -f "<本目录>/iotrace.sh"
set -eu

IOTRACE_SEC=${1:-30}
SCRIPT_DIR=$(cd "$(dirname "$0")" && pwd)

[ -f "$SCRIPT_DIR/monitor.sh" ] && [ -f "$SCRIPT_DIR/iotrace.sh" ] || { echo "❌ 本目录缺少 monitor.sh/iotrace.sh" >&2; exit 1; }
[ "$(id -u)" -eq 0 ] || { echo "❌ 需要 root" >&2; exit 1; }

echo "① chmod +x 本目录脚本"
chmod +x "$SCRIPT_DIR"/*.sh

echo "② 停止旧实例（如有）"
pkill -f "$SCRIPT_DIR/monitor.sh" 2>/dev/null || true
pkill -f "$SCRIPT_DIR/iotrace.sh" 2>/dev/null || true
sleep 1

echo "③ 启动（脚本自带的 start/log 子命令：内部 nohup 后台 + 写 pid 文件，status/stop 可用）"
bash "$SCRIPT_DIR/monitor.sh" start
bash "$SCRIPT_DIR/iotrace.sh" log "$IOTRACE_SEC"
sleep 2

echo "✅ 已启动（nohup 后台进程）"
ps -ef | grep -E "$SCRIPT_DIR/(monitor|iotrace).sh" | grep -v grep || true
