# Repeatable experiments

TokenGate's experiments create immutable run directories. Running an
experiment again creates a new directory instead of replacing earlier data.
Activate the repository's Python virtual environment before starting.

```bash
source .venv/bin/activate
make experiment EXP=exp1_scaling
```

## Default matrices

| Experiment | Default comparison | Duration and repetitions |
|---|---|---|
| `exp1_scaling` | loads 100, 200, 400 × gateway replicas 1, 2, 4, 8 (stress profile, CPU limit per gateway) | 60 seconds × 3 |
| `exp2_routing` | steady, heavy-tenant, bursty × round-robin, least-requests, least-tokens | 60 seconds × 3 |
| `exp3_ratelimit` | 1, 10, 50, 100 workers × naive and atomic Redis | 3 benchmark runs |
| `exp4_faults` | baseline vs health checks + retry + circuit breaker | 90 seconds × 3 |
| `exp5_infra_faults` | one gateway killed; Redis outage with fail-closed/open/local | 60 seconds × 3 |
| `exp6_reservation` | `RESERVE_MODE` max vs average: one burst of 100 heavy-batch requests, real quotas | about 2 minutes × 3 |

The scaling experiment is set up so that a single gateway is the bottleneck
before anything else: the `stress` Locust profile has no think time,
`deploy/compose/docker-compose.scaling.yml` makes the mock backends fast
(`SCALING_TOKENS_PER_SEC`, default 2000; `SCALING_TTFT_MS`, default 5) and limits
each gateway container to `GATEWAY_CPUS` (default 0.25), and Locust forks
`LOCUST_PROCESSES` workers (default 4; 0 turns this off, and it is not
available on native Windows). After every run the script reads each gateway's
CPU use from Prometheus into `gateway_cpu.csv`, and `summary.md` gets a
"Gateway CPU" table. A valid scaling result needs the one-gateway runs at or
near 100% utilization while throughput stops growing with load; if they are
not, raise `LOADS` or `LOCUST_PROCESSES`, or lower `GATEWAY_CPUS`, and rerun.

The fault experiment injects a backend failure after 30 seconds and recovers it
30 seconds later. The baseline explicitly disables all three resilience
features, which makes the comparison controlled and reproducible.

The reservation experiment uses the Redis limiter with the real quotas in
`configs/quotas.yaml` (the scaling experiment uses `quotas-loadtest.yaml`, which
never rejects anything), and it does not use Locust. For each `RESERVE_MODE`
it sends a warm-up of `WARMUP_REQUESTS` (40 per gateway, so
every gateway has enough finished replies for its average), waits 45 seconds
for the budget to refill, and then sends `BURST_SIZE` (100) heavy-batch
requests at the same moment. `deploy/compose/docker-compose.reservation.yml`
makes the mock replies 5% to 30% of `max_tokens`, because real models usually
stop well before the limit. The real usage of the whole burst (about 100 × 156
tokens) fits in heavy-batch's 20,000-token capacity, so every `over_budget`
rejection is a false rejection caused by reserving `max_tokens` up front.
Results go to `bursts.csv` and `burst-served.svg`, and `token_accounting.csv`
records each app's reserved, used, refunded and overshoot tokens from
Prometheus; `summary.md` gets both tables.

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

REPETITIONS=1 BURST_SIZE=60 make experiment EXP=exp6_reservation
```

Other controls include `USERS`, `SPAWN_RATE`, `GATEWAYS`, `RESULTS_ROOT`, and
`RUN_ID`. Bursty traffic can be tuned with `BURST_BASE_USERS`,
`BURST_PEAK_USERS`, `BURST_PERIOD_SECONDS`, and `BURST_DURATION_SECONDS`.

## Final evidence procedure

1. Record the exact commit and ensure `git status` is clean.
2. Keep Docker resource limits and the test host unchanged across comparisons.
3. Run all default experiments without reusing `RUN_ID` or `RESULTS_ROOT`.
4. Check `metadata.json`, raw CSVs, aggregate CSV, Markdown tables, and SVGs.
5. Copy the relevant tables and charts into the final report, identifying the
   run directory for traceability.
6. Preserve raw evidence. If a run is invalid, document why and create a new
   run rather than editing the CSV files.

## Prompt token estimate check

The gateway reserves tokens before a reply exists, using an estimate of the
prompt size: UTF-8 bytes divided by 4. `experiments/token_estimate.py` measures
how far that estimate is from a real tokenizer for English, code, JSON, IDs and
numbers, Spanish, Hindi and Chinese prompts. It needs a local Ollama model:

```bash
ollama pull llama3.2:3b
python3 experiments/token_estimate.py
```

It writes `token_estimate.csv` and `summary.md` under
`experiments/runs/token_estimate/<time>/`. Counts come from Ollama's raw
`/api/generate` endpoint, so the chat template's extra tokens are not included;
consecutive prompts that share a prefix can be off by a token or two because of
Ollama's prompt cache. Set `OLLAMA_URL` or `OLLAMA_MODEL` to use another server
or model.
