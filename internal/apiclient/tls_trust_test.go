package apiclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTLSTrustClient(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.EscapedPath())
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/v1/tls/trust/bundle.pem":
			_, _ = io.WriteString(w, "PEM")
		default:
			_, _ = io.WriteString(w, `{"anchors":null}`)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "")
	ctx := context.Background()
	if _, err := c.ListTLSTrust(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteTLSTrust(ctx, "ta_1/x"); err != nil {
		t.Fatal(err)
	}
	b, err := c.TLSTrustBundle(ctx)
	if err != nil || string(b) != "PEM" {
		t.Fatalf("bundle = %q, %v", b, err)
	}
	want := []string{"GET /api/v1/tls/trust", "DELETE /api/v1/tls/trust/ta_1%2Fx", "GET /api/v1/tls/trust/bundle.pem"}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("request %d = %q, want %q", i, got[i], w)
		}
	}
}
