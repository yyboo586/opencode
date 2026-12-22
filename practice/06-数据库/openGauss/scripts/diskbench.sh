#!/bin/bash
# diskbench.sh —— Linux ARM 磁盘性能测试（dd 零依赖快速定性 + fio 精细化）
#
# 背景：0.77 (linaro-alip, eMMC mmcblk0) 磁盘饱和致 openGauss 写入超时排查配套工具。
# 目标：量化吞吐上限与 fsync 提交延迟，判断磁盘是否为瓶颈（对应监控中的 io_ms/write_kb）。
#
# 用法:
#   ./diskbench.sh quick           # dd 快速定性：顺序写/读吞吐（零依赖，默认）
#   ./diskbench.sh wal             # WAL 模拟：fio 8k fsync=1，p99 提交延迟（需 fio）
#   ./diskbench.sh full            # 全量：seqw(1m) + randrw(4k) + wal 三段（需 fio）
#   ./diskbench.sh quick -y        # -y/--yes 跳过生产机确认（参数可混排）
#
# 环境变量:
#   TARGET_DIR  测试文件落盘目录（默认 /userdata；必须是被测磁盘真实挂载点）
#   SIZE        总写入量（quick 默认 512M，wal/full 默认 2G；支持 K/M/G）
#   RUNTIME     fio 运行秒数（默认 30）
#
# 输出:
#   $TARGET_DIR/diskbench-<时间戳>.log   完整结果（屏幕同步 tee）
#
# 防坑:
#   - tmpfs/overlay 上拒绝运行（测的是内存/页缓存，不是磁盘）
#   - 剩余空间不足 SIZE×2 拒绝运行
#   - 生产机运行需 y 确认（-y 跳过；非交互 tty 直接拒绝）
#   - 测试文件 EXIT/中断 trap 清理，失败不静默
set -eu

TARGET_DIR=${TARGET_DIR:-/userdata}
RUNTIME=${RUNTIME:-30}
ASSUME_YES=0
TEST_FILE=$TARGET_DIR/diskbench.test

# ---------- 参数解析 ----------
mode=quick
for arg in "$@"; do
  case "$arg" in
    quick|wal|full) mode=$arg ;;
    -y|--yes) ASSUME_YES=1 ;;
    *) echo "[错误] 未知参数: $arg（支持 quick / wal / full / -y）" >&2; exit 1 ;;
  esac
done

SIZE=${SIZE:-$( [ "$mode" = quick ] && echo 512M || echo 2G )}

# ---------- 工具函数 ----------
to_bytes() {
  local v=$1
  case "$v" in
    *G) echo $(( ${v%G} * 1024 * 1024 * 1024 )) ;;
    *M) echo $(( ${v%M} * 1024 * 1024 )) ;;
    *K) echo $(( ${v%K} * 1024 )) ;;
    *)  echo "$v" ;;
  esac
}

# 从 dd 输出提取速率（兼容中英文 locale：...已复制，0.02 s，3.3 GB/s）
dd_rate() {
  awk '{ n = match($0, /[0-9.]+ ?[kKMG]?B\/s$/); if (n) { print substr($0, n); exit } }'
}

cleanup() {
  rm -f "$TEST_FILE" "$TARGET_DIR"/seqw* "$TARGET_DIR"/randrw* "$TARGET_DIR"/wal*
}
trap cleanup EXIT INT TERM

