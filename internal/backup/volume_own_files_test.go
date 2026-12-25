package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestImportOwnFiles(t *testing.T) {
	t.Parallel()
	entries := []tarEntry{{name: "./", typ: tar.TypeDir}, {name: "a", body: "x"}, {name: "theme", link: "/srv/theme", typ: tar.TypeSymlink}}
	f := &fakeTransferRuntime{}
	st, err := (&VolumeTransfer{Runtime: f}).Import(context.Background(), "v", bytes.NewReader(buildArchive(t, entries)), ImportOptions{MaxBytes: 1 << 20, OwnFiles: true})
	if err != nil || st.Entries != 2 {
		t.Fatalf("own files = %+v, %v", st, err)
	}
	if !slices.ContainsFunc(f.cmds, func(c []string) bool { return c[0] == "chmod" && c[1] == "644" }) {
		t.Errorf("the volume root did not get the folder's mode: %v", f.cmds)
	}
	through := append(slices.Clone(entries), tarEntry{name: "theme/evil", body: "x"})
	for name, tc := range map[string]struct {
		entries []tarEntry
		own     bool
	}{"absolute link in an upload": {entries, false}, "written through a link": {through, true}} {
		_, err := (&VolumeTransfer{Runtime: &fakeTransferRuntime{}}).Import(context.Background(), "v", bytes.NewReader(buildArchive(t, tc.entries)), ImportOptions{MaxBytes: 1 << 20, OwnFiles: tc.own})
		if !errors.Is(err, ErrUnsafeArchive) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// The helper image's tar does not read PAX records, so names have to be in the headers it knows.
func TestImportOwnFiles_NamesWithoutPAX(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"\u00e9.png", strings.Repeat("a", 120) + ".txt", "\u30c7\u30fc\u30bf/" + strings.Repeat("\u00fc", 80) + ".db"} {
		f := &fakeTransferRuntime{}
		archive := buildArchive(t, []tarEntry{{name: "./", typ: tar.TypeDir}, {name: name, body: "x"}, {name: "link", link: "/srv/" + name, typ: tar.TypeSymlink}})
		if _, err := (&VolumeTransfer{Runtime: f}).Import(context.Background(), "v", bytes.NewReader(archive), ImportOptions{MaxBytes: 1 << 20, OwnFiles: true}); err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		if bytes.Contains(f.extracted, []byte("PaxHeaders")) {
			t.Errorf("%q was written with a PAX record", name)
		}
		found := false
		for tr := tar.NewReader(bytes.NewReader(f.extracted)); ; {
			h, err := tr.Next()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					t.Errorf("%q: %v", name, err)
				}
				break
			}
			found = found || h.Name == name
		}
		if !found {
			t.Errorf("%q is not in the archive under its own name", name)
		}
	}
}
