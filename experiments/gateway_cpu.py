"""Record and summarize gateway CPU use from Prometheus.

The scaling experiment uses this to show whether one gateway was saturated:
compare the CPU each gateway used with its CPU limit.

  gateway_cpu.py record <csv> <label> <repetition> <prometheus-url> <window> <cpu-limit>
  gateway_cpu.py summarize <csv>
"""

from __future__ import annotations

import csv
import json
import sys
import urllib.parse
import urllib.request
from collections import defaultdict
from pathlib import Path
from statistics import mean
from typing import Sequence

FIELDS = ("label", "repetition", "gateways", "mean_cores", "max_cores", "cpu_limit")


def query_url(prometheus_url: str, window: str) -> str:
    query = f'sum by (instance) (rate(process_cpu_seconds_total{{job="gateway"}}[{window}]))'
    return prometheus_url.rstrip("/") + "/api/v1/query?" + urllib.parse.urlencode({"query": query})


def cores_per_gateway(response: dict) -> list[float]:
    if response.get("status") != "success":
        raise ValueError(f"Prometheus query failed: {response.get('error', 'unknown error')}")
    return [float(item["value"][1]) for item in response["data"]["result"]]


def record(path: Path, label: str, repetition: str, prometheus_url: str, window: str, cpu_limit: str) -> None:
    try:
        with urllib.request.urlopen(query_url(prometheus_url, window), timeout=10) as reply:
            cores = cores_per_gateway(json.load(reply))
    except (OSError, ValueError, KeyError) as error:
        print(f"Could not read gateway CPU from Prometheus: {error}", file=sys.stderr)
        return
    if not cores:
        print("Prometheus returned no gateway CPU samples", file=sys.stderr)
        return
    new_file = not path.exists()
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", newline="", encoding="utf-8") as handle:
        writer = csv.writer(handle)
        if new_file:
            writer.writerow(FIELDS)
        writer.writerow([label, repetition, len(cores), f"{mean(cores):.3f}", f"{max(cores):.3f}", cpu_limit])


def summarize(rows: Sequence[dict]) -> str:
    groups: dict[str, list[dict]] = defaultdict(list)
    for row in rows:
        groups[row["label"]].append(row)
    lines = [
        "| Configuration | Gateways | Mean cores per gateway | Max cores | CPU limit | Utilization |",
        "|---|---:|---:|---:|---:|---:|",
    ]
    for label, items in groups.items():
        mean_cores = mean(float(item["mean_cores"]) for item in items)
        max_cores = max(float(item["max_cores"]) for item in items)
        limit = items[0]["cpu_limit"]
        try:
            utilization = f"{100 * mean_cores / float(limit):.0f}%"
        except (ValueError, ZeroDivisionError):
            utilization = "n/a"
        lines.append(
            f"| {label} | {items[0]['gateways']} | {mean_cores:.3f} | {max_cores:.3f} | {limit} | {utilization} |"
        )
    return "\n".join(lines) + "\n"


def main(argv: Sequence[str]) -> None:
    if len(argv) == 7 and argv[0] == "record":
        record(Path(argv[1]), *argv[2:])
    elif len(argv) == 2 and argv[0] == "summarize":
        path = Path(argv[1])
        if not path.exists():
            print("No gateway CPU samples were recorded.")
            return
        with path.open(newline="", encoding="utf-8") as handle:
            print(summarize(list(csv.DictReader(handle))), end="")
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main(sys.argv[1:])