check_target() {
  local fs_type avail
  [ -d "$TARGET_DIR" ] || { echo "[错误] TARGET_DIR 不存在: $TARGET_DIR" >&2; exit 1; }
  fs_type=$(df -T "$TARGET_DIR" | awk 'NR==2 {print $2}')
  case "$fs_type" in
    tmpfs|overlay)
      echo "[错误] $TARGET_DIR 是 $fs_type，测的是内存/页缓存而非磁盘" >&2
      echo "       0.77 需在宿主 root 下执行，TARGET_DIR 指向 mmcblk0 挂载点（df -T 确认）" >&2
      exit 1 ;;
  esac
  avail=$(df --output=avail "$TARGET_DIR" | awk 'NR==2 {print $1}')
  need_kb=$(( $(to_bytes "$SIZE") / 1024 ))
  [ "$avail" -gt $(( need_kb * 2 )) ] || {
    echo "[错误] $TARGET_DIR 剩余空间不足（需 ≥ ${SIZE}×2）" >&2; exit 1; }
  if [ "$ASSUME_YES" -ne 1 ]; then
    echo "[警告] 磁盘性能测试会真实写盘 ${SIZE}（$RUNTIME 秒级）"
    echo "       生产机请确认处于空闲窗口；测试文件会自动清理"
    if [ ! -t 0 ]; then
      echo "[错误] 非交互终端无法确认，加 -y 跳过" >&2; exit 1; fi
    read -r -p "继续? [y/N] " ans
    case "$ans" in
      y|Y) ;;
      *) echo "已取消"; exit 1 ;;
    esac
  fi
}

fio_jobs() {
  # $1=name  $2=bs  $3=rw  $4=jobs  $5=额外选项
  local name=$1 bs=$2 rw=$3 jobs=$4 extra=${5:-} size
  command -v fio >/dev/null 2>&1 || {
    echo "[错误] fio 未安装（$mode 模式必需）" >&2
    echo "       安装: apt install -y fio" >&2
    exit 1; }
  size=$(( $(to_bytes "$SIZE") / jobs ))
  fio --name="$name" --directory="$TARGET_DIR" --rw="$rw" --bs="$bs" \
      --size="$size" --direct=1 --ioengine=libaio --iodepth=16 \
      --numjobs="$jobs" --runtime="$RUNTIME" --time_based \
      --group_reporting --lat_percentiles=1 $extra
}

# ---------- 测试模式 ----------
dd_quick() {
  local size_mb out
  size_mb=$(( $(to_bytes "$SIZE") / 1048576 ))
  echo "== [1/2] 顺序写（direct + fsync）=="
  out=$(dd if=/dev/zero of="$TEST_FILE" bs=1M count=$size_mb \
        conv=fsync oflag=direct 2>&1)
  echo "  写吞吐: $(echo "$out" | dd_rate)"
  echo "== [2/2] 顺序读（direct）=="
  out=$(dd if="$TEST_FILE" of=/dev/null bs=1M iflag=direct 2>&1)
  echo "  读吞吐: $(echo "$out" | dd_rate)"
}

mode_wal() {
  echo "== WAL 模拟：8k 同步写 + fsync（$RUNTIME s，4 并发）=="
  echo "  关注：lat 的 p99 / p99.99 提交延迟（openGauss 事务提交同路径）"
  fio_jobs wal 8k write 4 --fsync=1
}

mode_full() {
  echo "== [1/3] 顺序写：1m 大块（吞吐上限）=="
  fio_jobs seqw 1m write 1
  echo "== [2/3] 随机读写：4k（数据页/索引）=="
  fio_jobs randrw 4k randrw 4
  echo "== [3/3] WAL 模拟：8k 同步写 + fsync（提交延迟）=="
  fio_jobs wal 8k write 4 --fsync=1
}

# ---------- 主流程 ----------
check_target

TS=$(date +%Y%m%d-%H%M%S)-$$
LOG="$TARGET_DIR/diskbench-$TS.log"
exec > >(tee "$LOG") 2>&1

echo "=========================================="
echo "  磁盘性能测试 mode=$mode"
echo "=========================================="
echo "目标: $TARGET_DIR"
df -T "$TARGET_DIR" | tail -1
uname -m
echo "结果归档: $LOG"
echo ""

case "$mode" in
  quick) dd_quick ;;
  wal)   mode_wal ;;
  full)  mode_full ;;
esac

echo ""
echo "完成，结果: $LOG"
