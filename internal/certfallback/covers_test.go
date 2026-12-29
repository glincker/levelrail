package certfallback

import "testing"

func TestCovers(t *testing.T) {
	set := map[string]bool{"a.example.com": true, "*.lab.example.com": true}
	for host, want := range map[string]bool{
		"A.example.com": true, "x.lab.example.com": true, "lab.example.com": false,
		"y.x.lab.example.com": false, "b.example.com": false,
	} {
		if got := Covers(set, host); got != want {
			t.Errorf("Covers(%q) = %v, want %v", host, got, want)
		}
	}
}
