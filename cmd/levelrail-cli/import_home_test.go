package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestImportCasaOSDryRun(t *testing.T) {
	var out, errb bytes.Buffer
	code := runImport("levelrail", []string{"casaos", "../../internal/homeimport/testdata/casaos"}, &out, &errb, noEnv)
	if code != exitOK {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	s := out.String()
	if !strings.Contains(s, "jellyfin") || !strings.Contains(s, "secret, value hidden") || strings.Contains(s, "nextcloud-db-pass") {
		t.Fatalf("report: %s", s)
	}
	if !strings.Contains(errb.String(), "nothing was created") {
		t.Fatalf("stderr: %s", errb.String())
	}
}

func TestImportUmbrelJSONAndFlagConflict(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runImport("levelrail", []string{"umbrel", "--json", "../../internal/homeimport/testdata/umbrel"}, &out, &errb, noEnv); code != exitOK || !strings.Contains(out.String(), `"uptime-kuma"`) {
		t.Fatalf("code %d: %s %s", code, out.String(), errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := runImport("levelrail", []string{"umbrel", "--dry-run", "--apply", "x"}, &out, &errb, noEnv); code == exitOK {
		t.Fatal("conflicting flags accepted")
	}
}

func TestImportApplyRefusesHostBindsBeforeAnyCall(t *testing.T) {
	var out, errb bytes.Buffer
	code := runImport("levelrail", []string{"casaos", "--apply", "--yes", "--api-url", "http://127.0.0.1:1", "../../internal/homeimport/testdata/casaos"}, &out, &errb, noEnv)
	if code == exitOK || !strings.Contains(out.String()+errb.String(), "root ability") {
		t.Fatalf("code %d: %s %s", code, out.String(), errb.String())
	}
}

func TestImportNameFlagNeedsOneApp(t *testing.T) {
	var out, errb bytes.Buffer
	code := runImport("levelrail", []string{"umbrel", "--json", "--name", "mine", "../../internal/homeimport/testdata/umbrel"}, &out, &errb, noEnv)
	if code == exitOK {
		t.Fatalf("--name accepted for many apps: %s", out.String())
	}
	out.Reset()
	errb.Reset()
	one := "../../internal/homeimport/testdata/umbrel/app-data/uptime-kuma"
	if code = runImport("levelrail", []string{"umbrel", "--json", "--name", "mine", one}, &out, &errb, noEnv); code != exitOK || !strings.Contains(out.String(), `"name": "mine"`) {
		t.Fatalf("code %d: %s %s", code, out.String(), errb.String())
	}
}
