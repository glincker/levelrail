package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/cloudcontract"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	goodKey   = "SCWSECRET-aaaa-bbbb-cccc"
	badKey    = "SCWWRONGKEY-zzzz-yyyy"
	projectID = "11111111-2222-3333-4444-555555555555"
)

type fakeSrv struct {
	ID        string                       `json:"id"`
	Name      string                       `json:"name"`
	State     string                       `json:"state"`
	Tags      []string                     `json:"tags"`
	Volumes   map[string]map[string]string `json:"volumes"`
	PublicIPs []map[string]any             `json:"public_ips"`
}

// fakeAPI is an in process Scaleway Instance API: just enough state to prove request shapes.
type fakeAPI struct {
	mu          sync.Mutex
	servers     map[string]*fakeSrv // key zone/id
	reqs        []string
	headers     []string
	bodies      map[string]string
	creates     int
	fail429     map[string]int // path prefix -> remaining 429 answers
	reserved    bool
	next        int
	userData    map[string]string
	groups      map[string]string
	ruleBody    string
	deletedIP   []string
	catalog     []map[string]any // nil means the default catalog
	catalogSt   int              // non zero forces this status on catalog calls
	catalogPage int              // when set, the page size the fake serves
	volumes     map[string]*fakeVol
	sbsRoot     bool // create makes a block root volume
	blockDenied bool
}

