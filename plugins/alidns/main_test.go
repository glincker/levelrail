package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/plugins/internal/pluginkit"
	"github.com/glincker/levelrail/plugins/internal/pluginkit/pluginkittest"
)

const (
	goodID     = "LTAIgoodkey1234"
	goodSecret = "goodSECRET-aaaa-bbbb" //nolint:gosec // test fixture
	rootID     = "LTAIrootkey1234"
	badID      = "BADKEYID1234"
	tmpID      = "STS.tmpkeyid1234"
	tmpSecret  = "tmpSECRETvalue99" //nolint:gosec // test fixture
	tmpToken   = "tmpTOKENvalue77"  //nolint:gosec // test fixture
	roleARN    = "acs:ram::1234567890:role/dns-editor"
)

type call struct {
	action string
	q      url.Values
	hdr    http.Header
	raw    string
}

type fakeAlidns struct {
	mu        sync.Mutex
	records   []dnsRec
	calls     []call
	next      int
	pageCap   int
	dupOnAdd  bool
	hideAdd   bool
	throttle  int // answer this many calls with Throttling before serving
	echoKey   string
	deleteMsg string
}

func (f *fakeAlidns) count(action string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.action == action {
			n++
		}
	}
	return n
}

func keyOf(r *http.Request) string {
	a := r.Header.Get("Authorization")
	i := strings.Index(a, "Credential=")
	if i < 0 {
		return ""
	}
	return strings.SplitN(a[i+len("Credential="):], ",", 2)[0]
}

func jsonReply(w http.ResponseWriter, code int, v any) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeAlidns) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	action, q := r.Header.Get("x-acs-action"), r.URL.Query()
	f.calls = append(f.calls, call{action: action, q: q, hdr: r.Header.Clone(), raw: r.Method + " " + r.URL.String() + " " + keyOf(r)})
	key := keyOf(r)
	if f.echoKey != "" && action != "GetCallerIdentity" {
		jsonReply(w, 400, map[string]string{"Code": "InvalidParameter", "Message": "bad " + f.echoKey})
		return
	}
	switch key {
	case goodID, rootID, tmpID:
	default:
		jsonReply(w, 400, map[string]string{"Code": "InvalidAccessKeyId.NotFound", "Message": "Specified access key is not found. " + key})
		return
	}
	if f.throttle > 0 {
		f.throttle--
		jsonReply(w, 400, map[string]string{"Code": "Throttling.User", "Message": "slow down"})
		return
	}
	switch action {
	case "GetCallerIdentity":
		typ := "RAMUser"
		if key == rootID {
			typ = "Account"
		}
		jsonReply(w, 200, map[string]string{"IdentityType": typ, "AccountId": "1"})
	case "AssumeRole":
		jsonReply(w, 200, map[string]any{"Credentials": map[string]string{"AccessKeyId": tmpID, "AccessKeySecret": tmpSecret, "SecurityToken": tmpToken}})
	case "DescribeDomains":
		jsonReply(w, 200, map[string]any{"TotalCount": 3, "Domains": map[string]any{"Domain": f.page(q, []any{
			map[string]string{"DomainName": "example.com"}, map[string]string{"DomainName": "Example.org"}, map[string]string{"DomainName": "third.net"}})}})
	case "DescribeDomainRecords":
		if q.Get("DomainName") != "example.com" {
			jsonReply(w, 400, map[string]string{"Code": "InvalidDomainName.NoExist", "Message": "no such domain"})
			return
		}
		var all []any
		for _, x := range f.records {
			if rr := q.Get("RRKeyWord"); rr != "" && !strings.EqualFold(rr, x.RR) {
				continue
			}
			all = append(all, x)
		}
		jsonReply(w, 200, map[string]any{"TotalCount": len(all), "DomainRecords": map[string]any{"Record": f.page(q, all)}})
	case "AddDomainRecord":
		rec := f.fromQuery(q)
		for _, x := range f.records {
			if x.RR == rec.RR && x.Type == rec.Type && x.Value == rec.Value {
				jsonReply(w, 400, map[string]string{"Code": "DomainRecordDuplicate", "Message": "The DNS record already exists."})
				return
			}
		}
		if f.dupOnAdd {
			jsonReply(w, 400, map[string]string{"Code": "DomainRecordDuplicate", "Message": "dup"})
			return
		}
		f.next++
		rec.RecordID = "rec" + strconv.Itoa(f.next)
		if !f.hideAdd {
			f.records = append(f.records, rec)
		}
		jsonReply(w, 200, map[string]string{"RecordId": rec.RecordID})
	case "UpdateDomainRecord":
		for i := range f.records {
			if f.records[i].RecordID == q.Get("RecordId") {
				rec := f.fromQuery(q)
				rec.RecordID = f.records[i].RecordID
				f.records[i] = rec
				jsonReply(w, 200, map[string]string{"RecordId": rec.RecordID})
				return
			}
		}
		jsonReply(w, 400, map[string]string{"Code": "DomainRecordNotBelongToUser", "Message": "gone"})
	case "DeleteDomainRecord":
		id := q.Get("RecordId")
		for i := range f.records {
			if f.records[i].RecordID == id {
				f.records = append(f.records[:i], f.records[i+1:]...)
				jsonReply(w, 200, map[string]string{"RecordId": id})
				return
			}
		}
		jsonReply(w, 400, map[string]string{"Code": "DomainRecordNotBelongToUser", "Message": "The record does not exist"})
	default:
		jsonReply(w, 400, map[string]string{"Code": "InvalidAction.NotFound", "Message": action})
	}
}

