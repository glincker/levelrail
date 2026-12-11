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
jq --arg repo "$repo" '
  {"voidauth/voidauth": "/app/dist/index.mjs",
   "portabase/portabase": "/etc/ssl/private/ssl-cert-snakeoil.key"}[$repo] as $known
  | [.Results[]? | .Target as $target | .Secrets[]? | {target: $target, rule: .RuleID}]
  | length - (if any(.[]; .target == $known and .rule == "private-key") then 1 else 0 end)
' "$report"
