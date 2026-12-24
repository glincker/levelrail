package api

import (
	"context"
	"errors"
	"testing"
)

func TestControlPlaneBaseURL(t *testing.T) {
	tests := []struct {
		name      string
		primary   string
		dashboard string
		want      string
	}{
		{name: "primary only", primary: "deploy.example.com", want: "https://deploy.example.com"},
		{name: "dashboard only", dashboard: "https://panel.example.com", want: "https://panel.example.com"},
		{name: "dashboard with port", dashboard: "https://panel.example.com:8443", want: "https://panel.example.com:8443"},
		{name: "dashboard public ip", dashboard: "https://8.8.8.8", want: "https://8.8.8.8"},
		{name: "both, primary wins", primary: "deploy.example.com", dashboard: "https://panel.example.com", want: "https://deploy.example.com"},
		{name: "nothing set"},
		{name: "http dashboard", dashboard: "http://panel.example.com"},
		{name: "lan ip", dashboard: "https://192.168.1.5:8443"},
		{name: "loopback", dashboard: "https://127.0.0.1"},
		{name: "short loopback form", dashboard: "https://127.1"},
		{name: "hex ip form", dashboard: "https://127.0.0.0x1"},
		{name: "cgnat", dashboard: "https://100.64.0.7"},
		{name: "mapped lan ip", dashboard: "https://[::ffff:10.0.0.4]"},
		{name: "mapped cgnat", dashboard: "https://[::ffff:100.64.0.7]"},
		{name: "ipv6 loopback", dashboard: "https://[::1]"},
		{name: "localhost", dashboard: "https://localhost:8443"},
		{name: "mdns name", dashboard: "https://nas.local"},
		{name: "home arpa name", dashboard: "https://nas.home.arpa"},
		{name: "single label", dashboard: "https://nas"},
		{name: "userinfo", dashboard: "https://panel.example.com@10.0.0.4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			rt, db := newTestRouter(t)
			if tt.primary != "" {
				s, err := db.GetIngressSettings(ctx)
				if err != nil {
					t.Fatal(err)
				}
				s.PrimaryDomain = tt.primary
				if err := db.UpdateIngressSettings(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			if tt.dashboard != "" {
				if err := db.SetDashboardURL(ctx, tt.dashboard); err != nil {
					t.Fatal(err)
				}
			}
			got, err := rt.controlPlaneBaseURL(ctx)
			if got != tt.want {
				t.Fatalf("base = %q, want %q (err %v)", got, tt.want, err)
			}
			if tt.want == "" && !errors.Is(err, errNoPrimaryDomain) {
				t.Fatalf("err = %v, want errNoPrimaryDomain", err)
			}
			if tt.want != "" && err != nil {
				t.Fatal(err)
			}
		})
	}
}
