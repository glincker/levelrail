#!/usr/bin/env bash
# Real-host proof: volume export and import through the real API and CLI on
# three throwaway compose apps (source, target, bad archive). Their apps and
# their volumes are removed on exit; no setting and no other volume is touched.
#
# Required env:
#   LEVELRAIL_API_URL   HTTPS dashboard address of the host under test
#   LEVELRAIL_TOKEN     API token with root access (short lived)
#   PROOF_SSH           ssh target of the host: helper container check and volume removal
# Optional env:
#   PROOF_CLI           CLI binary (default levelrail-cli)
#   PROOF_BASE_IMAGE    image with sh and httpd (default busybox:1.36)
#   PROOF_WAIT_SECONDS  wait for each stage (default 240)
set -euo pipefail

PROOF_NAME=proof-volume
. "$(dirname "$0")/proof-lib.sh"
need_cli
need_ssh "helper containers and volume cleanup are checked on the host"
command -v python3 >/dev/null || die "python3 is required"
BASE_IMAGE="${PROOF_BASE_IMAGE:-busybox:1.36}"
STACKS=()
VOLUMES=()

cleanup() {
  local s v
  for s in ${STACKS[@]+"${STACKS[@]}"}; do
    api DELETE "/api/v1/apps/$s/compose"
    case "$CODE" in 2* | 404) ;; *) log "WARNING: delete stack $s answered HTTP $CODE" ;; esac
  done
  sleep 10
  # Only exact names carrying this run's id.
  for v in ${VOLUMES[@]+"${VOLUMES[@]}"}; do
    case "$v" in
      app-proof-vol-*"$RUN"*) host_ssh "docker volume rm '$v'" >/dev/null 2>&1 || log "WARNING: volume $v still present" ;;
    esac
  done
}

# new_app ROLE: sets app and volume (logical name).
new_app() {
  local stack="proof-vol-$1-$RUN"
  api GET "/api/v1/apps/$stack-app"
  [ "$CODE" = 404 ] || die "refusing: $stack-app already exists"
  cat >"$WORK/compose.yaml" <<EOF
services:
  app:
    image: $BASE_IMAGE
    user: "1000:1000"
    command: ["sh", "-c", "if [ -f /data/plain.txt ]; then date > /data/proof-write; fi; exec httpd -f -p 8080 -h /tmp"]
    volumes: ["data:/data"]
volumes:
  data: {}
EOF
  STACKS+=("$stack")
  API_CONTENT_TYPE=application/yaml api POST "/api/v1/apps/$stack/compose" "@$WORK/compose.yaml"
  want "deploy stack $stack" 200 201
  app="$stack-app"
  api GET "/api/v1/apps/$app"
  want "read $app" 200
  volume="$(jq -r '.volumes[0].name' "$WORK/body")"
  # The name goes into a remote ssh command, so refuse anything that is not a plain volume name.
  [[ "$volume" =~ ^[A-Za-z0-9_.-]+$ ]] || die "unexpected volume name from the API: $volume"
  VOLUMES+=("app-$app-$volume")
}

# Ready means a running container holds the volume. The check is on the host, so it does not
# depend on the node offering the volume files API (a remote node answers 501 there).
ready() { [ -n "$(host_ssh "docker ps -q --filter status=running --filter 'volume=app-$1-$2'" 2>/dev/null)" ]; }
set_state() {
  api POST "/api/v1/apps/$1/$2"
  want "$2 $1" 200 202 204
  sleep 8
}

# archive FILE KIND: writes the seed (or traversal) tar.gz.
archive() {
  python3 -I - "$1" "$2" <<'EOF'
import io, sys, tarfile
out, kind = sys.argv[1], sys.argv[2]
def add(t, name, data=None, typ=tarfile.REGTYPE, uid=0, link="", mode=0o644):
    i = tarfile.TarInfo(name)
    i.type, i.uid, i.gid, i.linkname, i.mode, i.mtime = typ, uid, uid, link, mode, 1700000000
    i.size = len(data) if data is not None else 0
    t.addfile(i, io.BytesIO(data) if data is not None else None)
with tarfile.open(out, "w:gz") as t:
    if kind == "seed":
        add(t, "./", typ=tarfile.DIRTYPE, uid=1000, mode=0o755)
        add(t, "./plain.txt", b"plain file\n", uid=1000)
        add(t, "./root-owned.txt", b"root owned\n", uid=0)
        add(t, "./nested/", typ=tarfile.DIRTYPE, uid=1000, mode=0o750)
        add(t, "./nested/blob.bin", bytes(range(256)) * 4096, uid=1001, mode=0o600)
        add(t, "./link", typ=tarfile.SYMTYPE, uid=1000, link="plain.txt")
    else:
        add(t, "./ok.txt", b"ok\n")
        add(t, "../escape.txt", b"escape\n")
EOF
}

