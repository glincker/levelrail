package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsEnvEditPlanSkipsUntouchedMaskedAndSecrets(t *testing.T) {
	stored := map[string]string{"TOKEN": apiclient.MaskedEnvValue, "MODE": "a", "OLD": "x", "NOTE": "two\nlines"}
	secrets := []string{"DB_PASSWORD"}
	original := renderEnvEditBuffer("web", stored, secrets)
	edited := strings.Replace(strings.Replace(original, "MODE=a", "MODE=b", 1), "OLD=x\n", "", 1) + "NEW=1\n"

	req, res, err := planEnvEdit(original, edited, stored, secrets)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Set) != 2 || req.Set["MODE"] != "b" || req.Set["NEW"] != "1" || !slices.Equal(req.Unset, []string{"OLD"}) {
		t.Fatalf("set %v unset %v", req.Set, req.Unset)
	}
	if !slices.Equal(res.Added, []string{"NEW"}) || !slices.Equal(res.Changed, []string{"MODE"}) {
		t.Fatalf("result %+v", res)
	}

	for label, bad := range map[string]string{
		"secret set":  original + "DB_PASSWORD=v\n",
		"copied mask": original + "OTHER=" + apiclient.MaskedEnvValue + "\n",
		"broken line": strings.Replace(original, "MODE=a", "MODE a", 1),
		"empty file":  "",
	} {
		if _, _, err := planEnvEdit(original, bad, stored, secrets); err == nil {
			t.Errorf("%s: want error", label)
		}
	}
}

func TestAppsEnvEditTempFileIsPrivateAndRemoved(t *testing.T) {
	old := editorRunner
	defer func() { editorRunner = old }()
	var seen string
	editorRunner = func(_, path string) error {
		seen = path
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
			t.Errorf("mode %v", info.Mode().Perm())
		}
		return os.ErrClosed
	}
	if _, err := editInTempFile("vi", "A=1\n"); err == nil {
		t.Fatal("want the editor error")
	}
	if _, err := os.Stat(seen); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind: %v", err)
	}
}
