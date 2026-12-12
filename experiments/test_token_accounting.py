import tempfile
import unittest
from pathlib import Path

import token_accounting


def sample(value, **labels):
    return {"metric": labels, "value": [1, str(value)]}


class TokenAccountingTest(unittest.TestCase):
    def test_builds_one_row_per_app(self):
        results = {
            "tokens": token_accounting.samples({"status": "success", "data": {"result": [
                sample(5200, app_id="heavy-batch", type="reserved"),
                sample(3100, app_id="heavy-batch", type="used"),
                sample(2300, app_id="heavy-batch", type="refunded"),
                sample(200, app_id="heavy-batch", type="overshoot"),
                sample(400, app_id="support-bot", type="reserved"),
            ]}}),
            "over_budget": [({"app_id": "heavy-batch"}, 12.0)],
            "served": [({"app_id": "heavy-batch"}, 10.0), ({"app_id": "support-bot"}, 8.0)],
        }
        rows = token_accounting.build_rows(results)
        self.assertEqual(sorted(rows), ["heavy-batch", "support-bot"])
        self.assertEqual(rows["heavy-batch"]["reserved"], 5200)
        self.assertEqual(rows["heavy-batch"]["overshoot"], 200)
        self.assertEqual(rows["heavy-batch"]["over_budget"], 12)
        self.assertEqual(rows["support-bot"]["served"], 8)
        self.assertEqual(rows["support-bot"]["used"], 0)

    def test_unknown_app_is_dropped(self):
        rows = token_accounting.build_rows({"served": [({"app_id": "unknown"}, 3.0)]})
        self.assertEqual(rows, {})

    def test_failed_query_raises(self):
        with self.assertRaises(ValueError):
            token_accounting.samples({"status": "error", "error": "bad query"})

    def test_summary_averages_repetitions(self):
        base = {"label": "reserve-max", "app_id": "heavy-batch", "used": "0", "refunded": "0", "overshoot": "0"}
        rows = [
            dict(base, repetition="1", served="10", over_budget="20", reserved="5000"),
            dict(base, repetition="2", served="30", over_budget="10", reserved="15000"),
        ]
        table = token_accounting.summarize(rows)
        self.assertIn("| reserve-max | heavy-batch | 20 | 15 | 10000 | 0 | 0 | 0 | 500 |", table)

    def test_summary_without_served_requests(self):
        row = {"label": "x", "repetition": "1", "app_id": "a", "served": "0", "over_budget": "5",
               "reserved": "0", "used": "0", "refunded": "0", "overshoot": "0"}
        self.assertIn("| n/a |", token_accounting.summarize([row]))

    def test_record_skips_when_prometheus_is_down(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "token_accounting.csv"
            token_accounting.record(path, "x", "1", "http://127.0.0.1:9")
            self.assertFalse(path.exists())


if __name__ == "__main__":
    unittest.main()
