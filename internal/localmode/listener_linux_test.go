//go:build linux

package localmode

import "testing"

func TestProcLoopbackHeldByUser(t *testing.T) {
	row := func(addr, uid string) string {
		return "   0: " + addr + ":1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  " + uid + "        0 4242 1\n"
	}
	mine := func(uid, _ string) bool { return uid == "1000" }
	for name, tc := range map[string]struct {
		table string
		want  bool
	}{
		"mine":                    {row("0100007F", "1000"), true},
		"another user":            {row("0100007F", "1001"), false},
		"another user's wildcard": {row("0100007F", "1000") + row("00000000", "0"), false},
		"only a wildcard":         {row("00000000", "1000"), false},
		"nothing":                 {"", false},
	} {
		if got := procLoopbackHeldBy(tc.table, 8080, mine); got != tc.want {
			t.Errorf("%s = %v, want %v", name, got, tc.want)
		}
	}
}
