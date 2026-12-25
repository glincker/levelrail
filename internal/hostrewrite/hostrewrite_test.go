package hostrewrite

import "testing"

func TestReplaceWholeHostsOnly(t *testing.T) {
	const from, to = "old.example.com", "new.example.com"
	cases := []struct {
		in, want string
		n        int
		email    bool
	}{
		{"https://OLD.example.com:8443/a?b=1", "https://new.example.com:8443/a?b=1", 1, false},
		{"old.example.com,my-old.example.com", "new.example.com,my-old.example.com", 1, false},
		{"https://old.example.com.au", "https://old.example.com.au", 0, false},
		{"https://api.old.example.com", "https://api.old.example.com", 0, false},
		{"https%3A%2F%2Fold.example.com%2Fcb", "https%3A%2F%2Fnew.example.com%2Fcb", 1, false},
		{"mail@old.example.com", "mail@old.example.com", 0, true},
		{"postgres://u:p@old.example.com/db", "postgres://u:p@new.example.com/db", 1, false},
		{"see old.example.com.", "see new.example.com.", 1, false},
		{"", "", 0, false},
	}
	for _, tc := range cases {
		got, n, email := Replace(tc.in, from, to)
		if got != tc.want || n != tc.n || email != tc.email {
			t.Errorf("Replace(%q) = %q, %d, %v; want %q, %d, %v", tc.in, got, n, email, tc.want, tc.n, tc.email)
		}
	}
}
