import json
import os
import sys
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))

from levelrail import Client, DeployError, DeployTimeoutError  # noqa: E402


class Handler(BaseHTTPRequestHandler):
    release = threading.Event()
    blips = 0

    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.path.endswith("/logs"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            self.wfile.write(b': connected\n\ndata: {"line": "building", "stream": "stdout"}\n\n')
            self.wfile.flush()
            Handler.release.wait(5)
            return
        app = self.path.split("/")[4]
        if app == "blip":
            Handler.blips += 1
            if Handler.blips == 1:
                self.send_response(502)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            app = "ok"
        outcome = {"ok": "healthy", "bad": "failed"}.get(app, "in_progress")
        raw = json.dumps({"id": "d1", "outcome": outcome, "failure": {"cause": "boom"}}).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)


class DeployTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.srv = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        cls.srv.daemon_threads = True
        threading.Thread(target=cls.srv.serve_forever, daemon=True).start()
        cls.client = Client("http://127.0.0.1:%d" % cls.srv.server_port, "tok", timeout=5)

    @classmethod
    def tearDownClass(cls):
        Handler.release.set()
        cls.srv.shutdown()
        cls.srv.server_close()

    def test_wait(self):
        self.assertEqual(self.client.wait_for_deploy("ok", interval=0.01)["id"], "d1")
        with self.assertRaises(DeployError) as ctx:
            self.client.wait_for_deploy("bad", interval=0.01)
        self.assertEqual(ctx.exception.reason, "boom")
        with self.assertRaises(DeployTimeoutError):
            self.client.wait_for_deploy("slow", timeout=0.05, interval=0.01)

    def test_wait_rides_out_a_bad_gateway(self):
        Handler.blips = 0
        client = Client("http://127.0.0.1:%d" % self.srv.server_port, "tok", timeout=5, max_retries=0)
        self.assertEqual(client.wait_for_deploy("blip", interval=0.01)["id"], "d1")

    def test_follow_ends_after_finished_and_quiet(self):
        lines = [e["line"] for e in self.client.follow_deploy_log("ok", interval=0.05, quiet=0.1)]
        self.assertEqual(lines, ["building"])


if __name__ == "__main__":
    unittest.main()
