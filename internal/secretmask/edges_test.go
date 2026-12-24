package secretmask

import "testing"

func TestMaskEdges(t *testing.T) {
	if got := New().MaskEdges("ok\n", true); got != "ok\n" {
		t.Errorf("empty registry: got %q", got)
	}
	r := New()
	r.Add("first-secret-line\nshared-secret-line")
	r.Add("shared-secret-line\nother-secret-line")
	for name, tc := range map[string]struct {
		in   string
		cut  bool
		want string
	}{
		"cut before":            {"shared-secret-line\nok", true, "[redacted]\nok"},
		"not cut keeps a tail":  {"shared-secret-line\nok", false, "shared-secret-line\nok"},
		"cut after":             {"ok\nfirst-secret-line\nsha", false, "ok\n[redacted]"},
		"cut on both sides":     {"secret-li", true, "[redacted]"},
		"overlap keeps nothing": {"ok\nfirst-secret-line\nshared-secret-line", true, "ok\n[redacted]"},
		"plain text":            {"nothing here\n", true, "nothing here\n"},
	} {
		if got := r.MaskEdges(tc.in, tc.cut); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
	if got := r.MaskEdges("extra-two\nok", true, "extra-one\nextra-two"); got != "[redacted]\nok" {
		t.Errorf("extra: got %q", got)
	}
}
