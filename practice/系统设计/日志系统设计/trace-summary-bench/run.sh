#!/usr/bin/env bash
# 一键跑批：./run.sh t0|d1
#
#   VARIANT=r|c|both   默认 r（只跑行存）
#   DAYS=30            分区天数
#   TRACES=...         覆盖档位 trace 数
#   BASE_MS=...        覆盖起始日 00:00 UTC 毫秒（默认今天往前 DAYS 天）
#   SKIP_LOAD=1        复用已灌好的 span（跳过造数）
#   QUICK=1            大档位查询用（不做 warmup、只跑 1 次）
set -euo pipefail
cd "$(dirname "$0")"

TIER="${1:-d1}"
shift || true

DAYS="${DAYS:-30}"
VARIANT="${VARIANT:-r}"
CHUNK="${CHUNK:-250000}"
BASE_MS="${BASE_MS:-0}"
QUICK="${QUICK:-0}"
SKIP_LOAD="${SKIP_LOAD:-0}"
CONTAINER="${OG_CONTAINER:-og-trace-bench}"

case "$TIER" in
  t0) TRACES="${TRACES:-100000}" ;;
  d0) TRACES="${TRACES:-3000000}" ;;
  d1) TRACES="${TRACES:-30000000}" ;;
  d2) TRACES="${TRACES:-150000000}" ;;
  *) echo "用法: ./run.sh t0|d0|d1|d2" >&2; exit 1 ;;
esac

case "$VARIANT" in
  r) VARIANTS="r" ;;
  c) VARIANTS="c" ;;
  both) VARIANTS="r c" ;;
  *) echo "VARIANT 必须是 r/c/both" >&2; exit 1 ;;
esac

RESULTS="results/${TIER}"
mkdir -p "$RESULTS" bin
if [ ! -x bin/gen ]; then
  echo "首次运行，编译中..."
  for c in gen write verify bench serve schema report; do go build -o "bin/$c" "./cmd/$c"; done
fi
LOG="$RESULTS/run-$(date +%Y%m%d-%H%M%S).log"
exec > >(tee -a "$LOG") 2>&1

step() { echo; echo "===== $* ====="; }
base_args() { [ "$BASE_MS" != "0" ] && echo "-base $BASE_MS" || true; }

step "0 预检"
./bin/gen -estimate -traces "$TRACES" -days "$DAYS" -schema r $(base_args)
(cd deploy && docker compose up -d)
for _ in $(seq 1 60); do
  [ "$(docker inspect "$CONTAINER" --format '{{.State.Health.Status}}' 2>/dev/null || true)" = "healthy" ] && break
  sleep 5
done
[ "$(docker inspect "$CONTAINER" --format '{{.State.Health.Status}}')" = "healthy" ] || { echo "容器未就绪"; exit 1; }

if [ "$SKIP_LOAD" = "1" ]; then
  step "1-5 建表/写入/造数/索引/回填（SKIP_LOAD=1，跳过）"
else
step "1 建表（rb_trace 不含索引，summary 含主键）"
./bin/schema -variant summary -schema s -part tables -apply
for v in $VARIANTS; do
  ./bin/schema -variant "$v" -schema "$v" -days "$DAYS" $(base_args) -part tables -apply
done
# T0 用的小表（写入吞吐/正确性）
./bin/schema -variant r -schema t_r -days "$DAYS" $(base_args) -part all -apply
./bin/schema -variant summary -schema t_r -part tables -apply
./bin/schema -variant c -schema t_c -days "$DAYS" $(base_args) -part all -apply
./bin/schema -variant summary -schema t_c -part tables -apply

step "2 写入吞吐（batch 10/100/1000，干净实例）"
off=1000000
for v in r c; do
  for b in 10 100 1000; do
    ./bin/write -schema "t_$v" -spans 20000 -batch "$b" -days 1 -offset "$off" \
      -out "$RESULTS/write-${v}-b${b}.json"
    off=$((off + 20000 / 5 + 10))
  done
done

step "3 造数：$TRACES trace × 5 span"
for v in $VARIANTS; do
  ./bin/gen -schema "$v" -traces "$TRACES" -chunk "$CHUNK" -days "$DAYS" $(base_args) -analyze=false
done

step "4 重建 rb_trace 索引"
for v in $VARIANTS; do
  ./bin/schema -variant "$v" -schema "$v" -part indexes -apply
done

step "5 回填 summary（按天聚合）"
./bin/gen -schema "${VARIANTS%% *}" -traces 0 -summary -days "$DAYS" $(base_args)
./bin/schema -variant summary -schema s -part indexes -apply
fi

# 造数守卫：rb_trace 实际行数必须等于 预期（2026-10-31 实证：占位符错位导致
# 每天 10 万 trace 静默塌缩成 1 条，全档查询数字作废）。查第一个 variant。
step "3.5 造数守卫"
gsqlc="LD_LIBRARY_PATH=/usr/local/opengauss/lib /usr/local/opengauss/bin/gsql -h localhost -U gaussdb -d trace_bench -W \$GS_PASSWORD -t -A -c 'SELECT count(*) FROM ${VARIANTS%% *}.rb_trace;'"
got=$(docker exec "$CONTAINER" bash -c "$gsqlc" | tr -d '[:space:]')
want=$((TRACES * 5))
[ "$got" = "$want" ] || { echo "造数守卫失败：${VARIANTS%% *}.rb_trace 实际 $got 行，预期 $want 行"; exit 1; }
echo "造数守卫通过：spans=$got"

step "6 对账"
if [ "$VARIANT" = "both" ]; then
  ./bin/verify -schema r -mode d1 -compare c -out "$RESULTS/verify.json"
else
  ./bin/verify -schema "${VARIANTS%% *}" -mode d1 -out "$RESULTS/verify.json"
fi

step "7 查询对比（无 e2e 索引）"
for v in $VARIANTS; do
  q=""; [ "$QUICK" = "1" ] && q="-quick"
  ./bin/bench -variant "$v" -windows 10,20,30 $q -out "$RESULTS/bench-${v}.json"
done

step "8 建 e2e 索引后复测"
if [ "$SKIP_LOAD" != "1" ]; then ./bin/schema -variant summary -schema s -part e2e -apply; fi
for v in $VARIANTS; do
  q=""; [ "$QUICK" = "1" ] && q="-quick"
  ./bin/bench -variant "$v" -windows 10,20,30 $q -e2e-index -out "$RESULTS/bench-${v}-e2e.json"
done

step "9 汇总"
./bin/report -dir "$RESULTS"
echo
echo "完成。日志：$LOG"
