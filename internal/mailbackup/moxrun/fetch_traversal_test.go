package moxrun

import "testing"

func TestSafeJoinRefusesEscapes(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"../evil", "a/../../evil", "/etc/passwd", ".."} {
		if _, err := safeJoin(root, name); err == nil {
			t.Errorf("%q: expected refusal", name)
		}
	}
	if _, err := safeJoin(root, "a/b"); err != nil {
		t.Fatal(err)
	}
}
