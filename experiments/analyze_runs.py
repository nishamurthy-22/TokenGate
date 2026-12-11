"""Create aggregate CSV, Markdown, and dependency-free SVG experiment charts."""

from __future__ import annotations

import csv
import html
import statistics
import sys
from collections import defaultdict
from dataclasses import dataclass
from pathlib import Path
from typing import Iterable, Sequence

import summarize


@dataclass(frozen=True)
class Overview:
    configuration: str
    runs: int
    requests_mean: float
    failure_pct_mean: float
    requests_per_second_mean: float
    requests_per_second_sd: float


def locust_overview(root: Path) -> list[Overview]:
    grouped = defaultdict(list)
    for path in sorted(root.rglob("*_stats.csv")):
        post = next(
            row
            for row in summarize.summarize_file(str(path))
            if row.kind == "POST" and row.name == "all-apps"
        )
        configuration = str(path.parent.relative_to(root))
        grouped[configuration].append(post)

    output = []
    for configuration, rows in sorted(grouped.items()):
        rates = [row.requests_per_second for row in rows]
        output.append(
            Overview(
                configuration=configuration,
                runs=len(rows),
                requests_mean=statistics.mean(row.requests for row in rows),
                failure_pct_mean=statistics.mean(row.failure_pct for row in rows),
                requests_per_second_mean=statistics.mean(rates),
                requests_per_second_sd=(
                    statistics.stdev(rates) if len(rates) > 1 else 0
                ),
            )
        )
    return output


def write_overview_csv(path: Path, rows: Sequence[Overview]) -> None:
    with path.open("w", newline="", encoding="utf-8") as handle:
        writer = csv.writer(handle)
        writer.writerow(
            [
                "configuration",
                "runs",
                "requests_mean",
                "failure_pct_mean",
                "requests_per_second_mean",
                "requests_per_second_sd",
            ]
        )
        for row in rows:
            writer.writerow(
                [
                    row.configuration,
                    row.runs,
                    f"{row.requests_mean:.2f}",
                    f"{row.failure_pct_mean:.3f}",
                    f"{row.requests_per_second_mean:.3f}",
                    f"{row.requests_per_second_sd:.3f}",
                ]
            )


def append_overview_markdown(path: Path, rows: Sequence[Overview]) -> None:
    with path.open("a", encoding="utf-8") as handle:
        handle.write("\n## Real-request overview\n\n")
        handle.write(
            "| configuration | runs | requests mean | failure % mean | req/s mean | req/s SD |\n"
        )
        handle.write("|---|---:|---:|---:|---:|---:|\n")
        for row in rows:
            handle.write(
                f"| {row.configuration} | {row.runs} | {row.requests_mean:.1f} | "
                f"{row.failure_pct_mean:.2f} | {row.requests_per_second_mean:.2f} | "
                f"{row.requests_per_second_sd:.2f} |\n"
            )


def write_bar_chart(
    path: Path,
    title: str,
    rows: Sequence[tuple[str, float, float]],
    unit: str,
) -> None:
    width = 1000
    left = 300
    bar_width = 560
    row_height = 46
    height = 100 + row_height * max(1, len(rows))
    maximum = max((value + deviation for _, value, deviation in rows), default=1)
    maximum = maximum or 1
    elements = [
        f'<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="{height}" viewBox="0 0 {width} {height}">',
        '<rect width="100%" height="100%" fill="white"/>',
        f'<text x="24" y="36" font-family="Arial" font-size="22" font-weight="bold">{html.escape(title)}</text>',
    ]
    for index, (label, value, deviation) in enumerate(rows):
        y = 70 + index * row_height
        scaled = bar_width * value / maximum
        error = bar_width * deviation / maximum
        elements.extend(
            [
                f'<text x="{left - 12}" y="{y + 20}" text-anchor="end" font-family="Arial" font-size="14">{html.escape(label)}</text>',
                f'<rect x="{left}" y="{y}" width="{scaled:.2f}" height="26" rx="3" fill="#2563eb"/>',
                f'<line x1="{left + scaled - error:.2f}" y1="{y + 13}" x2="{left + scaled + error:.2f}" y2="{y + 13}" stroke="#111827" stroke-width="2"/>',
                f'<text x="{left + scaled + max(error, 8) + 8:.2f}" y="{y + 20}" font-family="Arial" font-size="14">{value:.2f} {html.escape(unit)}</text>',
            ]
        )
    elements.append("</svg>")
    path.write_text("\n".join(elements) + "\n", encoding="utf-8")