# manifest FILE: one sorted line per entry with type, owner, link and sha256.
manifest() {
  python3 -I - "$1" <<'EOF'
import hashlib, posixpath, sys, tarfile
rows = []
with tarfile.open(sys.argv[1], "r:gz") as t:
    for m in t:
        name = posixpath.normpath(m.name)
        if name == ".":
            continue
        kind = "dir" if m.isdir() else "link" if m.issym() else "file"
        digest = hashlib.sha256(t.extractfile(m).read()).hexdigest() if m.isfile() else "-"
        rows.append(f"{name} {kind} {m.uid}:{m.gid} {m.linkname or '-'} {digest}")
print("\n".join(sorted(rows)))
EOF
}

export_to() { cli volumes export "$1" "$2" --out "$3" >"$WORK/cli.log" 2>&1 || die "export $1: $(tail -n 3 "$WORK/cli.log")"; }
import_from() { cli volumes import "$1" "$2" --in "$3" >"$WORK/cli.log" 2>&1; }
refused_import() {
  if import_from "$2" "$3" "$4"; then
    fail "$1: import was accepted"
  elif grep -qiE "$5" "$WORK/cli.log"; then
    pass "$1: refused"
  else
    fail "$1: refused for another reason: $(tail -n 3 "$WORK/cli.log")"
  fi
}

archive "$WORK/seed.tgz" seed
archive "$WORK/evil.tgz" traversal
new_app src
src="$app" vol="$volume"
new_app dst
dst="$app"
new_app bad
bad="$app"
for a in "$src" "$dst" "$bad"; do wait_for "$WAIT" ready "$a" "$vol" || die "$a never became ready (HTTP $CODE $(brief))"; done

refused_import "running app" "$src" "$vol" "$WORK/seed.tgz" 'stop the app|409'
set_state "$src" stop
set_state "$dst" stop
set_state "$bad" stop

import_from "$src" "$vol" "$WORK/seed.tgz" || die "seed import: $(tail -n 3 "$WORK/cli.log")"
export_to "$src" "$vol" "$WORK/e1.tgz"
manifest "$WORK/seed.tgz" >"$WORK/seed.manifest"
manifest "$WORK/e1.tgz" >"$WORK/e1.manifest"
if diff "$WORK/seed.manifest" "$WORK/e1.manifest"; then pass "source volume matches the seed (non root owners and symlink kept)"; else fail "source volume differs from the seed"; fi

import_from "$dst" "$vol" "$WORK/e1.tgz" || die "import: $(tail -n 3 "$WORK/cli.log")"
grep -i warning "$WORK/cli.log" || true
export_to "$dst" "$vol" "$WORK/e2.tgz"
manifest "$WORK/e2.tgz" >"$WORK/e2.manifest"
if diff "$WORK/e1.manifest" "$WORK/e2.manifest"; then pass "imported volume checksums equal the source"; else fail "imported volume differs"; fi

refused_import "populated volume without force" "$dst" "$vol" "$WORK/e1.tgz" 'already holds files'
export_to "$bad" "$vol" "$WORK/bad-before.tgz"
refused_import "traversal archive" "$bad" "$vol" "$WORK/evil.tgz" 'unsafe|escape|\.\.'
export_to "$bad" "$vol" "$WORK/bad-after.tgz"
if [ "$(manifest "$WORK/bad-before.tgz")" = "$(manifest "$WORK/bad-after.tgz")" ]; then pass "target unchanged after the refusal"; else fail "target changed"; fi

set_state "$dst" start
wrote() {
  export_to "$dst" "$vol" "$WORK/e3.tgz"
  manifest "$WORK/e3.tgz" | grep -q '^proof-write file 1000:1000'
}
if wait_for "$WAIT" wrote; then pass "app started on the imported volume and wrote to it as uid 1000"; else fail "app did not write to the imported volume"; fi

export_to "$src" "$vol" "$WORK/e4.tgz"
if [ "$(manifest "$WORK/e4.tgz")" = "$(cat "$WORK/e1.manifest")" ]; then pass "source volume unchanged"; else fail "source volume changed"; fi

left="$(host_ssh "docker ps -a --format '{{.Names}}'" | grep -cE 'vol(export|import)-' || true)"
if [ "$left" = 0 ]; then pass "helper containers left: 0"; else fail "helper containers left: $left"; fi
exit "$FAIL"