func catProd(id, status, unit, cur string, units, nanos int64, extra map[string]any) map[string]any {
	p := map[string]any{
		"sku": "sku-" + id, "product": id, "status": status, "locality": map[string]any{"zone": "fr-par-1"},
		"unit_of_measure": map[string]any{"unit": unit, "size": 1},
		"price":           map[string]any{"retail_price": map[string]any{"currency_code": cur, "units": units, "nanos": nanos}},
		"properties":      map[string]any{"instance": map[string]any{"offer_id": id}},
	}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

func defaultCatalog() []map[string]any {
	return []map[string]any{
		catProd("DEV1-S", "general_availability", "hour", "EUR", 0, 10800000, nil),
		catProd("DEV1-M", "general_availability", "hour", "EUR", 0, 21600000, nil),
		catProd("COPARM", "general_availability", "hour", "EUR", 0, 10000000, nil),
	}
}

func (f *fakeAPI) serveCatalog(w http.ResponseWriter, r *http.Request) {
	if f.catalogSt != 0 {
		w.WriteHeader(f.catalogSt)
		_, _ = w.Write([]byte(`{"message":"catalog down"}`))
		return
	}
	cat := f.catalog
	if cat == nil {
		cat = defaultCatalog()
	}
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if f.catalogPage > 0 {
		size = f.catalogPage
	}
	lo, hi := (page-1)*size, page*size
	lo, hi = min(lo, len(cat)), min(hi, len(cat))
	_ = json.NewEncoder(w).Encode(map[string]any{"products": cat[lo:hi], "total_count": len(cat)})
}

func newFake() *fakeAPI {
	return &fakeAPI{servers: map[string]*fakeSrv{}, bodies: map[string]string{}, fail429: map[string]int{}, userData: map[string]string{}, groups: map[string]string{}, volumes: map[string]*fakeVol{}}
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	f.headers = append(f.headers, r.Header.Get("X-Auth-Token"))
	f.bodies[r.Method+" "+r.URL.Path] = string(raw)
	out := func(code int, v any) {
		w.WriteHeader(code)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}
	if r.Header.Get("X-Auth-Token") != goodKey {
		out(401, map[string]string{"message": "denied for " + r.Header.Get("X-Auth-Token")})
		return
	}
	for p, n := range f.fail429 {
		if n > 0 && strings.HasPrefix(r.Method+" "+r.URL.Path, p) {
			f.fail429[p]--
			out(429, map[string]string{"message": "slow down"})
			return
		}
	}
	if r.URL.Path == "/product-catalog/v2alpha1/public-catalog/products" {
		f.serveCatalog(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/block/v1/zones/") {
		f.serveBlock(w, r, raw)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/instance/v1/zones/"), "/")
	zone := parts[0]
	rest := "/" + strings.Join(parts[1:], "/")
	switch {
	case rest == "/products/servers":
		out(200, map[string]any{"servers": map[string]any{
			"DEV1-S": map[string]any{"hourly_price": 0.0, "monthly_price": 0.0, "ncpus": 2, "ram": 2147483648, "arch": "x86_64", "volumes_constraint": map[string]any{"min_size": 20000000000, "max_size": 20000000000}},
			"DEV1-M": map[string]any{"hourly_price": 0.0, "monthly_price": 0.0, "ncpus": 3, "ram": 4294967296, "arch": "x86_64", "volumes_constraint": map[string]any{"min_size": 40000000000, "max_size": 40000000000}},
			"COPARM": map[string]any{"hourly_price": 0.0, "monthly_price": 0.0, "ncpus": 2, "ram": 2147483648, "arch": "arm64"},
		}})
	case rest == "/servers" && r.Method == "GET":
		tag := r.URL.Query().Get("tags")
		list := []*fakeSrv{}
		for k, s := range f.servers {
			if strings.HasPrefix(k, zone+"/") && s.State != "deleted" && (tag == "" || contains(s.Tags, tag)) {
				list = append(list, s)
			}
		}
		out(200, map[string]any{"servers": list})
	case rest == "/servers" && r.Method == "POST":
		f.creates++
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		f.next++
		id := fmt.Sprintf("00000000-0000-0000-0000-%012d", f.next)
		tags := []string{}
		for _, t := range b["tags"].([]any) {
			tags = append(tags, t.(string))
		}
		s := &fakeSrv{ID: id, Name: b["name"].(string), State: "stopped", Tags: tags}
		ip := map[string]any{"id": fmt.Sprintf("99999999-0000-0000-0000-%012d", f.next), "address": "203.0.113.7", "dynamic": !f.reserved}
		s.PublicIPs = []map[string]any{ip}
		s.Volumes = map[string]map[string]string{"0": {"id": "vol"}}
		if f.sbsRoot {
			s.Volumes["0"] = map[string]string{"id": bootVol, "volume_type": sbsVolume}
			f.volumes[bootVol] = attachedVol(bootVol, id)
		}
		f.servers[zone+"/"+id] = s
		out(201, map[string]any{"server": s})
	case strings.HasSuffix(rest, "/user_data/cloud-init") && r.Method == "PATCH":
		f.userData[rest] = string(raw)
		out(204, nil)
	case strings.HasSuffix(rest, "/action"):
		id := strings.Split(rest, "/")[2]
		s := f.servers[zone+"/"+id]
		var b map[string]string
		_ = json.Unmarshal(raw, &b)
		switch {
		case s == nil:
			out(404, map[string]string{"message": "not found"})
		case b["action"] == "poweron":
			s.State = "starting"
			out(202, map[string]any{"task": map[string]string{}})
		case b["action"] == "terminate":
			s.State = "deleted"
			f.detach(id)
			out(202, map[string]any{"task": map[string]string{}})
		}
	case strings.HasPrefix(rest, "/servers/") && r.Method == "GET":
		s := f.servers[zone+"/"+strings.TrimPrefix(rest, "/servers/")]
		if s == nil || s.State == "deleted" {
			out(404, map[string]string{"message": "not found"})
			return
		}
		if s.State == "starting" {
			defer func() { s.State = "running" }()
		}
		out(200, map[string]any{"server": s})
	case strings.HasPrefix(rest, "/ips/") && r.Method == "DELETE":
		f.deletedIP = append(f.deletedIP, strings.TrimPrefix(rest, "/ips/"))
		out(204, nil)
	case rest == "/security_groups" && r.Method == "GET":
		list := []map[string]string{}
		if id, ok := f.groups[r.URL.Query().Get("name")]; ok {
			list = append(list, map[string]string{"id": id, "name": r.URL.Query().Get("name")})
		}
		out(200, map[string]any{"security_groups": list})
	case rest == "/security_groups" && r.Method == "POST":
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		id := "77777777-0000-0000-0000-000000000001"
		f.groups[b["name"].(string)] = id
		out(201, map[string]any{"security_group": map[string]string{"id": id}})
	case strings.HasSuffix(rest, "/rules") && r.Method == "PUT":
		f.ruleBody = string(raw)
		out(200, map[string]any{"rules": []any{}})
	default:
		out(404, map[string]string{"message": "no route " + r.URL.Path})
	}
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func (f *fakeAPI) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeAPI) exact(req string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if r == req {
			n++
		}
	}
	return n
}

func credJSON(key string) []byte {
	b, _ := json.Marshal(map[string]string{"secret_key": key, "project_id": projectID})
	return b
}

func setup(t *testing.T) (*fakeAPI, pluginpb.CloudProviderServiceClient) {
	t.Helper()
	f := newFake()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	cl := newClient(hs.URL)
	cl.sleep = func(context.Context, time.Duration) error { return nil }
	return f, cloudcontract.Dial(t, &service{cl: cl})
}

func TestContractKit(t *testing.T) {
	f, c := setup(t)
	cloudcontract.Run(t, cloudcontract.Target{
		Client: c, Credential: credJSON(goodKey), BadCredential: credJSON(badKey),
		CreateCalls: func() int { f.mu.Lock(); defer f.mu.Unlock(); return f.creates },
	})
}

func TestCreateRequestShape(t *testing.T) {
	f, c := setup(t)
	resp, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{
		Credential: credJSON(goodKey), Region: "fr-par-1", Size: "DEV1-S", Name: "node-1", UserData: "#cloud-config\nx: 1", ProvisionId: "prov-1", Tags: []string{"levelrail"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.GetServerId(), "fr-par-1/") || resp.GetIpv4() != "203.0.113.7" {
		t.Fatalf("resp %+v", resp)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(f.bodies["POST /instance/v1/zones/fr-par-1/servers"]), &body); err != nil {
		t.Fatal(err)
	}
	tags := fmt.Sprint(body["tags"])
	if body["commercial_type"] != "DEV1-S" || body["project"] != projectID || body["image"] != "ubuntu_noble" || body["dynamic_ip_required"] != true || tags != "[prov-1 levelrail]" {
		t.Fatalf("body %v", body)
	}
	for _, h := range f.headers {
		if h != goodKey {
			t.Fatalf("X-Auth-Token was %q", h)
		}
	}
	// order: lookup, create, user data, power on
	want := []string{"GET /instance/v1/zones/fr-par-1/servers", "POST /instance/v1/zones/fr-par-1/servers"}
	if f.reqs[0] != want[0] || f.reqs[1] != want[1] || !strings.HasSuffix(f.reqs[2], "/user_data/cloud-init") || !strings.HasSuffix(f.reqs[3], "/action") {
		t.Fatalf("order %v", f.reqs)
	}
	if !strings.Contains(f.bodies[f.reqs[3]], "poweron") {
		t.Fatalf("no power on: %v", f.bodies[f.reqs[3]])
	}
	if ud := f.userData["/servers/"+strings.TrimPrefix(resp.GetServerId(), "fr-par-1/")+"/user_data/cloud-init"]; ud != "#cloud-config\nx: 1" {
		t.Fatalf("user data %q", ud)
	}
}

func TestCreateIsIdempotentByTag(t *testing.T) {
	f, c := setup(t)
	req := &pluginpb.CreateCloudServerRequest{Credential: credJSON(goodKey), Region: "nl-ams-1", Size: "DEV1-S", ProvisionId: "dup"}
	a, err := c.CreateServer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.CreateServer(context.Background(), req)
	if err != nil || a.GetServerId() != b.GetServerId() {
		t.Fatalf("second create %v %v", b, err)
	}
	if n := f.creates; n != 1 {
		t.Fatalf("%d creates", n)
	}
}

func TestDeleteTerminatesAndKeepsAReservedIP(t *testing.T) {
	f, c := setup(t)
	f.reserved = true
	r, _ := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: credJSON(goodKey), Region: "fr-par-1", Size: "DEV1-S", ProvisionId: "del"})
	_, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: credJSON(goodKey), ServerId: r.GetServerId()})
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "fr-par-1/ip/99999999-") {
		t.Fatalf("a kept ip must be reported: %v", err)
	}
	id := strings.TrimPrefix(r.GetServerId(), "fr-par-1/")
	if !strings.Contains(f.bodies["POST /instance/v1/zones/fr-par-1/servers/"+id+"/action"], "terminate") {
		t.Fatal("no terminate action")
	}
	// second delete reads 404 and succeeds without another terminate
	before := f.count("POST /instance/v1/zones/fr-par-1/servers/" + id + "/action")
	if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: credJSON(goodKey), ServerId: r.GetServerId()}); err != nil {
		t.Fatal(err)
	}
	if f.count("POST /instance/v1/zones/fr-par-1/servers/"+id+"/action") != before {
		t.Fatal("terminated twice")
	}
	if len(f.deletedIP) != 0 {
		t.Fatalf("released a reserved ip: %v", f.deletedIP)
	}
}

