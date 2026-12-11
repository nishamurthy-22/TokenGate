#!/usr/bin/env bash
# Backend failure comparison, repeated without and with resilience features.
set -euo pipefail
source "$(dirname "$0")/../lib.sh"
export LIMITER=none POLICY=round_robin GATEWAYS="${GATEWAYS:-2}" DURATION="${DURATION:-90s}"
export CASES="baseline:health=false,retries=0,breaker=false;resilient:health=true,retries=1,breaker=true"
FAIL_AT_SECONDS="${FAIL_AT_SECONDS:-30}"
RECOVER_AFTER_SECONDS="${RECOVER_AFTER_SECONDS:-30}"
export FAIL_AT_SECONDS RECOVER_AFTER_SECONDS
init_experiment exp4_faults
enable_cleanup

run_case() {
  local name="$1"
  local health_checks="$2"
  local retries="$3"
  local breaker="$4"
  local repetition="$5"
  local prefix="$RUN_ROOT/$name/run-$(printf '%02d' "$repetition")"
  export HEALTH_CHECKS="$health_checks" MAX_RETRIES="$retries" CIRCUIT_BREAKER="$breaker"

  echo "=== $name repetition $repetition/$REPETITIONS (health=$health_checks retries=$retries breaker=$breaker) ==="
  start_system
  run_locust "$prefix" --csv-full-history &
  LOCUST_PID=$!
  sleep "$FAIL_AT_SECONDS"
  echo "Injecting failure into backend-slow"
  curl -s -X POST "http://localhost:9002/admin/fail?mode=error" >/dev/null || true
  sleep "$RECOVER_AFTER_SECONDS"
  echo "Recovering backend-slow"
  curl -s -X POST "http://localhost:9002/admin/recover" >/dev/null || true
  wait "$LOCUST_PID"
  LOCUST_PID=""
  stop_system
}

mkdir -p "$RUN_ROOT/baseline" "$RUN_ROOT/resilient"
for repetition in $(seq 1 "$REPETITIONS"); do
  run_case baseline false 0 false "$repetition"
  run_case resilient true 1 true "$repetition"
done

append_summary baseline "$RUN_ROOT/baseline"
append_summary resilient "$RUN_ROOT/resilient"
analyze_experiment
