// Command alidns manages DNS records in Alibaba Cloud DNS for the control plane.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	pluginVersion = "0.1.0"
	maxPages      = 40
	domainPage    = 100
	recordPage    = 500
	maxTTL        = 86400
	// defaultMinTTL is the free tier floor. Paid plans allow less: set ALIDNS_MIN_TTL on the plugin.
	defaultMinTTL = 600
	rootKeyDetail = "this is a main account key: create a RAM user with the Alidns policy and use its access key"
	defaultLine   = "default"
)

var (
	cl     = newClient(defaultBase)
	minTTL = envMinTTL()
	// additive types hold several values at one name, so a new value never replaces another.
	additive = map[string]bool{"TXT": true, "MX": true, "NS": true, "CAA": true, "SRV": true}
	allowed  = map[string]bool{"A": true, "AAAA": true, "CNAME": true, "TXT": true, "MX": true, "SRV": true, "CAA": true, "NS": true}
)

func envMinTTL() int {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("ALIDNS_MIN_TTL"))); err == nil && n > 0 && n <= maxTTL {
		return n
	}
	return defaultMinTTL
}

type dnsRec struct {
	RecordID string `json:"RecordId"`
	RR       string `json:"RR"`
	Type     string `json:"Type"`
	Value    string `json:"Value"`
	TTL      int64  `json:"TTL"`
	Priority int64  `json:"Priority"`
	Line     string `json:"Line"`
}

func newPlugin() pluginkit.Plugin {
	return pluginkit.Plugin{
		Name: pluginName, Version: pluginVersion,
		ConfigSchema: `{"type":"object","additionalProperties":false}`,
		DNS: &pluginkit.DNSProvider{
			ListZones: listZones, ListRecords: listRecords, Upsert: upsert, Delete: remove, Verify: verify,
		},
	}
}

func outcome(err error) pluginkit.DNSOutcome {
	var ae *apiError
	if errors.As(err, &ae) {
		return pluginkit.DNSOutcome{Detail: ae.detail, Retryable: ae.retryable}
	}
	return pluginkit.DNSOutcome{Detail: "the request failed"}
}

func fail(detail string) pluginkit.DNSOutcome { return pluginkit.DNSOutcome{Detail: detail} }

// session parses the credential and refuses a main account key before any DNS call.
func session(ctx context.Context, secret string) (*creds, *pluginkit.DNSOutcome) {
	if strings.TrimSpace(secret) == "" {
		o := fail("an Alibaba Cloud RAM user access key is required")
		return nil, &o
	}
	c, err := parseCreds(secret)
	if err != nil {
		o := fail(err.Error())
		return nil, &o
	}
	typ, err := cl.callerType(ctx, c)
	if err != nil {
		o := outcome(err)
		return nil, &o
	}
	switch typ {
	case "RAMUser", "AssumedRoleUser":
		return c, nil
	case "Account":
		o := fail(rootKeyDetail)
		return nil, &o
	}
	o := fail("the access key identity type is not one this plugin accepts")
	return nil, &o
}

func zoneName(z string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(z)), ".") }

// rrOf turns a record name into the Alidns RR: "@" for the apex, "*" kept for wildcards.
func rrOf(name, zone string) string {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	switch {
	case name == "" || name == "@" || name == zone:
		return "@"
	case strings.HasSuffix(name, "."+zone):
		return strings.TrimSuffix(name, "."+zone)
	}
	return name
}