def analyze_locust(root: Path) -> None:
    rows = locust_overview(root)
    if not rows:
        return
    write_overview_csv(root / "overview.csv", rows)
    append_overview_markdown(root / "summary.md", rows)
    write_bar_chart(
        root / "throughput.svg",
        "Real request throughput (mean ± sample SD)",
        [
            (
                row.configuration,
                row.requests_per_second_mean,
                row.requests_per_second_sd,
            )
            for row in rows
        ],
        "req/s",
    )
    write_bar_chart(
        root / "failure-rate.svg",
        "Real request failure rate (mean)",
        [(row.configuration, row.failure_pct_mean, 0) for row in rows],
        "%",
    )


def analyze_overshoot(root: Path) -> None:
    source = root / "overshoot.csv"
    if not source.exists():
        return
    grouped = defaultdict(list)
    with source.open(newline="", encoding="utf-8") as handle:
        for row in csv.DictReader(handle):
            grouped[(row["workers"], row["limiter"])].append(row)

    overview_rows = []
    summary_path = root / "summary.md"
    with summary_path.open("a", encoding="utf-8") as summary:
        summary.write("\n## Rate-limit overview\n\n")
        summary.write(
            "| workers | limiter | runs | admitted tokens mean | overshoot % mean | duration ms mean |\n"
        )
        summary.write("|---:|---|---:|---:|---:|---:|\n")
        chart_rows = []
        for (workers, limiter), rows in sorted(
            grouped.items(), key=lambda item: (int(item[0][0]), item[0][1])
        ):
            admitted = statistics.mean(float(row["admitted_tokens"]) for row in rows)
            overshoot = statistics.mean(float(row["overshoot_pct"]) for row in rows)
            duration = statistics.mean(float(row["duration_ms"]) for row in rows)
            summary.write(
                f"| {workers} | {limiter} | {len(rows)} | {admitted:.1f} | "
                f"{overshoot:.2f} | {duration:.1f} |\n"
            )
            chart_rows.append((f"{workers} / {limiter}", overshoot, 0))
            overview_rows.append(
                (workers, limiter, len(rows), admitted, overshoot, duration)
            )
    with (root / "rate-limit-overview.csv").open(
        "w", newline="", encoding="utf-8"
    ) as handle:
        writer = csv.writer(handle)
        writer.writerow(
            [
                "workers",
                "limiter",
                "runs",
                "admitted_tokens_mean",
                "overshoot_pct_mean",
                "duration_ms_mean",
            ]
        )
        for workers, limiter, runs, admitted, overshoot, duration in overview_rows:
            writer.writerow(
                [
                    workers,
                    limiter,
                    runs,
                    f"{admitted:.3f}",
                    f"{overshoot:.3f}",
                    f"{duration:.3f}",
                ]
            )
    write_bar_chart(
        root / "overshoot.svg",
        "Token budget overshoot",
        chart_rows,
        "%",
    )


def main(argv: Iterable[str] | None = None) -> None:
    args = list(sys.argv[1:] if argv is None else argv)
    if len(args) != 1:
        raise SystemExit("usage: analyze_runs.py <run-root>")
    root = Path(args[0])
    analyze_locust(root)
    analyze_overshoot(root)


if __name__ == "__main__":
    main()
