import tempfile
import unittest
from pathlib import Path

import gateway_cpu


class GatewayCpuTest(unittest.TestCase):
    def test_reads_cores_per_gateway(self):
        response = {
            "status": "success",
            "data": {"result": [
                {"metric": {"instance": "a:8000"}, "value": [1, "0.240"]},
                {"metric": {"instance": "b:8000"}, "value": [1, "0.180"]},
            ]},
        }
        self.assertEqual(gateway_cpu.cores_per_gateway(response), [0.24, 0.18])

    def test_failed_query_raises(self):
        with self.assertRaises(ValueError):
            gateway_cpu.cores_per_gateway({"status": "error", "error": "bad query"})

    def test_query_uses_window(self):
        url = gateway_cpu.query_url("http://localhost:9090/", "60s")
        self.assertTrue(url.startswith("http://localhost:9090/api/v1/query?query="))
        self.assertIn("60s", url)

    def test_summary_averages_repetitions(self):
        rows = [
            {"label": "users100-gw1", "repetition": "1", "gateways": "1", "mean_cores": "0.240", "max_cores": "0.240", "cpu_limit": "0.25"},
            {"label": "users100-gw1", "repetition": "2", "gateways": "1", "mean_cores": "0.220", "max_cores": "0.220", "cpu_limit": "0.25"},
        ]
        table = gateway_cpu.summarize(rows)
        self.assertIn("| users100-gw1 | 1 | 0.230 | 0.240 | 0.25 | 92% |", table)

    def test_summary_without_numeric_limit(self):
        rows = [{"label": "aws", "repetition": "1", "gateways": "2", "mean_cores": "1.5", "max_cores": "1.9", "cpu_limit": "node"}]
        self.assertIn("| node | n/a |", gateway_cpu.summarize(rows))

    def test_record_skips_when_prometheus_is_down(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "gateway_cpu.csv"
            gateway_cpu.record(path, "x", "1", "http://127.0.0.1:9", "60s", "0.25")
            self.assertFalse(path.exists())


if __name__ == "__main__":
    unittest.main()
