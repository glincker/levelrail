package cloudflarehub

import (
	"strings"
	"testing"
)

func TestTunnelRouteHelpers(t *testing.T) {
	run := RunSnippets("My Edge!", "ab'c", true)
	if !strings.Contains(run.Docker, "cloudflared-my-edge ") || !strings.Contains(run.Docker, `'ab'\''c'`) || !run.ShownOnce {
		t.Fatalf("snippets wrong: %+v", run)
	}

	want, err := NormalizeRoutes([]HostnameRoute{{Hostname: " App.Example.com ", Service: "http://localhost:80"}, {Hostname: "b.example.com", Service: "https://x:443"}})
	if err != nil || want[0].Hostname != "app.example.com" {
		t.Fatalf("normalize: %v %+v", err, want)
	}
	for _, bad := range [][]HostnameRoute{
		{{Hostname: "nodot", Service: "http://x"}},
		{{Hostname: "a.example.com", Service: "localhost:80"}},
		{{Hostname: "a.example.com", Service: "http://x"}, {Hostname: "a.example.com", Service: "http://y"}},
	} {
		if _, err := NormalizeRoutes(bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}

	cur := []HostnameRoute{{Hostname: "a.example.com", Service: "http://old"}, {Hostname: "gone.example.com", Service: "http://g"}}
	diff := DiffRoutes(cur, []HostnameRoute{{Hostname: "a.example.com", Service: "http://new"}, {Hostname: "b.example.com", Service: "http://b"}})
	got := ""
	for _, d := range diff {
		got += d.Op + ":" + d.Hostname + " "
	}
	if got != "update:a.example.com add:b.example.com remove:gone.example.com " {
		t.Fatalf("diff %q", got)
	}
	if z, ok := zoneFor([]cfZone{{ID: "1", Name: "example.com"}, {ID: "2", Name: "a.example.com"}}, "x.a.example.com"); !ok || z.ID != "2" {
		t.Fatalf("zoneFor picked %+v", z)
	}
}
