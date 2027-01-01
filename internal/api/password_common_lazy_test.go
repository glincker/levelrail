package api

import "testing"

func TestIsCommonPasswordBuildsListOnFirstUse(t *testing.T) {
	cases := map[string]bool{"Password123": true, "letmein2031!": true, "vT9#qLm2-zR8wd": false}
	for password, want := range cases {
		if got := isCommonPassword(password); got != want {
			t.Errorf("isCommonPassword(%q) = %v, want %v", password, got, want)
		}
	}
}
