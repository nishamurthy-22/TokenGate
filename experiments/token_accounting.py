"""Record and summarize per-app token accounting from Prometheus.

The reservation experiment uses this to compare RESERVE_MODE=max with
RESERVE_MODE=average: how many requests were served or rejected for budget,
and how many tokens were reserved, used, refunded and charged as overshoot.

  token_accounting.py record <csv> <label> <repetition> <prometheus-url>
  token_accounting.py summarize <csv>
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

TOKEN_TYPES = ("reserved", "used", "refunded", "overshoot")
FIELDS = ("label", "repetition", "app_id", "served", "over_budget") + TOKEN_TYPES

QUERIES = {
    "tokens": "sum by (app_id, type) (tg_tokens_total)",
    "over_budget": 'sum by (app_id) (tg_rejections_total{reason="over_budget"})',
    "served": 'sum by (app_id) (tg_requests_total{status="200"})',
}


def query_url(prometheus_url: str, query: str) -> str:
    return prometheus_url.rstrip("/") + "/api/v1/query?" + urllib.parse.urlencode({"query": query})


def samples(response: dict) -> list[tuple[dict, float]]:
    if response.get("status") != "success":
        raise ValueError(f"Prometheus query failed: {response.get('error', 'unknown error')}")
    return [(item["metric"], float(item["value"][1])) for item in response["data"]["result"]]


def build_rows(results: dict[str, list[tuple[dict, float]]]) -> dict[str, dict[str, float]]:
    """Turns the three query results into one row of numbers per app."""
    apps: dict[str, dict[str, float]] = defaultdict(lambda: dict.fromkeys(FIELDS[3:], 0.0))
    for metric, value in results.get("tokens", []):
        if metric.get("type") in TOKEN_TYPES:
            apps[metric.get("app_id", "unknown")][metric["type"]] = value
    for name in ("over_budget", "served"):
        for metric, value in results.get(name, []):
            apps[metric.get("app_id", "unknown")][name] = value
    apps.pop("unknown", None)
    return dict(apps)


def record(path: Path, label: str, repetition: str, prometheus_url: str) -> None:
    results = {}
    try:
        for name, query in QUERIES.items():
            with urllib.request.urlopen(query_url(prometheus_url, query), timeout=10) as reply:
                results[name] = samples(json.load(reply))
    except (OSError, ValueError, KeyError) as error:
        print(f"Could not read token accounting from Prometheus: {error}", file=sys.stderr)
        return
    rows = build_rows(results)
    if not rows:
        print("Prometheus returned no token accounting samples", file=sys.stderr)
        return
    new_file = not path.exists()
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", newline="", encoding="utf-8") as handle:
        writer = csv.writer(handle)
        if new_file:
            writer.writerow(FIELDS)
        for app in sorted(rows):
            writer.writerow([label, repetition, app] + [f"{rows[app][field]:.0f}" for field in FIELDS[3:]])


def summarize(rows: Sequence[dict]) -> str:
    groups: dict[tuple[str, str], list[dict]] = defaultdict(list)
    for row in rows:
        groups[(row["label"], row["app_id"])].append(row)
    lines = [
        "Averages per run. Held per request is reserved tokens divided by served requests.",
        "",
        "| Configuration | App | Served | Rejected over budget | Reserved | Used | Refunded | Overshoot | Held per request |",
        "|---|---|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for (label, app), items in groups.items():
        avg = {field: mean(float(item[field]) for item in items) for field in FIELDS[3:]}
        # Reserved also includes admitted requests that later failed; there
        # are no injected faults in this experiment, so served is close enough.
        held = f"{avg['reserved'] / avg['served']:.0f}" if avg["served"] else "n/a"
        lines.append(
            f"| {label} | {app} | {avg['served']:.0f} | {avg['over_budget']:.0f} | {avg['reserved']:.0f} "
            f"| {avg['used']:.0f} | {avg['refunded']:.0f} | {avg['overshoot']:.0f} | {held} |"
        )
    return "\n".join(lines) + "\n"


def main(argv: Sequence[str]) -> None:
    if len(argv) == 5 and argv[0] == "record":
        record(Path(argv[1]), *argv[2:])
    elif len(argv) == 2 and argv[0] == "summarize":
        path = Path(argv[1])
        if not path.exists():
            print("No token accounting was recorded.")
            return
        with path.open(newline="", encoding="utf-8") as handle:
            print(summarize(list(csv.DictReader(handle))), end="")
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main(sys.argv[1:])
