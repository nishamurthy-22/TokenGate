"""Summarize Locust ``*_stats.csv`` files without double-counting requests.

Locust records three rows for each logical TokenGate request:

* ``POST`` measures the real HTTP request and is the only row used for request
  throughput and failures.
* ``TTFT`` measures time to first token.
* ``FULL`` measures time to the final token.

The Locust ``Aggregated`` row mixes all three event types and must not be used
for request throughput or failure rates.

Examples:
  python3 experiments/summarize.py results/run1_stats.csv
  python3 experiments/summarize.py --average-label round-robin \
      results/run1_stats.csv results/run2_stats.csv results/run3_stats.csv
"""

from __future__ import annotations

import argparse
import csv
import os
import statistics
from dataclasses import dataclass
from typing import Iterable, Sequence


@dataclass(frozen=True)
class SummaryRow:
    kind: str
    name: str
    requests: float
    failures: float
    failure_pct: float
    requests_per_second: float
    p50_ms: float | None
    p95_ms: float | None
    p99_ms: float | None


def _number(row: dict[str, str], column: str) -> float:
    return float(row.get(column, "") or 0)


def _latency(row: dict[str, str], column: str) -> float | None:
    value = row.get(column, "")
    return float(value) if value not in (None, "") else None


def summarize_file(path: str) -> list[SummaryRow]:
    """Return one real-request total plus per-application TTFT/FULL rows."""
    with open(path, newline="", encoding="utf-8") as handle:
        raw_rows = list(csv.DictReader(handle))

    post_rows = [
        row
        for row in raw_rows
        if row.get("Type") == "POST" and row.get("Name") != "Aggregated"
    ]
    requests = sum(_number(row, "Request Count") for row in post_rows)
    failures = sum(_number(row, "Failure Count") for row in post_rows)
    output = [
        SummaryRow(
            kind="POST",
            name="all-apps",
            requests=requests,
            failures=failures,
            failure_pct=(100 * failures / requests if requests else 0),
            requests_per_second=sum(
                _number(row, "Requests/s") for row in post_rows
            ),
            # Percentiles cannot be reconstructed correctly by combining the
            # per-application POST rows, so leave them blank instead of using
            # Locust's triple-counted Aggregated row.
            p50_ms=None,
            p95_ms=None,
            p99_ms=None,
        )
    ]

    for row in raw_rows:
        kind = row.get("Type", "")
        name = row.get("Name", "")
        if kind not in ("TTFT", "FULL") or name == "Aggregated":
            continue
        row_requests = _number(row, "Request Count")
        row_failures = _number(row, "Failure Count")
        output.append(
            SummaryRow(
                kind=kind,
                name=name,
                requests=row_requests,
                failures=row_failures,
                failure_pct=(
                    100 * row_failures / row_requests if row_requests else 0
                ),
                requests_per_second=_number(row, "Requests/s"),
                p50_ms=_latency(row, "50%"),
                p95_ms=_latency(row, "95%"),
                p99_ms=_latency(row, "99%"),
            )
        )
    return output


def _format_number(value: float | None, digits: int = 1) -> str:
    if value is None:
        return "-"
    return f"{value:.{digits}f}"


def _print_table(columns: Sequence[str], rows: Iterable[Sequence[str]]) -> None:
    print("| " + " | ".join(columns) + " |")
    print("|" + "---|" * len(columns))
    for row in rows:
        print("| " + " | ".join(row) + " |")


def print_runs(paths: Sequence[str]) -> None:
    columns = [
        "run",
        "type",
        "name",
        "requests",
        "failures",
        "fail_%",
        "req/s",
        "p50_ms",
        "p95_ms",
        "p99_ms",
    ]
    values = []
    for path in paths:
        run = os.path.basename(path).removesuffix("_stats.csv")
        for row in summarize_file(path):
            values.append(
                [
                    run,
                    row.kind,
                    row.name,
                    _format_number(row.requests, 0),
                    _format_number(row.failures, 0),
                    _format_number(row.failure_pct),
                    _format_number(row.requests_per_second),
                    _format_number(row.p50_ms, 0),
                    _format_number(row.p95_ms, 0),
                    _format_number(row.p99_ms, 0),
                ]
            )
    _print_table(columns, values)


def _mean(values: Sequence[float | None]) -> float | None:
    present = [value for value in values if value is not None]
    return statistics.mean(present) if present else None


def _sample_stdev(values: Sequence[float | None]) -> float | None:
    present = [value for value in values if value is not None]
    if not present:
        return None
    return statistics.stdev(present) if len(present) > 1 else 0


def print_average(label: str, paths: Sequence[str]) -> None:
    """Average repeated runs of one configuration and show variability."""
    grouped: dict[tuple[str, str], list[SummaryRow]] = {}
    for path in paths:
        for row in summarize_file(path):
            grouped.setdefault((row.kind, row.name), []).append(row)

    columns = [
        "configuration",
        "type",
        "name",
        "runs",
        "requests_mean",
        "fail_%_mean",
        "req/s_mean",
        "req/s_sd",
        "p50_mean",
        "p95_mean",
        "p95_sd",
        "p99_mean",
    ]
    values = []
    for (kind, name), rows in sorted(grouped.items()):
        p50 = [row.p50_ms for row in rows]
        p95 = [row.p95_ms for row in rows]
        p99 = [row.p99_ms for row in rows]
        values.append(
            [
                label,
                kind,
                name,
                str(len(rows)),
                _format_number(statistics.mean(row.requests for row in rows)),
                _format_number(
                    statistics.mean(row.failure_pct for row in rows)
                ),
                _format_number(
                    statistics.mean(row.requests_per_second for row in rows)
                ),
                _format_number(
                    _sample_stdev(
                        [row.requests_per_second for row in rows]
                    )
                ),
                _format_number(_mean(p50)),
                _format_number(_mean(p95)),
                _format_number(_sample_stdev(p95)),
                _format_number(_mean(p99)),
            ]
        )
    _print_table(columns, values)


def parse_args(argv: Sequence[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--average-label",
        metavar="NAME",
        help="treat all input files as repetitions of one configuration",
    )
    parser.add_argument("paths", nargs="+", help="Locust *_stats.csv files")
    return parser.parse_args(argv)


def main(argv: Sequence[str] | None = None) -> None:
    args = parse_args(argv)
    if args.average_label:
        print_average(args.average_label, args.paths)
    else:
        print_runs(args.paths)


if __name__ == "__main__":
    main()
