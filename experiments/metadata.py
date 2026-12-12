"""Write reproducibility metadata for one TokenGate experiment run."""

from __future__ import annotations

import json
import os
import platform
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path


SAFE_ENV_KEYS = (
    "LB_URL",
    "USERS",
    "SPAWN_RATE",
    "DURATION",
    "REPETITIONS",
    "LOADS",
    "REPLICAS",
    "PROFILES",
    "POLICIES",
    "CASES",
    "WORKERS",
    "PROFILE",
    "GATEWAYS",
    "LIMITER",
    "POLICY",
    "FAIL_MODE",
    "HEALTH_CHECKS",
    "MAX_RETRIES",
    "CIRCUIT_BREAKER",
    "BREAKER_FAILURE_THRESHOLD",
    "BREAKER_OPEN_MS",
    "FAIL_AT_SECONDS",
    "RECOVER_AFTER_SECONDS",
    "FAULT_AT_SECONDS",
    "FAULT_DURATION_SECONDS",
    "BURST_BASE_USERS",
    "BURST_PEAK_USERS",
    "BURST_PERIOD_SECONDS",
    "BURST_DURATION_SECONDS",
    "QUOTAS_FILE",
    "GATEWAY_CPUS",
    "LOCUST_PROCESSES",
    "SCALING_TOKENS_PER_SEC",
    "SCALING_TTFT_MS",
    "OLLAMA_MODEL",
    "RESERVE_MODES",
    "RESERVE_MODE",
    "RESERVE_MARGIN",
    "BURST_SIZE",
    "WARMUP_REQUESTS",
    "RESERVATION_OUTPUT_MIN_FRAC",
    "RESERVATION_OUTPUT_MAX_FRAC",
)


def git(root: Path, *args: str) -> str:
    result = subprocess.run(
        ["git", "-C", str(root), *args],
        check=True,
        capture_output=True,
        text=True,
    )
    return result.stdout.strip()


def collect(root: Path, experiment: str) -> dict:
    return {
        "schema_version": 1,
        "experiment": experiment,
        "started_at_utc": datetime.now(timezone.utc).isoformat(),
        "git": {
            "commit": git(root, "rev-parse", "HEAD"),
            "branch": git(root, "branch", "--show-current"),
            "dirty": bool(git(root, "status", "--porcelain")),
        },
        "host": {
            "hostname": platform.node(),
            "system": platform.system(),
            "release": platform.release(),
            "machine": platform.machine(),
            "cpu_count": os.cpu_count(),
            "python": platform.python_version(),
        },
        "parameters": {
            key: os.environ[key]
            for key in SAFE_ENV_KEYS
            if key in os.environ and os.environ[key] != ""
        },
    }


def main() -> None:
    if len(sys.argv) != 3:
        raise SystemExit("usage: metadata.py <output.json> <experiment>")
    output = Path(sys.argv[1])
    root = Path(__file__).resolve().parent.parent
    metadata = collect(root, sys.argv[2])
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(
        json.dumps(metadata, indent=2, sort_keys=True) + "\n",
        encoding="utf-8",
    )


if __name__ == "__main__":
    main()
