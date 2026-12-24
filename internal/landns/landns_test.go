package landns

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/libdns/libdns"
)

const validKey = "fake-credential"

func a(name, ip string) libdns.RR { return libdns.RR{Name: name, Type: "A", Data: ip} }

func TestPlanLeavesForeignEntriesAlone(t *testing.T) {
	current := []libdns.Record{a("hand", "10.0.0.1"), a("same", "10.0.0.5"), a("old", "10.0.0.5"), a("edited", "10.0.0.7")}
	want := []libdns.RR{a("hand", "10.0.0.5"), a("same", "10.0.0.5"), a("new", "10.0.0.5"), a("edited", "10.0.0.5")}
	p, err := Plan("home.arpa", current, want, []libdns.RR{a("old", "10.0.0.5"), a("edited", "10.0.0.5")})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Add, []libdns.RR{a("new", "10.0.0.5")}) || !slices.Equal(p.Remove, []libdns.RR{a("old", "10.0.0.5")}) {
		t.Errorf("add %v remove %v", p.Add, p.Remove)
	}
	if len(p.Conflicts) != 2 || p.Conflicts[0].Have[0] != a("hand", "10.0.0.1") {
		t.Errorf("conflicts %+v", p.Conflicts)
	}
	// An identical entry somebody else made is never adopted.
	if len(p.Owned) != 0 {
		t.Errorf("owned %v", p.Owned)
	}
}

func TestInvalidRecordsRefused(t *testing.T) {
	for _, rr := range []libdns.RR{
		a("*", "10.0.0.1"), a("two words", "10.0.0.1"), a("x,y", "10.0.0.1"), a("x", "host"), a("x", ""),
		{Name: "x", Type: "TXT", Data: "v"},
	} {
		if _, err := Plan("home.arpa", nil, []libdns.RR{rr}, nil); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%v: %v", rr, err)
		}
	}
}

// fakeServers keeps records as "name value" and speaks all three APIs.
type fakeServers struct {
	records  []string
	zones    map[string]string // technitium: record name to comment
	read     []string          // technitium: zones whose records were listed
	sessions int
	logins   int
	readOnly bool // pi-hole: app_sudo is off
}

func (f *fakeServers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	del := func(row string) { f.records = slices.DeleteFunc(f.records, func(s string) bool { return s == row }) }
	_ = r.ParseForm()
	switch {
	case r.URL.Path == "/api/auth" && r.Method == http.MethodPost:
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["password"] != validKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.sessions++
		f.logins++
		reply(map[string]any{"session": map[string]any{"valid": true, "sid": "sid"}})
	case r.URL.Path == "/api/auth":
		f.sessions--
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.URL.Path, "/api/config/dns/"):
		if r.Header.Get("X-FTL-SID") != "sid" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.readOnly && r.Method != http.MethodGet {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		list, item, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/config/dns/"), "/")
		ip, name, _ := strings.Cut(item, " ")
		switch r.Method {
		case http.MethodPut:
			f.records = append(f.records, name+" "+ip)
		case http.MethodDelete:
			del(name + " " + ip)
		default:
			rows := []string{}
			for _, s := range f.records {
				n, v, _ := strings.Cut(s, " ")
				rows = append(rows, v+" "+n)
			}
			if list != "hosts" {
				rows = nil
			}
			reply(map[string]any{"config": map[string]any{"dns": map[string]any{list: rows}}})
		}
	case strings.HasPrefix(r.URL.Path, "/control/"):
		if _, pw, _ := r.BasicAuth(); pw != validKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var in adGuardRewrite
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch r.URL.Path {
		case "/control/rewrite/add":
			f.records = append(f.records, in.Domain+" "+in.Answer)
		case "/control/rewrite/delete":
			del(in.Domain + " " + in.Answer)
		default:
			rows := []adGuardRewrite{}
			for _, s := range f.records {
				n, v, _ := strings.Cut(s, " ")
				rows = append(rows, adGuardRewrite{n, v})
			}
			reply(rows)
		}
	default:
		f.technitium(r.URL.Path, r.PostForm, reply, del)
	}
}

