#!/bin/bash
# 容器资源 + 内存监控（每 10s）。压测期间后台运行，由 run.sh 拉起。
CONTAINER=${CONTAINER:-opengauss}

while true; do
  echo "=== $(date '+%F %T') ==="
  docker stats --no-stream --format 'cpu={{.CPUPerc}} mem={{.MemUsage}} blockIO={{.BlockIO}}' "$CONTAINER"
  free -m | sed -n '2p'
  sleep 10
done
