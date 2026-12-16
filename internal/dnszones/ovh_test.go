package dnszones

import (
	"context"
	"crypto/sha1" //nolint:gosec // verifies the OVH SHA-1 signature format
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOVHCredentialParsing(t *testing.T) {
	for _, bad := range []string{"", "a:b", "a:b:c:d:e", "xx:a:b:c", `{"application_key":"a"}`, "{nope"} {
		if _, err := NewOVH(bad); err == nil {
			t.Errorf("credential %q accepted", bad)
		}
	}
	for cred, base := range map[string]string{
		"a:b:c":    ovhEndpoints["eu"],
		"ca:a:b:c": ovhEndpoints["ca"],
		`{"endpoint":"us","application_key":"a","application_secret":"b","consumer_key":"c"}`: ovhEndpoints["us"],
	} {
		o, err := NewOVH(cred)
		if err != nil || o.rc.base != base {
			t.Errorf("credential %q: %v %v", cred, err, o)
		}
	}
}

// ovhServer fakes the zone API and checks every signed call against the documented scheme.
func ovhServer(t *testing.T, calls *[]string) *httptest.Server {
	t.Helper()
	records := map[string]ovhRecord{
		"1": {ID: 1, FieldType: "A", SubDomain: "app", Target: "1.1.1.1", TTL: 300},
		"2": {ID: 2, FieldType: "NS", SubDomain: "", Target: "dns.ovh.net.", TTL: 3600},
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/time" {
			_, _ = w.Write([]byte("1700000000"))
			return
		}
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Ovh-Timestamp")
		sum := sha1.Sum([]byte(strings.Join([]string{"sec", "ck", r.Method, srv.URL + r.URL.RequestURI(), string(body), ts}, "+"))) //nolint:gosec // OVH request signature format
		if r.Header.Get("X-Ovh-Signature") != "$1$"+hex.EncodeToString(sum[:]) || r.Header.Get("X-Ovh-Application") != "ak" || r.Header.Get("X-Ovh-Consumer") != "ck" {
			t.Errorf("bad signature on %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if ts < "1700000000" || ts > "1700000100" {
			t.Errorf("timestamp %s not taken from the API clock", ts)
		}
		*calls = append(*calls, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/domain/zone":
			_ = json.NewEncoder(w).Encode([]string{"example.com"})
		case r.URL.Path == "/domain/zone/example.com/record" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte("[1,2]"))
		case r.URL.Path == "/domain/zone/example.com/record" && r.Method == http.MethodPost:
			var in map[string]any
			_ = json.Unmarshal(body, &in)
			if in["subDomain"] != "" || in["fieldType"] != "TXT" || in["target"] != "tok" {
				t.Errorf("create body %v", in)
			}
			_, _ = w.Write([]byte("{}"))
		case strings.HasPrefix(r.URL.Path, "/domain/zone/example.com/record/") && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(records[strings.TrimPrefix(r.URL.Path, "/domain/zone/example.com/record/")])
		case strings.HasSuffix(r.URL.Path, "/refresh"):
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestOVHSignedZoneAndRecordFlow(t *testing.T) {
	var calls []string
	srv := ovhServer(t, &calls)
	o, err := NewOVH("ak:sec:ck")
	if err != nil {
		t.Fatal(err)
	}
	o.SetBaseURL(srv.URL, srv.Client())
	zone, err := o.GetZone(context.Background(), "example.com")
	if err != nil {
		t.Fatal(err)
	}
	sets, err := o.ListRecordSets(context.Background(), zone)
	if err != nil || len(sets) != 1 || sets[0].Name != "app" {
		t.Fatalf("sets %v err %v (apex NS must be hidden)", sets, err)
	}
	if err := o.UpsertRecordSet(context.Background(), zone, RecordSet{Name: Apex, Type: "TXT", TTL: 60, Values: []string{"tok"}}); err != nil {
		t.Fatal(err)
	}
	if last := calls[len(calls)-1]; last != "POST /domain/zone/example.com/refresh" {
		t.Fatalf("zone not refreshed after the change: %v", calls)
	}
}

func TestOVHClassifyForbidden(t *testing.T) {
	cases := map[string]string{
		"This credential is not valid":   OutcomeInvalid,
		"This call has not been granted": OutcomeDenied,
		"Invalid signature":              OutcomeInvalid,
		"something else":                 OutcomeDenied,
	}
	for msg, want := range cases {
		got := classifyHTTPError(&HTTPError{Provider: ProviderOVH, Status: 403, Message: msg}).outcome
		if got != want {
			t.Errorf("%q: got %s want %s", msg, got, want)
		}
	}
}
