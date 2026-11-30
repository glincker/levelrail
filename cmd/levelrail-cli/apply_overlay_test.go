package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

const overlayBase = `# keep this comment
version: 1
kind: App
metadata: {name: web}
spec:
  project: shop
  service:
    build: {type: image, image: "ghcr.io/acme/web:1"}
    port: 3000
    replicas: 1
    domains: [a.example.com, b.example.com]
    env:
      LOG_LEVEL: info
      MODE: base
---
version: 1
kind: Tag
metadata: {name: untouched}
`

func writeOverlay(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prod.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOverlay_MergesByKindAndName(t *testing.T) {
	dir := writeOverlay(t, `version: 1
kind: App
metadata: {name: web}
spec:
  service:
    replicas: 3
    domains: [prod.example.com]
    env: {LOG_LEVEL: warn, MODE: null}
`)
	out, err := applyOverlays([]apiclient.IaCFile{{Name: "a.yaml", Content: overlayBase}}, []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	got := out[0].Content
	for _, want := range []string{"replicas: 3", "prod.example.com", "LOG_LEVEL: warn", "port: 3000", "project: shop"} {
		if !strings.Contains(got, want) {
			t.Errorf("merged lacks %q:\n%s", want, got)
		}
	}
	for _, bad := range []string{"a.example.com", "MODE", "\"3\""} {
		if strings.Contains(got, bad) {
			t.Errorf("merged keeps %q:\n%s", bad, got)
		}
	}
	if !strings.HasSuffix(got, "---\nversion: 1\nkind: Tag\nmetadata: {name: untouched}\n") {
		t.Errorf("untouched document changed:\n%s", got)
	}
}

func TestOverlay_UnknownTargetErrors(t *testing.T) {
	dir := writeOverlay(t, "version: 1\nkind: App\nmetadata: {name: ghost}\nspec: {service: {replicas: 2}}\n")
	_, err := applyOverlays([]apiclient.IaCFile{{Name: "a.yaml", Content: overlayBase}}, []string{dir})
	if err == nil || !strings.Contains(err.Error(), "App/ghost") {
		t.Fatalf("err = %v", err)
	}
}

func TestOverlay_PlaceholdersStayStrings(t *testing.T) {
	dir := writeOverlay(t, "version: 1\nkind: App\nmetadata: {name: web}\nspec: {service: {replicas: \"${{ env.REPLICAS }}\"}}\n")
	out, err := applyOverlays([]apiclient.IaCFile{{Name: "a.yaml", Content: overlayBase}}, []string{dir})
	if err != nil || !strings.Contains(out[0].Content, "${{ env.REPLICAS }}") {
		t.Fatalf("%v\n%v", err, out)
	}
}

func TestOverlay_RequestCarriesMergedFiles(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "a.yaml"), []byte(overlayBase), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := writeOverlay(t, "version: 1\nkind: App\nmetadata: {name: web}\nspec: {service: {replicas: 5}}\n")
	af := &applyFlags{}
	af.files = stringListFlag{base}
	af.overlays = stringListFlag{dir}
	prune, source, project, nd, coe := false, "", "", false, false
	af.prune, af.source, af.project, af.noDeploy, af.continueOnError = &prune, &source, &project, &nd, &coe
	req, err := buildIaCRequest(af, func(string) (string, bool) { return "", false })
	if err != nil || !strings.Contains(req.Files[0].Content, "replicas: 5") {
		t.Fatalf("%v %+v", err, req.Files)
	}
}
