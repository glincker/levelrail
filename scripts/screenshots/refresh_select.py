#!/usr/bin/env python3
"""Manifest helper for refresh.sh: list, select by changed files, hash inputs.

Usage: refresh_select.py MANIFEST HASHES MODE [ARGS]
  list                  print id, route, hash state
  select-files F...     ids whose globs match the files (shared globs count for all)
  hash ID...            print "id hash" per id
  stamp ID...           write current input hashes to HASHES
  fresh ID              exit 0 when stored hash equals the current one
"""
import hashlib
import json
import os
import re
import subprocess
import sys

manifest_path, hashes_path, mode, *args = sys.argv[1:]
root = subprocess.check_output(["git", "rev-parse", "--show-toplevel"], text=True).strip()
os.chdir(root)
man = json.load(open(manifest_path))
shots = {s["id"]: s for s in man["shots"]}
try:
    stored = json.load(open(hashes_path))
except (OSError, ValueError):
    stored = {}


def rx(glob):
    out, i = "", 0
    while i < len(glob):
        c = glob[i]
        if glob[i:i + 3] == "**/":
            out += "(?:.*/)?"; i += 3; continue
        if glob[i:i + 2] == "**":
            out += ".*"; i += 2; continue
        out += "[^/]*" if c == "*" else "[^/]" if c == "?" else re.escape(c)
        i += 1
    return re.compile("^" + out + "$")


def globs(sid):
    return [rx(g) for g in shots[sid]["globs"] + man["shared"]]


def tracked():
    out = subprocess.check_output(["git", "ls-files", "-co", "--exclude-standard"], text=True)
    return sorted(set(out.splitlines()))


def digest(sid, files):
    h = hashlib.sha256()
    h.update(json.dumps(shots[sid], sort_keys=True).encode())
    for f in files:
        if any(r.match(f) for r in globs(sid)) and os.path.isfile(f):
            h.update(f.encode())
            h.update(open(f, "rb").read())
    return h.hexdigest()[:16]


def state(sid, files):
    cur = digest(sid, files)
    if sid not in stored:
        return "no-baseline", cur
    return ("fresh" if stored[sid] == cur else "stale"), cur


if mode == "list":
    files = tracked()
    cfg = open(man["config"]).read()
    for s in man["shots"]:
        st, _ = state(s["id"], files)
        ok = "" if "/%s.png" % s["id"] in cfg else " MISSING-IN-YML"
        used = "" if s.get("usedIn") else " UNUSED"
        print("%-24s %-38s %s %s %s%s%s" % (s["id"], s["route"], s["viewport"], s["scenario"], st, ok, used))
elif mode == "select-files":
    for sid in shots:
        if not shots[sid].get("usedIn") and os.environ.get("ALL_SHOTS") != "1":
            continue  # nobody references it, capture only with --all
        hit = [f for f in args if any(r.match(f) for r in globs(sid))]
        if hit:
            print("%s\t%s" % (sid, hit[0]))
elif mode == "hash":
    files = tracked()
    for sid in args:
        print(sid, digest(sid, files))
elif mode == "stamp":
    files = tracked()
    for sid in args:
        stored[sid] = digest(sid, files)
    json.dump(dict(sorted(stored.items())), open(hashes_path, "w"), indent=2)
    open(hashes_path, "a").write("\n")
elif mode == "fresh":
    st, _ = state(args[0], tracked())
    sys.exit(0 if st == "fresh" else 1)
