"""Warm up the gateways, wait for the budget to refill, then send one burst.

The reservation experiment uses this to count how many requests of a single
burst each RESERVE_MODE admits. Every request in the burst would fit in the
app's budget if only its real usage were counted, so a request rejected as
over_budget is a false rejection caused by reserving too much up front.

  reservation_burst.py run <csv> <label> <repetition> <lb-url>
  reservation_burst.py summarize <csv> [<chart.svg>]

Settings (environment): BURST_APP (heavy-batch), BURST_SIZE (100),
BURST_MAX_TOKENS (512), WARMUP_REQUESTS (80), WARMUP_CONCURRENCY (8),
REFILL_WAIT_SECONDS (45).
"""

from __future__ import annotations

import csv
import json
import os
import sys
import threading
import time
import urllib.error
import urllib.request
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from statistics import mean
from typing import Sequence

# Same prompt as loadtest/locustfile.py.
PROMPT = "Please answer this question about distributed systems in detail. " * 4
FIELDS = ("label", "repetition", "burst_size", "served", "over_budget", "other", "used_tokens", "warmup_served")


def send(lb_url: str, app: str, max_tokens: int) -> tuple[int, str, int]:
    """Sends one non-streamed request. Returns (status, error code, tokens used)."""
    body = json.dumps({
        "messages": [{"role": "user", "content": PROMPT}],
        "max_tokens": max_tokens,
        "stream": False,
    }).encode()
    request = urllib.request.Request(
        lb_url.rstrip("/") + "/v1/chat/completions",
        data=body,
        headers={"Content-Type": "application/json", "X-App-ID": app},
    )
    try:
        with urllib.request.urlopen(request, timeout=120) as reply:
            usage = json.load(reply).get("usage", {})
            return reply.status, "", usage.get("prompt_tokens", 0) + usage.get("completion_tokens", 0)
    except urllib.error.HTTPError as error:
        try:
            code = json.load(error).get("error", "")
        except ValueError:
            code = ""
        return error.code, code, 0
    except OSError as error:
        return 0, type(error).__name__, 0


def count(results: Sequence[tuple[int, str, int]]) -> dict[str, int]:
    served = [r for r in results if r[0] == 200]
    over_budget = [r for r in results if r[0] == 429 and r[1] == "over_budget"]
    return {
        "served": len(served),
        "over_budget": len(over_budget),
        "other": len(results) - len(served) - len(over_budget),
        "used_tokens": sum(r[2] for r in served),
    }


def burst(lb_url: str, app: str, max_tokens: int, size: int) -> list[tuple[int, str, int]]:
    """Sends size requests that all start at the same moment."""
    start = threading.Barrier(size)
    results: list[tuple[int, str, int]] = [(0, "", 0)] * size

    def one(index: int) -> None:
        start.wait()
        results[index] = send(lb_url, app, max_tokens)

    threads = [threading.Thread(target=one, args=(i,)) for i in range(size)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()
    return results


def run(path: Path, label: str, repetition: str, lb_url: str) -> None:
    app = os.getenv("BURST_APP", "heavy-batch")
    size = int(os.getenv("BURST_SIZE", "100"))
    max_tokens = int(os.getenv("BURST_MAX_TOKENS", "512"))
    warmup = int(os.getenv("WARMUP_REQUESTS", "80"))
    concurrency = int(os.getenv("WARMUP_CONCURRENCY", "8"))
    wait = float(os.getenv("REFILL_WAIT_SECONDS", "45"))

    # In average mode every gateway needs some finished replies before it
    # stops reserving max_tokens; the same warm-up runs in both modes.
    print(f"Warm-up: {warmup} requests to {app}")
    with ThreadPoolExecutor(max_workers=concurrency) as pool:
        warm = count(list(pool.map(lambda _: send(lb_url, app, max_tokens), range(warmup))))
    print(f"Warm-up served {warm['served']}; waiting {wait:.0f} s for the budget to refill")
    time.sleep(wait)

    print(f"Burst: {size} requests at once")
    result = count(burst(lb_url, app, max_tokens, size))
    print(f"Served {result['served']}, rejected over budget {result['over_budget']}, other {result['other']}")

    new_file = not path.exists()
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", newline="", encoding="utf-8") as handle:
        writer = csv.writer(handle)
        if new_file:
            writer.writerow(FIELDS)
        writer.writerow([label, repetition, size, result["served"], result["over_budget"],
                         result["other"], result["used_tokens"], warm["served"]])


def summarize(rows: Sequence[dict]) -> tuple[str, list[tuple[str, float, float]]]:
    groups: dict[str, list[dict]] = defaultdict(list)
    for row in rows:
        groups[row["label"]].append(row)
    lines = [
        "| Configuration | Runs | Burst size | Served | Rejected over budget | Other errors | Tokens used by served |",
        "|---|---:|---:|---:|---:|---:|---:|",
    ]
    chart = []
    for label, items in groups.items():
        avg = {field: mean(float(item[field]) for item in items)
               for field in ("burst_size", "served", "over_budget", "other", "used_tokens")}
        lines.append(
            f"| {label} | {len(items)} | {avg['burst_size']:.0f} | {avg['served']:.1f} | {avg['over_budget']:.1f} "
            f"| {avg['other']:.1f} | {avg['used_tokens']:.0f} |"
        )
        chart.append((label, avg["served"], 0.0))
    return "\n".join(lines) + "\n", chart


def main(argv: Sequence[str]) -> None:
    if len(argv) == 5 and argv[0] == "run":
        run(Path(argv[1]), argv[2], argv[3], argv[4])
    elif len(argv) in (2, 3) and argv[0] == "summarize":
        path = Path(argv[1])
        if not path.exists():
            print("No bursts were recorded.")
            return
        with path.open(newline="", encoding="utf-8") as handle:
            table, chart = summarize(list(csv.DictReader(handle)))
        print(table, end="")
        if len(argv) == 3 and chart:
            from analyze_runs import write_bar_chart

            write_bar_chart(Path(argv[2]), "Burst requests served", chart, "requests")
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main(sys.argv[1:])
