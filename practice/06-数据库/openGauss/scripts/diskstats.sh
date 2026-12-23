#!/bin/bash
# 磁盘 IO 1s 增量监控。用法: diskstats.sh [设备名，默认 mmcblk0]
# 输出：io_ms=该秒内磁盘忙碌时间增量（持续 900+ 为高负载），write_kb=该秒写入量
# diskstats 字段：$10=sectors_written（512B/扇区），$13=io_ticks(ms)
dev=${1:-mmcblk0}
last=$(grep " $dev " /proc/diskstats)
if [ -z "$last" ]; then
  echo "❌ 未找到设备 $dev，先用 lsblk 确认设备名" >&2
  exit 1
fi

while true; do
  sleep 1
  cur=$(grep " $dev " /proc/diskstats)
  io=$(( $(awk '{print $13}' <<<"$cur") - $(awk '{print $13}' <<<"$last") ))
  wkb=$(( ($(awk '{print $10}' <<<"$cur") - $(awk '{print $10}' <<<"$last")) / 2 ))
  echo "$(date '+%F %T') io_ms=$io write_kb=$wkb"
  last=$cur
done