func (f *fakeServers) technitium(path string, form url.Values, reply func(any), del func(string)) {
	ok := func(v any) { reply(map[string]any{"status": "ok", "response": v}) }
	if form.Get("token") != validKey {
		reply(map[string]any{"status": "invalid-token"})
		return
	}
	name := form.Get("domain")
	switch path {
	case "/api/zones/list":
		zones := []technitiumZone{}
		for z := range f.zones {
			zones = append(zones, technitiumZone{Name: z, Type: "Primary"})
		}
		ok(map[string]any{"zones": zones})
	case "/api/zones/create":
		f.zones[form.Get("zone")] = ""
		ok(nil)
	case "/api/zones/delete":
		delete(f.zones, form.Get("zone"))
		ok(nil)
	case "/api/zones/records/add":
		f.records = append(f.records, name+" "+form.Get("ipAddress"))
		f.zones[form.Get("zone")] = form.Get("comments")
		ok(nil)
	case "/api/zones/records/delete":
		del(name + " " + form.Get("ipAddress"))
		ok(nil)
	default:
		f.read = append(f.read, name)
		rows := []map[string]any{{"name": name, "type": "SOA"}}
		for _, s := range f.records {
			if n, v, _ := strings.Cut(s, " "); n == name {
				rows = append(rows, map[string]any{"name": n, "type": "A", "comments": f.zones[name], "rData": map[string]string{"ipAddress": v}})
			}
		}
		ok(map[string]any{"records": rows})
	}
}

func syncOnce(ctx context.Context, c *Client, zone string, want, owned []libdns.RR) (Changes, error) {
	current, err := c.GetRecords(ctx, zone)
	if err != nil {
		return Changes{}, err
	}
	p, err := c.Plan(zone, current, want, owned)
	if err != nil {
		return Changes{}, err
	}
	return Apply(ctx, c, zone, p, func([]libdns.RR) error { return nil })
}

func TestSyncAgainstEachServer(t *testing.T) {
	for _, kind := range []Kind{KindPiHole, KindAdGuard, KindTechnitium} {
		t.Run(string(kind), func(t *testing.T) {
			ctx := context.Background()
			f := &fakeServers{records: []string{"hand.home.arpa 10.0.0.1"}, zones: map[string]string{"hand.home.arpa": ""}}
			srv := httptest.NewServer(f)
			defer srv.Close()
			c, err := New(Config{Kind: kind, URL: srv.URL, Username: "admin", Secret: validKey}, http.DefaultClient)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Test(ctx); err != nil {
				t.Fatal(err)
			}
			p, err := syncOnce(ctx, c, "home.arpa", []libdns.RR{a("app", "10.0.0.5"), a("hand", "10.0.0.5")}, nil)
			if err != nil || len(p.Conflicts) != 1 || !slices.Equal(p.Owned, []libdns.RR{a("app", "10.0.0.5")}) {
				t.Fatalf("add: %+v %v", p, err)
			}
			if !slices.Contains(f.records, "app.home.arpa 10.0.0.5") {
				t.Fatalf("records %v", f.records)
			}
			p, err = syncOnce(ctx, c, "home.arpa", nil, p.Owned)
			if err != nil || len(p.Owned) != 0 || !slices.Equal(f.records, []string{"hand.home.arpa 10.0.0.1"}) {
				t.Fatalf("remove: %+v %v %v", p, err, f.records)
			}
			if _, mine := f.zones["app.home.arpa"]; mine || len(f.zones) != 1 {
				t.Errorf("zones %v", f.zones)
			}
			if err := c.Close(ctx); err != nil || f.sessions != 0 {
				t.Errorf("sessions %d %v", f.sessions, err)
			}
			bad, _ := New(Config{Kind: kind, URL: srv.URL, Secret: "wrong"}, http.DefaultClient)
			if err := bad.Test(ctx); !errors.Is(err, ErrUnauthorized) || strings.Contains(err.Error(), "wrong") {
				t.Errorf("bad credential: %v", err)
			}
		})
	}
}

func TestPiHoleSignsInAgainOnlyForAnExpiredSession(t *testing.T) {
	f := &fakeServers{readOnly: true}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, err := New(Config{Kind: KindPiHole, URL: srv.URL, Secret: validKey}, http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Test(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AppendRecords(t.Context(), "home.arpa", []libdns.Record{a("app", "10.0.0.5")}); !errors.Is(err, ErrUnauthorized) || f.logins != 1 {
		t.Errorf("a missing right: %d logins, %v", f.logins, err)
	}
	c.b.(*piHole).sid = "expired"
	if err := c.Test(t.Context()); err != nil || f.logins != 2 {
		t.Errorf("an expired session: %d logins, %v", f.logins, err)
	}
}
