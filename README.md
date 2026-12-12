# TokenGate

TokenGate is a token-aware gateway for shared LLM inference servers.

When many applications share the same LLM servers, request counts are a poor measure of load: one reply may be a few tokens and another thousands. TokenGate limits each application by the tokens it actually uses, routes each request to the least busy backend, and keeps failed backends out of rotation. It runs as several stateless Go gateway replicas that share token budgets through Redis, so it can scale horizontally.

This is the final project for our distributed systems course at Northeastern University (Fall 2026).

## Team

| Member |
|---|
| Nikhil Kundalli Harish |
| Nikhil Shreeshail Hugar |
| Nisha Murthy Dinesh |

## Repository layout

| Path | Contents |
|---|---|
| `cmd/gateway`, `cmd/mockbackend` | Entry points for the gateway and the mock LLM backend |
| `cmd/rlbench` | Benchmark for rate-limiter overshoot under concurrency |
| `internal/api` | Request, response and streaming formats shared by all components |
| `internal/gateway` | HTTP server, request handling, streaming proxy, retries |
| `internal/routing` | Backend pool and routing policies |
| `internal/health` | Active health checks |
| `internal/ratelimit` | Token budgets: atomic Redis (Lua scripts), naive Redis, local, fail modes |
| `internal/mock` | Mock LLM backend with fault injection |
| `internal/metrics` | Prometheus metric definitions |
| `internal/config` | Configuration loading |
| `configs` | Backends and per-application quotas |
| `deploy` | Dockerfiles and Docker Compose |
| `observability` | Prometheus and Grafana configuration |
| `loadtest` | Locust workloads |
| `experiments` | Experiment scripts and results |
| `docs` | Design contracts and reports |

## Getting started

Requirements: Go (version in `go.mod`), Docker with Docker Compose, and Python 3.9 or newer.

```bash
python3 -m venv .venv                   # first time only
source .venv/bin/activate
pip install -r loadtest/requirements.txt
make tidy                               # download Go dependencies
make check                              # format check, vet and tests (same as CI)
make up                                 # start the whole system (2 gateways)
make loadtest                           # Locust web UI on http://localhost:8089
make down
```

Try one request by hand:

```bash
curl -N http://localhost:8080/v1/chat/completions \
  -H 'Content-Type: application/json' -H 'X-App-ID: support-bot' \
  -d '{"messages":[{"role":"user","content":"hello"}],"max_tokens":10}'
```

## Run with a real local LLM

The default stack still uses deterministic mock backends so experiments remain
repeatable. To send prompts through TokenGate to a free local Ollama model, use
the separate provider-adapter stack:

```bash
ollama pull llama3.2:3b
make up-ollama
```

See [docs/OLLAMA.md](docs/OLLAMA.md) for installation, readiness checks, model
selection, a complete request example, and shutdown instructions.

| Service | Address |
|---|---|
| Gateways (through nginx) | http://localhost:8080 |
| Grafana dashboard | http://localhost:3000 |
| Prometheus | http://localhost:9090 |
| Mock backends (fault injection) | http://localhost:9001, http://localhost:9002 |

Change settings with environment variables, for example `make up GATEWAYS=4 POLICY=round_robin`. Circuit breakers are enabled by default; use `CIRCUIT_BREAKER=false` for a fault-tolerance baseline. All settings are listed in [docs/DESIGN.md](docs/DESIGN.md), section 8.

## Experiments

Each experiment defaults to three repetitions and writes to a new, timestamped
directory under `experiments/runs/`; prior evidence is never overwritten. Every
run includes Git/host/parameter metadata, raw CSV files, a Markdown summary,
machine-readable aggregate CSV, and dependency-free SVG charts.

```bash
make experiment EXP=exp1_scaling     # loads 100/200/400, gateway replicas 1/2/4/8, CPU per gateway
make experiment EXP=exp2_routing     # 3 policies across steady/heavy/bursty traffic
make experiment EXP=exp3_ratelimit   # overshoot: naive vs atomic Redis limiter
make experiment EXP=exp4_faults      # backend failure: baseline vs health checks, retries and breaker
make experiment EXP=exp5_infra_faults # gateway death and Redis fail-mode behavior
make experiment EXP=exp6_reservation  # burst with real quotas: reserve max_tokens vs average reply
```

The full default matrix takes time. Use a small override while developing:

```bash
LOADS=10 REPLICAS=1 REPETITIONS=1 DURATION=10s \
  make experiment EXP=exp1_scaling
```

See [docs/EXPERIMENTS.md](docs/EXPERIMENTS.md) for the complete matrices,
output layout, controls, and final evidence procedure. The original
`experiments/<experiment>/results/` files remain as preliminary evidence.

Locust records `POST`, `TTFT`, and `FULL` events for each logical request. Use
the included summarizer instead of Locust's `Aggregated` row, which combines
all three event types and therefore overcounts requests:

```bash
# One or more individual runs
python3 experiments/summarize.py \
  experiments/exp2_routing/results/round_robin_stats.csv

# Mean and sample standard deviation across repeated runs of one configuration
python3 experiments/summarize.py --average-label round-robin \
  results/round_robin_run1_stats.csv \
  results/round_robin_run2_stats.csv \
  results/round_robin_run3_stats.csv
```

The summary uses `POST` for real request throughput and failures, `TTFT` for
time to first token, and `FULL` for complete-response latency.

To check how far the gateway's prompt-token estimate (UTF-8 bytes / 4) is from
a real tokenizer, run this against a local Ollama model:

```bash
ollama pull llama3.2:3b
python3 experiments/token_estimate.py
```

## How we work

- One branch per task, named `area/short-description` (for example `infra/mock-backend`).
- Changes reach `main` only through a pull request reviewed by another team member.
- Changes to shared contracts (`internal/api`, `docs/DESIGN.md`, `configs`) need approval from all three members.

## Documentation

- [Design and shared contracts](docs/DESIGN.md)
