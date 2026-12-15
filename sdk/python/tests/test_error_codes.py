import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from levelrail import APIError, error_codes, is_code


class ErrorCodesTest(unittest.TestCase):
    def test_is_code_matches_api_error(self) -> None:
        err = APIError(429, "slow down", code="rate_limited")
        self.assertTrue(is_code(err, error_codes.RATE_LIMITED))
        self.assertFalse(is_code(err, error_codes.NOT_FOUND))
        self.assertFalse(is_code(ValueError("x"), error_codes.RATE_LIMITED))

    def test_all_codes_listed(self) -> None:
        self.assertIn(error_codes.STEP_UP_REQUIRED, error_codes.ALL_CODES)


if __name__ == "__main__":
    unittest.main()
