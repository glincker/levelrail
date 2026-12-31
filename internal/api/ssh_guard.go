package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sshguard"
	"github.com/glincker/levelrail/internal/store"
)

// sshGuardMemory is how long a dashboard address stays protected.
const sshGuardMemory = 24 * time.Hour

// sshGuardPeerTTL is how long resolved node addresses are reused.
const sshGuardPeerTTL = 30 * time.Second

// sshGuardResolveTimeout bounds the lookup of one node hostname.
const sshGuardResolveTimeout = 2 * time.Second

// sshGuardWriteKey marks a context allowed to write the guard's list settings.
type sshGuardWriteKey struct{}

var errSSHGuardManaged = errors.New("change this through the node's SSH guard (dashboard, levelrail-cli nodes ssh-guard or /api/v1/nodes/{id}/ssh-guard)")

func isSSHGuardListKey(key string) bool {
	// ref: 48a3994e3a71
	return key == runtimesettings.KeySSHGuardNodes || key == runtimesettings.KeySSHGuardAllow
}

// sshGuardSettingGuard keeps the node list and allowlist behind the routes that check node abilities.
func sshGuardSettingGuard(ctx context.Context, key string) error {
	if !isSSHGuardListKey(key) || ctx.Value(sshGuardWriteKey{}) != nil {
		return nil
	}
	return errSSHGuardManaged
}

// sshGuardCallTimeout bounds one operation on a node.
const sshGuardCallTimeout = 20 * time.Second

type sshGuardRunner interface {
	SSHGuard(ctx context.Context, req sshguard.Request) (sshguard.Response, error)
}

// sshGuardState is in memory only; blocks themselves live in the node's firewall.
type sshGuardState struct {
	// settings guards read-modify-write of the two list settings.
	settings sync.Mutex
	mu       sync.Mutex
	nodes    map[string]*sync.Mutex
	// peersMu is held during lookups, apart from mu and the node locks.
	peersMu sync.Mutex
	peers   []string
	peersAt time.Time
	// sessions holds, per node, the addresses root admins changed the guard from.
	sessions map[string]map[string]time.Time
	// local replaces the control plane host's executor in tests.
	local func(context.Context, sshguard.Request) (sshguard.Response, error)
}

type sshGuardResource struct {
	NodeID        string           `json:"node_id"`
	Enabled       bool             `json:"enabled"`
	Supported     bool             `json:"supported"`
	Reason        string           `json:"reason,omitempty"`
	Blocks        []sshguard.Block `json:"blocks"`
	Allowlist     []string         `json:"allowlist"`
	MaxFailures   int              `json:"max_failures"`
	WindowSeconds int64            `json:"window_seconds"`
	BlockSeconds  int64            `json:"block_seconds"`
	MaxBlocks     int              `json:"max_blocks"`
}

type sshGuardSetRequest struct {
	Enabled bool `json:"enabled"`
}

type sshGuardUnblockRequest struct {
	IP  string `json:"ip,omitempty"`
	All bool   `json:"all,omitempty"`
}

type sshGuardCIDRRequest struct {
	CIDR string `json:"cidr"`
}

func (s *sshGuardState) nodeLock(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nodes == nil {
		s.nodes = map[string]*sync.Mutex{}
	}
	if s.nodes[id] == nil {
		s.nodes[id] = &sync.Mutex{}
	}
	return s.nodes[id]
}

// sshGuardNode resolves the path's node, using one id for the control plane host.
func (rt *Router) sshGuardNode(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if rt.isLocalGuardNode(id) {
		return NodeGuardrailLocalID, true
	}
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return "", false
	} else if err != nil {
		rt.internalError(w, "api: ssh guard: load node failed", err, slog.String("node_id", id))
		return "", false
	}
	return id, true
}

