package platformimport

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/sourceupload"
)

func TestAdmitEntryHugeSizeCannotWrapTheByteCap(t *testing.T) {
	entries, total := 0, int64(0)
	if err := admitEntry(&entries, &total, "a", 1); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int64{math.MaxInt64, cpanelMaxBytes} {
		if err := admitEntry(&entries, &total, "b", size); !errors.Is(err, sourceupload.ErrTooLarge) {
			t.Fatalf("size %d: err = %v", size, err)
		}
	}
	if total != 1 || entries != 1 {
		t.Fatalf("refused entries were counted: %d %d", entries, total)
	}
	if err := admitEntry(&entries, &total, strings.Repeat("a", cpanelMaxPath+1), 0); !errors.Is(err, sourceupload.ErrTooLarge) {
		t.Fatalf("long name: err = %v", err)
	}
}

func TestRoomCapsDistinctNames(t *testing.T) {
	m := map[string]bool{}
	for i := range cpanelMaxNames {
		m[strconv.Itoa(i)] = true
	}
	if err := room(m, "0"); err != nil {
		t.Fatalf("known name refused: %v", err)
	}
	if err := room(m, "new"); !errors.Is(err, sourceupload.ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestClipDropsDirectionMarksAndCutsOnRunes(t *testing.T) {
	if got := clip("a\u202egpj.\u2066b\u200f\x1b"); got != "agpj.b" {
		t.Fatalf("clip = %q", got)
	}
	got := clip(strings.Repeat("a", 252) + "\u00e9\u00e9")
	if !utf8.ValidString(got) || len(got) != 252 {
		t.Fatalf("clip cut a rune: len %d valid %v", len(got), utf8.ValidString(got))
	}
}
