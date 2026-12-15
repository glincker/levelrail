package dnszones

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const cfZoneJSON = `{"success":true,"errors":[],"result":[{"id":"z1","name":"example.com","status":"active","name_servers":["a.ns.cloudflare.com"],"account":{"id":"a1"}}],"result_info":{"page":1,"total_pages":1}}`

func cfValidator(t *testing.T, verify, zones, records func(w http.ResponseWriter)) *Cloudflare {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/user/tokens/verify":
			verify(w)
		case r.URL.Path == "/zones":
			zones(w)
		case strings.HasSuffix(r.URL.Path, "/dns_records"):
			records(w)
		}
	}))
	t.Cleanup(srv.Close)
	return &Cloudflare{BaseURL: srv.URL, HTTP: srv.Client()}
}

func cfBody(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestCloudflareValidateOutcomes(t *testing.T) {
	activeBody := `{"success":true,"errors":[],"result":{"status":"active","expires_on":"2030-01-02T03:04:05Z"}}`
	okRecords := `{"success":true,"errors":[],"result":[],"result_info":{"page":1,"total_pages":1}}`
	denied := `{"success":false,"errors":[{"code":10000,"message":"Authentication error raw text"}]}`
	cases := []struct {
		name                    string
		verify, zones, records  func(http.ResponseWriter)
		outcome                 string
		ok, retryable, wantMiss bool
	}{
		{"ok", cfBody(200, activeBody), cfBody(200, cfZoneJSON), cfBody(200, okRecords), OutcomeOK, true, false, false},
		{"expired", cfBody(200, `{"success":true,"errors":[],"result":{"status":"expired"}}`), cfBody(200, cfZoneJSON), cfBody(200, okRecords), OutcomeInvalid, false, false, false},
		{"disabled", cfBody(200, `{"success":true,"errors":[],"result":{"status":"disabled"}}`), cfBody(200, cfZoneJSON), cfBody(200, okRecords), OutcomeInvalid, false, false, false},
		{"unauthorized", cfBody(401, denied), cfBody(200, cfZoneJSON), cfBody(200, okRecords), OutcomeInvalid, false, false, false},
		{"zones denied", cfBody(200, activeBody), cfBody(403, denied), cfBody(200, okRecords), OutcomeDenied, false, false, true},
		{"records denied", cfBody(200, activeBody), cfBody(200, cfZoneJSON), cfBody(403, denied), OutcomeDenied, false, false, true},
		{"rate limited", cfBody(200, activeBody), cfBody(429, denied), cfBody(200, okRecords), OutcomeRateLimited, false, true, false},
		{"server error", cfBody(200, activeBody), cfBody(500, denied), cfBody(200, okRecords), OutcomeError, false, false, false},
		{"account token without self check", cfBody(403, denied), cfBody(200, cfZoneJSON), cfBody(200, okRecords), OutcomeOK, true, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(context.Background(), cfValidator(t, tc.verify, tc.zones, tc.records), ValidateOptions{})
			if res.Outcome != tc.outcome || res.OK != tc.ok || res.Retryable != tc.retryable {
				t.Fatalf("got %+v", res)
			}
			if (len(res.MissingScopes) > 0) != tc.wantMiss {
				t.Fatalf("missing scopes %v", res.MissingScopes)
			}
			if strings.Contains(res.FixHint, "raw text") || res.FixHint == "" || res.HelpKey != ProviderCloudflare {
				t.Fatalf("hint %q key %q", res.FixHint, res.HelpKey)
			}
		})
	}
}

func TestCloudflareValidateReportsExpiryAndZones(t *testing.T) {
	c := cfValidator(t, cfBody(200, `{"success":true,"errors":[],"result":{"status":"active","expires_on":"2030-01-02T03:04:05Z"}}`),
		cfBody(200, cfZoneJSON), cfBody(200, `{"success":true,"errors":[],"result":[],"result_info":{"page":1,"total_pages":1}}`))
	res := Validate(context.Background(), c, ValidateOptions{Zone: "example.com"})
	if res.ZonesVisible != 1 || res.ZoneNames[0] != "example.com" || res.ExpiresAt == nil || !res.ExpiresAt.Equal(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)) || res.WriteProven {
		t.Fatalf("got %+v", res)
	}
	if res := Validate(context.Background(), c, ValidateOptions{Zone: "other.org"}); res.OK {
		t.Fatalf("unknown zone must not pass: %+v", res)
	}
}

