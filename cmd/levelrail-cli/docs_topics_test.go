package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDocsTopicsMatchTheEmbeddedFiles(t *testing.T) {
	entries, err := fs.ReadDir(docsTopicFS, "docs_topics")
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range entries {
		files = append(files, strings.TrimSuffix(e.Name(), ".txt"))
	}
	ordered := slices.Clone(docsTopicOrder)
	slices.Sort(ordered)
	if !slices.Equal(files, ordered) {
		t.Fatalf("docs_topics files %v, docsTopicOrder %v", files, docsTopicOrder)
	}
}

// Each "  {prog} cmd ... --flag" line must name a real command whose help lists that flag, so topics cannot drift.
func TestDocsTopicsNameRealCommandsAndFlags(t *testing.T) {
	for _, name := range docsTopicOrder {
		text, _ := docsTopic("levelrail-cli", name)
		for _, line := range strings.Split(text, "\n") {
			rest, ok := strings.CutPrefix(strings.TrimSpace(line), "levelrail-cli ")
			if !ok || !strings.HasPrefix(line, "  ") {
				continue
			}
			rest, _, _ = strings.Cut(rest, "  ")
			var path, flags []string
			pathDone := false
			for _, f := range strings.Fields(rest) {
				if f = strings.Trim(f, "[]"); strings.HasPrefix(f, "--") {
					flags = append(flags, f)
					pathDone = true
					continue
				}
				if !pathDone && f == strings.ToLower(f) && !strings.ContainsAny(f, "<=.") {
					path = append(path, f)
				} else {
					pathDone = true
				}
			}
			if len(path) == 0 {
				// "--debug <command>" style lines name a global flag, not a command.
				continue
			}
			help := helpFor(path)
			if !strings.Contains(help, "Usage") {
				t.Errorf("%s: %q is not a command: %s", name, strings.Join(path, " "), help)
				continue
			}
			for _, fl := range flags {
				fl, _, _ = strings.Cut(fl, "=")
				if !strings.Contains(help, fl) && !strings.Contains(help, strings.TrimPrefix(fl, "-")) {
					t.Errorf("%s: %q help lacks %s", name, strings.Join(path, " "), fl)
				}
			}
		}
	}
}

func TestDocsTopicPrintsAndListsOffline(t *testing.T) {
	var out, errb bytes.Buffer
	if code := runDocs("lrail", []string{"deploy"}, &out, &errb, nil); code != exitOK || !strings.Contains(out.String(), "lrail apps wait <app>") {
		t.Fatalf("exit %d out %q err %q", code, out.String(), errb.String())
	}
	out.Reset()
	if code := runDocs("lrail", []string{"topics", "--json"}, &out, &errb, nil); code != exitOK {
		t.Fatalf("topics exit %d: %s", code, errb.String())
	}
	var list []docsTopicEntry
	if err := json.Unmarshal(out.Bytes(), &list); err != nil || len(list) != len(docsTopicOrder) || list[0].Name != "getting-started" || list[0].Summary == "" {
		t.Fatalf("topics json %q: %v", out.String(), err)
	}
	out.Reset()
	errb.Reset()
	if code := runDocs("lrail", []string{"kubernetes"}, &out, &errb, nil); code != exitValidation || !strings.Contains(errb.String(), "docs topics") {
		t.Fatalf("unknown topic exit %d err %q", code, errb.String())
	}
}

func TestDocsManWritesTheOverviewPage(t *testing.T) {
	dir := t.TempDir()
	var out, errb bytes.Buffer
	if runDocs("levelrail-cli", []string{"--format", "man", "--out-dir", dir}, &out, &errb, nil) != exitOK {
		t.Fatal(errb.String())
	}
	page, err := os.ReadFile(filepath.Join(dir, "lrail.1")) //nolint:gosec // temp dir
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{".TH LRAIL 1", ".SH COMMANDS", ".SH TOPICS", ".SS troubleshooting", ".BR levelrail\\-cli\\-apps (1)"} {
		if !bytes.Contains(page, []byte(want)) {
			t.Errorf("lrail.1 lacks %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "levelrail-cli.1")); err != nil {
		t.Fatal(err)
	}
}
