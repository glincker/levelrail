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

func TestInfomaniakRequiresToken(t *testing.T) {
	if _, err := NewInfomaniak("  "); err == nil {
		t.Fatal("empty token accepted")
	}
}

// infomaniakServer fakes the domain and zone API with its result/data envelope and checks the bearer token.
func infomaniakServer(t *testing.T, calls *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"result":"error","error":{"code":"not_authorized","description":"token rejected"}}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/2/domains/domains":
			_, _ = w.Write([]byte(`{"result":"success","data":[{"name":"Example.com"}],"page":1,"pages":1}`))
		case r.URL.Path == "/2/zones/example.com/records" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"result":"success","pages":1,"data":[
				{"id":1,"source":".","type":"NS","ttl":3600,"target":"ns1.infomaniak.ch"},
				{"id":2,"source":"app","type":"A","ttl":300,"target":"1.1.1.1"},
				{"id":3,"source":".","type":"TXT","ttl":300,"target":"\"new\""}]}`))
		case r.URL.Path == "/2/zones/example.com/records" && r.Method == http.MethodPost:
			var in map[string]any
			_ = json.Unmarshal(body, &in)
			if in["source"] != "www" || in["type"] != "A" || in["target"] != "2.2.2.2" || in["ttl"] != float64(60) {
				t.Errorf("create body %v", in)
			}
			_, _ = w.Write([]byte(`{"result":"success","data":{"id":9}}`))
		case r.URL.Path == "/2/zones/example.com/records/3" && r.Method == http.MethodPut:
			var in map[string]any
			_ = json.Unmarshal(body, &in)
			if in["target"] != "new" || in["ttl"] != float64(120) {
				t.Errorf("update body %v", in)
			}
			_, _ = w.Write([]byte(`{"result":"success","data":{"id":3}}`))
		case r.URL.Path == "/2/zones/example.com/records/2" && r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"result":"success","data":true}`))
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInfomaniakZoneAndRecordFlow(t *testing.T) {
	var calls []string
	srv := infomaniakServer(t, &calls)
	p, err := NewInfomaniak("tok")
	if err != nil {
		t.Fatal(err)
	}
	p.SetBaseURL(srv.URL, srv.Client())
	ctx := context.Background()
	zone, err := p.GetZone(ctx, "example.com")
	if err != nil || zone.Name != "example.com" {
		t.Fatalf("zone %v err %v", zone, err)
	}
	sets, err := p.ListRecordSets(ctx, zone)
	if err != nil || len(sets) != 2 {
		t.Fatalf("sets %v err %v (apex NS must be hidden)", sets, err)
	}
	for _, s := range sets {
		if s.Type == "TXT" && (s.Name != Apex || s.Values[0] != "new") {
			t.Errorf("txt set %v", s)
		}
	}
	if err := p.UpsertRecordSet(ctx, zone, RecordSet{Name: "www", Type: "A", TTL: 30, Values: []string{"2.2.2.2"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertRecordSet(ctx, zone, RecordSet{Name: Apex, Type: "TXT", TTL: 120, Values: []string{"new"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.DeleteRecordSet(ctx, zone, Key{Name: "app", Type: "A"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(calls, "|"), "DELETE /2/zones/example.com/records/2") {
		t.Fatalf("record not deleted: %v", calls)
	}
}

func TestInfomaniakRejectedTokenIsInvalid(t *testing.T) {
	var calls []string
	srv := infomaniakServer(t, &calls)
	p, _ := NewInfomaniak("bad")
	p.SetBaseURL(srv.URL, srv.Client())
	_, err := p.ListZones(context.Background())
	if err == nil || !strings.Contains(err.Error(), "token rejected") {
		t.Fatalf("err %v", err)
	}
	if got := classifyHTTPError(&HTTPError{Provider: ProviderInfomaniak, Status: 401}).outcome; got != OutcomeInvalid {
		t.Fatalf("outcome %s", got)
	}
}

func TestInfomaniakIsTokenProvider(t *testing.T) {
	if !IsTokenProvider(ProviderInfomaniak) {
		t.Fatal("not registered as a token provider")
	}
	if p, err := NewTokenProvider(ProviderInfomaniak, "tok"); err != nil || p.Name() != ProviderInfomaniak {
		t.Fatalf("%v %v", p, err)
	}
}
