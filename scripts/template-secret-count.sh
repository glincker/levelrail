#!/usr/bin/env bash
# Prints how many secret findings in a Trivy JSON report block admission.
# usage: template-secret-count.sh <image-ref> <trivy.json>
set -euo pipefail
ref="${1:?image ref}"
report="${2:?trivy json}"
repo="${ref%@*}"
[[ "${repo##*/}" == *:* ]] && repo="${repo%:*}"
repo="${repo#docker.io/}"

# Reviewed exceptions, one hit each, any other finding still blocks:
# voidauth bundles ssh2, whose fixed feature-probe key literal trips this rule.
# portabase ships the Debian ssl-cert package's throwaway snakeoil key.
# Exact fingerprints (target|rule|line), one per reviewed finding:
# gitea-mirror bundles its test fixtures and redaction samples (placeholder PEM bodies, 7 to 10 chars).
# agent-zero ships the xpra package's build-time self-signed key and a sample JWT in pyjwt's docs.
jq --arg repo "$repo" '
  {"voidauth/voidauth": "/app/dist/index.mjs",
   "portabase/portabase": "/etc/ssl/private/ssl-cert-snakeoil.key"}[$repo] as $known
  | ({"ghcr.io/raylabshq/gitea-mirror": [
       "/app/dist/server/chunks/sources_C2o4NPQN.mjs|private-key|125",
       "/app/dist/server/chunks/sources_C2o4NPQN.mjs|private-key|150",
       "/app/dist/server/chunks/sources_C2o4NPQN.mjs|private-key|224",
       "/app/dist/server/chunks/_id__COoG9Ecz.mjs|private-key|126",
       "/app/dist/server/chunks/_id__COoG9Ecz.mjs|private-key|153",
       "/app/dist/server/chunks/export_DjH6XofR.mjs|private-key|144"],
     "agent0ai/agent-zero": [
       "/etc/xpra/ssl/key.pem|private-key|1",
       "/etc/xpra/ssl/ssl-cert.pem|private-key|1",
       "/opt/venv-a0/lib/python3.12/site-packages/pyjwt-2.15.1.dist-info/METADATA|jwt-token|77"]
    }[$repo] // []) as $exact
  | [.Results[]? | .Target as $target | .Secrets[]? | {target: $target, rule: .RuleID, line: .StartLine}]
  | length
    - (if any(.[]; .target == $known and .rule == "private-key") then 1 else 0 end)
    - ([.[] | select(("\(.target)|\(.rule)|\(.line)") as $k | $exact | index($k) != null)] | length)
' "$report"
