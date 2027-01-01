import json
import os
import sys
import threading
import time
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from levelrail import APIError, Client  # noqa: E402

with open(os.path.join(os.path.dirname(__file__), "..", "..", "fixtures", "contract.json")) as fh:
    FX = json.load(fh)


class Handler(BaseHTTPRequestHandler):
    mode = "error"
    keys = []
    calls = 0

    def log_message(self, *args):
        pass

    def _send(self, code, body, headers=None):
        raw = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        for k, v in (headers or {}).items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(raw)

    def _handle(self):
        n = int(self.headers.get("Content-Length") or 0)
        if n:
            self.rfile.read(n)
        if Handler.mode == "limited":
            Handler.calls += 1
            limit = FX["rate_limit"]
            if Handler.calls == 1:
                return self._send(limit["status"], limit["body"], {"Retry-After": str(limit["retry_after_seconds"])})
            return self._send(200, {"name": "web"})
        if Handler.mode == "error":
            return self._send(FX["error"]["status"], FX["error"]["body"])
        if Handler.mode == "pages":
            page = FX["pages"][1 if "cursor=%s" % FX["pages"][0]["next_cursor"] in self.path else 0]
            hdr = {"X-Next-Cursor": page["next_cursor"]} if page["next_cursor"] else {}
            return self._send(200, page["items"], hdr)
        Handler.keys.append(self.headers.get("Idempotency-Key"))
        return self._send(201, {"name": "web"})

    do_GET = do_POST = _handle


class ContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.srv = HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=cls.srv.serve_forever, daemon=True).start()
        cls.client = Client("http://127.0.0.1:%d" % cls.srv.server_port, "tok", timeout=5)

    @classmethod
    def tearDownClass(cls):
        cls.srv.shutdown()
        cls.srv.server_close()

    def test_typed_error(self):
        Handler.mode = "error"
        with self.assertRaises(APIError) as cm:
            self.client.get_app("web")
        e = cm.exception
        self.assertEqual(e.status, FX["error"]["status"])
        self.assertEqual(e.code, "app_name_taken")
        self.assertEqual(e.request_id, "req-contract-1")
        self.assertEqual(e.fix, {"id": "fix.rename_app"})

    def test_paginates_both_pages(self):
        Handler.mode = "pages"
        names = [a["name"] for a in self.client.all_apps(limit=2)]
        self.assertEqual(names, ["a", "b", "c"])

    def test_idempotency_key_replay(self):
        Handler.mode = "create"
        Handler.keys = []
        for _ in range(2):
            self.client.create_app({"name": "web"}, idempotency_key=FX["idempotency_key"])
        self.assertEqual(Handler.keys, [FX["idempotency_key"]] * 2)

    def test_retry_after_429(self):
        Handler.mode = "limited"
        Handler.calls = 0
        start = time.monotonic()
        self.assertEqual(self.client.get_app("web"), {"name": "web"})
        self.assertEqual(Handler.calls, 2)
        self.assertGreaterEqual(time.monotonic() - start, 1)
        Handler.calls = 0
        with self.assertRaises(APIError) as cm:
            self.client.create_app({"name": "web"})
        self.assertEqual((cm.exception.retry_after, Handler.calls), (1.0, 1))


if __name__ == "__main__":
    unittest.main()
