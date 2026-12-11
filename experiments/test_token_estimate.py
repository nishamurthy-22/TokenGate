import unittest

import token_estimate


class TokenEstimateTest(unittest.TestCase):
    def test_matches_gateway_formula(self):
        # Same cases as internal/api: 11 bytes -> 3 tokens.
        self.assertEqual(token_estimate.estimate_tokens("abcdefghabc"), 3)
        self.assertEqual(token_estimate.estimate_tokens(""), 0)

    def test_counts_utf8_bytes_like_go(self):
        # "é" is 2 bytes and "分" is 3 bytes in UTF-8, as Go's len() counts them.
        self.assertEqual(token_estimate.estimate_tokens("é"), 1)
        self.assertEqual(token_estimate.estimate_tokens("分分分分"), 3)

    def test_row_reports_signed_error(self):
        item = token_estimate.row("english", "a" * 40, 8)
        self.assertEqual(item["estimated_tokens"], 10)
        self.assertEqual(item["error_tokens"], 2)
        self.assertEqual(item["error_pct"], 25.0)

    def test_markdown_table(self):
        rows = [token_estimate.row("code", "x" * 40, 12)]
        table = token_estimate.markdown(rows, "llama3.2:3b")
        self.assertIn("| code | 40 | 40 | 10 | 12 | -2 | -16.7% |", table)
        self.assertIn("Mean absolute error: 16.7%", table)

    def test_every_sample_has_text(self):
        self.assertGreaterEqual(len(token_estimate.SAMPLES), 5)
        for category, text in token_estimate.SAMPLES:
            self.assertTrue(category and text.strip())


if __name__ == "__main__":
    unittest.main()
