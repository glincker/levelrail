package macosrt

import "testing"

func TestParseSystemProxy(t *testing.T) {
	manual := `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : build.corp
  }
  HTTPEnable : 0
  HTTPProxy : old
  HTTPSEnable : 1
  HTTPSPort : 8080
  HTTPSProxy : me:secret@proxy.corp
}`
	p := ParseSystemProxy(manual)
	if p.HTTPS != "proxy.corp:8080" || p.HTTP != "" || p.Script {
		t.Fatalf("%+v", p)
	}
	for host, want := range map[string]bool{"nas.local": true, "Build.corp": true, "server.example.com": false} {
		if p.Bypasses(host) != want {
			t.Errorf("Bypasses(%q) = %v", host, !want)
		}
	}
	if got := ParseSystemProxy("<dictionary> {\n  ProxyAutoConfigEnable : 1\n}"); !got.Script || got.HTTPS != "" {
		t.Fatalf("%+v", got)
	}
	if got := ParseSystemProxy("<dictionary> {\n}"); got.Script || got.HTTP != "" || got.HTTPS != "" {
		t.Fatalf("%+v", got)
	}
}
