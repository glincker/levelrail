package serverready

import "testing"

func TestParseLsofNames(t *testing.T) {
	long := "p1\ncssh\np2\ncssh\np3\ncnode\x1b[31m\nf7\n"
	if got := ParseLsofNames(long); got != "ssh, node[31m" {
		t.Fatalf("got %q", got)
	}
	if got := ParseLsofNames(""); got != "" {
		t.Fatalf("got %q", got)
	}
}
