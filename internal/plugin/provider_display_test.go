package plugin

import (
	"strings"
	"testing"
)

func TestProviderDisplayManifestRules(t *testing.T) {
	good := "summary: Plain cloud servers\nlinks:\n  docs_home: https://docs.fakecloud.example/\n  console_home: https://console.fakecloud.example/\nscopes: [Read servers, Create servers]\n"
	scopes9 := "scopes: [a, b, c, d, e, f, g, h, i]\n"
	cases := []struct {
		name  string
		extra string
		want  string
	}{
		{"accepts all", good, ""},
		{"accepts none", "", ""},
		{"empty links ok", "links:\n  docs_home: \"\"\n", ""},
		{"http link", "links:\n  docs_home: http://docs.fakecloud.example/\n", "https"},
		{"off domain", "links:\n  docs_home: https://docs.other.example/\n", "outbound domain"},
		{"lookalike suffix", "links:\n  docs_home: https://evilfakecloud.example/\n", "outbound domain"},
		{"userinfo", "links:\n  console_home: https://user:pw@console.fakecloud.example/\n", "https"},
		{"bare public suffix", "links:\n  docs_home: https://example/\n", "outbound domain"},
		{"overlong summary", "summary: " + strings.Repeat("a", 161) + "\n", "summary"},
		{"control in summary", "summary: \"hello\\u202eworld\"\n", "summary"},
		{"too many scopes", scopes9, "at most 8"},
		{"overlong scope", "scopes: [" + strings.Repeat("a", 81) + "]\n", "scope"},
		{"control in scope", "scopes: [\"a\\u0007b\"]\n", "scope"},
		{"control in link", "links:\n  docs_home: \"https://docs.fakecloud.example/\\u0001\"\n", "link"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseManifest(cloudManifest(c.extra))
			if c.want == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error with %q, got %v", c.want, err)
			}
		})
	}
}

func TestProviderDisplayFieldsRoundTripAndOtherKinds(t *testing.T) {
	m, err := ParseManifest(cloudManifest("summary: Plain\nlinks:\n  docs_home: https://docs.fakecloud.example/\nscopes: [Read servers]\n"))
	if err != nil || m.Summary != "Plain" || m.Links.DocsHome != "https://docs.fakecloud.example/" || len(m.Scopes) != 1 {
		t.Fatalf("parsed %+v, %v", m, err)
	}
	if _, err := ParseManifest(append(dnsManifest("[read]"), []byte("summary: x\n")...)); err == nil || !strings.Contains(err.Error(), "need kind") {
		t.Fatalf("summary on another kind must be refused, got %v", err)
	}
}

func TestSanitizeDisplayTextStripsControlAndFormat(t *testing.T) {
	in := "a\u202eb\x1b[31mc\u200bd\n\te   f"
	if got := SanitizeDisplayText(in); got != "ab[31mcd e f" {
		t.Fatalf("got %q", got)
	}
}

func TestLinkDomainsWidenLinksOnly(t *testing.T) {
	ld := "link_domains: [fakecloud-docs.example]\n"
	cases := []struct {
		name, extra, want string
	}{
		{"link on link domain", ld + "links:\n  docs_home: https://www.fakecloud-docs.example/help\n", ""},
		{"docs_url on link domain", ld + "credential_modes:\n  - {id: key, label: Key, docs_url: \"https://fakecloud-docs.example/ram\"}\n", ""},
		{"unrelated domain", ld + "links:\n  docs_home: https://other.example/\n", "outbound domain"},
		{"over four", "link_domains: [a.example, b.example, c.example, d.example, e.example]\n", "at most 4"},
		{"not a domain", "link_domains: [\"https://x.example\"]\n", "registrable"},
		{"subdomain value", "link_domains: [a.b.example]\n", "registrable"},
		{"on other kind", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ParseManifest(cloudManifest(c.extra))
			if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
				t.Fatalf("want %q, got %v", c.want, err)
			}
		})
	}
	if _, err := ParseManifest(append(dnsManifest("[read]"), []byte("link_domains: [a.example]\n")...)); err == nil {
		t.Fatal("link_domains on a non cloud kind must be refused")
	}
}

func TestLinkDomainsNeverReachEgress(t *testing.T) {
	m, err := ParseManifest(cloudManifest("link_domains: [fakecloud-docs.example]\n"))
	if err != nil {
		t.Fatal(err)
	}
	hosts, err := EffectiveOutboundHosts(m, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range append(hosts, m.OutboundHosts...) {
		if strings.Contains(h, "fakecloud-docs") {
			t.Fatalf("link domain leaked into egress hosts: %v", hosts)
		}
	}
}