func ncAnswer(body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = w.Write([]byte(body)) }
}

func TestNamecheapValidateOutcomes(t *testing.T) {
	list := `<ApiResponse Status="OK"><CommandResponse><DomainGetListResult><Domain Name="example.com"/></DomainGetListResult></CommandResponse></ApiResponse>`
	hosts := `<ApiResponse Status="OK"><CommandResponse><DomainDNSGetHostsResult IsUsingOurDNS="true"><host Name="@" Type="A" Address="1.1.1.1" TTL="1800"/></DomainDNSGetHostsResult></CommandResponse></ApiResponse>`
	fail := func(code string) string {
		return `<ApiResponse Status="ERROR"><Errors><Error Number="` + code + `">raw provider text</Error></Errors></ApiResponse>`
	}
	cases := []struct {
		name       string
		list, host func(http.ResponseWriter)
		outcome    string
		retryable  bool
	}{
		{"ok", ncAnswer(list), ncAnswer(hosts), OutcomeOK, false},
		{"ip blocked", ncAnswer(fail("1011150")), ncAnswer(hosts), OutcomeIPBlocked, false},
		{"invalid key", ncAnswer(fail("1011102")), ncAnswer(hosts), OutcomeInvalid, false},
		{"domain not on provider dns", ncAnswer(list), ncAnswer(fail("2019166")), OutcomeError, false},
		{"domain not on provider dns other code", ncAnswer(list), ncAnswer(fail("2030166")), OutcomeError, false},
		{"rate limited", cfBody(429, ""), ncAnswer(hosts), OutcomeRateLimited, true},
		{"server error", cfBody(503, ""), ncAnswer(hosts), OutcomeUnreachable, true},
		{"unknown code", ncAnswer(fail("9999999")), ncAnswer(hosts), OutcomeError, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				if r.PostForm.Get("Command") == "namecheap.domains.getList" {
					tc.list(w)
					return
				}
				tc.host(w)
			}))
			defer srv.Close()
			n, err := NewNamecheap("user:key:203.0.113.5")
			if err != nil {
				t.Fatal(err)
			}
			n.SetBaseURL(srv.URL, srv.Client())
			res := Validate(context.Background(), n, ValidateOptions{})
			if res.Outcome != tc.outcome || res.OK != (tc.outcome == OutcomeOK) || res.Retryable != tc.retryable {
				t.Fatalf("got %+v", res)
			}
			if strings.Contains(res.FixHint, "raw provider text") || res.FixHint == "" {
				t.Fatalf("hint %q", res.FixHint)
			}
		})
	}
}

// bareProvider has no Validator, so Validate must fall back to the shared probe.
type bareProvider struct {
	fakeProvider
	zoneErr error
}

func (b *bareProvider) Name() string { return ProviderDeSEC }
func (b *bareProvider) ListZones(context.Context) ([]Zone, error) {
	if b.zoneErr != nil {
		return nil, b.zoneErr
	}
	return []Zone{{ID: "z", Name: "example.org"}}, nil
}

func TestValidateFallbackUsesVerifyAccessShape(t *testing.T) {
	ok := Validate(context.Background(), &bareProvider{}, ValidateOptions{})
	if !ok.OK || ok.ZonesVisible != 1 || ok.Provider != ProviderDeSEC {
		t.Fatalf("got %+v", ok)
	}
	for status, want := range map[int]string{401: OutcomeInvalid, 403: OutcomeDenied, 429: OutcomeRateLimited, 502: OutcomeUnreachable, 400: OutcomeError} {
		res := Validate(context.Background(), &bareProvider{zoneErr: &HTTPError{Provider: ProviderDeSEC, Status: status, Message: "raw text"}}, ValidateOptions{})
		if res.Outcome != want || strings.Contains(res.FixHint, "raw text") {
			t.Fatalf("status %d: %+v", status, res)
		}
		if status == 403 && (len(res.MissingScopes) != 1 || strings.Contains(res.MissingScopes[0], "roles/dns")) {
			t.Fatalf("denied must name its own permission: %v", res.MissingScopes)
		}
	}
	if res := Validate(context.Background(), &bareProvider{zoneErr: errors.New("boom")}, ValidateOptions{}); res.Outcome != OutcomeError {
		t.Fatalf("got %+v", res)
	}
}
