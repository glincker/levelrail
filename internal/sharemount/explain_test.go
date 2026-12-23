package sharemount

import (
	"strings"
	"testing"
)

func TestExplain(t *testing.T) {
	cases := []struct{ protocol, host, cause, want string }{
		{"cifs", "10.0.0.2", "mount: permission denied", "refused the sign in"},
		{"nfs", "10.0.0.2", "mount: permission denied", "permission rule"},
		{"cifs", "10.0.0.2", "mount: no such file or directory", "share name"},
		{"nfs", "10.0.0.2", "NAS 10.0.0.2:2049 is not reachable from this node", "NFS is turned on"},
		{"nfs", "nas.local", "error resolving passed in network volume address", "IP address"},
		{"nfs", "10.0.0.2", "something else", "something else"},
	}
	for _, c := range cases {
		got := Explain(c.protocol, c.host, c.cause)
		if !strings.Contains(got, c.want) || !strings.Contains(got, c.cause) {
			t.Errorf("Explain(%q, %q, %q) = %q, want it to contain %q", c.protocol, c.host, c.cause, got, c.want)
		}
	}
}