func sameValue(a, b string) bool {
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

// wire is a record in Alidns terms: MX and SRV carry their priority apart from the value.
type wire struct {
	rr, typ, value string
	prio           int64
	hasPrio        bool
	ttl            int
}

// toWire validates a contract record and maps it to the Alidns shape.
func toWire(r *pluginpb.DnsRecord, zone string) (wire, error) {
	if r == nil || r.GetType() == "" || strings.TrimSpace(r.GetValue()) == "" {
		return wire{}, errors.New("a record with a type and a value is required")
	}
	if r.GetProxied() {
		return wire{}, errors.New("this DNS service has no proxied or CDN mode: send proxied false")
	}
	typ := strings.ToUpper(strings.TrimSpace(r.GetType()))
	if !allowed[typ] {
		return wire{}, fmt.Errorf("record type %s is not supported, use A, AAAA, CNAME, TXT, MX, SRV, CAA or NS", typ)
	}
	ttl := int(r.GetTtlSeconds())
	switch {
	case ttl == 0:
		ttl = minTTL
	case ttl < minTTL:
		return wire{}, fmt.Errorf("ttl %d is below the Alibaba Cloud DNS minimum of %d seconds: use %d or more", ttl, minTTL, minTTL)
	case ttl > maxTTL:
		return wire{}, fmt.Errorf("ttl %d is above the maximum of %d seconds", ttl, maxTTL)
	}
	w := wire{rr: rrOf(r.GetName(), zone), typ: typ, value: strings.TrimSpace(r.GetValue()), ttl: ttl}
	if w.rr == "" || strings.ContainsAny(w.rr, " \t\r\n") {
		return wire{}, errors.New("the record name is not valid")
	}
	switch typ {
	case "TXT":
		// Alidns stores the raw text, so one pair of surrounding quotes is dropped.
		if n := len(w.value); n >= 2 && w.value[0] == '"' && w.value[n-1] == '"' {
			w.value = w.value[1 : n-1]
		}
	case "MX", "SRV":
		head, rest, ok := strings.Cut(w.value, " ")
		p, err := strconv.ParseInt(head, 10, 32)
		if !ok || err != nil || p < 0 || strings.TrimSpace(rest) == "" {
			return wire{}, fmt.Errorf("a %s value must start with its priority, such as %q", typ, map[string]string{"MX": "10 mail.example.com", "SRV": "10 5 5060 sip.example.com"}[typ])
		}
		w.prio, w.hasPrio, w.value = p, true, strings.TrimSpace(rest)
	}
	return w, nil
}

// fromRec is the contract view of an Alidns record.
func fromRec(x dnsRec) *pluginpb.DnsRecord {
	v := x.Value
	if x.Type == "MX" || x.Type == "SRV" {
		v = strconv.FormatInt(x.Priority, 10) + " " + x.Value
	}
	return &pluginpb.DnsRecord{Name: x.RR, Type: x.Type, Value: v, TtlSeconds: uint32(max(min(x.TTL, maxTTL), 0))} //nolint:gosec // TTL is clamped
}

func listZones(ctx context.Context, c pluginkit.DNSCall) ([]string, pluginkit.DNSOutcome) {
	cr, o := session(ctx, c.Secret)
	if o != nil {
		return nil, *o
	}
	var names []string
	for page := 1; page <= maxPages; page++ {
		r, err := cl.dnsCall(ctx, cr, "DescribeDomains", url.Values{"PageNumber": {strconv.Itoa(page)}, "PageSize": {strconv.Itoa(domainPage)}}, true)
		if err != nil {
			return nil, outcome(err)
		}
		if !okCode(r.code) {
			return nil, outcome(failReply(cr, r))
		}
		var body struct {
			TotalCount int64 `json:"TotalCount"`
			Domains    struct {
				Domain []struct {
					DomainName string `json:"DomainName"`
				} `json:"Domain"`
			} `json:"Domains"`
		}
		if err := decode(r, &body); err != nil {
			return nil, outcome(err)
		}
		for _, d := range body.Domains.Domain {
			names = append(names, strings.ToLower(d.DomainName)+".")
		}
		if len(body.Domains.Domain) == 0 || int64(len(names)) >= body.TotalCount {
			break
		}
	}
	return names, pluginkit.DNSOutcome{OK: true}
}

// records lists the default line records of a zone, narrowed by RR and type when given.
func records(ctx context.Context, cr *creds, zone, rr, typ string) ([]dnsRec, error) {
	var out []dnsRec
	seen := int64(0)
	for page := 1; page <= maxPages; page++ {
		q := url.Values{"DomainName": {zone}, "PageNumber": {strconv.Itoa(page)}, "PageSize": {strconv.Itoa(recordPage)}}
		if rr != "" {
			q.Set("RRKeyWord", rr)
			q.Set("SearchMode", "EXACT")
		}
		if typ != "" {
			q.Set("TypeKeyWord", typ)
		}
		r, err := cl.dnsCall(ctx, cr, "DescribeDomainRecords", q, true)
		if err != nil {
			return nil, err
		}
		if zoneMissing(r) {
			return nil, &apiError{detail: "zone " + zone + " was not found for this access key"}
		}
		if !okCode(r.code) {
			return nil, failReply(cr, r)
		}
		var body struct {
			TotalCount    int64 `json:"TotalCount"`
			DomainRecords struct {
				Record []dnsRec `json:"Record"`
			} `json:"DomainRecords"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		for _, x := range body.DomainRecords.Record {
			if x.Line == "" || x.Line == defaultLine {
				out = append(out, x)
			}
		}
		got := len(body.DomainRecords.Record)
		seen += int64(got)
		if got == 0 || seen >= body.TotalCount {
			break
		}
	}
	return out, nil
}

func decode(r reply, into any) error {
	if err := json.Unmarshal(r.body, into); err != nil {
		return &apiError{detail: "unexpected response from Alibaba Cloud"}
	}
	return nil
}

func listRecords(ctx context.Context, c pluginkit.DNSCall) ([]*pluginpb.DnsRecord, pluginkit.DNSOutcome) {
	cr, o := session(ctx, c.Secret)
	if o != nil {
		return nil, *o
	}
	rs, err := records(ctx, cr, zoneName(c.Zone), "", "")
	if err != nil {
		return nil, outcome(err)
	}
	out := make([]*pluginpb.DnsRecord, 0, len(rs))
	for _, x := range rs {
		out = append(out, fromRec(x))
	}
	return out, pluginkit.DNSOutcome{OK: true}
}

// find lists the default line records at the wire's name and type.
func find(ctx context.Context, cr *creds, zone string, w wire) ([]dnsRec, error) {
	rs, err := records(ctx, cr, zone, w.rr, w.typ)
	if err != nil {
		return nil, err
	}
	var out []dnsRec
	for _, x := range rs {
		if strings.EqualFold(x.RR, w.rr) && x.Type == w.typ {
			out = append(out, x)
		}
	}
	return out, nil
}

func (w wire) matches(x dnsRec) bool {
	return sameValue(x.Value, w.value) && (!w.hasPrio || x.Priority == w.prio)
}

func (w wire) params() url.Values {
	q := url.Values{"RR": {w.rr}, "Type": {w.typ}, "Value": {w.value}, "TTL": {strconv.Itoa(w.ttl)}}
	if w.hasPrio {
		q.Set("Priority", strconv.FormatInt(w.prio, 10))
	}
	return q
}

// prepare validates the call and opens the session.
func prepare(ctx context.Context, c pluginkit.DNSCall) (*creds, string, wire, *pluginkit.DNSOutcome) {
	zone := zoneName(c.Zone)
	if zone == "" {
		o := fail("a zone is required")
		return nil, "", wire{}, &o
	}
	w, err := toWire(c.Record, zone)
	if err != nil {
		o := fail(err.Error())
		return nil, "", wire{}, &o
	}
	cr, o := session(ctx, c.Secret)
	if o != nil {
		return nil, "", wire{}, o
	}
	return cr, zone, w, nil
}

func upsert(ctx context.Context, c pluginkit.DNSCall) pluginkit.DNSOutcome {
	cr, zone, w, o := prepare(ctx, c)
	if o != nil {
		return *o
	}
	cur, err := find(ctx, cr, zone, w)
	if err != nil {
		return outcome(err)
	}
	for _, x := range cur {
		if w.matches(x) {
			if x.TTL == int64(w.ttl) {
				return pluginkit.DNSOutcome{OK: true, Detail: "record already present"}
			}
			return write(ctx, cr, zone, w, "UpdateDomainRecord", x.RecordID)
		}
	}
	// Single value types replace the first record at the name, multi value types add a record.
	if !additive[w.typ] && len(cur) > 0 {
		return write(ctx, cr, zone, w, "UpdateDomainRecord", cur[0].RecordID)
	}
	return write(ctx, cr, zone, w, "AddDomainRecord", "")
}

// write sends one add or update. It is never retried: a duplicate answer is resolved by a read.
func write(ctx context.Context, cr *creds, zone string, w wire, action, id string) pluginkit.DNSOutcome {
	q := w.params()
	if id != "" {
		q.Set("RecordId", id)
	} else {
		q.Set("DomainName", zone)
	}
	r, err := cl.dnsCall(ctx, cr, action, q, false)
	if err != nil {
		return outcome(err)
	}
	switch {
	case okCode(r.code):
		return pluginkit.DNSOutcome{OK: true, Detail: "record saved"}
	case isDuplicate(r):
		cur, err := find(ctx, cr, zone, w)
		if err != nil {
			return outcome(err)
		}
		for _, x := range cur {
			if w.matches(x) {
				return pluginkit.DNSOutcome{OK: true, Detail: "record already present"}
			}
		}
		return fail("Alibaba Cloud DNS reports a duplicate record but none matches this value")
	case zoneMissing(r):
		return fail("zone " + zone + " was not found for this access key")
	}
	return outcome(failReply(cr, r))
}

func remove(ctx context.Context, c pluginkit.DNSCall) pluginkit.DNSOutcome {
	cr, zone, w, o := prepare(ctx, c)
	if o != nil {
		return *o
	}
	cur, err := find(ctx, cr, zone, w)
	if err != nil {
		return outcome(err)
	}
	// Only a record whose name, type and value all match is deleted.
	for _, x := range cur {
		if !w.matches(x) {
			continue
		}
		r, err := cl.dnsCall(ctx, cr, "DeleteDomainRecord", url.Values{"RecordId": {x.RecordID}}, false)
		if err != nil {
			return outcome(err)
		}
		if !okCode(r.code) && !recordGone(r) {
			return outcome(failReply(cr, r))
		}
	}
	return pluginkit.DNSOutcome{OK: true, Detail: "record removed"}
}

func verify(ctx context.Context, c pluginkit.DNSCall) (bool, pluginkit.DNSOutcome) {
	cr, zone, w, o := prepare(ctx, c)
	if o != nil {
		return false, *o
	}
	cur, err := find(ctx, cr, zone, w)
	if err != nil {
		return false, outcome(err)
	}
	for _, x := range cur {
		if w.matches(x) {
			return true, pluginkit.DNSOutcome{OK: true, Detail: "record is live"}
		}
	}
	return false, pluginkit.DNSOutcome{OK: true, Detail: "record was not found after the write"}
}

func main() {
	// The SDK prints full requests when DEBUG names it, so the switch is cleared before any call.
	_ = os.Unsetenv("DEBUG")
	pluginkit.Main(newPlugin())
}
