package domaindoctor

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPostQuantumAgainstLocalServer(t *testing.T) {
	cases := []struct {
		name   string
		curves []tls.CurveID
		hybrid bool
	}{
		{"hybrid", []tls.CurveID{tls.X25519MLKEM768}, true},
		{"classic", []tls.CurveID{tls.X25519}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.NotFoundHandler())
			srv.TLS = &tls.Config{CurvePreferences: tc.curves, MinVersion: tls.VersionTLS13}
			srv.StartTLS()
			defer srv.Close()
			pc, err := NetTLS{}.Handshake(context.Background(), srv.Listener.Addr().String(), "example.com")
			if err != nil {
				t.Fatal(err)
			}
			c := (&run{tls: &pc}).checkPostQuantum(context.Background())
			if c.State != StatePass || hybridGroup(pc.Group) != tc.hybrid {
				t.Fatalf("check = %+v, group %v", c, pc.Group)
			}
		})
	}
}