func TestDynamicIPIsNotDeleted(t *testing.T) {
	f, c := setup(t)
	r, _ := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: credJSON(goodKey), Region: "fr-par-1", Size: "DEV1-S", ProvisionId: "dyn"})
	_, _ = c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: credJSON(goodKey), ServerId: r.GetServerId()})
	if len(f.deletedIP) != 0 {
		t.Fatalf("deleted %v", f.deletedIP)
	}
}

func TestBadKeyIsTypedAndNeverEchoed(t *testing.T) {
	_, c := setup(t)
	_, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: credJSON(badKey), Region: "fr-par-1"})
	if status.Code(err) != codes.Unauthenticated || strings.Contains(err.Error(), badKey) {
		t.Fatalf("err %v", err)
	}
	v, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: credJSON(badKey)})
	if err != nil || v.GetOk() || strings.Contains(v.GetDetail(), badKey) {
		t.Fatalf("validate %v %v", v, err)
	}
	g, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: credJSON(goodKey)})
	if err != nil || !g.GetOk() || strings.Contains(g.GetDetail(), goodKey) || !strings.Contains(g.GetDetail(), projectID) {
		t.Fatalf("validate %v %v", g, err)
	}
}

func TestUpstreamMessageIsRedacted(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"message":"bad request from ` + goodKey + `"}`))
	}))
	defer hs.Close()
	c := cloudcontract.Dial(t, &service{cl: newClient(hs.URL)})
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: credJSON(goodKey), Region: "fr-par-1", Size: "DEV1-S", ProvisionId: "x"})
	if err == nil || strings.Contains(err.Error(), goodKey) {
		t.Fatalf("err %v", err)
	}
}

func TestReadsBackOffOn429ButCreateDoesNot(t *testing.T) {
	f, c := setup(t)
	f.fail429["GET /instance/v1/zones/fr-par-1/products/servers"] = 2
	z, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: credJSON(goodKey), Region: "fr-par-1"})
	if err != nil || len(z.GetSizes()) != 2 {
		t.Fatalf("sizes %v %v", z, err)
	}
	if n := f.count("GET /instance/v1/zones/fr-par-1/products/servers"); n != 3 {
		t.Fatalf("%d attempts", n)
	}
	f.fail429["POST /instance/v1/zones/fr-par-1/servers"] = 5
	_, err = c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: credJSON(goodKey), Region: "fr-par-1", Size: "DEV1-S", ProvisionId: "r"})
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("err %v", err)
	}
	if n := f.exact("POST /instance/v1/zones/fr-par-1/servers"); n != 1 {
		t.Fatalf("create sent %d times", n)
	}
}

func TestSizesPriceParsing(t *testing.T) {
	_, c := setup(t)
	z, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: credJSON(goodKey), Region: "fr-par-1"})
	if err != nil {
		t.Fatal(err)
	}
	s := z.GetSizes()[0]
	if s.GetId() != "DEV1-S" || s.GetCurrency() != "EUR" || s.GetMonthlyPrice() != 7.884 || s.GetVcpu() != 2 || s.GetMemoryMb() != 2048 || s.GetDiskGb() != 20 {
		t.Fatalf("size %+v", s)
	}
}

func TestMalformedResponses(t *testing.T) {
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{not json`))
	}))
	defer hs.Close()
	c := cloudcontract.Dial(t, &service{cl: newClient(hs.URL)})
	cr := credJSON(goodKey)
	if _, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: cr, Region: "fr-par-1"}); status.Code(err) != codes.Internal {
		t.Fatalf("sizes %v", err)
	}
	if _, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: cr, Region: "fr-par-1", Size: "DEV1-S", ProvisionId: "m"}); err == nil {
		t.Fatal("create accepted garbage")
	}
	if _, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: []byte("plain-token"), Region: "fr-par-1"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("plain credential %v", err)
	}
}

