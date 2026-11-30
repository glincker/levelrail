package k8srelay

import (
	"strings"
	"testing"
)

func TestParsePathRoundTrip(t *testing.T) {
	for _, p := range []string{
		"/version", "/readyz", "/api/v1/nodes", "/api/v1/namespaces/apps",
		"/api/v1/namespaces/apps/pods/web-1/log",
		"/apis/apps/v1/namespaces/apps/deployments/web",
		"/apis/networking.k8s.io/v1/ingresses",
	} {
		tg, err := ParsePath(p)
		if err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if tg.Path() != p {
			t.Errorf("round trip %q -> %q", p, tg.Path())
		}
	}
}

// FuzzParsePath checks the invariant that anything accepted is already in
// canonical form, so what the policy matched is exactly what is forwarded.
func FuzzParsePath(f *testing.F) {
	for _, s := range []string{
		"/api/v1/namespaces/apps/pods", "/api/v1/namespaces/a%2fb/pods", "/api/v1//pods",
		"/api/v1/namespaces/apps/pods/../secrets", "/apis/apps/v1/namespaces/x/deployments/y",
		"/api/v1/namespaces/apps/Pods", "/version", "/\x00", "/api/v1/namespaces/%2e%2e/pods",
		"/api/v1/namespaces/apps/pods/", "/api/v1/./pods", "",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		tg, err := ParsePath(p)
		if err != nil {
			return
		}
		if tg.Path() != p {
			t.Fatalf("accepted %q but canonical form is %q", p, tg.Path())
		}
		for _, bad := range []string{"..", "//", "%", "\\", ";", "?", "#"} {
			if strings.Contains(p, bad) {
				t.Fatalf("accepted %q containing %q", p, bad)
			}
		}
		if p != strings.ToLower(p) {
			t.Fatalf("accepted uppercase path %q", p)
		}
	})
}
