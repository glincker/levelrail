package casecheck

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestTracked(t *testing.T) {
	got := Tracked([]string{"src/Button.tsx", "src/app.ts", "src/App.ts", "gone.ts"}, []string{"src/button.tsx", "src/app.ts"})
	if len(got) != 2 || got[0].Actual != "src/button.tsx" || got[1].Wrote != "src/App.ts" {
		t.Fatalf("%+v", got)
	}
}

func TestImports(t *testing.T) {
	root := t.TempDir()
	src := "import a from './Button'\nimport b from './util.js'\n// import c from './BUTTON'\n" +
		"const d = require('./lib')\nimport e from './nothing'\nimport f from 'react'\n"
	if err := os.WriteFile(filepath.Join(root, "main.ts"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	files := []string{"main.ts", "button.tsx", "util.ts", "lib/index.js"}
	got := Imports(context.Background(), root, files, 10)
	if len(got) != 1 || got[0].Line != 1 || got[0].Actual != "button.tsx" {
		t.Fatalf("%+v", got)
	}
	if got := Imports(context.Background(), root, files, 0); got != nil {
		t.Fatalf("cap ignored: %+v", got)
	}
}

func TestAccentForms(t *testing.T) {
	composed, split := "caf\u00e9.png", "cafe\u0301.png"
	if got := Tracked([]string{composed}, []string{split}); len(got) != 1 || got[0].Actual != split {
		t.Fatalf("%+v", got)
	}
	if got := Tracked([]string{composed}, []string{composed}); got != nil {
		t.Fatalf("same form: %+v", got)
	}
}
