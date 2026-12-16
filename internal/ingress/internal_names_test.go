package ingress

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestACMEIssuableInternalNames(t *testing.T) {
	extra := []string{".intra.acme.io", "*.office.net"}
	for host, want := range map[string]bool{
		"nas.lan": false, "a.home.arpa": false, "x.corp": false, "x.intranet": false,
		"x.private": false, "x.internal": false, "*.x.local": false, "printer": false,
		"10.0.0.4": false, "git.intra.acme.io": false, "intra.acme.io": false,
		"a.office.net": false, "app.acme.io": true, "notintra.acme.io": true,
		"plan.io": true, "corp.io": true,
	} {
		if got := ACMEIssuable(host, extra...); got != want {
			t.Errorf("ACMEIssuable(%q) = %v, want %v", host, got, want)
		}
	}
}

func internalNamesConfig(t *testing.T, suffixes []string, hosts ...string) *Config {
	t.Helper()
	routes := make([]ProxyRoute, 0, len(hosts))
	for _, h := range hosts {
		routes = append(routes, ProxyRoute{Hosts: []string{h}, BackendDial: "127.0.0.1:8080"})
	}
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "s", ListenAddr: ":443", TLS: true, ACMEEnabled: true,
		ACMEEmail: "ops@acme.io", Routes: routes, InternalSuffixes: suffixes,
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestACMEPolicyInternalHost(t *testing.T) {
	cfg := internalNamesConfig(t, []string{"intra.acme.io"}, "app.acme.io", "git.intra.acme.io", "nas.lan")
	for _, p := range cfg.Apps.TLS.Automation.Policies {
		raw, err := json.Marshal(p.Issuers)
		if err != nil {
			t.Fatal(err)
		}
		public := slices.Contains(p.Subjects, "app.acme.io")
		hasACME := jsonHasModule(t, raw, "acme")
		if public != hasACME || (public && len(p.Subjects) != 1) {
			t.Errorf("policy %v issuers %s", p.Subjects, raw)
		}
	}
	if n := len(cfg.Apps.TLS.Automation.Policies); n != 2 {
		t.Errorf("policies = %d, want 2", n)
	}
}

func TestACMEPublicOnlyConfigUnchanged(t *testing.T) {
	plain, err := json.Marshal(internalNamesConfig(t, nil, "app.acme.io"))
	if err != nil {
		t.Fatal(err)
	}
	with, err := json.Marshal(internalNamesConfig(t, []string{"intra.acme.io"}, "app.acme.io"))
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != string(with) {
		t.Errorf("public-only config changed:\n%s\n%s", plain, with)
	}
}

func jsonHasModule(t *testing.T, raw []byte, module string) bool {
	t.Helper()
	var issuers []struct {
		Module string `json:"module"`
	}
	if err := json.Unmarshal(raw, &issuers); err != nil {
		t.Fatal(err)
	}
	for _, i := range issuers {
		if i.Module == module {
			return true
		}
	}
	return false
}

func TestInternalZonePrimaryStillValid(t *testing.T) {
	if !PrimaryDomainAllowed("levelrail.corp") || ACMEIssuable("levelrail.corp") {
		t.Error("a .corp primary must save and stay on the internal issuer")
	}
	if err := ValidateACMEContact("ops@acme.corp"); err != nil {
		t.Errorf("ValidateACMEContact(.corp) = %v, want nil", err)
	}
}
