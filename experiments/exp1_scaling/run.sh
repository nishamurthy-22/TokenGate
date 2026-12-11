#!/usr/bin/env bash
# Horizontal scaling across increasing loads and gateway replica counts.
# Quick smoke test:
#   LOADS=10 REPLICAS=1 REPETITIONS=1 DURATION=10s make experiment EXP=exp1_scaling
set -euo pipefail
source "$(dirname "$0")/../lib.sh"
LOADS="${LOADS:-50 100 200}"
REPLICAS="${REPLICAS:-1 2 4 8}"
export LOADS REPLICAS DURATION="${DURATION:-60s}"
export LIMITER=redis POLICY=least_tokens QUOTAS_FILE=configs/quotas-loadtest.yaml
# Per-case values are encoded by LOADS/REPLICAS and by each output directory.
unset USERS GATEWAYS
init_experiment exp1_scaling
enable_cleanup

for users in $LOADS; do
  export USERS="$users"
  for replicas in $REPLICAS; do
    export GATEWAYS="$replicas"
    config="users${users}-gw${replicas}"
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
