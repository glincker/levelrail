package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envControlPlaneAddr   = "APP_CONTROL_PLANE_ADDR"
	maxAgentAddressBody   = 1 << 10
	agentReconnectWindow  = 2 * time.Minute
	msgAgentAddressNoSave = "the agent address cannot be saved on this control plane"
	msgAgentAddressPerson = "agent tokens cannot change the agent addresses, ask a person to do it"
)

// States of a server in the agent address list.
const (
	agentUsesCurrent = "current"
	agentUsesOld     = "old"
	agentUsesOther   = "other"
	agentUsesIP      = "unknown_ip"
	agentWaiting     = "waiting"
	agentOffline     = "offline"
)

// agentDialSource is the part of *agent.Server that knows the open sessions.
type agentDialSource interface {
	SessionDials() map[string]agent.SessionDial
}

// agentAddressServer is one server and the address it dials.
type agentAddressServer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// State is current, old, other, unknown_ip, waiting or offline.
	State      string     `json:"state"`
	Address    string     `json:"address,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	// Command moves a Linux server that runs the agent as a service. Empty means a manual edit.
	Command string `json:"command,omitempty"`
}

// agentOldAddress is one remembered address.
type agentOldAddress struct {
	Address string     `json:"address"`
	Since   *time.Time `json:"since,omitempty"`
	By      string     `json:"by,omitempty"`
	Added   bool       `json:"added,omitempty"`
	// Using names the servers seen on the address, Unclear those that may use it.
	Using   []string `json:"using"`
	Unclear []string `json:"unclear"`
	// Confirm is sent back to forget the address although servers are listed.
	Confirm string `json:"confirm,omitempty"`
}

type agentAddressesResource struct {
	Current string               `json:"current"`
	Target  string               `json:"target,omitempty"`
	EnvVar  string               `json:"env_var"`
	Old     []agentOldAddress    `json:"old"`
	Servers []agentAddressServer `json:"servers"`
}

type addAgentAddressRequest struct {
	Address string `json:"address"`
}

// changeAgentHost is the only writer of the agent address, so every change remembers the
// address it replaces.
func (rt *Router) changeAgentHost(ctx context.Context, host, actor string) error {
	// ref: d6167f615b57
	rt.fixit.addrMu.Lock()
	defer rt.fixit.addrMu.Unlock()
	if err := agentaddr.Change(ctx, rt.fixit.store, rt.doctorAgentAdvertiseHost, host, actor, time.Now()); err != nil {
		return err
	}
	rt.fixit.override.Store(&host)
	return nil
}

func (rt *Router) agentSessionDials() map[string]agent.SessionDial {
	if src, ok := rt.nodeCerts.sessions.(agentDialSource); ok {
		return src.SessionDials()
	}
	return nil
}

func (rt *Router) buildAgentAddresses(ctx context.Context, now time.Time) (agentAddressesResource, error) {
	cur, err := agentaddr.Current(ctx, rt.fixit.store, rt.doctorAgentAdvertiseHost)
	if err != nil {
		return agentAddressesResource{}, err
	}
	history, err := agentaddr.LoadFor(ctx, rt.fixit.store, rt.doctorAgentAdvertiseHost, cur)
	if err != nil {
		return agentAddressesResource{}, err
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return agentAddressesResource{}, fmt.Errorf("list servers: %w", err)
	}
	res := agentAddressesResource{
		Current: cur, EnvVar: envControlPlaneAddr, Old: []agentOldAddress{}, Servers: []agentAddressServer{},
	}
	// Both are pasted on a server, so they are only built from a checked host.
	if host, ok := agentaddr.Canonical(cur); ok && rt.doctorAgentAdvertisePort > 0 {
		res.Target = net.JoinHostPort(host, strconv.Itoa(rt.doctorAgentAdvertisePort))
	}
	command := agentaddr.MoveCommand(cur, rt.doctorAgentAdvertisePort, rt.brand.AgentName())
	known := []string{cur}
	for _, h := range history.Hosts() {
		if !agentaddr.Same(h, cur) {
			known = append(known, h)
		}
	}
	dials := rt.agentSessionDials()
	for _, n := range nodes {
		if rt.localNodeID != "" && n.ID == rt.localNodeID {
			continue
		}
		dial, connected := dials[n.ID]
		srv := agentAddressState(n, dial, connected, cur, known, now)
		if srv.State != agentUsesCurrent && srv.State != agentWaiting && n.AgentOS == "linux" && n.Role != store.NodeRoleClusterAgent {
			srv.Command = command
		}
		res.Servers = append(res.Servers, srv)
	}
	slices.SortFunc(res.Servers, func(a, b agentAddressServer) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	for _, h := range known[1:] {
		res.Old = append(res.Old, describeOldAddress(h, history.Past, res.Servers))
	}
	return res, nil
}

func agentAddressState(n store.Node, dial agent.SessionDial, connected bool, cur string, known []string, now time.Time) agentAddressServer {
	srv := agentAddressServer{ID: n.ID, Name: n.Name, LastSeenAt: n.LastSeenAt}
	if !connected {
		srv.State = agentOffline
		if n.Status == store.NodeStatusOnline || (n.LastSeenAt != nil && now.Sub(*n.LastSeenAt) < agentReconnectWindow) {
			srv.State = agentWaiting
		}
		return srv
	}
	usage := agentaddr.Classify(agentaddr.Dial{ServerName: dial.ServerName, LocalIP: dial.LocalIP}, known)
	srv.Address = usage.Address
	switch {
	case usage.Kind == agentaddr.UsesUnknownIP:
		srv.State = agentUsesIP
	case usage.Kind == agentaddr.UsesOther:
		srv.State = agentUsesOther
	case agentaddr.Same(usage.Address, cur):
		srv.State = agentUsesCurrent
	default:
		srv.State = agentUsesOld
	}
	return srv
}

func describeOldAddress(host string, past []agentaddr.Entry, servers []agentAddressServer) agentOldAddress {
	old := agentOldAddress{Address: host, Using: []string{}, Unclear: []string{}}
	for _, e := range past {
		if agentaddr.Same(e.Host, host) {
			old.By, old.Added = e.Actor, e.Source == agentaddr.SourceAdded
			if at := e.At; !at.IsZero() {
				old.Since = &at
			}
		}
	}
	_, ipErr := netip.ParseAddr(host)
	var shown []string
	for _, s := range servers {
		switch s.State {
		case agentUsesOld:
			if !agentaddr.Same(s.Address, host) {
				continue
			}
			old.Using = append(old.Using, s.Name)
		case agentUsesIP:
			// A name shows up in the handshake, so such a server can only be on an IP address.
			if ipErr != nil {
				continue
			}
			old.Unclear = append(old.Unclear, s.Name)
		case agentOffline, agentWaiting:
			old.Unclear = append(old.Unclear, s.Name)
		default:
			continue
		}
		shown = append(shown, s.ID+" "+s.State)
	}
	if len(shown) > 0 {
		slices.Sort(shown)
		sum := sha256.Sum256([]byte(host + "\n" + strings.Join(shown, "\n")))
		old.Confirm = hex.EncodeToString(sum[:8])
	}
	return old
}

func (rt *Router) agentAddressReady(w http.ResponseWriter) bool {
	if rt.fixit.store == nil {
		writeError(w, http.StatusNotImplemented, msgAgentAddressNoSave)
		return false
	}
	return true
}

// agentAddressPerson refuses agent tokens: these names decide which address every server trusts.
func (rt *Router) agentAddressPerson(w http.ResponseWriter, r *http.Request) bool {
	if rt.callerIsAgent(r) || agentNameFrom(r.Context()) != "" {
		writeError(w, http.StatusForbidden, msgAgentAddressPerson)
		return false
	}
	return true
}

func (rt *Router) writeAgentAddresses(w http.ResponseWriter, r *http.Request) {
	res, err := rt.buildAgentAddresses(r.Context(), time.Now())
	if err != nil {
		rt.internalError(w, "api: list agent addresses failed", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleGetAgentAddresses handles GET /api/v1/mesh/agent-addresses.
func (rt *Router) handleGetAgentAddresses(w http.ResponseWriter, r *http.Request) {
	if rt.agentAddressReady(w) {
		rt.writeAgentAddresses(w, r)
	}
}

// handleAddAgentAddress handles POST /api/v1/mesh/agent-addresses.
func (rt *Router) handleAddAgentAddress(w http.ResponseWriter, r *http.Request) {
	if !rt.agentAddressReady(w) || !rt.agentAddressPerson(w, r) {
		return
	}
	var req addAgentAddressRequest
	if !decodeReqLimit(w, r, &req, maxAgentAddressBody) {
		return
	}
	host := strings.TrimSpace(req.Address)
	_, _, actor, _ := rt.currentActor(r)
	rt.fixit.addrMu.Lock()
	err := agentaddr.Add(r.Context(), rt.fixit.store, host, actor, time.Now())
	rt.fixit.addrMu.Unlock()
	switch {
	case errors.Is(err, agentaddr.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, agentaddr.ErrFull):
		writeError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		rt.internalError(w, "api: add agent address failed", err)
		return
	}
	rt.logger.Info("api: agent address added", slog.String("host", host), slog.String("actor", actor))
	rt.writeAgentAddresses(w, r)
}

// handleForgetAgentAddress handles DELETE /api/v1/mesh/agent-addresses/{address}.
func (rt *Router) handleForgetAgentAddress(w http.ResponseWriter, r *http.Request) {
	if !rt.agentAddressReady(w) || !rt.agentAddressPerson(w, r) {
		return
	}
	host := r.PathValue("address")
	// Held over the check and the write, so the address cannot become the current one in between.
	rt.fixit.addrMu.Lock()
	defer rt.fixit.addrMu.Unlock()
	res, err := rt.buildAgentAddresses(r.Context(), time.Now())
	if err != nil {
		rt.internalError(w, "api: check agent address failed", err)
		return
	}
	if agentaddr.Same(res.Current, host) {
		writeError(w, http.StatusConflict, agentaddr.ErrCurrent.Error())
		return
	}
	i := slices.IndexFunc(res.Old, func(o agentOldAddress) bool { return agentaddr.Same(o.Address, host) })
	if i < 0 {
		writeError(w, http.StatusNotFound, agentaddr.ErrNotFound.Error())
		return
	}
	// The confirmation names the servers that were shown, so a server that turned up since is refused.
	if old := res.Old[i]; old.Confirm != "" && r.URL.Query().Get("confirm") != old.Confirm {
		writeError(w, http.StatusConflict, forgetRefusal(old))
		return
	}
	_, _, actor, _ := rt.currentActor(r)
	if err := agentaddr.Forget(r.Context(), rt.fixit.store, rt.doctorAgentAdvertiseHost, host, actor, time.Now()); err != nil {
		rt.internalError(w, "api: forget agent address failed", err)
		return
	}
	rt.logger.Info("api: agent address forgotten", slog.String("host", res.Old[i].Address), slog.String("actor", actor))
	rt.writeAgentAddresses(w, r)
}

func forgetRefusal(old agentOldAddress) string {
	var parts []string
	if len(old.Using) > 0 {
		parts = append(parts, "still used by "+strings.Join(old.Using, ", "))
	}
	if len(old.Unclear) > 0 {
		parts = append(parts, "may be used by "+strings.Join(old.Unclear, ", "))
	}
	return old.Address + " is " + strings.Join(parts, " and ") + ". These servers cannot connect again once it is forgotten. Read the list again and confirm to go on"
}
