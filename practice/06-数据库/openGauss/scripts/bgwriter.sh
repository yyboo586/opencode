#!/bin/bash
# checkpoint 计数监控（每 10s）。压测期间后台运行，由 run.sh 拉起。
# 输出字段：timed/req=定时/请求触发的 checkpoint 累计数，write_ms/sync_ms=刷盘/同步累计耗时，buf_ckpt=checkpoint 刷脏页数
GSQL_USER=${GSQL_USER:-gaussdb}
GSQL_PASS=${GSQL_PASS:-Password@1234}
CONTAINER=${CONTAINER:-opengauss}
OG_HOME=${OG_HOME:-/usr/local/opengauss}

while true; do
  echo "=== $(date '+%F %T') ==="
  docker exec -e LD_LIBRARY_PATH="$OG_HOME/lib" "$CONTAINER" \
    "$OG_HOME/bin/gsql" -d postgres -U "$GSQL_USER" -W "$GSQL_PASS" -t -A \
    -c "SELECT 'timed='||checkpoints_timed||' req='||checkpoints_req||' write_ms='||checkpoint_write_time||' sync_ms='||checkpoint_sync_time||' buf_ckpt='||buffers_checkpoint FROM pg_stat_bgwriter;"
  sleep 10
done
