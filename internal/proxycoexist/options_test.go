package proxycoexist

import (
	"strings"
	"testing"
)

func commands(sw Switch) string {
	var b strings.Builder
	for _, c := range sw.Commands {
		b.WriteString(c.Run + "\n")
	}
	return b.String()
}

func TestOptions(t *testing.T) {
	onWeb := State{CLI: "lr-cli", Service: "lr", Current: Builtin, HTTPPort: 80, HTTPSPort: 443}
	opts := Options(onWeb)
	if len(opts) != 4 || opts[0].Kind != Builtin || !opts[0].Recommended || !opts[0].Selected || opts[0].RestartRequired {
		t.Fatalf("options = %+v", opts)
	}
	for _, o := range opts[1:] {
		if o.Recommended || o.Selected || !o.RestartRequired || o.HTTPS == "" || o.Deploys == "" {
			t.Errorf("option = %+v", o)
		}
	}
}

func TestSwitchTo(t *testing.T) {
	onWeb := State{CLI: "lr-cli", Service: "lr", Current: Builtin, HTTPPort: 80, HTTPSPort: 443}
	moved := State{CLI: "lr-cli", Service: "lr", Current: Nginx, Detected: Nginx, HTTPPort: 8088, HTTPSPort: 8443, TLSUpstream: true}
	tests := []struct {
		name         string
		state        State
		use          Kind
		restart      bool
		want, absent []string
	}{
		{"external from builtin", onWeb, Nginx, true, []string{"20-behind-proxy.conf", "APP_INGRESS_HTTP_ADDR=:8088", "systemctl restart lr", "proxy setup --provider nginx --confirm"}, []string{"stop nginx"}},
		{"detected and already moved", moved, Nginx, false, []string{"proxy setup --provider nginx", "proxy verify"}, []string{"systemctl"}},
		{"external caddy is manual", onWeb, Caddy, true, []string{"settings ingress set --tls-terminated-upstream"}, []string{"--confirm"}},
		{"back to builtin", moved, Builtin, true, []string{"proxy disable", "--tls-terminated-upstream=false", "rm -f"}, []string{"stop nginx"}},
		{"already builtin", onWeb, Builtin, false, nil, []string{"systemctl"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sw := SwitchTo(tt.state, tt.use, nil)
			got := commands(sw)
			if sw.RestartRequired != tt.restart {
				t.Errorf("restart = %v", sw.RestartRequired)
			}
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(got, a) {
					t.Errorf("unexpected %q in:\n%s", a, got)
				}
			}
		})
	}
	if _, err := ParseChoice("haproxy"); err == nil {
		t.Error("haproxy is not a choice here")
	}
}
