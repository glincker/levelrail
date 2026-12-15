package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dockerssh"
	"github.com/glincker/levelrail/internal/platformimport"
)

type fakeDokkuRunner struct{ ran [][]string }

func (f *fakeDokkuRunner) RunDokku(_ context.Context, args []string) ([]byte, error) {
	f.ran = append(f.ran, args)
	name := strings.ReplaceAll(strings.Join(args, "_"), ":", "-") + ".txt"
	b, err := os.ReadFile(filepath.Join("..", "platformimport", "testdata", "dokku_ssh", name)) //nolint:gosec // fixed fixture dir
	if err != nil {
		return nil, errors.New("not recorded")
	}
	return b, nil
}

func TestDokkuSSHDryRunReturnsPlanWithoutSecretValues(t *testing.T) {
	h, _, _ := newSSHHarness(t, &moveSaver{})
	runner := &fakeDokkuRunner{}
	h.rt.appImportLive.newDokkuRunner = func(dockerssh.Config) platformimport.DokkuRunner { return runner }
	body := `{"platform":"dokku-ssh","ssh":{"host":"127.0.0.1","user":"root","private_key":` + jsonString(sshTestKey) +
		`,"host_key_fingerprint":"` + sshTestFingerprint + `"}}`
	rec := h.call(http.MethodPost, "/api/v1/imports/platform/discover", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("discover: %d %s", rec.Code, rec.Body.String())
	}
	out := rec.Body.String()
	for _, want := range []string{"blog.example.com", "blogdb", "linked to postgres service", "linked database data"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan lacks %q: %s", want, out)
		}
	}
	for _, leak := range []string{"fixture-not-real", "secret-key-material", "private_key"} {
		if strings.Contains(out, leak) {
			t.Fatalf("plan leaks %q", leak)
		}
	}
	noFP := `{"platform":"dokku-ssh","ssh":{"host":"127.0.0.1","user":"root","private_key":"k"}}`
	if rec = h.call(http.MethodPost, "/api/v1/imports/platform/discover", noFP); rec.Code != http.StatusBadRequest {
		t.Fatalf("no fingerprint: %d", rec.Code)
	}
}
