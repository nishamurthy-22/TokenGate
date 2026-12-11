# Repeatable experiments

TokenGate's four experiments create immutable run directories. Running an
experiment again creates a new directory instead of replacing earlier data.
Activate the repository's Python virtual environment before starting.

```bash
source .venv/bin/activate
make experiment EXP=exp1_scaling
```

## Default matrices

| Experiment | Default comparison | Duration and repetitions |
|---|---|---|
| `exp1_scaling` | loads 50, 100, 200 × gateway replicas 1, 2, 4, 8 | 60 seconds × 3 |
| `exp2_routing` | steady, heavy-tenant, bursty × round-robin, least-requests, least-tokens | 60 seconds × 3 |
| `exp3_ratelimit` | 1, 10, 50, 100 workers × naive and atomic Redis | 3 benchmark runs |
| `exp4_faults` | baseline vs health checks + retry + circuit breaker | 90 seconds × 3 |
| `exp5_infra_faults` | one gateway killed; Redis outage with fail-closed/open/local | 60 seconds × 3 |

The fault experiment injects a backend failure after 30 seconds and recovers it
30 seconds later. The baseline explicitly disables all three resilience
features, which makes the comparison controlled and reproducible.

## Outputs

A normal Locust run is stored at:

```text
experiments/runs/<experiment>/<UTC timestamp>-<commit>-<process>/
├── metadata.json
├── summary.md
├── overview.csv
├── throughput.svg
├── failure-rate.svg
└── <configuration>/run-01_*.csv
```

The rate-limit experiment instead produces `overshoot.csv`,
`rate-limit-overview.csv`, and `overshoot.svg`. `metadata.json` captures the Git
commit and dirty state, host details, and non-secret experiment parameters.

Locust records `POST`, `TTFT`, and `FULL` rows for each request. Reports use only
`POST` rows for real request count, failure rate, and throughput; `TTFT` measures
time to first token and `FULL` measures complete stream latency. Locust's
`Aggregated` row must not be used because it combines all three event types.

## Overrides and quick validation

All experiment dimensions can be narrowed without editing scripts:

```bash
LOADS=10 REPLICAS=1 REPETITIONS=1 DURATION=10s \
  make experiment EXP=exp1_scaling

PROFILES=steady POLICIES=least_tokens REPETITIONS=1 DURATION=10s \
  make experiment EXP=exp2_routing

WORKERS=10 REPETITIONS=1 make experiment EXP=exp3_ratelimit

REPETITIONS=1 DURATION=12s FAIL_AT_SECONDS=3 RECOVER_AFTER_SECONDS=3 \
  make experiment EXP=exp4_faults

REPETITIONS=1 DURATION=12s FAULT_AT_SECONDS=3 FAULT_DURATION_SECONDS=3 \
  make experiment EXP=exp5_infra_faults
```

Other controls include `USERS`, `SPAWN_RATE`, `GATEWAYS`, `RESULTS_ROOT`, and
`RUN_ID`. Bursty traffic can be tuned with `BURST_BASE_USERS`,
`BURST_PEAK_USERS`, `BURST_PERIOD_SECONDS`, and `BURST_DURATION_SECONDS`.

## Final evidence procedure

1. Record the exact commit and ensure `git status` is clean.
2. Keep Docker resource limits and the test host unchanged across comparisons.
3. Run all four default experiments without reusing `RUN_ID` or `RESULTS_ROOT`.
4. Check `metadata.json`, raw CSVs, aggregate CSV, Markdown tables, and SVGs.
5. Copy the relevant tables and charts into the final report, identifying the
   run directory for traceability.
6. Preserve raw evidence. If a run is invalid, document why and create a new
   run rather than editing the CSV files.
