// Package dohubtest is a small stateful fake of the DigitalOcean API, so hub writes are proven with no real spend.
package dohubtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Fixed objects the fake serves.
const (
	DropletID   = "7"
	FirewallID  = "bb4b2611-3d72-467b-8602-280330ecd65c"
	Domain      = "example.test"
	RecordID    = "3"
	ActionID    = "42"
	dropletName = "web-1"
)

// Call is one request the fake received.
type Call struct {
	Method string
	Path   string
	Body   string
}

// Fake serves one droplet, one firewall and one domain with one record.
type Fake struct {
	srv   *httptest.Server
	token string

	mu       sync.Mutex
	calls    []Call
	tags     []string
	inbound  json.RawMessage
	outbound json.RawMessage
	records  map[string]json.RawMessage
	nextRec  int
}

// New starts the fake; every call needs the bearer token, and Close stops it.
func New(token string) *Fake {
	// ref: cc1151ee1f6c
	f := &Fake{
		token:    token,
		tags:     []string{"prod"},
		inbound:  json.RawMessage(`[{"protocol":"tcp","ports":"22","sources":{"addresses":["0.0.0.0/0"]}}]`),
		outbound: json.RawMessage(`[{"protocol":"tcp","ports":"0","destinations":{"addresses":["0.0.0.0/0"]}},{"protocol":"icmp","ports":"0","destinations":{"addresses":["0.0.0.0/0"]}}]`),
		records:  map[string]json.RawMessage{RecordID: json.RawMessage(`{"id":3,"type":"A","name":"www","data":"203.0.113.9","ttl":300}`)},
		nextRec:  100,
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// URL is the base URL to give the client.
func (f *Fake) URL() string { return f.srv.URL }

// Close stops the server.
func (f *Fake) Close() { f.srv.Close() }

// Calls returns every request received so far.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// Writes counts the requests that were not reads.
func (f *Fake) Writes() int {
	n := 0
	for _, c := range f.Calls() {
		if c.Method != http.MethodGet {
			n++
		}
	}
	return n
}

// Find returns the first call with this method and path, and whether there was one.
func (f *Fake) Find(method, path string) (Call, bool) {
	for _, c := range f.Calls() {
		if c.Method == method && c.Path == path {
			return c, true
		}
	}
	return Call{}, false
}

// DropletTags returns the tags the fake holds for the droplet.
func (f *Fake) DropletTags() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.tags)
}

// RecordCount returns how many records the domain holds.
func (f *Fake) RecordCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.records)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, Call{Method: r.Method, Path: r.URL.Path, Body: string(raw)})
	switch p := r.URL.Path; {
	case p == "/v2/droplets/"+DropletID && r.Method == http.MethodGet:
		tags, _ := json.Marshal(f.tags)
		_, _ = fmt.Fprintf(w, `{"droplet":{"id":%s,"name":%q,"status":"active","size_slug":"s-1vcpu-1gb","region":{"slug":"nyc3"},"tags":%s}}`, DropletID, dropletName, tags)
	case p == "/v2/droplets/"+DropletID+"/actions" && r.Method == http.MethodPost:
		var body struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"action":{"id":%s,"type":%q,"status":"in-progress","started_at":"2026-01-01T00:00:00Z","completed_at":null,"resource_id":%s,"resource_type":"droplet"}}`, ActionID, body.Type, DropletID)
	case p == "/v2/actions/"+ActionID && r.Method == http.MethodGet:
		_, _ = fmt.Fprintf(w, `{"action":{"id":%s,"type":"reboot","status":"completed","started_at":"2026-01-01T00:00:00Z","completed_at":"2026-01-01T00:00:09Z","resource_id":%s,"resource_type":"droplet"}}`, ActionID, DropletID)
	case p == "/v2/tags" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprint(w, `{"tag":{}}`)
	case strings.HasPrefix(p, "/v2/tags/") && strings.HasSuffix(p, "/resources"):
		f.tagResource(w, r.Method, strings.TrimSuffix(strings.TrimPrefix(p, "/v2/tags/"), "/resources"))
	case p == "/v2/firewalls" && r.Method == http.MethodGet:
		_, _ = fmt.Fprintf(w, `{"firewalls":[{"id":%q,"name":"edge","status":"succeeded","inbound_rules":[],"outbound_rules":[],"droplet_ids":[],"tags":["prod"]}],"links":{},"meta":{"total":1}}`, FirewallID)
	case p == "/v2/firewalls/"+FirewallID:
		f.firewall(w, r.Method, raw)
	case strings.HasPrefix(p, "/v2/domains/"+Domain+"/records"):
		f.record(w, r.Method, strings.Trim(strings.TrimPrefix(p, "/v2/domains/"+Domain+"/records"), "/"), raw)
	default:
		http.NotFound(w, r)
	}
}

func (f *Fake) tagResource(w http.ResponseWriter, method, tag string) {
	switch method {
	case http.MethodPost:
		if !slices.Contains(f.tags, tag) {
			f.tags = append(f.tags, tag)
		}
	case http.MethodDelete:
		f.tags = slices.DeleteFunc(f.tags, func(t string) bool { return t == tag })
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) firewall(w http.ResponseWriter, method string, raw []byte) {
	if method == http.MethodPut {
		var body struct {
			In  json.RawMessage `json:"inbound_rules"`
			Out json.RawMessage `json:"outbound_rules"`
		}
		_ = json.Unmarshal(raw, &body)
		f.inbound, f.outbound = body.In, body.Out
	}
	_, _ = fmt.Fprintf(w, `{"firewall":{"id":%q,"name":"fw","droplet_ids":[7],"tags":["edge"],"inbound_rules":%s,"outbound_rules":%s}}`, FirewallID, f.inbound, f.outbound)
}

func (f *Fake) record(w http.ResponseWriter, method, id string, raw []byte) {
	stamp := func(id string) json.RawMessage {
		var m map[string]json.RawMessage
		_ = json.Unmarshal(raw, &m)
		n, _ := strconv.Atoi(id)
		m["id"] = json.RawMessage(strconv.Itoa(n))
		out, _ := json.Marshal(m)
		return out
	}
	switch {
	case method == http.MethodPost && id == "":
		f.nextRec++
		id = strconv.Itoa(f.nextRec)
		f.records[id] = stamp(id)
		w.WriteHeader(http.StatusCreated)
	case f.records[id] == nil:
		http.Error(w, `{"id":"not_found","message":"The resource you requested could not be found."}`, http.StatusNotFound)
		return
	case method == http.MethodDelete:
		delete(f.records, id)
		w.WriteHeader(http.StatusNoContent)
		return
	case method == http.MethodPut:
		f.records[id] = stamp(id)
	}
	_, _ = fmt.Fprintf(w, `{"domain_record":%s}`, f.records[id])
}
