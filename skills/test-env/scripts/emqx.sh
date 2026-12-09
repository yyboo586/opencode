#!/bin/bash
# emqx.sh — EMQX 5.2.0 测试环境部署（自包含）
# 规则：单容器，固定名 emqx、默认端口；已运行则跳过，已停止则 docker start 复用，不存在则创建。
# 端口映射：1883 MQTT / 8883 MQTT-SSL / 8083 MQTT-WS / 8084 MQTT-WSS / 18083 Dashboard

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
source "$SCRIPT_DIR/lib.sh"
CONTAINER_NAME="emqx"
IMAGE="emqx/emqx:5.2.0"
MQTT_PORT="${EMQX_MQTT_PORT:-1883}"
SSL_PORT="${EMQX_SSL_PORT:-8883}"
WS_PORT="${EMQX_WS_PORT:-8083}"
WSS_PORT="${EMQX_WSS_PORT:-8084}"
DASHBOARD_PORT="${EMQX_DASHBOARD_PORT:-18083}"

if docker ps --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
    echo "✅ EMQX 已在运行（容器 $CONTAINER_NAME），跳过"
    exit 0
fi

local_guard

if docker ps -a --format '{{.Names}}' | grep -qx "$CONTAINER_NAME"; then
    echo "启动已存在的 EMQX 容器 $CONTAINER_NAME..."
    docker start "$CONTAINER_NAME" >/dev/null
else
    echo "创建 EMQX 容器 $CONTAINER_NAME（bridge 网络）..."
    docker run -d \
        --name "$CONTAINER_NAME" \
        -v /etc/localtime:/etc/localtime \
        -p ${MQTT_PORT}:1883 \
        -p ${WS_PORT}:8083 \
        -p ${SSL_PORT}:8883 \
        -p ${WSS_PORT}:8084 \
        -p ${DASHBOARD_PORT}:18083 \
        "$IMAGE" >/dev/null
fi

echo "等待 EMQX 就绪（轮询 http://localhost:${DASHBOARD_PORT}/api/v5/status）..."
for i in $(seq 1 30); do
    if curl -fs -o /dev/null -u admin:public \
        "http://localhost:${DASHBOARD_PORT}/api/v5/status"; then
        echo "✅ EMQX 就绪"
        echo "   容器:     $CONTAINER_NAME"
        echo "   MQTT:     localhost:${MQTT_PORT}（匿名）"
        echo "   Dashboard: http://localhost:${DASHBOARD_PORT}（admin/public）"
        exit 0
    fi
    sleep 3
done

echo "❌ EMQX 90s 内未就绪，请执行 'docker logs $CONTAINER_NAME' 排查" >&2
exit 1
