#!/usr/bin/env bash
# Tier 3 proof for Domain Connect against a throwaway Cloudflare zone (ADR 091).
# Dry run by default: prints every step and changes nothing. --run executes it,
# which needs a signed-in CLI, the published templates and a zone you own.
set -euo pipefail

usage() {
	cat <<'EOF'
Usage: scripts/proof/domain-connect-cloudflare.sh [--run] [--wildcard] [--conflict]

Dry run by default. --run executes the steps against your control plane and zone.
--wildcard  also prove the preview (wildcard) template on LEVELRAIL_PROOF_PREVIEW_DOMAIN
--conflict  also prove that a conflicting A record is shown first and replaced only after approval

Environment:
  LEVELRAIL_PROOF_DOMAIN          throwaway host in your Cloudflare zone, e.g. dc-proof.example.com (required)
  LEVELRAIL_PROOF_EXPECTED_IP     public IP the A record must point at (required with --run)
  LEVELRAIL_PROOF_EXPECTED_TTL    TTL the template sets (default 600)
  LEVELRAIL_PROOF_PREVIEW_DOMAIN  preview base for --wildcard, e.g. dc-preview.example.com
  LEVELRAIL_PROOF_DNS_TIMEOUT     how long to wait for the DNS check (default 5m)
  LEVELRAIL_PROOF_DOH_URL         DNS over HTTPS JSON endpoint (default https://cloudflare-dns.com/dns-query)
  LEVELRAIL_CLI                   CLI binary (default: ./levelrail-cli, then levelrail-cli on PATH)
EOF
}

run=0 wildcard=0 conflict=0
for arg in "$@"; do
	case "$arg" in
	--run) run=1 ;;
	--wildcard) wildcard=1 ;;
	--conflict) conflict=1 ;;
	-h | --help) usage; exit 0 ;;
	*) echo "unknown argument: $arg" >&2; usage >&2; exit 2 ;;
	esac
done

DOMAIN="${LEVELRAIL_PROOF_DOMAIN:-}"
EXPECTED_IP="${LEVELRAIL_PROOF_EXPECTED_IP:-}"
EXPECTED_TTL="${LEVELRAIL_PROOF_EXPECTED_TTL:-600}"
PREVIEW_DOMAIN="${LEVELRAIL_PROOF_PREVIEW_DOMAIN:-}"
DNS_TIMEOUT="${LEVELRAIL_PROOF_DNS_TIMEOUT:-5m}"
DOH_URL="${LEVELRAIL_PROOF_DOH_URL:-https://cloudflare-dns.com/dns-query}"
CLI="${LEVELRAIL_CLI:-}"
if [ -z "$CLI" ]; then
	if [ -x ./levelrail-cli ]; then CLI=./levelrail-cli; else CLI=levelrail-cli; fi
fi

if [ -z "$DOMAIN" ]; then
	echo "LEVELRAIL_PROOF_DOMAIN is required (a throwaway host in your Cloudflare zone)" >&2
	exit 2
fi
if [ "$wildcard" -eq 1 ] && [ -z "$PREVIEW_DOMAIN" ]; then
	echo "--wildcard needs LEVELRAIL_PROOF_PREVIEW_DOMAIN" >&2
	exit 2
fi
if [ "$run" -eq 1 ]; then
	[ -n "$EXPECTED_IP" ] || { echo "--run needs LEVELRAIL_PROOF_EXPECTED_IP" >&2; exit 2; }
	for tool in curl jq; do
		command -v "$tool" >/dev/null || { echo "--run needs $tool on PATH" >&2; exit 2; }
	done
	command -v "$CLI" >/dev/null || [ -x "$CLI" ] || { echo "CLI not found: $CLI" >&2; exit 2; }
fi

results=()
record() { results+=("$1|$2|$3"); }

# step prints the command in a dry run and runs it with --run.
step() {
	local label="$1"
	shift
	echo
	echo "== $label"
	echo "   \$ $*"
	if [ "$run" -eq 0 ]; then
		return 0
	fi
	"$@"
}

# manual pauses for a person to act in a browser; dry runs only describe it.
manual() {
	echo
	echo "== MANUAL: $1"
	if [ "$run" -eq 1 ]; then
		read -r -p "   Press Enter when done (Ctrl+C to stop) " _
	fi
}

# public_a prints "<ip> <ttl>" lines for host from public DNS, never from the control plane.
public_a() {
	curl -fsS -H 'accept: application/dns-json' "${DOH_URL}?name=$1&type=A" |
		jq -r '.Answer[]? | select(.type == 1) | "\(.data) \(.TTL)"'
}

