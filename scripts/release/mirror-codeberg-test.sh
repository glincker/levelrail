#!/usr/bin/env bash
# Runs mirror-codeberg.sh against a local fake Forgejo API and a local bare repo.
# Never talks to a real host.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'kill "${srv:-0}" 2>/dev/null || true; rm -rf "$work"' EXIT

cat >"$work/fake.py" <<'PY'
import json, sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import urlparse, parse_qs

releases = {}
log = open(sys.argv[2], "a")

class H(BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def send(self, code, body=None):
        raw = json.dumps(body if body is not None else {}).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)
    def auth_ok(self):
        return self.headers.get("Authorization") == "token test-token"
    def do_GET(self):
        log.write("GET %s\n" % self.path); log.flush()
        if not self.auth_ok(): return self.send(401)
        p = urlparse(self.path).path
        if "/releases/tags/" in p:
            r = releases.get(p.rsplit("/", 1)[1])
            return self.send(200, r) if r else self.send(404)
        if "/releases/" in p:
            rid = int(p.rsplit("/", 1)[1])
            for r in releases.values():
                if r["id"] == rid: return self.send(200, r)
        self.send(404)
    def do_POST(self):
        n = int(self.headers.get("Content-Length", 0))
        body = self.rfile.read(n)
        p = urlparse(self.path)
        log.write("POST %s\n" % self.path); log.flush()
        if not self.auth_ok(): return self.send(401)
        if p.path.endswith("/wiki/new"): return self.send(201, {})
        if p.path.endswith("/releases"):
            d = json.loads(body)
            r = {"id": len(releases) + 1, "tag_name": d["tag_name"], "assets": []}
            releases[d["tag_name"]] = r
            return self.send(201, r)
        if p.path.endswith("/assets"):
            rid = int(p.path.split("/")[-2])
            for r in releases.values():
                if r["id"] == rid:
                    r["assets"].append({"name": parse_qs(p.query)["name"][0]})
                    return self.send(201, {})
        self.send(404)

HTTPServer(("127.0.0.1", int(sys.argv[1])), H).serve_forever()
PY

port="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
python3 "$work/fake.py" "$port" "$work/requests.log" &
srv=$!
for _ in $(seq 1 50); do curl -s "http://127.0.0.1:${port}/" >/dev/null 2>&1 && break; sleep 0.1; done

git init -q --bare "$work/remote.git"
git init -q -b main "$work/src"
git -C "$work/src" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m init
git -C "$work/src" branch release/v1.2.3
git -C "$work/src" tag v1.2.3
mkdir "$work/src/docs"
printf -- '---\ntitle: Home\n---\nSee [install](install.md) and ![x](/assets/a.png)\n' >"$work/src/docs/README.md"
printf 'plain\n' >"$work/src/docs/install.md"
git -C "$work/src" add docs
git -C "$work/src" -c user.name=t -c user.email=t@example.invalid commit -q -m docs
git init -q --bare "$work/wiki.git"
git -C "$work/src" update-ref refs/pull/1/head HEAD

mkdir "$work/dist"
for f in levelrail-linux-amd64 levelrail-linux-arm64 levelrail-cli-linux-amd64 levelrail-cli-linux-arm64 checksums.txt checksums.txt.sigstore.json images.json; do echo "$f" >"$work/dist/$f"; done

export CODEBERG_TOKEN=test-token CODEBERG_OWNER=glinr CODEBERG_HOST="http://127.0.0.1:${port}" CODEBERG_GIT_URL="file://$work/remote.git"
export CODEBERG_WIKI_GIT_URL="file://$work/wiki.git"
export RELEASE_PUBLISHED_AT=2026-01-02T03:04:05Z
(cd "$work/src" && "$here/mirror-codeberg.sh" all v1.2.3 "$work/dist") >"$work/out1.txt" 2>&1 || { cat "$work/out1.txt"; exit 1; }
(cd "$work/src" && "$here/mirror-codeberg.sh" all v1.2.3 "$work/dist") >"$work/out2.txt" 2>&1 || { cat "$work/out2.txt"; exit 1; }

fail() { echo "FAIL: $*" >&2; exit 1; }
refs="$(git -C "$work/remote.git" for-each-ref --format='%(refname)')"
for want in refs/heads/main refs/heads/release/v1.2.3 refs/tags/v1.2.3 refs/heads/mirror-meta; do
	printf '%s\n' "$refs" | grep -Fxq "$want" || fail "missing $want"
done
printf '%s\n' "$refs" | grep -q 'refs/pull' && fail "refs/pull leaked"
[ "$(git -C "$work/remote.git" show mirror-meta:latest.json | jq -r .tag)" = v1.2.3 ] || fail "listing tag"
[ "$(grep -c 'POST .*/releases$' "$work/requests.log")" = 1 ] || fail "release created more than once"
[ "$(grep -c '/assets?name=' "$work/requests.log")" = 7 ] || fail "assets uploaded again or missing"
if grep -q 'test-token' "$work/out1.txt" "$work/out2.txt"; then
	grep -v '::add-mask::' "$work/out1.txt" "$work/out2.txt" | grep -q 'test-token' && fail "token echoed"
fi
git -C "$work/wiki.git" show main:Home.md | grep -q '^See \[install\](install)' || fail "wiki link not rewritten"
git -C "$work/wiki.git" show main:Home.md | grep -q '^title:' && fail "wiki front matter kept"
git -C "$work/wiki.git" show main:install.md >/dev/null || fail "wiki page missing"
echo "mirror-codeberg: ok"
