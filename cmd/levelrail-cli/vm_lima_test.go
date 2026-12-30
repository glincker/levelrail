package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/limadist"
)

func fakeLimaHost(t *testing.T, installed *[]limadist.Options) {
	t.Helper()
	old := hostLima
	t.Cleanup(func() { hostLima = old })
	dir := t.TempDir()
	hostLima = limaHost{
		goos: "darwin", arch: "arm64",
		dataDir:  func() (string, error) { return dir, nil },
		lookPath: func(string) (string, error) { return "", errors.New("missing") },
		install: func(_ context.Context, o limadist.Options) (string, error) {
			*installed = append(*installed, o)
			o.Progress(5<<20, 10<<20)
			return "/x/bin/limactl", nil
		},
	}
}

func TestVMLimaAsksBeforeDownloading(t *testing.T) {
	var installed []limadist.Options
	fakeLimaHost(t, &installed)
	env := vmEnvMap(map[string]string{limadist.EnvBaseURL: "https://mirror.example.com/l"})
	var out, errb bytes.Buffer

	if code := runVM("lr", []string{"lima", "status", "--json"}, &out, &errb, env); code != exitOK {
		t.Fatalf("status: %d %s", code, errb.String())
	}
	var st limaStatus
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || st.Installed || st.Version != limadist.Version ||
		st.DownloadBytes <= 0 || !strings.HasPrefix(st.DownloadURL, "https://mirror.example.com/l/v") || !strings.HasSuffix(st.PartPath, ".part") {
		t.Fatalf("status = %+v %v", st, err)
	}

	out.Reset()
	if code := runVM("lr", []string{"lima", "install"}, &out, &errb, env); code != exitUsage || len(installed) != 0 {
		t.Fatalf("without --yes: code %d, %d installs", code, len(installed))
	}

	out.Reset()
	errb.Reset()
	if code := runVM("lr", []string{"lima", "install", "--yes"}, &out, &errb, env); code != exitOK || len(installed) != 1 {
		t.Fatalf("install: %d %s", code, errb.String())
	}
	if !strings.Contains(errb.String(), "50% (5 of 10 MiB)") {
		t.Errorf("progress = %q", errb.String())
	}
}

func TestOfferLimaInstallsOnlyAfterAYes(t *testing.T) {
	env := vmEnvMap(nil)
	for _, c := range []struct {
		name, answer string
		terminal     bool
		f            vmFlags
		want         bool
	}{
		{"yes", "y\n", true, vmFlags{}, true},
		{"no", "n\n", true, vmFlags{}, false},
		{"no terminal", "", false, vmFlags{}, false},
		{"--yes without a terminal", "", false, vmFlags{yes: true}, true},
		{"--json never asks", "y\n", true, vmFlags{jsonOut: true}, false},
		{"--json --yes", "", true, vmFlags{jsonOut: true, yes: true}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var installed []limadist.Options
			fakeLimaHost(t, &installed)
			fakeLimaPrompt(t, c.terminal, c.answer)
			var out, errb bytes.Buffer
			got, err := offerLima(c.f, &out, &errb, env)
			if err != nil || got != c.want || (len(installed) == 1) != c.want || out.Len() != 0 {
				t.Fatalf("got %v err %v installs %d stdout %q", got, err, len(installed), out.String())
			}
		})
	}
}

func TestOfferLimaReportsFailedDownloadAndPreflight(t *testing.T) {
	var installed []limadist.Options
	fakeLimaHost(t, &installed)
	fakeLimaPrompt(t, false, "")
	hostLima.install = func(context.Context, limadist.Options) (string, error) { return "", errors.New("offline") }
	var out, errb bytes.Buffer
	if got, err := offerLima(vmFlags{yes: true}, &out, &errb, vmEnvMap(nil)); got || err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("got %v %v", got, err)
	}
	limaPreflight = func(func(string) (string, bool)) error { return errors.New("this Mac cannot") }
	if got, err := offerLima(vmFlags{yes: true}, &out, &errb, vmEnvMap(nil)); got || err == nil || !strings.Contains(err.Error(), "cannot") {
		t.Fatalf("got %v %v", got, err)
	}
}

func fakeLimaPrompt(t *testing.T, terminal bool, answer string) {
	t.Helper()
	oldIn, oldPre := limaPromptInput, limaPreflight
	t.Cleanup(func() { limaPromptInput, limaPreflight = oldIn, oldPre })
	limaPreflight = func(func(string) (string, bool)) error { return nil }
	limaPromptInput = func(io.Writer) io.Reader {
		if !terminal {
			return nil
		}
		return strings.NewReader(answer)
	}
}

func TestOldLimaIsJudgedAndReplacedOnlyAfterAYes(t *testing.T) {
	for _, c := range []struct {
		name, version string
		yes, reload   bool
		refused       bool
	}{
		{"too old, no consent", "limactl version 1.2.0\n", false, false, true},
		{"too old, --yes", "limactl version 1.2.0\n", true, true, false},
		{"unreadable never blocks", "weird\n", false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var installed []limadist.Options
			fakeLimaHost(t, &installed)
			fakeLimaPrompt(t, false, "")
			hostLima.lookPath = func(string) (string, error) { return "/usr/local/bin/limactl", nil }
			hostLima.version = func(context.Context, string) (string, error) { return c.version, nil }
			var out, errb bytes.Buffer
			reload, err := refreshOldLima("lr", vmFlags{yes: c.yes}, &out, &errb, vmEnvMap(nil))
			if reload != c.reload || (err != nil) != c.refused {
				t.Fatalf("reload %v err %v", reload, err)
			}
		})
	}
}
