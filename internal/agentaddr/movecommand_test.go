package agentaddr

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const zoneInjection = "::ffff:1.2.3.4%'; cmd; '"

func TestMoveCommandRefusesUnsafeHosts(t *testing.T) {
	for _, host := range []string{zoneInjection, "fe80::1%eth0", `x"; reboot; "`, "$(id)", "a b", ""} {
		if c, ok := Canonical(host); ok {
			t.Errorf("Canonical(%q) = %q, want a refusal", host, c)
		}
		if cmd := MoveCommand(host, 9443, "lr-agent"); cmd != "" {
			t.Errorf("%q reached the command: %q", host, cmd)
		}
	}
	if MoveCommand("cp.example.com", 9443, "lr'agent") != "" || MoveCommand("cp.example.com", 0, "lr-agent") != "" {
		t.Error("an unsafe unit or port reached the command")
	}
	if cmd := MoveCommand("cp.example.com", 9443, "lr-agent"); strings.Count(cmd, "'") != 2 {
		t.Errorf("the script breaks its quoting: %q", cmd)
	}
}

// moveBox is a fake server: a temp /etc plus fake systemctl, openssl, timeout and sleep.
type moveBox struct {
	root, env string
}

func newMoveBox(t *testing.T, envPath, content string) moveBox {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the command is for Linux servers")
	}
	root := t.TempDir()
	b := moveBox{root: root, env: filepath.Join(root, envPath)}
	id := filepath.Join(root, "identity.json")
	write := func(path, body string, mode os.FileMode) {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(id, "{\n  \"ca_cert_pem\": \""+base64.StdEncoding.EncodeToString([]byte("pem"))+"\"\n}", 0o600)
	write(b.env, content+"APP_AGENT_IDENTITY_FILE="+id+"\n", 0o600)
	bin := filepath.Join(root, "bin")
	write(filepath.Join(bin, "systemctl"), `#!/bin/sh
case "$1" in
cat) echo "EnvironmentFile=`+b.env+`" ;;
restart) echo restart >>"`+root+`/calls"; [ -z "$FAIL_RESTART" ] ;;
esac
`, 0o700)
	write(filepath.Join(bin, "openssl"), "#!/bin/sh\ncase \"$1\" in base64) cat ;; *) echo \"$TLS_ANSWER\" ;; esac\n", 0o700)
	write(filepath.Join(bin, "timeout"), "#!/bin/sh\nshift\nexec \"$@\"\n", 0o700)
	write(filepath.Join(bin, "sleep"), "#!/bin/sh\n", 0o700)
	return b
}

func (b moveBox) run(t *testing.T, env ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", "-c", moveScript(b.root, "cp.example.com", 9443, "lr-agent")) //nolint:gosec // the script under test
	cmd.Env = append([]string{"PATH=" + filepath.Join(b.root, "bin") + ":" + os.Getenv("PATH")}, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (b moveBox) read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // test temp file
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestMoveScript(t *testing.T) {
	const (
		trusted = "TLS_ANSWER=BEGIN CERTIFICATE Verify return code: 0 (ok)"
		before  = "APP_CONTROL_PLANE_ADDR=203.0.113.10:9443\n"
		after   = "APP_CONTROL_PLANE_ADDR=cp.example.com:9443\n"
	)
	for _, path := range []string{"etc/lr-agent.env", "etc/lr-agent/agent.env"} {
		t.Run("moves "+path, func(t *testing.T) {
			b := newMoveBox(t, path, before)
			out, err := b.run(t, trusted)
			if err != nil || !strings.Contains(out, "Way back:") {
				t.Fatalf("%v: %s", err, out)
			}
			if !strings.HasPrefix(b.read(t, b.env), after) || !strings.HasPrefix(b.read(t, b.env+".bak"), before) {
				t.Fatalf("settings file: %s", b.read(t, b.env))
			}
		})
	}

	unchanged := []struct {
		name, content, want string
		env                 []string
		restarts            int
	}{
		{"wrong certificate", before, "Nothing changed", []string{"TLS_ANSWER=BEGIN CERTIFICATE Verify return code: 62"}, 0},
		{"no certificate", before, "Nothing changed", []string{"TLS_ANSWER=Verify return code: 0 (ok)"}, 0},
		{"no address line", "OTHER=1\n", "Nothing changed", []string{trusted}, 0},
		{"failed restart is undone", before, "was put back", []string{trusted, "FAIL_RESTART=1"}, 2},
	}
	for _, tt := range unchanged {
		t.Run(tt.name, func(t *testing.T) {
			b := newMoveBox(t, "etc/lr-agent.env", tt.content)
			want := b.read(t, b.env)
			out, err := b.run(t, tt.env...)
			if err == nil || !strings.Contains(out, tt.want) {
				t.Fatalf("err %v: %s", err, out)
			}
			if got := b.read(t, b.env); got != want {
				t.Fatalf("settings file changed: %s", got)
			}
			calls, _ := os.ReadFile(filepath.Join(b.root, "calls"))
			if n := strings.Count(string(calls), "restart"); n != tt.restarts {
				t.Fatalf("restarts = %d, want %d", n, tt.restarts)
			}
		})
	}
}
