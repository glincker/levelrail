package envrules

import "testing"

func TestStripCommentOnly(t *testing.T) {
	for raw, want := range map[string]string{
		" # note": "", "\t# note": "", "#x": "#x", " a # b": " a # b", ` "# q"`: ` "# q"`, "": "",
	} {
		if got := StripCommentOnly(raw); got != want {
			t.Errorf("StripCommentOnly(%q) = %q, want %q", raw, got, want)
		}
	}
}
