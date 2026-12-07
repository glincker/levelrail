package hostingerfake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server is the fake API. Fields are read and written under Mu by tests.
type Server struct {
	*httptest.Server
	Mu        sync.Mutex
	Token     string
	VMs       []VM
	Firewalls []Firewall
	// Calls records "METHOD path" for every request.
	Calls []string
	// RateLimitNext makes the next request answer 429 with RetryAfter.
	RateLimitNext int
	RetryAfter    string
	// ActionPolls is how many GETs an action answers "started" before "success".
	ActionPolls int
	// ActionFinal is the state an action ends in; empty means success.
	ActionFinal string
	actionHits  map[int64]int
	nextRule    int64
}

// New starts a fake with the default fixtures and token "tok-fake".
func New() *Server {
	s := &Server{Token: "tok-fake", VMs: DefaultVMs(), Firewalls: DefaultFirewalls(), actionHits: map[int64]int{}, nextRule: 100}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	write(w, status, map[string]string{"message": msg, "correlation_id": "corr-fake"})
}

func addrs(in []string) []map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(in))
	for i, a := range in {
		out = append(out, map[string]any{"id": i + 1, "address": a, "ptr": ""})
	}
	return out
}

func vmDoc(v VM) map[string]any {
	lock := "unlocked"
	if v.Locked {
		lock = "locked"
	}
	d := map[string]any{
		"id": v.ID, "firewall_group_id": v.FirewallID, "data_center_id": v.DataCenterID, "plan": v.Plan, "hostname": v.Hostname,
		"state": v.State, "actions_lock": lock, "cpus": v.CPUs, "memory": v.MemoryMB, "disk": v.DiskMB,
		"ipv4": addrs(v.IPv4), "ipv6": addrs(v.IPv6), "created_at": "2026-01-02T03:04:05Z",
	}
	if v.Template != "" {
		d["template"] = map[string]any{"id": 1, "name": v.Template}
	}
	return d
}

func (s *Server) vm(id string) *VM {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	for i := range s.VMs {
		if s.VMs[i].ID == n {
			return &s.VMs[i]
		}
	}
	return nil
}

