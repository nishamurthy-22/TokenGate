"""Measure how far TokenGate's prompt-token estimate is from a real tokenizer.

The gateway estimates prompt tokens as the UTF-8 byte length of the message
text divided by 4, rounded up (api.EstimatePromptTokens). This script sends
sample prompts of different kinds to a local Ollama model and compares that
estimate with the model's own prompt token count.

  ollama pull llama3.2:3b
  python3 experiments/token_estimate.py

Settings: OLLAMA_URL (default http://localhost:11434), OLLAMA_MODEL
(default llama3.2:3b), RESULTS_ROOT (default experiments/runs/token_estimate/<time>).
"""

from __future__ import annotations

import csv
import json
import os
import sys
import urllib.request
from datetime import datetime, timezone
from pathlib import Path
from statistics import mean
from typing import Sequence

SAMPLES = [
    ("english", "A distributed system spreads work across many machines that talk over a "
                "network. When one machine fails or slows down, the others keep serving "
                "requests, so users rarely notice. The hard part is agreeing on shared state, "
                "such as how many tokens each application has left this minute."),
    ("code", "def reserve(bucket, cost):\n"
             "    if bucket.tokens < cost:\n"
             "        return False\n"
             "    bucket.tokens -= cost\n"
             "    return True\n\n"
             "for app_id, quota in quotas.items():\n"
             "    print(f\"{app_id}: {quota['capacity']} tokens, refill {quota['refill_per_sec']}/s\")\n"),
    ("json", '{"apps": {"support-bot": {"capacity": 20000, "refill_per_sec": 500}, '
             '"summarizer": {"capacity": 50000, "refill_per_sec": 1000}}, '
             '"backends": [{"id": "backend-fast", "url": "http://backend-fast:9000"}, '
             '{"id": "backend-slow", "url": "http://backend-slow:9000"}]}'),
    ("numbers_ids", "Request 7f3c2a91-4b6e-4d2f-9c1a-0e5b8d7f6a21 reserved 4096 tokens at "
                    "2026-12-10T18:42:07Z; settled 1873 used, 2223 refunded, gateway gw-3, "
                    "backend 10.0.42.17:9001, latency p99 1834.5 ms."),
    ("spanish", "Los sistemas distribuidos reparten el trabajo entre muchas máquinas para que "
                "el servicio siga funcionando aunque una de ellas falle."),
    ("hindi", "वितरित प्रणालियाँ कई मशीनों पर एक साथ काम करती हैं। जब एक मशीन विफल हो जाती है, "
              "तो बाकी मशीनें काम जारी रखती हैं, इसलिए उपयोगकर्ता को सेवा मिलती रहती है।"),
    ("chinese", "分布式系统由多台计算机组成，它们通过网络协同工作。当一台机器出现故障时，"
                "其他机器可以继续提供服务，因此用户几乎不会察觉到中断。"),
]


def estimate_tokens(text: str) -> int:
    """Same formula as the gateway: UTF-8 bytes / 4, rounded up."""
    return (len(text.encode("utf-8")) + 3) // 4


def actual_tokens(base_url: str, model: str, text: str) -> int:
    """Prompt token count reported by Ollama for the raw text (no chat template)."""
    body = json.dumps({
        "model": model,
        "prompt": text,
        "raw": True,
        "stream": False,
        "options": {"num_predict": 1},
    }).encode("utf-8")
    request = urllib.request.Request(
        base_url.rstrip("/") + "/api/generate",
        data=body,
        headers={"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(request, timeout=300) as reply:
        result = json.load(reply)
    if "prompt_eval_count" not in result:
        raise ValueError(f"Ollama did not report prompt_eval_count: {result}")
    return int(result["prompt_eval_count"])


def row(category: str, text: str, actual: int) -> dict:
    estimate = estimate_tokens(text)
    return {
        "category": category,
        "characters": len(text),
        "utf8_bytes": len(text.encode("utf-8")),
        "estimated_tokens": estimate,
        "actual_tokens": actual,
        "error_tokens": estimate - actual,
        "error_pct": round(100 * (estimate - actual) / actual, 1) if actual else 0.0,
    }


def markdown(rows: Sequence[dict], model: str) -> str:
    lines = [
        f"Model: `{model}`. Error = estimate - actual; positive means the gateway over-reserves.",
        "",
        "| Prompt kind | Characters | UTF-8 bytes | Estimated tokens | Actual tokens | Error | Error % |",
        "|---|---:|---:|---:|---:|---:|---:|",
    ]
    for item in rows:
        lines.append(
            f"| {item['category']} | {item['characters']} | {item['utf8_bytes']} | "
            f"{item['estimated_tokens']} | {item['actual_tokens']} | {item['error_tokens']:+d} | "
            f"{item['error_pct']:+.1f}% |"
        )
    lines.append("")
    lines.append(f"Mean absolute error: {mean(abs(item['error_pct']) for item in rows):.1f}%")
    return "\n".join(lines) + "\n"


def main() -> None:
    base_url = os.getenv("OLLAMA_URL", "http://localhost:11434")
    model = os.getenv("OLLAMA_MODEL", "llama3.2:3b")
    root = Path(__file__).resolve().parent.parent
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    out_dir = Path(os.getenv("RESULTS_ROOT", root / "experiments" / "runs" / "token_estimate" / stamp))

    rows = []
    for category, text in SAMPLES:
        try:
            rows.append(row(category, text, actual_tokens(base_url, model, text)))
        except (OSError, ValueError) as error:
            raise SystemExit(f"Could not get a token count from Ollama at {base_url}: {error}")

    out_dir.mkdir(parents=True, exist_ok=True)
    with (out_dir / "token_estimate.csv").open("w", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)
    summary = markdown(rows, model)
    (out_dir / "summary.md").write_text("# Prompt token estimate check\n\n" + summary, encoding="utf-8")
    print(summary, end="")
    print(f"Results: {out_dir}")


if __name__ == "__main__":
    main()
