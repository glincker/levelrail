package mirror

import (
	"slices"
	"testing"
)

func TestCandidates(t *testing.T) {
	const orig = "https://github.com/a/b.tgz"
	for _, tc := range []struct {
		name, base, original string
		want                 []string
		wantErr              bool
	}{
		{"unset", "", orig, []string{orig}, false},
		{"mirror then original", "https://m.example/dl/", orig, []string{"https://m.example/dl/github.com/a/b.tgz", orig}, false},
		{"query kept as is", "https://m.example", orig + "?t=1", []string{orig + "?t=1"}, false},
		{"userinfo kept as is", "https://m.example", "https://u:p@h/x", []string{"https://u:p@h/x"}, false},
		{"plain http mirror", "http://m.example", orig, nil, true},
		{"mirror with credentials", "https://u@m.example", orig, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Candidates(tc.base, tc.original)
			if (err != nil) != tc.wantErr || !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}
