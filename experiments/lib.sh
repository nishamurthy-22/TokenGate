# Shared helpers for the experiment scripts. Source this file; do not run it.
# Locust must be installed: pip install -r loadtest/requirements.txt

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_FILE="$ROOT/deploy/compose/docker-compose.yml"
LB_URL="${LB_URL:-http://localhost:8080}"
USERS="${USERS:-50}"
SPAWN_RATE="${SPAWN_RATE:-10}"
DURATION="${DURATION:-}"
REPETITIONS="${REPETITIONS:-3}"
COMPOSE_OVERLAY="${COMPOSE_OVERLAY:-}"
PROMETHEUS_URL="${PROMETHEUS_URL:-http://localhost:9090}"
SYSTEM_STARTED=false
LOCUST_PID=""

compose() {
  if [ -n "$COMPOSE_OVERLAY" ]; then
    docker compose -f "$COMPOSE_FILE" -f "$COMPOSE_OVERLAY" "$@"
  else
    docker compose -f "$COMPOSE_FILE" "$@"
  fi
}

init_experiment() {
  local experiment="$1"
  local default_id
  validate_positive_integer "REPETITIONS" "$REPETITIONS"
  default_id="$(date -u +%Y%m%dT%H%M%SZ)-$(git -C "$ROOT" rev-parse --short HEAD)-$$"
  RUN_ID="${RUN_ID:-$default_id}"
  RUN_ROOT="${RESULTS_ROOT:-$ROOT/experiments/runs/$experiment/$RUN_ID}"
  SUMMARY_FILE="$RUN_ROOT/summary.md"
  python3 "$ROOT/experiments/metadata.py" "$RUN_ROOT/metadata.json" "$experiment"
  printf '# %s: %s\n' "$experiment" "$RUN_ID" > "$SUMMARY_FILE"
  echo "Results: $RUN_ROOT"
}

enable_cleanup() {
  trap cleanup_system EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM
}

cleanup_system() {
  if [ -n "$LOCUST_PID" ]; then
    kill "$LOCUST_PID" >/dev/null 2>&1 || true
    wait "$LOCUST_PID" >/dev/null 2>&1 || true
    LOCUST_PID=""
  fi
  if [ "$SYSTEM_STARTED" = true ]; then
    compose down --remove-orphans >/dev/null 2>&1 || true
    SYSTEM_STARTED=false
  fi
}

validate_positive_integer() {
  local name="$1"
  local value="$2"
  if ! [[ "$value" =~ ^[1-9][0-9]*$ ]]; then
    echo "$name must be a positive integer; got '$value'" >&2
    exit 2
  fi
}

# Start the system with the current environment settings and wait until it serves.
start_system() {
  compose up -d --build --remove-orphans
  SYSTEM_STARTED=true
  compose restart lb >/dev/null
  wait_ready
}

stop_system() {
  if [ "$SYSTEM_STARTED" = true ]; then
    compose down --remove-orphans
    SYSTEM_STARTED=false
  fi
}

wait_ready() {
  local code
  for _ in $(seq 1 60); do
    code=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$LB_URL/v1/chat/completions" \
      -H 'Content-Type: application/json' -H 'X-App-ID: support-bot' \
      -d '{"messages":[{"role":"user","content":"hi"}],"max_tokens":4}' || true)
    if [ "$code" = "200" ]; then
      return 0
    fi
    sleep 2
  done
  echo "System did not become ready at $LB_URL" >&2
  exit 1
}

# run_locust <output prefix> [extra locust arguments]
run_locust() {
  local out="$1"
  local duration="${DURATION:-60s}"
  shift
  mkdir -p "$(dirname "$out")"
  (cd "$ROOT" && PROFILE="${PROFILE:-steady}" DURATION_SECONDS="${duration%s}" \
    locust -f loadtest/locustfile.py --headless -u "$USERS" -r "$SPAWN_RATE" \
    -t "$duration" --host "$LB_URL" --csv "$out" --only-summary \
    --exit-code-on-error 0 "$@")
}

append_summary() {
  local label="$1"
  local directory="$2"
  local files=("$directory"/run-*_stats.csv)
  if [ ! -e "${files[0]}" ]; then
    echo "No result files found for $label" >&2
    return 1
  fi
  {
    printf '\n## %s\n\n' "$label"
    python3 "$ROOT/experiments/summarize.py" --average-label "$label" "${files[@]}"
  } >> "$SUMMARY_FILE"
}

# record_gateway_cpu <label> <repetition>: CPU used by each gateway during the
# last run, read from Prometheus. Call it before stop_system.
record_gateway_cpu() {
  python3 "$ROOT/experiments/gateway_cpu.py" record "$RUN_ROOT/gateway_cpu.csv" \
    "$1" "$2" "$PROMETHEUS_URL" "${DURATION:-60s}" "${GATEWAY_CPUS:-none}" || true
}

analyze_experiment() {
  python3 "$ROOT/experiments/analyze_runs.py" "$RUN_ROOT"
  echo "Summary: $SUMMARY_FILE"
}
