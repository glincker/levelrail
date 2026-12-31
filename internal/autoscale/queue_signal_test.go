package autoscale

import "testing"

func TestParseRef(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Ref{
		"queue:redis/emails":     {Database: "redis", Prefix: "bull", Queue: "emails"},
		"queue:redis/a:b:emails": {Database: "redis", Prefix: "a:b", Queue: "emails"},
	} {
		if got, ok := ParseRef(in); !ok || got != want {
			t.Errorf("ParseRef(%q) = %+v, %v, want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"cpu", "queue:redis", "queue:/emails", "queue:redis/", "queue:redis/:emails"} {
		if _, ok := ParseRef(in); ok {
			t.Errorf("ParseRef(%q) accepted", in)
		}
	}
}
