#!/usr/bin/env bash
# Compare routing policies across steady, heavy-tenant, and bursty traffic.
# Quick smoke test:
#   PROFILES=steady POLICIES=round_robin REPETITIONS=1 DURATION=10s make experiment EXP=exp2_routing
set -euo pipefail
source "$(dirname "$0")/../lib.sh"
PROFILES="${PROFILES:-steady heavy_tenant bursty}"
POLICIES="${POLICIES:-round_robin least_requests least_tokens}"
export PROFILES POLICIES DURATION="${DURATION:-60s}"
export LIMITER=none GATEWAYS="${GATEWAYS:-2}"
init_experiment exp2_routing
enable_cleanup

for profile in $PROFILES; do
  export PROFILE="$profile"
  for policy in $POLICIES; do
    export POLICY="$policy"
    config="${profile}-${policy}"
    config_dir="$RUN_ROOT/$config"
    mkdir -p "$config_dir"
    for repetition in $(seq 1 "$REPETITIONS"); do
      prefix="$config_dir/run-$(printf '%02d' "$repetition")"
      echo "=== $config repetition $repetition/$REPETITIONS ==="
      start_system
      run_locust "$prefix"
      stop_system
    done
    append_summary "$config" "$config_dir"
  done
done

analyze_experiment
