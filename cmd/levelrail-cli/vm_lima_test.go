package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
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
	env := vmEnvMap(map[string]string{vmruntime.EnvExperimental: "on", limadist.EnvBaseURL: "https://mirror.example.com/l"})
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
