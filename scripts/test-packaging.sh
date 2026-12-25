#!/usr/bin/env bash
# Checks the Homebrew formula and npm package generators against a real CLI build.
# Usage: scripts/test-packaging.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
tag="v9.9.9-test.1"

fail() { echo "FAIL: $*" >&2; exit 1; }

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }

mkdir -p "$work/dist"
(cd "$root" && CGO_ENABLED=0 go build -o "$work/host-cli" ./cmd/levelrail-cli)
for p in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64.exe windows-arm64.exe; do
	cp "$work/host-cli" "$work/dist/levelrail-cli-$p"
done
for p in darwin-amd64 darwin-arm64; do
	printf 'agent %s' "$p" >"$work/dist/levelrail-agent-$p"
done
(cd "$work/dist" && sha256 -- * | sed 's/ \*/  /' >checksums.txt)

echo "== homebrew formula"
"$root/scripts/render-homebrew-formula.sh" "$tag" "$work/dist/checksums.txt" >"$work/levelrail-cli.rb"
grep -q '@' "$work/levelrail-cli.rb" && fail "unreplaced placeholder in formula"
grep -q 'version "9.9.9-test.1"' "$work/levelrail-cli.rb" || fail "formula version"
grep -q 'bin.install_symlink "levelrail-cli" => "lrail"' "$work/levelrail-cli.rb" || fail "formula lrail link"
grep -q "download/$tag/levelrail-cli-darwin-arm64" "$work/levelrail-cli.rb" || fail "formula url"
grep -q 'chmod 0555, bin/"levelrail-cli"' "$work/levelrail-cli.rb" || fail "formula must chmod the raw download executable"
want="$(awk '$2 == "levelrail-cli-linux-amd64" { print $1 }' "$work/dist/checksums.txt")"
grep -q "$want" "$work/levelrail-cli.rb" || fail "formula checksum"
if command -v ruby >/dev/null; then ruby -c "$work/levelrail-cli.rb" >/dev/null || fail "formula is not valid ruby"; fi
if "$root/scripts/render-homebrew-formula.sh" "$tag" /dev/null >/dev/null 2>&1; then fail "missing checksum should fail"; fi

echo "== homebrew agent formula"
"$root/scripts/render-homebrew-agent-formula.sh" "$tag" "$work/dist/checksums.txt" >"$work/levelrail-agent.rb"
grep -q '@[A-Z_]*@' "$work/levelrail-agent.rb" && fail "unreplaced placeholder in agent formula"
grep -q "download/$tag/levelrail-agent-darwin-arm64" "$work/levelrail-agent.rb" || fail "agent formula url"
want="$(awk '$2 == "levelrail-agent-darwin-amd64" { print $1 }' "$work/dist/checksums.txt")"
grep -q "$want" "$work/levelrail-agent.rb" || fail "agent formula checksum"
grep -q '^  service do' "$work/levelrail-agent.rb" || fail "agent formula needs a service block"
if command -v ruby >/dev/null; then ruby -c "$work/levelrail-agent.rb" >/dev/null || fail "agent formula is not valid ruby"; fi
if "$root/scripts/render-homebrew-agent-formula.sh" "$tag" /dev/null >/dev/null 2>&1; then fail "missing agent checksum should fail"; fi

echo "== npm packages"
"$root/scripts/build-npm-packages.sh" "$tag" "$work/dist" "$work/npm" >/dev/null
for d in "$work"/npm/*/; do node -e 'JSON.parse(require("fs").readFileSync(process.argv[1]+"package.json"))' "$d" || fail "bad package.json in $d"; done
node -e '
const p = require(process.argv[1]);
const deps = Object.keys(p.optionalDependencies);
if (deps.length !== 6) { console.error("want 6 platform deps, got", deps.length); process.exit(1); }
if (p.version !== "9.9.9-test.1") { console.error("version", p.version); process.exit(1); }
if (!deps.includes("levelrail-cli-win32-x64") && !deps.includes("levelrail-cli-windows-amd64")) process.exit(1);
' "$work/npm/levelrail-cli/package.json" || fail "main package.json"
[ "$(find "$work/npm" -mindepth 1 -maxdepth 1 -type d | wc -l | tr -d ' ')" = 9 ] || fail "want 9 npm packages"
node -e '
const dir = process.argv[1];
const v = "9.9.9-test.1";
const want = { levelrail: "levelrail", "levelrail-scoped": "@levelrail/cli" };
for (const [d, name] of Object.entries(want)) {
  const p = require(dir + "/" + d + "/package.json");
  if (p.name !== name || p.version !== v) { console.error("bad forwarder", d, p.name, p.version); process.exit(1); }
  const deps = Object.entries(p.dependencies || {});
  if (deps.length !== 1 || deps[0][0] !== "levelrail-cli" || deps[0][1] !== v) { console.error("bad pin", d); process.exit(1); }
  if (p.scripts) { console.error("scripts not allowed", d); process.exit(1); }
}
' "$work/npm" || fail "forwarder package.json"
for d in "$work"/npm/*/; do
	node -e '