// rememberSSHGuardSession protects the caller's address on this node. Only the
// root-gated write routes call it.
func (rt *Router) rememberSSHGuardSession(r *http.Request, id string) {
	a, err := netip.ParseAddr(clientIP(r))
	if err != nil {
		return
	}
	s := &rt.sshGuard
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions == nil {
		s.sessions = map[string]map[string]time.Time{}
	}
	if s.sessions[id] == nil {
		s.sessions[id] = map[string]time.Time{}
	}
	s.sessions[id][a.String()] = time.Now()
}

// sshGuardPeers returns the node addresses. Callers warm it before taking a node lock.
func (rt *Router) sshGuardPeers(ctx context.Context) ([]string, error) {
	s := &rt.sshGuard
	s.peersMu.Lock()
	defer s.peersMu.Unlock()
	if !s.peersAt.IsZero() && time.Since(s.peersAt) < sshGuardPeerTTL {
		return s.peers, nil
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, n := range nodes {
		hosts = append(hosts, n.Address, n.MeshAddress)
	}
	s.peers, s.peersAt = rt.sshGuardNodeHosts(ctx, hosts), time.Now()
	return s.peers, nil
}

// sshGuardNodeHosts returns every node address, resolving hostnames.
func (rt *Router) sshGuardNodeHosts(ctx context.Context, hosts []string) []string {
	var out []string
	for _, h := range hosts {
		if v, _, err := net.SplitHostPort(h); err == nil {
			h = v
		}
		if _, err := sshguard.ParsePrefix(h); err == nil || h == "" {
			out = append(out, h)
			continue
		}
		lctx, cancel := context.WithTimeout(ctx, sshGuardResolveTimeout)
		ips, err := net.DefaultResolver.LookupHost(lctx, h)
		cancel()
		if err != nil {
			rt.logger.Warn("api: ssh guard: resolve node address failed", slog.String("host", h), slog.String("error", err.Error()))
			continue
		}
		out = append(out, ips...)
	}
	return out
}

func (rt *Router) sshGuardEnabled(ctx context.Context, id string) bool {
	return slices.Contains(rt.runtimeSettings.List(ctx, runtimesettings.KeySSHGuardNodes), id)
}

func (rt *Router) sshGuardAllowlist(ctx context.Context, id string) []string {
	out := []string{}
	for _, e := range rt.runtimeSettings.List(ctx, runtimesettings.KeySSHGuardAllow) {
		if v, ok := strings.CutPrefix(e, id+"="); ok {
			out = append(out, v)
		}
	}
	return out
}

// sshGuardRequest builds the policy for one node, adding every address that must never be blocked.
func (rt *Router) sshGuardRequest(ctx context.Context, id, op string) sshguard.Request {
	rs := rt.runtimeSettings
	req := sshguard.Request{
		Op:            op,
		MaxFailures:   rs.Int(ctx, runtimesettings.KeySSHGuardMaxFailures),
		WindowSeconds: int64(rs.Duration(ctx, runtimesettings.KeySSHGuardWindow).Seconds()),
		BlockSeconds:  int64(rs.Duration(ctx, runtimesettings.KeySSHGuardBlockDuration).Seconds()),
		MaxBlocks:     rs.Int(ctx, runtimesettings.KeySSHGuardMaxBlocks),
		Allow:         rt.sshGuardAllowlist(ctx, id),
	}
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				req.Allow = append(req.Allow, n.IP.String())
			}
		}
	}
	peers, err := rt.sshGuardPeers(ctx)
	if err != nil {
		rt.logger.Warn("api: ssh guard: list nodes failed", slog.String("error", err.Error()))
		// Without the peer list a tick could block a peer, so only read.
		if op == sshguard.OpTick {
			req.Op = sshguard.OpStatus
		}
	}
	req.Allow = append(req.Allow, peers...)
	s := &rt.sshGuard
	s.mu.Lock()
	defer s.mu.Unlock()
	for ip, at := range s.sessions[id] {
		if time.Since(at) > sshGuardMemory {
			delete(s.sessions[id], ip)
			continue
		}
		req.Allow = append(req.Allow, ip)
	}
	return req
}