func TestEnsureFirewall(t *testing.T) {
	f, c := setup(t)
	req := &pluginpb.EnsureCloudFirewallRequest{Credential: credJSON(goodKey), Region: "fr-par-1", Name: "levelrail", AllowSshInbound: true}
	a, err := c.EnsureFirewall(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.EnsureFirewall(context.Background(), req)
	if err != nil || a.GetFirewallId() != b.GetFirewallId() {
		t.Fatalf("second %v %v", b, err)
	}
	if n := f.count("POST /instance/v1/zones/fr-par-1/security_groups"); n != 1 {
		t.Fatalf("%d groups created", n)
	}
	var created map[string]any
	_ = json.Unmarshal([]byte(f.bodies["POST /instance/v1/zones/fr-par-1/security_groups"]), &created)
	if created["inbound_default_policy"] != "drop" {
		t.Fatalf("group %v", created)
	}
	if !strings.Contains(f.ruleBody, `"dest_port_from":22`) || !strings.Contains(f.ruleBody, `"dest_port_from":443`) || !strings.Contains(f.ruleBody, `"dest_port_from":80`) {
		t.Fatalf("rules %s", f.ruleBody)
	}
}

func TestManifestMatchesCode(t *testing.T) {
	raw, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := string(raw)
	for _, want := range []string{"kind: cloud_provider", "- api.scaleway.com", "version: " + pluginVersion, "https://console.scaleway.com/", "https://www.scaleway.com/en/docs/"} {
		if !strings.Contains(m, want) {
			t.Errorf("manifest lacks %q", want)
		}
	}
	if strings.Count(m, "outbound_hosts:\n  - ") != 1 || strings.Count(m, "\n  - ") < 1 {
		t.Error("egress must list only api.scaleway.com")
	}
	d, _ := (&service{}).DescribeProvider(context.Background(), nil)
	if d.GetId() != pluginName || d.GetContractVersion() != contractVersion {
		t.Errorf("describe %+v", d)
	}
}

func listSizes(t *testing.T, c pluginpb.CloudProviderServiceClient) ([]*pluginpb.CloudSize, error) {
	t.Helper()
	z, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: credJSON(goodKey), Region: "fr-par-1"})
	return z.GetSizes(), err
}

