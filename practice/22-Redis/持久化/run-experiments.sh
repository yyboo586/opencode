#!/usr/bin/env bash
# Redis AOF 损坏场景对照实验 — 调度入口
# 源调查报告：22-Redis/docs/investigation/调查-Redis持久化断电恢复.md
# 环境：WSL2 Ubuntu + Docker 29.x
# 用法：
#   bash run-experiments.sh env                 # 拉双版本镜像
#   bash run-experiments.sh <NN> [6.2|7.4]      # 跑单个实验
#   bash run-experiments.sh all [6.2|7.4]       # 跑全部 4 个实验（默认 7.4）
#   bash run-experiments.sh all-all             # 跑全部 × 双版本（共 8 次）
#
# 实验 01 + 02：AOF 尾部截断 — 反面（aof-load-truncated no）vs 正面（yes）
# 实验 03 + 04：AOF 中部损坏 — 反面（不 fix）vs 正面（redis-check-aof --fix）
# 想单独跑某个实验，直接 bash scripts/NN-name.sh [6.2|7.4] 即可。

LAB_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPTS="$LAB_DIR/scripts"

YEL='\033[1;33m'; GRN='\033[0;32m'; NC='\033[0m'
banner() { echo -e "${YEL}=== $* ===${NC}"; }
ok()     { echo -e "${GRN}✓ $*${NC}"; }

env_setup() {
    banner "环境准备：拉双版本镜像（首次约 90 秒）"
    docker pull redis:6.2.6-alpine >/dev/null
    docker pull redis:7.4-alpine >/dev/null
    mkdir -p "$LAB_DIR/data-6.2" "$LAB_DIR/data-7.4"
    ok "镜像 + 数据目录就绪"
}

run_one() {
    local script="$SCRIPTS/$1"
    local ver="${2:-7.4}"
    if [ ! -f "$script" ]; then
        echo "未找到: $script"
        return 1
    fi
    banner "[$ver] 调用: $1"
    bash "$script" "$ver"
}

run_all_for() {
    local ver="$1"
    run_one 01-aof-truncated-tail-no-recovery.sh "$ver"
    run_one 02-aof-truncated-tail.sh "$ver"
    run_one 03-aof-corrupt-middle.sh "$ver"
    run_one 04-aof-check-fix.sh "$ver"
}

case "${1:-help}" in
    env)
        env_setup
        ;;
    all-all)
        env_setup
        run_all_for 6.2
        echo
        run_all_for 7.4
        ;;
    all)
        ver="${2:-7.4}"
        env_setup
        run_all_for "$ver"
        ;;
    01)   run_one 01-aof-truncated-tail-no-recovery.sh "${2:-7.4}" ;;
    02)   run_one 02-aof-truncated-tail.sh "${2:-7.4}" ;;
    03)   run_one 03-aof-corrupt-middle.sh "${2:-7.4}" ;;
    04)   run_one 04-aof-check-fix.sh "${2:-7.4}" ;;
    *)
        cat <<USAGE
用法: bash run-experiments.sh [env|all|all-all|NN] [6.2|7.4]

  env                  拉双版本镜像 + 准备数据目录
  all [ver]            跑全部 4 个实验（默认 7.4）
  all-all              跑 4 实验 × 双版本（共 8 次）
  01 [ver]             跑单个实验（H-A1 no）
  02 [ver]             跑单个实验（H-A1 yes）
  03 [ver]             跑单个实验（H-A2 中部损坏）
  04 [ver]             跑单个实验（H-A3 redis-check-aof --fix）

单独跑某个实验: bash scripts/NN-name.sh [6.2|7.4]
USAGE
        exit 1
        ;;
esac
ok "完成"