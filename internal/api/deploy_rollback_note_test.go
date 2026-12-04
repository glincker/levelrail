package api

import "testing"

func TestRollbackNoteKeepsTheConfigChoice(t *testing.T) {
	for note, want := range map[string]struct {
		to       string
		keep, ok bool
	}{
		rollbackNote("dep_a", false):                     {"dep_a", false, true},
		"policy ok " + rollbackNote("dep_a", true):       {"dep_a", true, true},
		"RollbackTo: dep_b. PR comment by someone on #3": {"dep_b", false, true},
		"no rollback here":                               {"", false, false},
		"RollbackTo: ":                                   {"", false, false},
	} {
		to, keep, ok := parseRollbackNote(note)
		if to != want.to || keep != want.keep || ok != want.ok {
			t.Errorf("parseRollbackNote(%q) = %q %v %v, want %+v", note, to, keep, ok, want)
		}
	}
}
