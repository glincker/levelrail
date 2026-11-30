package clistyle

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

var bannerInfo = []string{"Levelrail CLI v1.6.0", "api.example.com  server v1.6.0", "~/projects/shop"}

func TestBanner_Golden(t *testing.T) {
	for _, m := range modes {
		t.Run(m.String(), func(t *testing.T) {
			got := BannerString(m, false, true, bannerInfo)
			path := filepath.Join("testdata", "banner_"+m.String()+".golden")
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Fatalf("golden mismatch for %s", path)
			}
		})
	}
}

func TestBanner_AlignsTextAndFits80Columns(t *testing.T) {
	out := BannerString(ModeNone, false, true, bannerInfo)
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != len(mediumLines) {
		t.Fatalf("banner has %d rows, want the mark's %d", len(lines), len(mediumLines))
	}
	col := -1
	for _, l := range lines {
		if utf8.RuneCountInString(l) > 80 {
			t.Fatalf("row is wider than 80 columns: %q", l)
		}
		if strings.HasSuffix(l, " ") {
			t.Fatalf("trailing space in %q", l)
		}
		if i := strings.Index(l, "Levelrail"); i >= 0 {
			col = utf8.RuneCountInString(l[:i])
		}
	}
	if col < 0 {
		t.Fatal("product name missing")
	}
	// Every text line starts in the same column, right of the widest mark row.
	for _, want := range bannerInfo {
		for _, l := range lines {
			if i := strings.Index(l, want); i >= 0 && utf8.RuneCountInString(l[:i]) != col {
				t.Fatalf("%q starts in column %d, want %d", want, utf8.RuneCountInString(l[:i]), col)
			}
		}
	}
}

func TestBanner_NoUnicodeIsTextOnlyAndNoEscapesWhenOff(t *testing.T) {
	if got := BannerString(ModeTrueColor, false, false, bannerInfo); strings.ContainsAny(got, "▗▝▖▘█\x1b") {
		t.Fatalf("no-unicode banner must be plain text: %q", got)
	}
	if got := BannerString(ModeNone, true, true, bannerInfo); strings.Contains(got, "\x1b") {
		t.Fatalf("color off must print no escapes: %q", got)
	}
}