func (s *Server) fw(id string) *Firewall {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil
	}
	for i := range s.Firewalls {
		if s.Firewalls[i].ID == n {
			return &s.Firewalls[i]
		}
	}
	return nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	s.Calls = append(s.Calls, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer "+s.Token {
		fail(w, http.StatusUnauthorized, "Unauthenticated.")
		return
	}
	if s.RateLimitNext > 0 {
		s.RateLimitNext--
		w.Header().Set("Retry-After", s.RetryAfter)
		fail(w, http.StatusTooManyRequests, "slow down")
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/vps/v1"), "/"), "/")
	switch parts[0] {
	case "data-centers":
		write(w, 200, []map[string]any{{"id": 9, "name": "dc", "location": "nl", "city": "Amsterdam", "continent": "Europe"}})
	case "virtual-machines":
		s.serveVM(w, r, parts[1:])
	case "firewall":
		s.serveFirewall(w, r, parts[1:])
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) serveVM(w http.ResponseWriter, r *http.Request, p []string) {
	if len(p) == 0 {
		docs := []map[string]any{}
		for _, v := range s.VMs {
			docs = append(docs, vmDoc(v))
		}
		write(w, 200, docs)
		return
	}
	v := s.vm(p[0])
	if v == nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	if len(p) == 1 {
		write(w, 200, vmDoc(*v))
		return
	}
	switch p[1] {
	case "start", "stop", "restart":
		if v.Locked {
			fail(w, http.StatusConflict, "locked")
			return
		}
		s.actionHits[v.ID] = 0
		write(w, 200, s.action(v, p[1]))
	case "actions":
		s.serveActions(w, v, p[2:])
	case "ssh-keys":
		s.serveKeys(w, r, v)
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) action(v *VM, name string) map[string]any {
	state := "created"
	if s.ActionPolls == 0 {
		state = s.final()
		s.apply(v, name, state)
	}
	return map[string]any{"id": 5000 + v.ID, "name": name, "state": state, "created_at": time.Now().UTC().Format(time.RFC3339)}
}

func (s *Server) final() string {
	if s.ActionFinal == "" {
		return "success"
	}
	return s.ActionFinal
}

func (s *Server) apply(v *VM, name, state string) {
	if state != "success" {
		return
	}
	switch name {
	case "start", "restart":
		v.State = "running"
	case "stop":
		v.State = "stopped"
	}
}

func (s *Server) serveActions(w http.ResponseWriter, v *VM, p []string) {
	if len(p) == 0 {
		write(w, 200, map[string]any{"data": []map[string]any{
			{"id": 1, "name": "start", "state": "success", "created_at": "2026-01-01T00:00:00Z"},
			{"id": 2, "name": "stop", "state": "success", "created_at": "2026-06-01T00:00:00Z"},
		}, "meta": map[string]any{}})
		return
	}
	s.actionHits[v.ID]++
	state := "started"
	if s.actionHits[v.ID] > s.ActionPolls {
		state = s.final()
		s.apply(v, "start", state)
	}
	write(w, 200, map[string]any{"id": 5000 + v.ID, "name": "action", "state": state, "created_at": "2026-01-01T00:00:00Z"})
}

func (s *Server) serveKeys(w http.ResponseWriter, r *http.Request, v *VM) {
	var body struct {
		Keys []string `json:"keys"`
	}
	if r.Method != http.MethodGet {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	switch r.Method {
	case http.MethodGet:
		out := []map[string]any{}
		for _, k := range v.Keys {
			f := strings.Fields(k)
			name := ""
			if len(f) > 2 {
				name = f[2]
			}
			out = append(out, map[string]any{"key": k, "type": f[0], "data": f[1], "name": name})
		}
		write(w, 200, out)
	case http.MethodPost:
		v.Keys = append(v.Keys, body.Keys...)
		write(w, 200, map[string]any{"message": "ok"})
	case http.MethodDelete:
		kept := v.Keys[:0]
		for _, k := range v.Keys {
			drop := false
			for _, d := range body.Keys {
				drop = drop || d == k
			}
			if !drop {
				kept = append(kept, k)
			}
		}
		v.Keys = kept
		write(w, 200, map[string]any{"message": "ok"})
	}
}

func (s *Server) serveFirewall(w http.ResponseWriter, r *http.Request, p []string) {
	if len(p) == 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	f := s.fw(p[0])
	if f == nil {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	switch {
	case len(p) == 1:
		rules := []map[string]any{}
		for _, ru := range f.Rules {
			rules = append(rules, map[string]any{"id": ru.ID, "action": "accept", "protocol": ru.Protocol, "port": ru.Port, "source": ru.Source, "source_detail": ru.SourceDetail})
		}
		write(w, 200, map[string]any{"id": f.ID, "name": f.Name, "is_synced": f.Synced, "rules": rules})
	case p[1] == "sync":
		f.Synced = true
		write(w, 200, map[string]any{"message": "ok"})
	case p[1] == "rules" && r.Method == http.MethodPost:
		var b struct{ Protocol, Port, Source, SourceDetail string }
		var raw map[string]string
		_ = json.NewDecoder(r.Body).Decode(&raw)
		b.Protocol, b.Port, b.Source, b.SourceDetail = raw["protocol"], raw["port"], raw["source"], raw["source_detail"]
		s.nextRule++
		f.Rules = append(f.Rules, Rule{ID: s.nextRule, Protocol: b.Protocol, Port: b.Port, Source: b.Source, SourceDetail: b.SourceDetail})
		f.Synced = false
		write(w, 200, map[string]any{"id": s.nextRule})
	case p[1] == "rules" && r.Method == http.MethodDelete && len(p) == 3:
		kept := f.Rules[:0]
		for _, ru := range f.Rules {
			if strconv.FormatInt(ru.ID, 10) != p[2] {
				kept = append(kept, ru)
			}
		}
		f.Rules = kept
		f.Synced = false
		write(w, 200, map[string]any{"message": "ok"})
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}