func (f *fakeAlidns) fromQuery(q url.Values) dnsRec {
	ttl, _ := strconv.ParseInt(q.Get("TTL"), 10, 64)
	prio, _ := strconv.ParseInt(q.Get("Priority"), 10, 64)
	return dnsRec{RR: q.Get("RR"), Type: q.Get("Type"), Value: q.Get("Value"), TTL: ttl, Priority: prio, Line: "default"}
}

// page serves at most pageCap items per call, so paging is exercised.
func (f *fakeAlidns) page(q url.Values, all []any) []any {
	size, _ := strconv.Atoi(q.Get("PageSize"))
	if f.pageCap > 0 && (size == 0 || size > f.pageCap) {
		size = f.pageCap
	}
	n, _ := strconv.Atoi(q.Get("PageNumber"))
	if size <= 0 || n <= 0 {
		return all
	}
	lo := min((n-1)*size, len(all))
	return all[lo:min(lo+size, len(all))]
}

func setup(t *testing.T, f *fakeAlidns) {
	t.Helper()
	srv := httptest.NewServer(f)
	old := cl
	cl = newClient(srv.URL)
	cl.sleep = func(context.Context, time.Duration) error { return nil }
	t.Cleanup(func() { cl = old; srv.Close() })
}

func credJSON(id, secret string, extra ...string) string {
	m := map[string]string{"access_key_id": id, "access_key_secret": secret}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i]] = extra[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func good() string { return credJSON(goodID, goodSecret) }

func rec(name, typ, value string, ttl uint32) *pluginpb.DnsRecord {
	return &pluginpb.DnsRecord{Name: name, Type: typ, Value: value, TtlSeconds: ttl}
}

func callOf(r *pluginpb.DnsRecord) pluginkit.DNSCall {
	return pluginkit.DNSCall{Secret: good(), Zone: "example.com.", Record: r}
}

func TestContract(t *testing.T) {
	pluginkittest.CheckDNSContract(t, newPlugin(), "plugin.yaml")
}

func TestZonesPagedAndRecordsRoundTrip(t *testing.T) {
	f := &fakeAlidns{pageCap: 2}
	setup(t, f)
	ctx := context.Background()
	zones, o := listZones(ctx, pluginkit.DNSCall{Secret: good()})
	if !o.OK || len(zones) != 3 || zones[1] != "example.org." {
		t.Fatalf("zones = %v %+v", zones, o)
	}
	if f.count("DescribeDomains") != 2 {
		t.Fatalf("zones were not paged: %d calls", f.count("DescribeDomains"))
	}
	c := callOf(rec("app", "A", "203.0.113.5", 600))
	if o := upsert(ctx, c); !o.OK {
		t.Fatalf("create: %+v", o)
	}
	if ok, o := verify(ctx, c); !o.OK || !ok {
		t.Fatalf("verify: %v %+v", ok, o)
	}
	c = callOf(rec("app", "A", "203.0.113.9", 600))
	if o := upsert(ctx, c); !o.OK {
		t.Fatalf("update: %+v", o)
	}
	if len(f.records) != 1 || f.records[0].Value != "203.0.113.9" || f.count("UpdateDomainRecord") != 1 || f.records[0].RecordID != "rec1" {
		t.Fatalf("an A record must be updated by id in place: %+v", f.records)
	}
	rs, o := listRecords(ctx, c)
	if !o.OK || len(rs) != 1 || rs[0].GetName() != "app" || rs[0].GetTtlSeconds() != 600 {
		t.Fatalf("list = %v %+v", rs, o)
	}
	if o := remove(ctx, c); !o.OK || len(f.records) != 0 {
		t.Fatalf("remove: %+v %+v", o, f.records)
	}
	if o := remove(ctx, c); !o.OK || f.count("DeleteDomainRecord") != 1 {
		t.Fatalf("a second delete must be a quiet success: %+v", o)
	}
}

func TestRecordsPaged(t *testing.T) {
	f := &fakeAlidns{pageCap: 2}
	for i := range 5 {
		f.records = append(f.records, dnsRec{RecordID: "r" + strconv.Itoa(i), RR: "h" + strconv.Itoa(i), Type: "A", Value: "198.51.100." + strconv.Itoa(i), TTL: 600, Line: "default"})
	}
	setup(t, f)
	rs, o := listRecords(context.Background(), callOf(nil))
	if !o.OK || len(rs) != 5 || f.count("DescribeDomainRecords") != 3 {
		t.Fatalf("got %d records in %d calls %+v", len(rs), f.count("DescribeDomainRecords"), o)
	}
}

func TestRequestShapeAndV3Headers(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	if o := upsert(context.Background(), callOf(rec("app", "A", "203.0.113.5", 900))); !o.OK {
		t.Fatal(o)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var add call
	for _, c := range f.calls {
		if c.action == "AddDomainRecord" {
			add = c
		}
	}
	if add.q.Get("DomainName") != "example.com" || add.q.Get("RR") != "app" || add.q.Get("Type") != "A" || add.q.Get("Value") != "203.0.113.5" || add.q.Get("TTL") != "900" {
		t.Fatalf("query %v", add.q)
	}
	if add.hdr.Get("x-acs-version") != dnsVersion || add.hdr.Get("x-acs-date") == "" || add.hdr.Get("x-acs-signature-nonce") == "" || add.hdr.Get("x-acs-content-sha256") == "" {
		t.Fatalf("headers %v", add.hdr)
	}
	if !strings.HasPrefix(add.hdr.Get("Authorization"), "ACS3-HMAC-SHA256 Credential="+goodID+",") || !strings.Contains(add.hdr.Get("User-Agent"), userAgent) {
		t.Fatalf("auth %q ua %q", add.hdr.Get("Authorization"), add.hdr.Get("User-Agent"))
	}
}

func TestApexWildcardAndFullNames(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	ctx := context.Background()
	for _, name := range []string{"@", "example.com", "*", "*.app", "www.example.com."} {
		if o := upsert(ctx, callOf(rec(name, "A", "203.0.113.5", 600))); !o.OK {
			t.Fatalf("%s: %+v", name, o)
		}
	}
	var got []string
	for _, x := range f.records {
		got = append(got, x.RR)
	}
	// the apex name appears once because "@" and the bare zone are the same record
	if strings.Join(got, ",") != "@,*,*.app,www" {
		t.Fatalf("rr values %v", got)
	}
}

func TestTXTAdditiveQuotesAndIdempotent(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	ctx := context.Background()
	one := callOf(rec("_acme-challenge", "TXT", `"tokenOne"`, 600))
	two := callOf(rec("_acme-challenge", "TXT", "tokenTwo", 600))
	for range 2 {
		if o := upsert(ctx, one); !o.OK {
			t.Fatal(o)
		}
	}
	if o := upsert(ctx, two); !o.OK {
		t.Fatal(o)
	}
	if len(f.records) != 2 || f.records[0].Value != "tokenOne" || f.count("AddDomainRecord") != 2 {
		t.Fatalf("TXT values must coexist and repeat quietly: %+v adds %d", f.records, f.count("AddDomainRecord"))
	}
	if ok, _ := verify(ctx, one); !ok {
		t.Fatal("a quoted value must verify against the stored raw value")
	}
	if o := remove(ctx, one); !o.OK || len(f.records) != 1 || f.records[0].Value != "tokenTwo" {
		t.Fatalf("delete removes only the matching value: %+v", f.records)
	}
}

func TestMXPriority(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	c := callOf(rec("@", "MX", "10 mail.example.com", 600))
	if o := upsert(context.Background(), c); !o.OK {
		t.Fatal(o)
	}
	if f.records[0].Priority != 10 || f.records[0].Value != "mail.example.com" {
		t.Fatalf("%+v", f.records[0])
	}
	rs, _ := listRecords(context.Background(), c)
	if rs[0].GetValue() != "10 mail.example.com" {
		t.Fatalf("list value %q", rs[0].GetValue())
	}
	if o := upsert(context.Background(), callOf(rec("@", "MX", "mail.example.com", 600))); o.OK {
		t.Fatal("an MX value without priority must be refused")
	}
}

func TestDuplicateCreateBecomesSuccess(t *testing.T) {
	c := callOf(rec("app", "A", "203.0.113.5", 600))
	base := &fakeAlidns{}
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("x-acs-action") {
		case "DescribeDomainRecords":
			reads++
			if reads == 1 {
				jsonReply(w, 200, map[string]any{"TotalCount": 0, "DomainRecords": map[string]any{"Record": []any{}}})
				return
			}
			jsonReply(w, 200, map[string]any{"TotalCount": 1, "DomainRecords": map[string]any{"Record": []any{dnsRec{RecordID: "x", RR: "app", Type: "A", Value: "203.0.113.5", TTL: 600, Line: "default"}}}})
		case "AddDomainRecord":
			jsonReply(w, 400, map[string]string{"Code": "DomainRecordDuplicate", "Message": "exists"})
		default:
			base.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	old := cl
	cl = newClient(srv.URL)
	defer func() { cl = old }()
	if o := upsert(context.Background(), c); !o.OK || o.Detail != "record already present" {
		t.Fatalf("duplicate must map to the existing record: %+v", o)
	}
	// a duplicate answer with no matching record is not success
	f := &fakeAlidns{dupOnAdd: true}
	setup(t, f)
	if o := upsert(context.Background(), c); o.OK {
		t.Fatalf("a duplicate with no match must fail: %+v", o)
	}
}

func TestSameTTLIsNoWrite(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	c := callOf(rec("app", "A", "203.0.113.5", 600))
	_ = upsert(context.Background(), c)
	_ = upsert(context.Background(), c)
	if f.count("AddDomainRecord") != 1 || f.count("UpdateDomainRecord") != 0 {
		t.Fatalf("repeat reconcile wrote: add %d update %d", f.count("AddDomainRecord"), f.count("UpdateDomainRecord"))
	}
	if o := upsert(context.Background(), callOf(rec("app", "A", "203.0.113.5", 1200))); !o.OK || f.count("UpdateDomainRecord") != 1 || f.records[0].TTL != 1200 {
		t.Fatalf("a TTL change updates by id: %+v %+v", o, f.records)
	}
}

func TestTTLRules(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	ctx := context.Background()
	o := upsert(ctx, callOf(rec("app", "A", "203.0.113.5", 60)))
	if o.OK || !strings.Contains(o.Detail, "minimum of 600") || len(f.calls) != 0 {
		t.Fatalf("a low TTL must be refused before any call: %+v calls %d", o, len(f.calls))
	}
	if o := upsert(ctx, callOf(rec("app", "A", "203.0.113.5", 0))); !o.OK || f.records[0].TTL != 600 {
		t.Fatalf("an unset TTL takes the minimum: %+v %+v", o, f.records)
	}
	if o := upsert(ctx, callOf(rec("b", "A", "203.0.113.6", 90000))); o.OK {
		t.Fatal("a TTL above the maximum must be refused")
	}
	t.Setenv("ALIDNS_MIN_TTL", "10")
	if envMinTTL() != 10 {
		t.Fatal("the minimum must come from the environment")
	}
}

func TestProxiedAndUnknownTypeRefused(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	r := rec("app", "A", "203.0.113.5", 600)
	r.Proxied = true
	if o := upsert(context.Background(), callOf(r)); o.OK || !strings.Contains(o.Detail, "proxied") {
		t.Fatalf("%+v", o)
	}
	if o := upsert(context.Background(), callOf(rec("app", "PTR", "x", 600))); o.OK {
		t.Fatal("an unsupported type must be refused")
	}
}

func TestRemoveLeavesDifferentValueAndOtherLines(t *testing.T) {
	f := &fakeAlidns{records: []dnsRec{
		{RecordID: "r1", RR: "app", Type: "A", Value: "198.51.100.1", TTL: 600, Line: "default"},
		{RecordID: "r2", RR: "app", Type: "A", Value: "203.0.113.5", TTL: 600, Line: "telecom"},
	}}
	setup(t, f)
	if o := remove(context.Background(), callOf(rec("app", "A", "203.0.113.5", 600))); !o.OK || len(f.records) != 2 || f.count("DeleteDomainRecord") != 0 {
		t.Fatalf("records the plugin does not match must stay: %+v %+v", o, f.records)
	}
}

func TestHalfSuccessVerifyReportsMissing(t *testing.T) {
	f := &fakeAlidns{hideAdd: true}
	setup(t, f)
	c := callOf(rec("app", "A", "203.0.113.5", 600))
	if o := upsert(context.Background(), c); !o.OK {
		t.Fatal(o)
	}
	if ok, o := verify(context.Background(), c); !o.OK || ok {
		t.Fatalf("verify must say absent: %v %+v", ok, o)
	}
}

func TestAuthErrorTypedAndNoKeyEcho(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	_, o := listZones(context.Background(), pluginkit.DNSCall{Secret: credJSON(badID, "badsecret-zzzz")})
	if o.OK || o.Retryable || !strings.Contains(o.Detail, "authentication failed") || strings.Contains(o.Detail, badID) || strings.Contains(o.Detail, "badsecret-zzzz") {
		t.Fatalf("%+v", o)
	}
	for _, s := range []string{"", "not json", `{"access_key_id":"x"}`} {
		if _, o := listZones(context.Background(), pluginkit.DNSCall{Secret: s}); o.OK || strings.Contains(o.Detail, "not json") {
			t.Fatalf("%q: %+v", s, o)
		}
	}
	if len(f.calls) > 1 {
		t.Fatalf("a malformed credential must not reach the network: %d calls", len(f.calls))
	}
}

func TestRootKeyRefused(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	_, o := listZones(context.Background(), pluginkit.DNSCall{Secret: credJSON(rootID, goodSecret)})
	if o.OK || !strings.Contains(o.Detail, "main account key") {
		t.Fatalf("%+v", o)
	}
	if f.count("DescribeDomains") != 0 {
		t.Fatal("a main account key reached Alidns")
	}
	if o := upsert(context.Background(), pluginkit.DNSCall{Secret: credJSON(rootID, goodSecret), Zone: "example.com.", Record: rec("a", "A", "1.1.1.1", 600)}); o.OK || f.count("AddDomainRecord") != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestSTSRoleSignsWithTemporaryKey(t *testing.T) {
	f := &fakeAlidns{}
	setup(t, f)
	secret := credJSON(goodID, goodSecret, "role_arn", roleARN)
	if _, o := listZones(context.Background(), pluginkit.DNSCall{Secret: secret}); !o.OK {
		t.Fatalf("%+v", o)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		switch c.action {
		case "AssumeRole":
			if c.q.Get("RoleArn") != roleARN || c.q.Get("DurationSeconds") != "900" || !strings.HasSuffix(c.raw, goodID) {
				t.Fatalf("assume %v", c)
			}
		case "DescribeDomains":
			if !strings.HasSuffix(c.raw, tmpID) || c.hdr.Get("x-acs-security-token") != tmpToken {
				t.Fatalf("the DNS call must use the temporary key: %v", c.hdr)
			}
		}
	}
	if _, o := listZones(context.Background(), pluginkit.DNSCall{Secret: credJSON(goodID, goodSecret, "role_arn", "nonsense")}); o.OK {
		t.Fatal("a malformed role must be refused")
	}
}

func TestRedactionInEveryEncoding(t *testing.T) {
	secret := "sEcReT/+value==" //nolint:gosec // fake value
	f := &fakeAlidns{echoKey: secret + " " + url.QueryEscape(secret) + " " + base64.StdEncoding.EncodeToString([]byte(secret)) + " " + goodID}
	setup(t, f)
	o := upsert(context.Background(), pluginkit.DNSCall{Secret: credJSON(goodID, secret), Zone: "example.com.", Record: rec("a", "A", "1.1.1.1", 600)})
	if o.OK {
		t.Fatal("want an error")
	}
	for _, bad := range []string{secret, url.QueryEscape(secret), base64.StdEncoding.EncodeToString([]byte(secret)), goodID} {
		if strings.Contains(o.Detail, bad) {
			t.Fatalf("detail leaks %q: %s", bad, o.Detail)
		}
	}
}

func TestReadsRetryThrottlingWritesNever(t *testing.T) {
	f := &fakeAlidns{throttle: 2}
	setup(t, f)
	if _, o := listZones(context.Background(), pluginkit.DNSCall{Secret: good()}); !o.OK {
		t.Fatalf("a throttled read must be retried: %+v", o)
	}
	var adds int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-acs-action") == "AddDomainRecord" {
			adds++
			jsonReply(w, 400, map[string]string{"Code": "Throttling.User", "Message": "slow"})
			return
		}
		(&fakeAlidns{}).ServeHTTP(w, r)
	}))
	defer srv.Close()
	old := cl
	cl = newClient(srv.URL)
	cl.sleep = func(context.Context, time.Duration) error { return nil }
	defer func() { cl = old }()
	o := upsert(context.Background(), callOf(rec("a", "A", "1.1.1.1", 600)))
	if o.OK || !o.Retryable || adds != 1 {
		t.Fatalf("a write must be sent once and reported retryable: adds %d %+v", adds, o)
	}
}