// callSSHGuard runs req on the node. An agent that cannot do it reads as unsupported.
func (rt *Router) callSSHGuard(ctx context.Context, id string, req sshguard.Request) (sshguard.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, sshGuardCallTimeout)
	defer cancel()
	if rt.isLocalGuardNode(id) {
		if rt.sshGuard.local != nil {
			return rt.sshGuard.local(ctx, req)
		}
		d := sshguard.SystemDeps()
		d.Judge = func(f sshguard.Facts) sshguard.Verdict {
			return sshguard.Verdict(core.JudgeSSHGuard(core.SSHGuardFacts(f)))
		}
		return sshguard.Handle(ctx, d, req)
	}
	runtime, err := rt.execRuntimeFor(id)
	if err != nil {
		return sshguard.Response{}, err
	}
	node, ok := runtime.(sshGuardRunner)
	if !ok {
		return sshguard.Response{Reason: "this node's agent does not support SSH guard"}, nil
	}
	res, err := node.SSHGuard(ctx, req)
	if errors.Is(err, agent.ErrAgentLacksCapability) {
		return sshguard.Response{Reason: "update this node's agent to use SSH guard"}, nil
	}
	return res, err
}

func (rt *Router) sshGuardStatus(ctx context.Context, id string) sshGuardResource {
	req := rt.sshGuardRequest(ctx, id, sshguard.OpStatus)
	res, err := rt.callSSHGuard(ctx, id, req)
	if err != nil {
		rt.logger.Warn("api: ssh guard status failed", slog.String("node_id", id), slog.String("error", err.Error()))
		res = sshguard.Response{Reason: "the node could not be reached"}
	}
	if res.Blocks == nil {
		res.Blocks = []sshguard.Block{}
	}
	return sshGuardResource{
		NodeID: id, Enabled: rt.sshGuardEnabled(ctx, id), Supported: res.Supported, Reason: res.Reason,
		Blocks: res.Blocks, Allowlist: rt.sshGuardAllowlist(ctx, id), MaxFailures: req.MaxFailures,
		WindowSeconds: req.WindowSeconds, BlockSeconds: req.BlockSeconds, MaxBlocks: req.MaxBlocks,
	}
}

// editSSHGuardList adds or removes one entry of a list setting.
func (rt *Router) editSSHGuardList(ctx context.Context, key, entry string, add bool, actor string) error {
	rt.sshGuard.settings.Lock()
	defer rt.sshGuard.settings.Unlock()
	list := slices.DeleteFunc(slices.Clone(rt.runtimeSettings.List(ctx, key)), func(e string) bool { return e == entry })
	if add {
		list = append(list, entry)
	}
	if list == nil {
		list = []string{}
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = rt.runtimeSettings.Set(context.WithValue(ctx, sshGuardWriteKey{}, true), key, raw, actor)
	return err
}

func (rt *Router) saveSSHGuardAudit(ctx context.Context, e store.AuditEntry, detail map[string]string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: ssh guard audit id failed", slog.String("error", err.Error()))
		return
	}
	body, _ := json.Marshal(detail)
	e.ID, e.Ability, e.Detail = id, AbilityRoot, string(body)
	if e.StatusCode == 0 {
		e.StatusCode = http.StatusOK
	}
	e.CreatedAt = store.FormatAuditTime(time.Now())
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(ctx), e); err != nil {
		rt.logger.Warn("api: save ssh guard audit entry failed", slog.String("error", err.Error()))
		return
	}
	rt.emitAuditEvent(e)
}

func (rt *Router) auditSSHGuard(r *http.Request, action string, detail map[string]string) {
	rt.auditSSHGuardStatus(r, action, http.StatusOK, detail)
}

func (rt *Router) auditSSHGuardStatus(r *http.Request, action string, status int, detail map[string]string) {
	actorType, actorID, actorName, _ := rt.currentActor(r)
	rt.saveSSHGuardAudit(r.Context(), store.AuditEntry{
		ActorType: actorType, ActorID: actorID, ActorName: actorName, Action: action, StatusCode: status,
		Method: r.Method, Path: r.URL.Path, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.UserAgent()),
	}, detail)
}

