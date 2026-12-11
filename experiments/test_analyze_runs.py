import csv
import tempfile
import unittest
from pathlib import Path

import analyze_runs


FIELDS = [
    "Type",
    "Name",
    "Request Count",
    "Failure Count",
    "Requests/s",
    "50%",
    "95%",
    "99%",
]


class AnalyzeRunsTests(unittest.TestCase):
    def write_run(self, root, configuration, run, rps, failures):
        directory = root / configuration
        directory.mkdir(parents=True, exist_ok=True)
        path = directory / f"run-{run:02d}_stats.csv"
        with path.open("w", newline="", encoding="utf-8") as handle:
            writer = csv.DictWriter(handle, fieldnames=FIELDS)
            writer.writeheader()
            writer.writerow(
                {
                    "Type": "POST",
                    "Name": "support-bot",
                    "Request Count": 100,
                    "Failure Count": failures,
                    "Requests/s": rps,
                }
            )
            writer.writerow(
                {
                    "Type": "",
                    "Name": "Aggregated",
                    "Request Count": 300,
                    "Failure Count": failures,
                    "Requests/s": rps * 3,
                }
            )

    def test_analyze_uses_post_rows_and_creates_artifacts(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "summary.md").write_text("# test\n", encoding="utf-8")
            self.write_run(root, "config-a", 1, 10, 10)
            self.write_run(root, "config-a", 2, 14, 0)

            analyze_runs.analyze_locust(root)

            with (root / "overview.csv").open(
                newline="", encoding="utf-8"
            ) as handle:
                rows = list(csv.DictReader(handle))
            self.assertEqual(len(rows), 1)
            self.assertEqual(rows[0]["runs"], "2")
            self.assertEqual(rows[0]["requests_per_second_mean"], "12.000")
            self.assertEqual(rows[0]["failure_pct_mean"], "5.000")
            self.assertTrue((root / "throughput.svg").exists())
            self.assertTrue((root / "failure-rate.svg").exists())
            self.assertIn(
                "config-a",
                (root / "throughput.svg").read_text(encoding="utf-8"),
            )

    def test_overshoot_analysis_creates_csv_markdown_and_chart(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "summary.md").write_text("# test\n", encoding="utf-8")
            with (root / "overshoot.csv").open(
                "w", newline="", encoding="utf-8"
            ) as handle:
                writer = csv.DictWriter(
                    handle,
                    fieldnames=[
                        "workers",
                        "limiter",
                        "admitted_tokens",
                        "overshoot_pct",
                        "duration_ms",
                    ],
                )
                writer.writeheader()
                writer.writerow(
                    {
                        "workers": 10,
                        "limiter": "redis",
                        "admitted_tokens": 1000,
                        "overshoot_pct": 0,
                        "duration_ms": 20,
                    }
                )

            analyze_runs.analyze_overshoot(root)

            with (root / "rate-limit-overview.csv").open(
                newline="", encoding="utf-8"
            ) as handle:
                rows = list(csv.DictReader(handle))
            self.assertEqual(rows[0]["limiter"], "redis")
            self.assertEqual(rows[0]["overshoot_pct_mean"], "0.000")
            self.assertTrue((root / "overshoot.svg").exists())


if __name__ == "__main__":
    unittest.main()
