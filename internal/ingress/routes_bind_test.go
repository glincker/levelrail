package ingress

import "testing"

func TestBuildRoutesConfig_RedirectHonoursBindHost(t *testing.T) {
	t.Parallel()
	for host, want := range map[string]string{"": ":8081", "127.0.0.1": "127.0.0.1:8081"} {
		cfg, err := BuildRoutesConfig(RoutesOptions{
			ServerName: "edge", ListenAddr: "127.0.0.1:8443", TLS: true, HTTPRedirect: true,
			HTTPPort: 8081, HTTPBindHost: host,
			Routes: []ProxyRoute{{Hosts: []string{"app.example.com"}, BackendDial: "127.0.0.1:9"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		srv := cfg.Apps.HTTP.Servers["edge-http"]
		if srv == nil || len(srv.Listen) != 1 || srv.Listen[0] != want {
			t.Errorf("host %q: redirect server = %+v, want listen %q", host, srv, want)
		}
	}
}
