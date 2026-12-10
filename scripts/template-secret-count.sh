#!/usr/bin/env bash
# Prints how many secret findings in a Trivy JSON report block admission.
# usage: template-secret-count.sh <image-ref> <trivy.json>
set -euo pipefail
ref="${1:?image ref}"
report="${2:?trivy json}"
repo="${ref%@*}"
[[ "${repo##*/}" == *:* ]] && repo="${repo%:*}"
repo="${repo#docker.io/}"

# One reviewed exception: voidauth bundles the ssh2 library, whose fixed Node feature-probe
# key literal trips this rule. It is not a VoidAuth secret. A second hit still blocks.
jq --arg repo "$repo" '
  [.Results[]? | .Target as $target | .Secrets[]? | {target: $target, rule: .RuleID}]
  | length - (if $repo == "voidauth/voidauth"
      and any(.[]; .target == "/app/dist/index.mjs" and .rule == "private-key")
    then 1 else 0 end)
' "$report"
