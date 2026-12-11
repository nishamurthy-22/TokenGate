#!/usr/bin/env bash
# Gateway-node and shared-budget-store failure experiments.
set -euo pipefail
source "$(dirname "$0")/../lib.sh"

export GATEWAYS="${GATEWAYS:-2}" POLICY=round_robin DURATION="${DURATION:-60s}"
FAULT_AT_SECONDS="${FAULT_AT_SECONDS:-20}"
FAULT_DURATION_SECONDS="${FAULT_DURATION_SECONDS:-20}"
export FAULT_AT_SECONDS FAULT_DURATION_SECONDS
export CASES="gateway_failure;redis_fail_closed;redis_fail_open;redis_fail_local"
init_experiment exp5_infra_faults
enable_cleanup

run_gateway_failure() {
  local repetition="$1"
  local directory="$RUN_ROOT/gateway-failure"
  local prefix="$directory/run-$(printf '%02d' "$repetition")"
  local gateway_id
  mkdir -p "$directory"
  export LIMITER=none FAIL_MODE=fail_closed

  echo "=== gateway failure repetition $repetition/$REPETITIONS ==="
  start_system
  run_locust "$prefix" --csv-full-history &
  LOCUST_PID=$!
  sleep "$FAULT_AT_SECONDS"
  gateway_id="$(compose ps -q gateway | head -n 1)"
  if [ -z "$gateway_id" ]; then
    echo "No gateway container found for fault injection" >&2
    return 1
  fi
  echo "Killing gateway container $gateway_id"
  docker kill "$gateway_id" >/dev/null
  wait "$LOCUST_PID"
  LOCUST_PID=""
  stop_system
}

run_redis_failure() {
  local mode="$1"
  local repetition="$2"
  local name="redis-${mode//_/-}"
  local directory="$RUN_ROOT/$name"
  local prefix="$directory/run-$(printf '%02d' "$repetition")"
  mkdir -p "$directory"
  export LIMITER=redis FAIL_MODE="$mode"

  echo "=== Redis $mode repetition $repetition/$REPETITIONS ==="
  start_system
  run_locust "$prefix" --csv-full-history &
  LOCUST_PID=$!
  sleep "$FAULT_AT_SECONDS"
  echo "Stopping Redis"
  compose stop redis
  sleep "$FAULT_DURATION_SECONDS"
  echo "Restarting Redis"
  compose start redis
  wait "$LOCUST_PID"
  LOCUST_PID=""
  stop_system
}

for repetition in $(seq 1 "$REPETITIONS"); do
  run_gateway_failure "$repetition"
  run_redis_failure fail_closed "$repetition"
  run_redis_failure fail_open "$repetition"
  run_redis_failure fail_local "$repetition"
done

append_summary gateway-failure "$RUN_ROOT/gateway-failure"
append_summary redis-fail-closed "$RUN_ROOT/redis-fail-closed"
append_summary redis-fail-open "$RUN_ROOT/redis-fail-open"
append_summary redis-fail-local "$RUN_ROOT/redis-fail-local"
analyze_experiment
