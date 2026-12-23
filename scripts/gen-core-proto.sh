#!/usr/bin/env bash
# Regenerates coreapi/corev1 from proto/core/v1/*.proto.
# Needs protoc on PATH; plugins come from .tools/bin (scripts/proto-tools.sh), then GOPATH/bin.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-$root/coreapi}"
PATH="$root/.tools/bin:$(go env GOPATH)/bin:$PATH"
module="github.com/glincker/levelrail/coreapi"
cd "$root"
protoc -I . \
  --go_out="$out" --go_opt=module="$module" \
  --go-grpc_out="$out" --go-grpc_opt=module="$module" \
  proto/core/v1/core.proto proto/core/v1/link.proto
