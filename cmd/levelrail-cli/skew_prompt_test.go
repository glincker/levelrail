package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

func TestSkewOffer_Tag(t *testing.T) {
	cases := []struct {
		name, cli, server, want string
	}{
		{"server newer", "1.0.1", "1.5.16", "v1.5.16"},
		{"v prefix", "v1.0.1", "v1.5.16", "v1.5.16"},
		{"same", "1.5.16", "1.5.16", ""},
		{"downgrade", "1.6.0", "1.5.16", ""},
		{"release over its own rc", "1.5.16", "1.5.16-rc.1", ""},
		{"dev cli", "dev", "1.5.16", ""},
		{"describe cli", "v1.0.1-3-gabc1234", "1.5.16", ""},
		{"flag injection", "1.0.1", "1.5.16 --force", ""},
		{"path", "1.0.1", "1.5.16/../x", ""},
		{"escape", "1.0.1", "1.5.16\x1b[2J", ""},
		{"two parts", "1.0.1", "1.5", ""},
		{"prerelease to stable", "1.0.1", "1.5.16-rc.1", ""},
		{"prerelease to prerelease", "1.5.16-rc.1", "1.5.16-rc.2", "v1.5.16-rc.2"},
	}
	for _, c := range cases {
		got, ok := skewOfferTag(c.cli, c.server, "")
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: got %q %v, want %q", c.name, got, ok, c.want)
		}
	}
}

func TestSkewOffer_BetaChannel(t *testing.T) {
	if got, ok := skewOfferTag("1.0.1", "1.5.16-rc.1", "beta"); !ok || got != "v1.5.16-rc.1" {
		t.Errorf("got %q %v, want the prerelease on the beta channel", got, ok)
	}
}

func TestSkewOffer_Prompt(t *testing.T) {
	cases := []struct {
		name, answer, exe string
		tty               bool
		asked, ran        bool
		args              []string
	}{
		{"yes", "y\n", "/opt/tools/levelrail-cli", true, true, true, nil},
		{"default no", "\n", "/opt/tools/levelrail-cli", true, true, false, nil},
		{"piped stdin", "y\n", "/opt/tools/levelrail-cli", false, false, false, nil},
		{"brew", "y\n", "/opt/homebrew/bin/levelrail-cli", true, false, false, nil},
		{"npm", "y\n", "/x/node_modules/levelrail-cli/levelrail-cli", true, false, false, nil},
		{"app", "y\n", "/Applications/Levelrail.app/Contents/MacOS/levelrail-cli", true, false, false, nil},
		{"system", "y\n", "/usr/bin/levelrail-cli", true, false, false, nil},
		{"yaml", "y\n", "/opt/tools/levelrail-cli", true, false, false, []string{"status", "--output", "yaml"}},
		{"ndjson", "y\n", "/opt/tools/levelrail-cli", true, false, false, []string{"status", "-o", "ndjson"}},
		{"query", "y\n", "/opt/tools/levelrail-cli", true, false, false, []string{"status", "--query=x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lookup := skewEnv(t, map[string]string{"NO_COLOR": "1"})
			seedServer(t, lookup)
			oldIn, oldTTY, oldRun, oldExe := stdinSource, autoUpdateTerminal, skewRunUpdate, updateExePath
			t.Cleanup(func() { stdinSource, autoUpdateTerminal, skewRunUpdate, updateExePath = oldIn, oldTTY, oldRun, oldExe })
			stdinSource = strings.NewReader(c.answer)
			autoUpdateTerminal = func() bool { return c.tty }
			updateExePath = func() (string, error) { return c.exe, nil }
			var got []string
			skewRunUpdate = func(_ string, args []string, _, _ io.Writer, _ func(string) (string, bool)) int {
				got = args
				return exitOK
			}
			var buf bytes.Buffer
			args := c.args
			if args == nil {
				args = []string{"status"}
			}
			maybeSkewWarn("levelrail-cli-test", args, &buf, true, lookup, time.Now)
			if asked := strings.Contains(buf.String(), "update to v1.5.16? [y/N]"); asked != c.asked {
				t.Errorf("asked=%v, output %q", asked, buf.String())
			}
			if ran := len(got) > 0; ran != c.ran {
				t.Fatalf("ran=%v args %q", ran, got)
			}
			if c.ran && strings.Join(got, " ") != "--version v1.5.16 --yes" {
				t.Errorf("args %q", got)
			}
			var again bytes.Buffer
			maybeSkewWarn("levelrail-cli-test", []string{"status"}, &again, true, lookup, time.Now)
			if again.Len() != 0 {
				t.Errorf("must stay quiet within the notice interval, got %q", again.String())
			}
		})
	}
}