const fs = require("fs");
const dir = process.argv[1];
const p = JSON.parse(fs.readFileSync(dir + "package.json"));
const need = ["levelrail", "deploy", "paas", "self-hosted", "cli", "docker", "nextjs", "coolify-alternative", "vercel-alternative", "mcp", "devops"];
for (const k of need) if (!(p.keywords || []).includes(k)) { console.error("missing keyword", k, p.name); process.exit(1); }
if (!p.bugs || !p.bugs.url) { console.error("bugs.url", p.name); process.exit(1); }
if (!p.repository || !p.repository.directory) { console.error("repository.directory", p.name); process.exit(1); }
if (!p.author || !p.author.name) { console.error("author", p.name); process.exit(1); }
if (!p.publishConfig || p.publishConfig.access !== "public" || p.publishConfig.provenance !== true) { console.error("publishConfig", p.name); process.exit(1); }
if (!p.description) { console.error("description", p.name); process.exit(1); }
for (const f of ["README.md", "LICENSE"]) if (!fs.existsSync(dir + f)) { console.error("missing", f, p.name); process.exit(1); }
' "$d" || fail "metadata in $d"
done
descs="$(for d in "$work"/npm/levelrail-cli-*/; do node -p 'require(process.argv[1]+"package.json").description' "$d"; done | sort | uniq -d)"
[ -z "$descs" ] || fail "duplicate package descriptions: $descs"
for d in "$work"/npm/*/; do (cd "$d" && npm pack --dry-run --silent >/dev/null 2>&1) || fail "npm pack failed for $d"; done

echo "== launcher resolves the platform package"
case "$(uname -s)" in Linux) goos=linux ;; Darwin) goos=darwin ;; *) echo "skip launcher run on $(uname -s)"; echo "OK"; exit 0 ;; esac
case "$(uname -m)" in x86_64 | amd64) goarch=amd64 ;; *) goarch=arm64 ;; esac
mkdir -p "$work/proj/node_modules"
cp -R "$work/npm/levelrail-cli" "$work/proj/node_modules/levelrail-cli"
cp -R "$work/npm/levelrail-cli-$goos-$goarch" "$work/proj/node_modules/levelrail-cli-$goos-$goarch"
out="$(node "$work/proj/node_modules/levelrail-cli/bin/levelrail-cli.js" help)" || fail "launcher exited non-zero"
echo "$out" | grep -q "deploy and run apps on your servers" || fail "launcher output: $out"
node "$work/proj/node_modules/levelrail-cli/bin/levelrail-cli.js" no-such-command >/dev/null 2>&1 && fail "exit code not propagated"
short="$(node "$work/proj/node_modules/levelrail-cli/bin/lrail.js" help)" || fail "lrail launcher exited non-zero"
echo "$short" | grep -q "lrail" || fail "lrail launcher help does not use its name: $short"
rm -rf "$work/proj/node_modules/levelrail-cli-$goos-$goarch"
missing="$(node "$work/proj/node_modules/levelrail-cli/bin/levelrail-cli.js" help 2>&1 || true)"
echo "$missing" | grep -q "package is missing" || fail "missing-platform message: $missing"

echo "== forwarders reach the launcher"
cp -R "$work/npm/levelrail-cli-$goos-$goarch" "$work/proj/node_modules/levelrail-cli-$goos-$goarch"
cp -R "$work/npm/levelrail" "$work/proj/node_modules/levelrail"
cp -R "$work/npm/levelrail-scoped" "$work/proj/node_modules/levelrail-scoped"
for f in levelrail levelrail-scoped; do
	out="$(node "$work/proj/node_modules/$f/bin/forward.js" help)" || fail "$f forwarder exited non-zero"
	echo "$out" | grep -q "deploy and run apps on your servers" || fail "$f forwarder output: $out"
	node "$work/proj/node_modules/$f/bin/forward.js" no-such-command >/dev/null 2>&1 && fail "$f exit code not propagated"
done

echo "OK"
