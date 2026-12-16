package build

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixturePatch = `--- a/src/app.txt
+++ b/src/app.txt
@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
--- /dev/null
+++ b/added.txt
@@ -0,0 +1,1 @@
+new file
`

func TestPrepareSourceAppliesPatchAndOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"src/app.txt": "one\ntwo\nthree\n", "Dockerfile": "FROM scratch\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	override := "FROM alpine\nCOPY . /app\n"
	rec, err := PrepareSource(dir, "Dockerfile", override, []SourcePatch{{Name: "fix.diff", Diff: fixturePatch}})
	if err != nil {
		t.Fatalf("PrepareSource: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	got, _ := root.ReadFile("src/app.txt")
	if string(got) != "one\nTWO\nthree\n" {
		t.Fatalf("patched file = %q", got)
	}
	if b, _ := root.ReadFile("added.txt"); string(b) != "new file\n" {
		t.Fatalf("added file = %q", b)
	}
	if b, _ := root.ReadFile("Dockerfile"); string(b) != override {
		t.Fatalf("build context Dockerfile = %q, want the override", b)
	}
	if rec.OverrideSHA256 != TextSHA256(override) || len(rec.Patches) != 1 || rec.Patches[0].Name != "fix.diff" {
		t.Fatalf("receipt = %+v", rec)
	}
}

func TestPrepareSourceBadPatchNamesPatch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\ny\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := "--- a/a.txt\n+++ b/a.txt\n@@ -1,2 +1,2 @@\n nope\n-y\n+z\n"
	_, err := PrepareSource(dir, "Dockerfile", "", []SourcePatch{{Name: "broken.diff", Diff: bad}})
	if !errors.Is(err, ErrPatchFailed) || !strings.Contains(err.Error(), "broken.diff") || !strings.Contains(err.Error(), "hunk 1") {
		t.Fatalf("err = %v", err)
	}
	escape := "--- a/../x\n+++ b/../x\n@@ -1,1 +1,1 @@\n-a\n+b\n"
	if _, err := PrepareSource(dir, "Dockerfile", "", []SourcePatch{{Name: "esc.diff", Diff: escape}}); !errors.Is(err, ErrPatchFailed) {
		t.Fatalf("escape err = %v", err)
	}
}