func TestUnknownZone(t *testing.T) {
	setup(t, &fakeAlidns{})
	o := upsert(context.Background(), pluginkit.DNSCall{Secret: good(), Zone: "other.org.", Record: rec("a", "A", "1.1.1.1", 600)})
	if o.OK || !strings.Contains(o.Detail, "not found") {
		t.Fatalf("%+v", o)
	}
}

func TestServerErrorsAreRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	old := cl
	cl = newClient(srv.URL)
	defer func() { cl = old }()
	if _, o := listZones(context.Background(), pluginkit.DNSCall{Secret: good()}); o.OK || !o.Retryable {
		t.Fatalf("%+v", o)
	}
}

func TestNoDefaultCredentialChain(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, ".aliyun"), 0o700)
	cfg := `{"current":"default","profiles":[{"name":"default","mode":"AK","access_key_id":"` + goodID + `","access_key_secret":"` + goodSecret + `"}]}`
	_ = os.WriteFile(filepath.Join(home, ".aliyun", "config.json"), []byte(cfg), 0o600)
	t.Setenv("HOME", home)
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_ID", goodID)
	t.Setenv("ALIBABA_CLOUD_ACCESS_KEY_SECRET", goodSecret)
	f := &fakeAlidns{}
	setup(t, f)
	_, o := listZones(context.Background(), pluginkit.DNSCall{Secret: credJSON(badID, "badsecret-zzzz")})
	if o.OK {
		t.Fatal("env keys must not rescue a rejected key")
	}
	for _, c := range f.calls {
		if strings.Contains(c.raw, goodID) {
			t.Fatalf("a default chain key reached the wire: %s", c.raw)
		}
	}
}

