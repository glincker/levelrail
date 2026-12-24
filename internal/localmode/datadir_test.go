package localmode

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMakeDataDirProtectsOnlyItsOwnFolder(t *testing.T) {
	var got []string
	protect := func(path string) error { got = append(got, path); return nil }
	fresh := filepath.Join(t.TempDir(), "data")
	if err := MakeDataDir(fresh, protect); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != fresh {
		t.Errorf("protected = %q, want the new folder", got)
	}
	refused := errors.New("refused")
	if err := MakeDataDir(fresh, func(string) error { return refused }); !errors.Is(err, refused) {
		t.Errorf("a failed protection must stop the start, got %v", err)
	}

	got = nil
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The second start finds the marker of the first.
	for range 2 {
		if err := MakeDataDir(other, protect); err != nil {
			t.Fatal(err)
		}
		if err := MarkInstance(other); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 0 {
		t.Errorf("a folder holding other files must keep its permissions, protected %q", got)
	}
}
