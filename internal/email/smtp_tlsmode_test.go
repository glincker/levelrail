package email

import "testing"

func TestEffectiveTLSMode(t *testing.T) {
	cases := []struct{ mode, port, want string }{
		{TLSAuto, "465", TLSImplicit},
		{TLSAuto, "2465", TLSImplicit},
		{TLSAuto, "587", TLSAuto},
		{TLSAuto, "2587", TLSAuto},
		{TLSStartTLS, "2465", TLSStartTLS},
		{TLSNone, "465", TLSNone},
	}
	for _, c := range cases {
		if got := effectiveTLSMode(c.mode, c.port); got != c.want {
			t.Errorf("effectiveTLSMode(%q, %q) = %q, want %q", c.mode, c.port, got, c.want)
		}
	}
}
