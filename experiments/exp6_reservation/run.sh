#!/usr/bin/env bash
# Reserve max_tokens vs reserve the app's average reply length. Uses the real
# quotas (configs/quotas.yaml): after a warm-up, one burst of BURST_SIZE
# heavy-batch requests is sent at once. Their real usage fits in the budget,
# so every over_budget rejection is caused by reserving too much up front.
# Quick smoke test:
#   REPETITIONS=1 make experiment EXP=exp6_reservation
set -euo pipefail
source "$(dirname "$0")/../lib.sh"
RESERVE_MODES="${RESERVE_MODES:-max average}"
export RESERVE_MODES RESERVE_MARGIN="${RESERVE_MARGIN:-1.25}"
export LIMITER=redis POLICY=least_tokens QUOTAS_FILE=configs/quotas.yaml
export GATEWAYS="${GATEWAYS:-2}" BURST_SIZE="${BURST_SIZE:-100}"
# Every gateway needs at least 20 finished replies before average mode starts.
export WARMUP_REQUESTS="${WARMUP_REQUESTS:-$((40 * GATEWAYS))}"
COMPOSE_OVERLAY="$ROOT/deploy/compose/docker-compose.reservation.yml"
unset USERS PROFILE DURATION
init_experiment exp6_reservation
enable_cleanup

for mode in $RESERVE_MODES; do
  export RESERVE_MODE="$mode"
  config="reserve-${mode}"
  for repetition in $(seq 1 "$REPETITIONS"); do
    echo "=== $config repetition $repetition/$REPETITIONS ==="
    start_system
    python3 "$ROOT/experiments/reservation_burst.py" run "$RUN_ROOT/bursts.csv" \
      "$config" "$repetition" "$LB_URL"
    # Let Prometheus scrape the final counter values (5 s interval).
    sleep 6
    python3 "$ROOT/experiments/token_accounting.py" record "$RUN_ROOT/token_accounting.csv" \
      "$config" "$repetition" "$PROMETHEUS_URL" || true
    stop_system
  done
done

{
  printf '\n## Burst of %s requests\n\n' "$BURST_SIZE"
  python3 "$ROOT/experiments/reservation_burst.py" summarize "$RUN_ROOT/bursts.csv" "$RUN_ROOT/burst-served.svg"
  printf '\n## Token accounting (whole run, warm-up included)\n\n'
  python3 "$ROOT/experiments/token_accounting.py" summarize "$RUN_ROOT/token_accounting.csv"
} >> "$SUMMARY_FILE"
echo "Summary: $SUMMARY_FILE"