// handleGetSSHGuard reports a node's SSH guard switch, active blocks and allowlist.
func (rt *Router) handleGetSSHGuard(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.sshGuardNode(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, rt.sshGuardStatus(r.Context(), id))
}

// handleSetSSHGuard turns the guard on or off; off removes every block it added.
func (rt *Router) handleSetSSHGuard(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.sshGuardNode(w, r)
	if !ok {
		return
	}
	body, ok := decodeJSON[sshGuardSetRequest](w, r, 1<<12)
	if !ok {
		return
	}
	rt.rememberSSHGuardSession(r, id)
	_, _ = rt.sshGuardPeers(r.Context()) // warm outside the lock; errors surface inside
	lock := rt.sshGuard.nodeLock(id)
	lock.Lock()
	defer lock.Unlock()
	if body.Enabled {
		if st := rt.sshGuardStatus(r.Context(), id); !st.Supported {
			writeError(w, http.StatusConflict, "SSH guard is not available on this node: "+st.Reason)
			return
		}
	}
	if err := rt.editSSHGuardList(r.Context(), runtimesettings.KeySSHGuardNodes, id, body.Enabled, rt.actorForRequest(r)); err != nil {
		rt.internalError(w, "api: ssh guard: save failed", err, slog.String("node_id", id))
		return
	}
	action := "ssh_guard.on"
	if !body.Enabled {
		action = "ssh_guard.off"
	}
	rt.auditSSHGuard(r, action, map[string]string{"node_id": id})
	if !body.Enabled {
		if _, err := rt.callSSHGuard(r.Context(), id, sshguard.Request{Op: sshguard.OpOff}); err != nil {
			rt.logger.Warn("api: ssh guard: remove blocks failed", slog.String("node_id", id), slog.String("error", err.Error()))
			writeError(w, http.StatusBadGateway, "SSH guard is off, but the node could not be reached to remove its blocks; they expire on their own, or repeat this when the node is back")
			return
		}
	}
	writeJSON(w, http.StatusOK, rt.sshGuardStatus(r.Context(), id))
}

