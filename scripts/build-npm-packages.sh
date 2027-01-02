#!/usr/bin/env bash
# Assemble the npm packages for a release: one binary package per platform plus
# the levelrail-cli launcher that depends on them.
# Usage: scripts/build-npm-packages.sh <tag> <dist-dir> <out-dir>
# <dist-dir> holds the release's levelrail-cli-<os>-<arch>[.exe] binaries.
set -euo pipefail

tag="${1:?usage: build-npm-packages.sh <tag> <dist-dir> <out-dir>}"
dist="${2:?usage: build-npm-packages.sh <tag> <dist-dir> <out-dir>}"
out="${3:?usage: build-npm-packages.sh <tag> <dist-dir> <out-dir>}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="${tag#v}"
# Shared across all nine packages so npm search and scanners see one story.
keywords='"keywords": ["levelrail", "deploy", "paas", "self-hosted", "cli", "docker", "nextjs", "coolify-alternative", "vercel-alternative", "mcp", "devops", "heroku-alternative", "netlify-alternative", "open-source"],'

platforms="linux:amd64:linux:x64 linux:arm64:linux:arm64 darwin:amd64:darwin:x64 darwin:arm64:darwin:arm64 windows:amd64:win32:x64 windows:arm64:win32:arm64"

rm -rf "$out"
mkdir -p "$out"
deps=""

for p in $platforms; do
	IFS=: read -r goos goarch npm_os npm_cpu <<<"$p"
	name="levelrail-cli-${goos}-${goarch}"
	ext=""
	[ "$goos" = "windows" ] && ext=".exe"
	src="$dist/${name}${ext}"
	[ -f "$src" ] || { echo "missing binary: $src" >&2; exit 1; }

	dir="$out/$name"
	mkdir -p "$dir/bin"
	cp "$src" "$dir/bin/levelrail-cli${ext}"
	chmod 755 "$dir/bin/levelrail-cli${ext}"
	cp "$root/LICENSE" "$dir/LICENSE"
	cat >"$dir/README.md" <<EOF3
# ${name}

Prebuilt Levelrail CLI binary for ${goos}/${goarch} (npm os ${npm_os}, cpu ${npm_cpu}).

Do not install this package directly. It is pulled in automatically by [levelrail-cli](https://www.npmjs.com/package/levelrail-cli), the client for the self-hosted Levelrail deployment platform. It installs the CLI only, never the server.

Docs: https://docs.levelrail.com. Issues: https://github.com/glincker/levelrail/issues.

Apache 2.0.
EOF3
	cat >"$dir/package.json" <<EOF
{
  "name": "${name}",
  "version": "${version}",
  "description": "Prebuilt Levelrail CLI binary for ${goos}/${goarch}. Installed automatically by levelrail-cli, do not install directly.",
  "license": "Apache-2.0",
  "repository": { "type": "git", "url": "git+https://github.com/glincker/levelrail.git", "directory": "deploy/packaging/npm" },
  "homepage": "https://levelrail.com",
  "author": { "name": "Glincker", "url": "https://levelrail.com" },
  "bugs": { "url": "https://github.com/glincker/levelrail/issues" },
  ${keywords}
  "publishConfig": { "access": "public", "provenance": true },
  "os": ["${npm_os}"],
  "cpu": ["${npm_cpu}"],
  "files": ["bin", "README.md", "LICENSE"]
}
EOF
	deps="${deps}    \"${name}\": \"${version}\",
"
done

main="$out/levelrail-cli"
mkdir -p "$main/bin"
# Server binary packages are a download fallback for install.sh when github.com is
# blocked. They carry the release's checksums.txt and signature so the installer
# runs the same verification whichever source served the bytes.
for arch in amd64 arm64; do
	src="$dist/levelrail-linux-${arch}"
	[ -f "$src" ] && [ -f "$dist/checksums.txt" ] || continue
	dir="$out/levelrail-server-linux-${arch}"
	mkdir -p "$dir"
	cp "$src" "$dir/levelrail-linux-${arch}"
	chmod 755 "$dir/levelrail-linux-${arch}"
	cp "$dist/checksums.txt" "$dir/checksums.txt"
	[ ! -f "$dist/checksums.txt.sigstore.json" ] || cp "$dist/checksums.txt.sigstore.json" "$dir/"
	cp "$root/LICENSE" "$dir/LICENSE"
	cat >"$dir/package.json" <<EOF3
{
  "name": "levelrail-server-linux-${arch}",
  "version": "${version}",
  "description": "Levelrail server binary for linux/${arch}, used by install.sh when GitHub is unreachable. Do not install directly.",
  "license": "Apache-2.0",
  "repository": { "type": "git", "url": "git+https://github.com/glincker/levelrail.git" },
  "os": ["linux"],
  "cpu": ["$([ "$arch" = amd64 ] && echo x64 || echo arm64)"],
  "files": ["levelrail-linux-${arch}", "checksums.txt", "checksums.txt.sigstore.json", "LICENSE"]
}
EOF3
done

cp "$root/deploy/packaging/npm/levelrail-cli.js" "$main/bin/levelrail-cli.js"
chmod 755 "$main/bin/levelrail-cli.js"
cp "$root/deploy/packaging/npm/lrail.js" "$main/bin/lrail.js"
chmod 755 "$main/bin/lrail.js"
cp "$root/deploy/packaging/npm/README.md" "$main/README.md"
cp "$root/LICENSE" "$main/LICENSE"
deps="${deps%,
}"
cat >"$main/package.json" <<EOF
{
  "name": "levelrail-cli",
  "version": "${version}",
  "description": "Command line client for Levelrail, the open source self-hosted PaaS",
  "license": "Apache-2.0",
  "repository": { "type": "git", "url": "git+https://github.com/glincker/levelrail.git", "directory": "deploy/packaging/npm" },
  "homepage": "https://levelrail.com",
  "author": { "name": "Glincker", "url": "https://levelrail.com" },
  "bugs": { "url": "https://github.com/glincker/levelrail/issues" },
  ${keywords}
  "publishConfig": { "access": "public", "provenance": true },
  "bin": { "levelrail-cli": "bin/levelrail-cli.js", "lrail": "bin/lrail.js" },
  "files": ["bin", "README.md", "LICENSE"],
  "optionalDependencies": {
${deps}
  }
}
EOF

# Thin forwarders that claim the brand names: unscoped levelrail and the
# scoped alias. Each depends on exactly the same levelrail-cli version.
forwarder() {
	local dir="$1" name="$2" bin="$3" readme="$4"
	mkdir -p "$out/$dir/bin"
	cp "$root/deploy/packaging/npm/forwarders/forward.js" "$out/$dir/bin/forward.js"
	chmod 755 "$out/$dir/bin/forward.js"
	cp "$root/deploy/packaging/npm/forwarders/$readme" "$out/$dir/README.md"
	cp "$root/LICENSE" "$out/$dir/LICENSE"
	cat >"$out/$dir/package.json" <<EOF2
{
  "name": "${name}",
  "version": "${version}",
  "description": "Command line client for Levelrail, the open source self-hosted PaaS (forwards to levelrail-cli)",
  "license": "Apache-2.0",
  "repository": { "type": "git", "url": "git+https://github.com/glincker/levelrail.git", "directory": "deploy/packaging/npm/forwarders" },
  "homepage": "https://levelrail.com",
  "author": { "name": "Glincker", "url": "https://levelrail.com" },
  "bugs": { "url": "https://github.com/glincker/levelrail/issues" },
  ${keywords}
  "bin": { "${bin}": "bin/forward.js" },
  "files": ["bin", "README.md", "LICENSE"],
  "engines": { "node": ">=18" },
  "publishConfig": { "access": "public", "provenance": true },
  "dependencies": {
    "levelrail-cli": "${version}"
  }
}
EOF2
}
forwarder levelrail levelrail levelrail README-levelrail.md
forwarder levelrail-scoped @levelrail/cli levelrail-scoped README-scoped.md

echo "built npm packages for ${version} in ${out}"