prove_host() {
	local host="$1" label="$2"
	shift 2
	local started
	started="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

	echo
	echo "== $label: discovery and start"
	echo "   \$ $CLI domains connect $host${*:+ $*} --no-open --no-wait --json"
	if [ "$run" -eq 1 ]; then
		local out provider url
		out="$("$CLI" domains connect "$host" "$@" --no-open --no-wait --json)"
		provider="$(jq -r '.provider_name // ""' <<<"$out")"
		url="$(jq -r '.url // ""' <<<"$out")"
		if [ "$provider" = "Cloudflare" ] && [ -n "$url" ]; then
			record "$label discovery returns Cloudflare" PASS "$provider"
		else
			record "$label discovery returns Cloudflare" FAIL "provider=${provider:-none}"
			return 0
		fi
		echo "   Open this link in a browser signed in to Cloudflare:"
		echo "   $url"
	fi
	manual "On the Cloudflare page, check the Levelrail name and logo, then approve"
	record "$label apply page shows the Levelrail name and logo" MANUAL "checked by the person approving"

	if step "$label: wait for the DNS check" "$CLI" domains wait "$host" --timeout "$DNS_TIMEOUT"; then
		[ "$run" -eq 0 ] || record "$label DNS check passes within $DNS_TIMEOUT" PASS "domains wait exit 0"
	else
		record "$label DNS check passes within $DNS_TIMEOUT" FAIL "domains wait did not pass"
	fi

	if [ "$run" -eq 1 ]; then
		local answers
		answers="$(public_a "$host" || true)"
		if grep -q "^$EXPECTED_IP " <<<"$answers"; then
			record "$label A record has the expected IP" PASS "$EXPECTED_IP"
			if grep -q "^$EXPECTED_IP $EXPECTED_TTL$" <<<"$answers"; then
				record "$label A record has the expected TTL" PASS "$EXPECTED_TTL"
			else
				record "$label A record has the expected TTL" FAIL "got: $(tr '\n' ' ' <<<"$answers")"
			fi
		else
			record "$label A record has the expected IP" FAIL "got: $(tr '\n' ' ' <<<"${answers:-none}")"
		fi
		local code
		code="$(curl -sS -o /dev/null -w '%{http_code}' "https://$host/" || echo 000)"
		if [ "$code" != "000" ]; then
			record "$label host answers over https" PASS "HTTP $code"
		else
			record "$label host answers over https" FAIL "no answer"
		fi
		local actions
		actions="$("$CLI" audit-log --actions domainconnect. --since "$started" --json |
			jq -r '[.[].action] | unique | join(",")')"
		if [ "$actions" = "domainconnect.return,domainconnect.start,domainconnect.verified" ]; then
			record "$label audit log has start, return and verified" PASS "$actions"
		else
			record "$label audit log has start, return and verified" FAIL "got: ${actions:-none}"
		fi
	fi
}

echo "Domain Connect Tier 3 proof (ADR 091) for $DOMAIN"
[ "$run" -eq 0 ] && echo "DRY RUN: nothing is changed. Add --run to execute."

previous=""
if [ "$run" -eq 1 ]; then
	previous="$("$CLI" settings runtime get domainconnect.enabled --json | jq -r '.value // ""')"
fi
step "enable Domain Connect" "$CLI" settings runtime set domainconnect.enabled true
restore() {
	if [ "$run" -eq 1 ] && [ -n "$previous" ] && [ "$previous" != "true" ]; then
		"$CLI" settings runtime set domainconnect.enabled "$previous" >/dev/null || true
		echo "restored domainconnect.enabled to $previous"
	fi
}
trap restore EXIT

prove_host "$DOMAIN" "host"

if [ "$conflict" -eq 1 ]; then
	manual "In the Cloudflare dashboard, change the A record of $DOMAIN to another IP (e.g. 192.0.2.10)"
	echo
	echo "== conflict: start without --confirm must refuse and name the existing record"
	echo "   \$ $CLI domains connect $DOMAIN --no-open --no-wait"
	if [ "$run" -eq 1 ]; then
		if out="$("$CLI" domains connect "$DOMAIN" --no-open --no-wait 2>&1)"; then
			record "conflict is shown before anything changes" FAIL "start succeeded without --confirm"
		else
			record "conflict is shown before anything changes" PASS "$(head -1 <<<"$out")"
		fi
	fi
	prove_host "$DOMAIN" "conflict" --confirm
fi

if [ "$wildcard" -eq 1 ]; then
	prove_host "$PREVIEW_DOMAIN" "wildcard" --preview
	echo "   If Cloudflare refused the * record, record the result as \"wildcard unsupported\" and check the fallback copy in the dashboard."
fi

manual "Remove the proof records for $DOMAIN${PREVIEW_DOMAIN:+ and *.$PREVIEW_DOMAIN} in the Cloudflare dashboard"

echo
echo "| Check | Result | Detail |"
echo "| --- | --- | --- |"
failed=0
for r in "${results[@]}"; do
	IFS='|' read -r check res detail <<<"$r"
	printf '| %s | %s | %s |\n' "$check" "$res" "$detail"
	[ "$res" = "FAIL" ] && failed=$((failed + 1))
done
[ "${#results[@]}" -eq 0 ] && echo "| (dry run) | not run | add --run |"
[ "$failed" -eq 0 ] || exit 1