// handleSSHGuardUnblock removes one block, or every block with all, and leaves the guard on.
func (rt *Router) handleSSHGuardUnblock(w http.ResponseWriter, r *http.Request) {
	id, ok := rt.sshGuardNode(w, r)
	if !ok {
		return
	}
	var body sshGuardUnblockRequest
	err := decodeJSONBodyLimit(r, &body, 1<<12) // keeps the audit row on a bad body
	detail := map[string]string{"node_id": id}
	op, ip := sshguard.OpFlush, ""
	if err == nil && !body.All {
		var addr netip.Addr
		addr, err = netip.ParseAddr(strings.TrimSpace(body.IP))
		op, ip = sshguard.OpUnblock, addr.Unmap().WithZone("").String()
	}
	action := "ssh_guard.unblock"
	if body.All {
		action = "ssh_guard.unblock_all"
	}
	if err != nil {
		rt.auditSSHGuardStatus(r, action, http.StatusBadRequest, detail)
		writeError(w, http.StatusBadRequest, "send an IP address in ip, or all set to true")
		return
	}
	if ip != "" {
		detail["ip"] = ip
	}
	rt.rememberSSHGuardSession(r, id)
	_, _ = rt.sshGuardPeers(r.Context()) // warm outside the lock; errors surface inside
	lock := rt.sshGuard.nodeLock(id)
	lock.Lock()
	defer lock.Unlock()
	req := rt.sshGuardRequest(r.Context(), id, op)
	req.IP = ip
	res, err := rt.callSSHGuard(r.Context(), id, req)
	if err != nil {
		rt.auditSSHGuardStatus(r, action, http.StatusInternalServerError, detail)
		rt.internalError(w, "api: ssh guard: unblock failed", err, slog.String("node_id", id))
		return
	}
	if !res.Supported {
		rt.auditSSHGuardStatus(r, action, http.StatusConflict, detail)
		writeError(w, http.StatusConflict, "SSH guard is not available on this node: "+res.Reason)
		return
	}
	nothing := res.Reason == sshguard.ReasonNothingBlocked
	if nothing {
		detail["result"] = res.Reason
	}
	rt.auditSSHGuard(r, action, detail)
	out := rt.sshGuardStatus(r.Context(), id)
	if nothing {
		out.Reason = res.Reason
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) changeSSHGuardAllow(w http.ResponseWriter, r *http.Request, add bool) {
	id, ok := rt.sshGuardNode(w, r)
	if !ok {
		return
	}
	body, ok := decodeJSON[sshGuardCIDRRequest](w, r, 1<<12)
	if !ok {
		return
	}
	p, err := sshguard.ParsePrefix(body.CIDR)
	if err != nil {
		writeError(w, http.StatusBadRequest, "cidr must be an IP address or CIDR")
		return
	}
	rt.rememberSSHGuardSession(r, id)
	cidr := p.String()
	if err := rt.editSSHGuardList(r.Context(), runtimesettings.KeySSHGuardAllow, id+"="+cidr, add, rt.actorForRequest(r)); err != nil {
		rt.internalError(w, "api: ssh guard: save allowlist failed", err, slog.String("node_id", id))
		return
	}
	action := "ssh_guard.allow"
	if !add {
		action = "ssh_guard.disallow"
	}
	rt.auditSSHGuard(r, action, map[string]string{"node_id": id, "cidr": cidr})
	writeJSON(w, http.StatusOK, rt.sshGuardStatus(r.Context(), id))
}

// handleSSHGuardAllow adds an address or CIDR that is never blocked.
func (rt *Router) handleSSHGuardAllow(w http.ResponseWriter, r *http.Request) {
	rt.changeSSHGuardAllow(w, r, true)
}

// handleSSHGuardDisallow removes an allowlist entry.
func (rt *Router) handleSSHGuardDisallow(w http.ResponseWriter, r *http.Request) {
	rt.changeSSHGuardAllow(w, r, false)
}

// tickSSHGuard reads and blocks on one guarded node and audits new blocks.
func (rt *Router) tickSSHGuard(ctx context.Context, id string) {
	lock := rt.sshGuard.nodeLock(id)
	lock.Lock()
	defer lock.Unlock()
	if !rt.sshGuardEnabled(ctx, id) {
		return
	}
	res, err := rt.callSSHGuard(ctx, id, rt.sshGuardRequest(ctx, id, sshguard.OpTick))
	if err != nil {
		rt.logger.Warn("api: ssh guard check failed", slog.String("node_id", id), slog.String("error", err.Error()))
	}
	for _, ip := range res.Blocked {
		rt.saveSSHGuardAudit(ctx, store.AuditEntry{
			ActorType: auditActorSystem, ActorID: "ssh-guard", ActorName: "SSH guard", Action: "ssh_guard.block",
			Method: auditMethodEvent, Path: "/api/v1/nodes/" + id + "/ssh-guard",
		}, map[string]string{"node_id": id, "ip": ip})
	}
}

// RunSSHGuard checks every guarded node on the configured interval until ctx ends.
func (rt *Router) RunSSHGuard(ctx context.Context) {
	every := func(ctx context.Context) time.Duration {
		if wait := rt.runtimeSettings.Duration(ctx, runtimesettings.KeySSHGuardInterval); wait > 0 {
			return wait
		}
		return time.Minute
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		// Resolve once for the whole tick, before any node lock.
		_, _ = rt.sshGuardPeers(ctx)
		var wg sync.WaitGroup
		for _, id := range rt.runtimeSettings.List(ctx, runtimesettings.KeySSHGuardNodes) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rt.tickSSHGuard(ctx, id)
			}()
		}
		wg.Wait()
	})
}
