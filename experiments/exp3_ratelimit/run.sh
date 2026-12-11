#!/usr/bin/env bash
# Rate-limit correctness under concurrent reservations. The benchmark itself
# performs REPETITIONS runs for every worker/limiter combination.
set -euo pipefail
source "$(dirname "$0")/../lib.sh"
WORKERS="${WORKERS:-1 10 50 100}"
export WORKERS
unset USERS GATEWAYS
init_experiment exp3_ratelimit
enable_cleanup

OUT="$RUN_ROOT/overshoot.csv"
compose up -d redis
SYSTEM_STARTED=true
sleep 2

header=true
: > "$OUT"
for workers in $WORKERS; do
  echo "=== $workers concurrent clients ==="
  (cd "$ROOT" && go run ./cmd/rlbench -redis localhost:6379 -workers "$workers" \
    -runs "$REPETITIONS" -limiters naive,redis -header="$header") | tee -a "$OUT"
  header=false
done

stop_system
python3 "$ROOT/experiments/analyze_runs.py" "$RUN_ROOT"
echo "Results: $OUT"
