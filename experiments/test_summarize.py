import csv
import io
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

import summarize


FIELDNAMES = [
    "Type",
    "Name",
    "Request Count",
    "Failure Count",
    "Requests/s",
    "50%",
    "95%",
    "99%",
]


class SummarizeTests(unittest.TestCase):
    def write_stats(self, rows):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        path = Path(directory.name) / "run1_stats.csv"
        with path.open("w", newline="", encoding="utf-8") as handle:
            writer = csv.DictWriter(handle, fieldnames=FIELDNAMES)
            writer.writeheader()
            writer.writerows(rows)
        return str(path)

    def sample_rows(self):
        return [
            {
                "Type": "POST",
                "Name": "support-bot",
                "Request Count": 80,
                "Failure Count": 8,
                "Requests/s": 8,
                "50%": 100,
                "95%": 200,
                "99%": 300,
            },
            {
                "Type": "POST",
                "Name": "summarizer",
                "Request Count": 20,
                "Failure Count": 2,
                "Requests/s": 2,
                "50%": 100,
                "95%": 200,
                "99%": 300,
            },
            {
                "Type": "TTFT",
                "Name": "support-bot",
                "Request Count": 72,
                "Failure Count": 0,
                "Requests/s": 7.2,
                "50%": 160,
                "95%": 410,
                "99%": 420,
            },
            {
                "Type": "FULL",
                "Name": "support-bot",
                "Request Count": 72,
                "Failure Count": 0,
                "Requests/s": 7.2,
                "50%": 400,
                "95%": 1400,
                "99%": 1600,
            },
            {
                "Type": "",
                "Name": "Aggregated",
                "Request Count": 244,
                "Failure Count": 10,
                "Requests/s": 24.4,
                "50%": 200,
                "95%": 1000,
                "99%": 1500,
            },
        ]

    def test_post_total_uses_only_real_requests(self):
        rows = summarize.summarize_file(self.write_stats(self.sample_rows()))
        post = rows[0]
        self.assertEqual(post.kind, "POST")
        self.assertEqual(post.name, "all-apps")
        self.assertEqual(post.requests, 100)
        self.assertEqual(post.failures, 10)
        self.assertEqual(post.failure_pct, 10)
        self.assertEqual(post.requests_per_second, 10)
        self.assertIsNone(post.p50_ms)

    def test_aggregated_row_is_never_emitted(self):
        rows = summarize.summarize_file(self.write_stats(self.sample_rows()))
        self.assertNotIn("Aggregated", [row.name for row in rows])
        self.assertEqual(
            [(row.kind, row.name) for row in rows[1:]],
            [("TTFT", "support-bot"), ("FULL", "support-bot")],
        )

    def test_average_mode_reports_run_count_and_variation(self):
        first = self.write_stats(self.sample_rows())
        second_rows = self.sample_rows()
        second_rows[0]["Requests/s"] = 10
        second_rows[1]["Requests/s"] = 2
        second = self.write_stats(second_rows)

        output = io.StringIO()
        with redirect_stdout(output):
            summarize.print_average("test", [first, second])

        rendered = output.getvalue()
        self.assertIn("req/s_sd", rendered)
        self.assertIn("| test | POST | all-apps | 2 |", rendered)
        self.assertIn("| 11.0 | 1.4 |", rendered)


if __name__ == "__main__":
    unittest.main()