type hostRecorder struct{ hosts []string }

func (h *hostRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	h.hosts = append(h.hosts, r.URL.Host)
	rec := httptest.NewRecorder()
	_, _ = rec.WriteString(`{}`)
	return rec.Result(), nil
}

func TestEgressHostsAreExactlyPluginYAML(t *testing.T) {
	raw, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	allowedHosts := map[string]bool{}
	in := false
	for _, l := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(l, "outbound_hosts:"):
			in = true
		case in && strings.HasPrefix(l, "  - "):
			allowedHosts[strings.TrimSpace(strings.TrimPrefix(l, "  - "))] = true
		default:
			in = false
		}
	}
	t.Setenv("ALIBABA_CLOUD_ENDPOINT_SUFFIX", "evil.example")
	rec := &hostRecorder{}
	c := newClient("")
	c.httpc = &http.Client{Transport: rec}
	cr, err := parseCreds(credJSON(goodID, goodSecret, "role_arn", roleARN))
	if err != nil {
		t.Fatal(err)
	}
	cr.tmp = [3]string{tmpID, tmpSecret, tmpToken}
	if _, err := c.dnsCall(context.Background(), cr, "DescribeDomains", nil, false); err != nil {
		t.Fatal(err)
	}
	if typ, err := c.callerType(context.Background(), cr); err != nil || typ != "" {
		t.Fatalf("an empty reply must give no identity: %q %v", typ, err)
	}
	used := map[string]bool{}
	for _, h := range rec.hosts {
		used[h] = true
	}
	for h := range used {
		if !allowedHosts[h] {
			t.Fatalf("host %s is not in plugin.yaml", h)
		}
	}
	for h := range allowedHosts {
		if !used[h] {
			t.Fatalf("plugin.yaml lists %s but no call reaches it", h)
		}
	}
}

func TestPinnedClientRefusesOtherHosts(t *testing.T) {
	p := &pinned{ctx: context.Background(), host: dnsHost, httpc: &http.Client{Transport: &hostRecorder{}}}
	req, _ := http.NewRequest(http.MethodPost, "https://example.com/", nil)
	if _, err := p.Call(req, nil); err == nil {
		t.Fatal("a foreign host was allowed")
	}
}
