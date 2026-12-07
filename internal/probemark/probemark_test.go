package probemark

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConsumeIsSingleUseAndHostBound(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://app.test:443/", nil)
	marked, release := Mark(req)
	defer release()
	nonce := marked.Header.Get(Header)
	try := func(host, value string) bool {
		r := httptest.NewRequest(http.MethodGet, "https://"+host+"/", nil)
		r.Header.Set(Header, value)
		ok := Consume(r)
		if r.Header.Get(Header) != "" {
			t.Fatal("header not stripped")
		}
		return ok
	}
	if try("app.test", "forged") || try("other.test", nonce) {
		t.Fatal("forged or foreign host accepted")
	}
	if !try("app.test", nonce) {
		t.Fatal("real probe refused")
	}
	if try("app.test", nonce) {
		t.Fatal("replay accepted")
	}
}
