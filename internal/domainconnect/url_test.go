package domainconnect

import (
	"net/url"
	"strings"
	"testing"
)

func baseApply() ApplyParams {
	return ApplyParams{
		URLSyncUX: "https://dash.example.com/sync", ProviderID: "levelrail.com", ServiceID: "app-domain",
		Domain: "example.com", Host: "app", RedirectURI: "https://signer.example.com/dc/return?t=abc",
		State: "st", Variables: map[string]string{"ttl": "300", "ip": "203.0.113.7"},
	}
}

func TestApplyURLEncoding(t *testing.T) {
	got, err := BuildApplyURL(baseApply())
	if err != nil {
		t.Fatal(err)
	}
	want := "https://dash.example.com/sync/v2/domainTemplates/providers/levelrail.com/services/app-domain/apply" +
		"?domain=example.com&host=app&redirect_uri=https%3A%2F%2Fsigner.example.com%2Fdc%2Freturn%3Ft%3Dabc&state=st&ip=203.0.113.7&ttl=300"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	u, _ := url.Parse(got)
	if u.Query().Get("redirect_uri") != "https://signer.example.com/dc/return?t=abc" {
		t.Fatal("redirect_uri does not round trip")
	}
	p := baseApply()
	p.Variables = map[string]string{"note": "a b&c=d"}
	got, err = BuildApplyURL(p)
	if err != nil || !strings.Contains(got, "note=a%20b%26c%3Dd") {
		t.Fatalf("variable not encoded: %s %v", got, err)
	}
}

func TestApplyURLRefusesInjection(t *testing.T) {
	mut := map[string]func(*ApplyParams){
		"domain amp":       func(p *ApplyParams) { p.Domain = "example.com&host=evil" },
		"domain slash":     func(p *ApplyParams) { p.Domain = "example.com/../x" },
		"domain upper":     func(p *ApplyParams) { p.Domain = "Example.com" },
		"host amp":         func(p *ApplyParams) { p.Host = "a&b=c" },
		"host space":       func(p *ApplyParams) { p.Host = "a b" },
		"host hash":        func(p *ApplyParams) { p.Host = "a#b" },
		"provider slash":   func(p *ApplyParams) { p.ProviderID = "x/../y" },
		"service query":    func(p *ApplyParams) { p.ServiceID = "a?b" },
		"redirect http":    func(p *ApplyParams) { p.RedirectURI = "http://evil.example.org/" },
		"redirect creds":   func(p *ApplyParams) { p.RedirectURI = "https://a:b@signer.example.com/" },
		"var reserved":     func(p *ApplyParams) { p.Variables = map[string]string{"sig": "x"} },
		"var reserved key": func(p *ApplyParams) { p.Variables = map[string]string{"Key": "x"} },
		"var name amp":     func(p *ApplyParams) { p.Variables = map[string]string{"a&b": "x"} },
		"var newline":      func(p *ApplyParams) { p.Variables = map[string]string{"a": "x\ny"} },
		"sync http":        func(p *ApplyParams) { p.URLSyncUX = "http://dash.example.com" },
	}
	for name, f := range mut {
		p := baseApply()
		f(&p)
		if _, err := BuildApplyURL(p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestApplyURLSignatureLast(t *testing.T) {
	unsigned, _ := BuildApplyURL(baseApply())
	signed := AppendSignature(unsigned, "a+b/c=", "_dcpubkeyv1")
	if !strings.HasSuffix(signed, "&sig=a%2Bb%2Fc%3D&key=_dcpubkeyv1") {
		t.Fatalf("signature not last: %s", signed)
	}
	if SignedPayload(unsigned) != strings.TrimPrefix(strings.SplitN(signed, "&sig=", 2)[0], strings.SplitN(signed, "?", 2)[0]+"?") {
		t.Fatal("signed payload differs from the query before sig")
	}
	if strings.Contains(SignedPayload(unsigned), "sig=") {
		t.Fatal("payload includes sig")
	}
}

func TestApplyURLHostVsRoot(t *testing.T) {
	p := baseApply()
	p.Host = ""
	root, err := BuildApplyURL(p)
	if err != nil || strings.Contains(root, "host=") {
		t.Fatalf("root apply carries host: %s %v", root, err)
	}
	p.Host = "*.preview"
	wild, err := BuildApplyURL(p)
	if err != nil || !strings.Contains(wild, "host=%2A.preview") {
		t.Fatalf("wildcard host: %s %v", wild, err)
	}
	p.Host = "a.b"
	if got, err := BuildApplyURL(p); err != nil || !strings.Contains(got, "host=a.b&") {
		t.Fatalf("nested host: %s %v", got, err)
	}
}

func TestBuildSignerURL(t *testing.T) {
	r := SignerRequest{SignerURL: "https://signer.example.com/dc/", Domain: "example.com", Host: "app", Kind: KindApp, IP: "203.0.113.7", ReturnURL: "https://dash.example.com/domains", State: "p.m"}
	got, err := BuildSignerURL(r)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(got)
	if u.Path != "/dc/start" || u.Query().Get("state") != "p.m" || u.Query().Get("return_url") != "https://dash.example.com/domains" || u.Query().Get("ip") != "203.0.113.7" {
		t.Fatalf("bad url %s", got)
	}
	for _, k := range []string{"key", "sig", "private"} {
		if u.Query().Has(k) {
			t.Fatalf("signer request carries %s", k)
		}
	}
	bad := map[string]func(*SignerRequest){
		"http signer": func(r *SignerRequest) { r.SignerURL = "http://signer.example.com" },
		"kind":        func(r *SignerRequest) { r.Kind = "x" },
		"ip":          func(r *SignerRequest) { r.IP = "not-an-ip&x=1" },
		"domain":      func(r *SignerRequest) { r.Domain = "example.com&x=1" },
		"host":        func(r *SignerRequest) { r.Host = "a&b" },
		"return":      func(r *SignerRequest) { r.ReturnURL = "http://dash.example.com" },
		"state":       func(r *SignerRequest) { r.State = "" },
	}
	for name, f := range bad {
		x := r
		f(&x)
		if _, err := BuildSignerURL(x); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	r.SignerURL = "http://localhost:8788/dc"
	if _, err := BuildSignerURL(r); err != nil {
		t.Errorf("localhost signer refused: %v", err)
	}
}

func TestDraftTemplates(t *testing.T) {
	for _, id := range []string{"app-domain", "preview-domain"} {
		m, err := DraftTemplate(id)
		if err != nil || m["serviceId"] != id || m["syncPubKeyDomain"] == "" {
			t.Fatalf("%s: %v %v", id, m, err)
		}
	}
	if _, err := DraftTemplate("../x"); err == nil {
		t.Error("path traversal accepted")
	}
}
