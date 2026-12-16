package dnszones

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type hcFake struct {
	t     *testing.T
	calls []string
	set   *hcRRSet
}

func (f *hcFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer tok" {
		f.t.Errorf("missing bearer token")
	}
	body, _ := io.ReadAll(r.Body)
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/zones":
		_, _ = w.Write([]byte(`{"zones":[{"id":42,"name":"example.com","status":"ok","record_count":3,"authoritative_nameservers":{"assigned":["hydrogen.ns.hetzner.com.","oxygen.ns.hetzner.com."]}}],"meta":{"pagination":{"last_page":1}}}`))
	case r.Method == http.MethodGet && r.URL.Path == "/zones/42/rrsets":
		_, _ = w.Write([]byte(`{"rrsets":[{"name":"www","type":"A","ttl":300,"records":[{"value":"192.0.2.1"},{"value":"192.0.2.2"}]},{"name":"@","type":"TXT","ttl":null,"records":[{"value":"\"v=x y\""}]}],"meta":{"pagination":{"last_page":1}}}`))
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones/42/rrsets/"):
		if f.set == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"message":"not found"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"rrset": f.set})
	case r.Method == http.MethodPost && r.URL.Path == "/zones/42/rrsets":
		var in struct {
			Name    string     `json:"name"`
			Type    string     `json:"type"`
			TTL     int        `json:"ttl"`
			Records []hcRecord `json:"records"`
		}
		_ = json.Unmarshal(body, &in)
		ttl := in.TTL
		f.set = &hcRRSet{Name: in.Name, Type: in.Type, TTL: &ttl, Records: in.Records}
		_, _ = w.Write([]byte(`{}`))
	case strings.HasSuffix(r.URL.Path, "/actions/set_records"):
		var in struct {
			Records []hcRecord `json:"records"`
		}
		_ = json.Unmarshal(body, &in)
		f.set.Records = in.Records
		_, _ = w.Write([]byte(`{}`))
	case strings.HasSuffix(r.URL.Path, "/actions/change_ttl"):
		var in struct {
			TTL int `json:"ttl"`
		}
		_ = json.Unmarshal(body, &in)
		f.set.TTL = &in.TTL
		_, _ = w.Write([]byte(`{}`))
	case r.Method == http.MethodDelete:
		f.set = nil
		_, _ = w.Write([]byte(`{}`))
	default:
		http.NotFound(w, r)
	}
}

func newHCFake(t *testing.T) (*HetznerCloud, *hcFake) {
	f := &hcFake{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := NewHetznerCloud("tok")
	h.SetBaseURL(srv.URL, srv.Client())
	return h, f
}

func TestHetznerCloudZonesAndTwoValueRRSet(t *testing.T) {
	h, _ := newHCFake(t)
	zones, err := h.ListZones(context.Background())
	if err != nil || len(zones) != 1 || zones[0].ID != "42" || len(zones[0].NameServers) != 2 {
		t.Fatalf("zones = %+v, err = %v", zones, err)
	}
	sets, err := h.ListRecordSets(context.Background(), zones[0])
	if err != nil || len(sets) != 2 {
		t.Fatalf("sets = %+v, err = %v", sets, err)
	}
	for _, s := range sets {
		switch s.Name {
		case "www":
			if len(s.Values) != 2 || s.TTL != 300 {
				t.Fatalf("www = %+v", s)
			}
		case Apex:
			if s.Values[0] != "v=x y" {
				t.Fatalf("txt = %+v", s)
			}
		default:
			t.Fatalf("unexpected set %+v", s)
		}
	}
}

func TestHetznerCloudRecordRoundTrip(t *testing.T) {
	h, f := newHCFake(t)
	ctx := context.Background()
	zone := Zone{ID: "42", Name: "example.com"}
	rs := RecordSet{Name: "api", Type: "A", TTL: 60, Values: []string{"192.0.2.9"}}
	if err := h.UpsertRecordSet(ctx, zone, rs); err != nil || f.set == nil {
		t.Fatalf("create: %v", err)
	}
	rs.Values, rs.TTL = []string{"192.0.2.9", "192.0.2.10"}, 120
	if err := h.UpsertRecordSet(ctx, zone, rs); err != nil {
		t.Fatalf("update: %v", err)
	}
	if len(f.set.Records) != 2 || *f.set.TTL != 120 {
		t.Fatalf("after update = %+v", f.set)
	}
	if err := h.DeleteRecordSet(ctx, zone, Key{Name: "api", Type: "A"}); err != nil || f.set != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestHetznerCredentialSelectsAPI(t *testing.T) {
	if _, ok := NewHetznerFromCredential("raw").(*Hetzner); !ok {
		t.Fatal("bare credential must stay on the legacy API")
	}
	if _, ok := NewHetznerFromCredential(StoreCredential(ProviderHetzner, "raw")).(*HetznerCloud); !ok {
		t.Fatal("newly saved credential must use the Cloud API")
	}
	if got := StoreCredential(ProviderHetzner, strings.Repeat("a", 32)); got != "legacy:"+strings.Repeat("a", 32) {
		t.Errorf("32 character console token stored as %q, want legacy marker", got)
	}
	if got := StoreCredential(ProviderHetzner, strings.Repeat("b", 64)); got != "cloud:"+strings.Repeat("b", 64) {
		t.Errorf("64 character cloud token stored as %q, want cloud marker", got)
	}
	if got := StoreCredential(ProviderHetzner, "legacy:raw"); got != "legacy:raw" {
		t.Fatalf("explicit legacy changed: %q", got)
	}
	hit := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = r.Header.Get("Auth-API-Token")
		_, _ = w.Write([]byte(`{"zones":[],"meta":{"pagination":{"last_page":1}}}`))
	}))
	defer srv.Close()
	p := NewHetznerFromCredential("legacy:raw")
	lg, ok := p.(*Hetzner)
	if !ok {
		t.Fatalf("legacy marker gave %T", p)
	}
	lg.SetBaseURL(srv.URL, srv.Client())
	if _, err := lg.ListZones(context.Background()); err != nil || hit != "raw" {
		t.Fatalf("legacy fake hit = %q, err = %v", hit, err)
	}
}