func TestSizesPricedFromCatalogNotServersEndpoint(t *testing.T) {
	_, c := setup(t)
	sz, err := listSizes(t, c)
	if err != nil || len(sz) != 2 || sz[0].GetMonthlyPrice() <= 0 || sz[1].GetMonthlyPrice() != 15.768 {
		t.Fatalf("sizes %v %v", sz, err)
	}
}

func TestSizesSkipRetiredUnpricedArmNonEURAndEndOfLife(t *testing.T) {
	f, c := setup(t)
	f.catalog = []map[string]any{
		catProd("DEV1-S", "general_availability", "hour", "EUR", 0, 10800000, nil),
		catProd("DEV1-M", "retired", "hour", "EUR", 0, 21600000, nil),
		catProd("COPARM", "general_availability", "hour", "EUR", 0, 10000000, nil),
		catProd("OLD", "general_availability", "hour", "EUR", 0, 10000000, map[string]any{"end_of_life_at": "2001-01-01T00:00:00Z"}),
		catProd("USD1", "general_availability", "hour", "USD", 0, 10000000, nil),
		catProd("MONTH", "general_availability", "month", "EUR", 7, 0, nil),
		catProd("ZERO", "general_availability", "hour", "EUR", 0, 0, nil),
	}
	sz, err := listSizes(t, c)
	if err != nil || len(sz) != 1 || sz[0].GetId() != "DEV1-S" {
		t.Fatalf("sizes %v %v", sz, err)
	}
}

func TestSizesPaginateCatalog(t *testing.T) {
	f, c := setup(t)
	f.catalogPage = 2
	f.catalog = append(defaultCatalog(), catProd("EXTRA", "general_availability", "hour", "EUR", 0, 5000000, nil))
	sz, err := listSizes(t, c)
	if err != nil || len(sz) != 2 {
		t.Fatalf("sizes %v %v", sz, err)
	}
	if n := f.count("GET /product-catalog/"); n != 2 {
		t.Fatalf("%d catalog pages", n)
	}
}

func TestSizesCatalog429RetriedAndFailureIsAnError(t *testing.T) {
	f, c := setup(t)
	f.fail429["GET /product-catalog/"] = 2
	if sz, err := listSizes(t, c); err != nil || len(sz) != 2 {
		t.Fatalf("sizes %v %v", sz, err)
	}
	f.catalogSt = 500
	if sz, err := listSizes(t, c); err == nil || len(sz) != 0 {
		t.Fatalf("catalog failure must be an error, got %v %v", sz, err)
	}
}

func TestSizesNanosPrecision(t *testing.T) {
	f, c := setup(t)
	f.catalog = []map[string]any{catProd("DEV1-S", "general_availability", "hour", "EUR", 0, 39449000, nil)}
	sz, err := listSizes(t, c)
	if err != nil || len(sz) != 1 || sz[0].GetMonthlyPrice() != 28.79777 {
		t.Fatalf("sizes %v %v", sz, err)
	}
}

func TestSizesEURCatalogOnly(t *testing.T) {
	f, c := setup(t)
	f.catalog = []map[string]any{
		catProd("DEV1-S", "general_availability", "hour", "EUR", 0, 10800000, nil),
		catProd("DEV1-M", "general_availability", "hour", "USD", 0, 21600000, nil),
	}
	sz, err := listSizes(t, c)
	if err != nil || len(sz) != 1 || sz[0].GetId() != "DEV1-S" {
		t.Fatalf("sizes %v %v", sz, err)
	}
}
