package clistyle

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// shellLogoBlock returns the marked logo functions of an installer script.
func shellLogoBlock(t *testing.T, script string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(script))) //nolint:gosec // fixed repo paths
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(strings.ReplaceAll(string(raw), "\r\n", "\n"), "# logo:begin\n")
	block, _, closed := strings.Cut(rest, "# logo:end\n")
	if !ok || !closed {
		t.Fatalf("%s: logo block markers missing", script)
	}
	return block
}

func TestShellLogo_MatchesMarkLines(t *testing.T) {
	scripts := []string{"install.sh", "scripts/install-agent.sh"}
	first := shellLogoBlock(t, scripts[0])
	for _, script := range scripts {
		block := shellLogoBlock(t, script)
		if block != first {
			t.Errorf("%s: logo block differs from %s", script, scripts[0])
		}
		for i, line := range markLines {
			if want := "logo_row" + string(rune('1'+i)) + "='" + line + "'\n"; !strings.Contains(block, want) {
				t.Errorf("%s: missing %q", script, want)
			}
		}
	}
}

func TestShellLogo_Gating(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	block := shellLogoBlock(t, "install.sh")
	run := func(src string, env ...string) string {
		cmd := exec.Command(sh, "-c", "set -eu\n"+src+"\nif logo_wanted; then print_mark LABEL; fi") //nolint:gosec // repo script under test
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if got := run(block, "LANG=en_US.UTF-8"); got != "" {
		t.Errorf("piped output must stay empty, got %q", got)
	}
	tty := strings.Replace(block, "[ -t 1 ] || return 1", "true", 1)
	for _, off := range []string{"CI=true", "LEVELRAIL_NO_BANNER=1"} {
		if got := run(tty, off); got != "" {
			t.Errorf("%s: want silence, got %q", off, got)
		}
	}
	plain := run(tty, "LANG=en_US.UTF-8", "TERM=xterm", "NO_COLOR=1")
	if !strings.Contains(plain, markLines[0]) || !strings.Contains(plain, "LABEL") || strings.Contains(plain, "\x1b") {
		t.Errorf("NO_COLOR UTF-8: %q", plain)
	}
	if got := run(tty, "LANG=en_US.UTF-8", "TERM=xterm"); !strings.Contains(got, "\x1b[96m") {
		t.Errorf("want color, got %q", got)
	}
	ascii := run(tty, "LANG=C", "TERM=xterm")
	for _, r := range ascii {
		if r > 127 {
			t.Fatalf("C locale printed non ASCII: %q", ascii)
		}
	}
}
