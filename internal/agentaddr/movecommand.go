package agentaddr

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

// envVar is the agent's own setting for the address it dials.
const envVar = "APP_CONTROL_PLANE_ADDR"

// Second line of defence: nothing else may reach a shell command, whatever Canonical accepts.
var (
	shellHost = regexp.MustCompile(`^[A-Za-z0-9.:_-]+$`)
	shellUnit = regexp.MustCompile(`^[a-z0-9_-]+$`)
)

// MoveCommand is the command a user pastes on a Linux server to point its agent service at
// host. Empty when a value may not go into a shell command.
func MoveCommand(host string, port int, unit string) string {
	// ref: f3ddec547567
	script := moveScript("", host, port, unit)
	if script == "" {
		return ""
	}
	return "sudo sh -c '" + script + "'"
}

// moveScript finds the settings file the service really uses, checks the new address, and puts
// the old file back when the agent does not start. root prefixes /etc in tests.
func moveScript(root, host string, port int, unit string) string {
	c, ok := Canonical(host)
	if !ok || !shellHost.MatchString(c) || !shellUnit.MatchString(unit) || port <= 0 || port > 65535 {
		return ""
	}
	verify := `-servername "$host" -verify_hostname "$host"`
	if net.ParseIP(c) != nil {
		verify = `-verify_ip "$host"`
	}
	return strings.NewReplacer(
		"@ROOT@", root, "@HOST@", c, "@PORT@", strconv.Itoa(port), "@UNIT@", unit, "@KEY@", envVar,
		"@TARGET@", net.JoinHostPort(c, strconv.Itoa(port)), "@VERIFY@", verify,
	).Replace(moveTemplate)
}

// moveTemplate runs inside single quotes, so it must not contain one.
const moveTemplate = `unit="@UNIT@"; host="@HOST@"; port="@PORT@"; target="@TARGET@"; f=""
service=$(systemctl cat "$unit" 2>/dev/null)
for c in "@ROOT@/etc/@UNIT@.env" "@ROOT@/etc/@UNIT@/agent.env"; do
  if [ -f "$c" ] && grep -q "^@KEY@=" "$c" && echo "$service" | grep -q "^EnvironmentFile=-\{0,1\}$c\$"; then f="$c"; fi
done
if [ -z "$f" ]; then
  echo "The service $unit has no settings file with @KEY@ here. Nothing changed. Set @KEY@=$target where this agent is configured and restart it."; exit 1
fi
id=$(sed -n "s/^APP_AGENT_IDENTITY_FILE=//p" "$f" | head -n 1)
[ -n "$id" ] || id=$(echo "$service" | sed -n "s/^Environment=APP_AGENT_IDENTITY_FILE=//p" | head -n 1)
ca=$(mktemp) || exit 1
trap "rm -f \"$ca\"" EXIT
if command -v openssl >/dev/null 2>&1 && [ -f "$id" ]; then
  sed -n "s/.*\"ca_cert_pem\": *\"\([^\"]*\)\".*/\1/p" "$id" | openssl base64 -d -A >"$ca" 2>/dev/null
fi
if [ -s "$ca" ]; then
  seen=$(timeout 10 openssl s_client -connect "$target" @VERIFY@ -alpn h2 -CAfile "$ca" </dev/null 2>/dev/null)
  if ! echo "$seen" | grep -q "BEGIN CERTIFICATE" || ! echo "$seen" | grep -q "Verify return code: 0 (ok)"; then
    echo "$target does not answer with the certificate of this control plane. Nothing changed."; exit 1
  fi
  echo "$target answers with the certificate of this control plane."
elif timeout 5 bash -c "exec 3<>/dev/tcp/$host/$port" 2>/dev/null; then
  echo "Only the port of $target was checked, not its certificate."
else
  echo "$target cannot be reached from here. Nothing changed."; exit 1
fi
old=$(sed -n "s/^@KEY@=//p" "$f" | head -n 1)
if [ "$old" = "$target" ]; then
  echo "$f already has $target, restarting $unit."; systemctl restart "$unit"; exit
fi
cp -p "$f" "$f.bak" || { echo "No backup of $f could be made. Nothing changed."; exit 1; }
echo "Way back: sudo cp -p $f.bak $f && sudo systemctl restart $unit"
if cp -p "$f" "$f.new" && sed "s|^@KEY@=.*|@KEY@=$target|" "$f.bak" >"$f.new" && mv "$f.new" "$f" && systemctl restart "$unit" && sleep 3 && systemctl is-active --quiet "$unit"; then
  echo "$unit now uses $target instead of $old."
else
  if cp -p "$f.bak" "$f"; then
    systemctl restart "$unit"; echo "$unit did not start with $target, so $old was put back."
  else
    echo "$old could not be put back. Use the way back above."
  fi
  exit 1
fi`
