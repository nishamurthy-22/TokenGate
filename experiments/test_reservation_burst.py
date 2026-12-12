import json
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import reservation_burst


class FakeGateway(BaseHTTPRequestHandler):
    """Admits the first `admit` requests, then answers 429 over_budget."""

    admit = 3
    seen = 0
    lock = threading.Lock()

    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"]))
        with FakeGateway.lock:
            FakeGateway.seen += 1
            admitted = FakeGateway.seen <= FakeGateway.admit
        if admitted:
            status, body = 200, {"usage": {"prompt_tokens": 66, "completion_tokens": 90}}
        else:
            status, body = 429, {"error": "over_budget"}
        data = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass


class ReservationBurstTest(unittest.TestCase):
    def setUp(self):
        FakeGateway.seen = 0
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), FakeGateway)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}"

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def test_burst_counts_served_and_rejected(self):
        result = reservation_burst.count(reservation_burst.burst(self.url, "heavy-batch", 512, 8))
        self.assertEqual(result, {"served": 3, "over_budget": 5, "other": 0, "used_tokens": 3 * 156})

    def test_summary_averages_repetitions(self):
        rows = [
            {"label": "reserve-max", "repetition": "1", "burst_size": "100", "served": "34",
             "over_budget": "66", "other": "0", "used_tokens": "5300", "warmup_served": "80"},
            {"label": "reserve-max", "repetition": "2", "burst_size": "100", "served": "36",
             "over_budget": "64", "other": "0", "used_tokens": "5500", "warmup_served": "80"},
        ]
        table, chart = reservation_burst.summarize(rows)
        self.assertIn("| reserve-max | 2 | 100 | 35.0 | 65.0 | 0.0 | 5400 |", table)
        self.assertEqual(chart, [("reserve-max", 35.0, 0.0)])

    def test_summarize_writes_chart(self):
        with tempfile.TemporaryDirectory() as directory:
            csv_path = Path(directory) / "bursts.csv"
            csv_path.write_text(
                "label,repetition,burst_size,served,over_budget,other,used_tokens,warmup_served\n"
                "reserve-average,1,100,100,0,0,15600,80\n",
                encoding="utf-8",
            )
            svg = Path(directory) / "burst-served.svg"
            reservation_burst.main(["summarize", str(csv_path), str(svg)])
            self.assertTrue(svg.read_text(encoding="utf-8").startswith("<svg"))


class NoGatewayTest(unittest.TestCase):
    def test_unreachable_gateway_counts_as_other(self):
        status, code, used = reservation_burst.send("http://127.0.0.1:9", "heavy-batch", 512)
        self.assertEqual((status, used), (0, 0))
        self.assertTrue(code)
        self.assertEqual(reservation_burst.count([(status, code, used)])["other"], 1)


if __name__ == "__main__":
    unittest.main()
