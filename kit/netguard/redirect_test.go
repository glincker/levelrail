package netguard

import (
	"errors"
	"net/http"
	"net/url"
	"testing"
)

func TestSameOriginRedirect(t *testing.T) {
	base, _ := url.Parse("https://vault.example:8200")
	check := SameOriginRedirect(base)
	req := func(u string) *http.Request { r, _ := http.NewRequest(http.MethodGet, u, nil); return r }
	if err := check(req("https://vault.example:8200/x"), nil); err != nil {
		t.Fatalf("same origin refused: %v", err)
	}
	for _, u := range []string{"https://other.example:8200/x", "http://vault.example:8200/x"} {
		if err := check(req(u), nil); !errors.Is(err, ErrRedirectBlocked) {
			t.Fatalf("%s: got %v", u, err)
		}
	}
	via := make([]*http.Request, maxRedirects+1)
	if err := check(req("https://vault.example:8200/x"), via); !errors.Is(err, ErrRedirectBlocked) {
		t.Fatalf("too many redirects: %v", err)
	}
}
