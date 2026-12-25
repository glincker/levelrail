package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

// providerFirewallStore is the link surface a firewall sync needs.
type providerFirewallStore interface {
	ListNodeProviderLinks(ctx context.Context, accountID string) ([]store.NodeProviderLink, error)
	SetNodeProviderOwnedRules(ctx context.Context, nodeID, rulesJSON string) error
}

const (
	httpTCPPort  = 80
	httpsTCPPort = 443
)

// firewallSyncMu serializes syncs so two requests cannot race over the owned list.
var firewallSyncMu sync.Mutex

type firewallRuleWire struct {
	ID       string `json:"id,omitempty"`
	Protocol string `json:"protocol"`
	Port     string `json:"port"`
	Source   string `json:"source"`
}

type providerFirewallWire struct {
	// FirewallID is empty when no firewall group is attached to the machine.
	FirewallID string             `json:"firewall_id"`
	Name       string             `json:"name,omitempty"`
	Synced     bool               `json:"synced"`
	NodeID     string             `json:"node_id,omitempty"`
	Rules      []firewallRuleWire `json:"rules"`
	Owned      []firewallRuleWire `json:"owned"`
	Desired    []firewallRuleWire `json:"desired"`
	// InSync is true when the owned rules already equal the desired ones.
	InSync bool `json:"in_sync"`
}

type providerFirewallSyncBody struct {
	FirewallID string `json:"firewall_id"`
}

func toFirewallWire(in []provision.FirewallRule) []firewallRuleWire {
	// ref: 9d15c14dc99a
	out := make([]firewallRuleWire, 0, len(in))
	for _, r := range in {
		out = append(out, firewallRuleWire{ID: r.ID, Protocol: r.Protocol, Port: r.Port, Source: r.Source})
	}
	return out
}

func firewallRuleKey(r provision.FirewallRule) string {
	return strings.ToLower(r.Protocol) + "|" + r.Port + "|" + strings.ToLower(r.Source)
}

// desiredNodeFirewallRules are the inbound rules a node needs: its SSH port, ingress
// HTTP and HTTPS and the mesh port. The dashboard and agent ports are added only on the
// control plane host itself, so a worker never exposes them.
func (rt *Router) desiredNodeFirewallRules(ctx context.Context, link store.NodeProviderLink) []provision.FirewallRule {
	var out []provision.FirewallRule
	seen := map[string]bool{}
	add := func(port int, proto string) {
		if port < 1 || port > 65535 {
			return
		}
		r := provision.FirewallRule{Protocol: proto, Port: strconv.Itoa(port), Source: "any"}
		if k := firewallRuleKey(r); !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	if p := rt.nodeRecordedSSHPort(ctx, link); p > 0 {
		add(p, "TCP")
	}
	for _, p := range rt.firewallSSHPorts(ctx) {
		add(p, "TCP")
	}
	add(httpTCPPort, "TCP")
	add(httpsTCPPort, "TCP")
	if rt.localNodeID != "" && link.NodeID == rt.localNodeID {
		for _, p := range slices.Sorted(slices.Values(rt.firewallRequiredPorts)) {
			add(p, "TCP")
		}
	}
	add(httpsUDPPort, "UDP")
	mesh := network.DefaultListenPort
	for _, l := range rt.ownListeners(ctx) {
		if l.Protocol == "udp" && l.Port > 0 {
			mesh = l.Port
			break
		}
	}
	add(mesh, "UDP")
	return out
}

// nodeRecordedSSHPort is the SSH port saved on the connection profile linked to the node, or 0.
func (rt *Router) nodeRecordedSSHPort(ctx context.Context, link store.NodeProviderLink) int {
	ps, ok := rt.apps.(connectionProfileStore)
	if !ok || link.ProfileID == "" {
		return 0
	}
	p, err := ps.GetConnectionProfile(ctx, link.ProfileID)
	if err != nil {
		return 0
	}
	return p.Port
}

// firewallSharedWithNonNodes reports whether another machine that backs no node uses the
// firewall group. It also reports true when that cannot be checked, so the sync is refused.
func (rt *Router) firewallSharedWithNonNodes(ctx context.Context, accountID, selfID, firewallID string, fs provision.FirewallSyncer) bool {
	im, ok := fs.(provision.InstanceManager)
	inv := rt.providerPool()
	if !ok || inv == nil {
		return true
	}
	snap, err := inv.List(ctx, accountID, false)
	if err != nil {
		return true
	}
	for _, m := range snap.Machines {
		if m.ID == selfID || m.Node != nil {
			continue
		}
		d, derr := im.DescribeInstance(ctx, m.ID)
		if derr != nil || d.FirewallID == firewallID {
			return true
		}
	}
	return false
}

func parseOwnedRules(raw string) ([]provision.FirewallRule, error) {
	var docs []firewallRuleWire
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &docs); err != nil {
			return nil, err
		}
	}
	out := make([]provision.FirewallRule, 0, len(docs))
	for _, d := range docs {
		out = append(out, provision.FirewallRule{ID: d.ID, Protocol: d.Protocol, Port: d.Port, Source: d.Source})
	}
	return out, nil
}

// firewallTarget resolves the machine, its driver, the node link behind it and its attached firewall, or answers the client.
func (rt *Router) firewallTarget(w http.ResponseWriter, r *http.Request) (store.CloudAccount, provision.FirewallSyncer, provision.InstanceDetail, store.NodeProviderLink, bool) {
	var none store.NodeProviderLink
	a, ok := rt.loadCloudAccount(w, r)
	if !ok {
		return a, nil, provision.InstanceDetail{}, none, false
	}
	im, ok := rt.cloudInstanceManager(w, r, a)
	if !ok {
		return a, nil, provision.InstanceDetail{}, none, false
	}
	fs, ok := im.(provision.FirewallSyncer)
	if !ok || !provision.InstanceCapabilities(im).Supports(provision.VerbFirewallSync) {
		writeError(w, http.StatusBadRequest, "this provider cannot manage firewall rules")
		return a, nil, provision.InstanceDetail{}, none, false
	}
	d, err := im.DescribeInstance(r.Context(), r.PathValue("mid"))
	if err != nil {
		rt.writeInstanceError(w, err, a.ID)
		return a, nil, d, none, false
	}
	if !regionAllowed(a, d.Region) {
		writeError(w, http.StatusNotFound, "the machine was not found at the provider")
		return a, nil, d, none, false
	}
	var link store.NodeProviderLink
	if ls, ok := rt.apps.(providerFirewallStore); ok {
		links, lerr := ls.ListNodeProviderLinks(r.Context(), a.ID)
		if lerr != nil {
			rt.internalError(w, "api: list provider links failed", lerr)
			return a, nil, d, none, false
		}
		for _, l := range links {
			if l.MachineID == d.ID {
				link = l
			}
		}
	}
	return a, fs, d, link, true
}

// handleGetProviderFirewall shows the firewall attached to a machine, the rules this install owns there and the rules a node needs.
func (rt *Router) handleGetProviderFirewall(w http.ResponseWriter, r *http.Request) {
	_, fs, d, link, ok := rt.firewallTarget(w, r)
	if !ok {
		return
	}
	out := providerFirewallWire{FirewallID: d.FirewallID, NodeID: link.NodeID, Rules: []firewallRuleWire{}, Owned: []firewallRuleWire{}}
	desired := rt.desiredNodeFirewallRules(r.Context(), link)
	out.Desired = toFirewallWire(desired)
	if d.FirewallID == "" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	st, err := fs.FirewallState(r.Context(), d.FirewallID)
	if err != nil {
		rt.writeInstanceError(w, err, r.PathValue("id"))
		return
	}
	owned, err := parseOwnedRules(link.OwnedFirewallRules)
	if err != nil {
		rt.internalError(w, "api: stored firewall rules unreadable", err)
		return
	}
	out.Name, out.Synced, out.Rules, out.Owned = st.Name, st.Synced, toFirewallWire(st.Rules), toFirewallWire(owned)
	out.InSync = st.Synced && sameRuleSet(owned, desired)
	writeJSON(w, http.StatusOK, out)
}

func sameRuleSet(a, b []provision.FirewallRule) bool {
	if len(a) != len(b) {
		return false
	}
	keys := map[string]bool{}
	for _, r := range a {
		keys[firewallRuleKey(r)] = true
	}
	for _, r := range b {
		if !keys[firewallRuleKey(r)] {
			return false
		}
	}
	return true
}

// handleSyncProviderFirewall makes the rules this install created on an existing
// firewall match what the node needs. It never creates, activates or replaces a firewall,
// and rules it does not own stay untouched.
func (rt *Router) handleSyncProviderFirewall(w http.ResponseWriter, r *http.Request) {
	var body providerFirewallSyncBody
	if err := decodeJSONBody(r, &body); err != nil || strings.TrimSpace(body.FirewallID) == "" {
		writeError(w, http.StatusBadRequest, "firewall_id is required")
		return
	}
	a, fs, d, link, ok := rt.firewallTarget(w, r)
	if !ok {
		return
	}
	if d.FirewallID == "" || d.FirewallID != body.FirewallID {
		writeError(w, http.StatusBadRequest, "that firewall is not attached to this machine")
		return
	}
	ls, lok := rt.apps.(providerFirewallStore)
	if link.NodeID == "" || !lok {
		writeError(w, http.StatusConflict, "the machine does not back a node yet, adopt or link it first")
		return
	}
	if rt.firewallSharedWithNonNodes(r.Context(), a.ID, d.ID, d.FirewallID, fs) {
		writeError(w, http.StatusConflict, "this firewall group is also attached to machines that are not nodes, or that could not be checked, so rules are not synced to it")
		return
	}
	firewallSyncMu.Lock()
	defer firewallSyncMu.Unlock()
	fresh, err := rt.freshOwnedRules(r.Context(), ls, a.ID, link)
	if err != nil {
		rt.internalError(w, "api: stored firewall rules unreadable", err)
		return
	}
	desired := rt.desiredNodeFirewallRules(r.Context(), link)
	owned, err := fs.SyncFirewall(r.Context(), d.FirewallID, fresh, desired)
	if err != nil {
		rt.writeInstanceError(w, err, a.ID)
		return
	}
	raw, _ := json.Marshal(toFirewallWire(owned))
	if err := ls.SetNodeProviderOwnedRules(r.Context(), link.NodeID, string(raw)); err != nil {
		if err = ls.SetNodeProviderOwnedRules(r.Context(), link.NodeID, string(raw)); err != nil {
			rt.internalError(w, "api: record owned firewall rules failed", err)
			return
		}
	}
	rt.auditCloud(r, "cloud.machine.firewall_sync", map[string]any{"account": a.ID, "machine": d.ID, "node": link.NodeID, "firewall": d.FirewallID, "owned": len(owned)})
	st, err := fs.FirewallState(r.Context(), d.FirewallID)
	if err != nil {
		rt.writeInstanceError(w, err, a.ID)
		return
	}
	writeJSON(w, http.StatusOK, providerFirewallWire{FirewallID: d.FirewallID, Name: st.Name, Synced: st.Synced, NodeID: link.NodeID,
		Rules: toFirewallWire(st.Rules), Owned: toFirewallWire(owned), Desired: toFirewallWire(desired), InSync: st.Synced && sameRuleSet(owned, desired)})
}

// freshOwnedRules re-reads the link under the sync lock so a concurrent sync's result is never overwritten with a stale list.
func (rt *Router) freshOwnedRules(ctx context.Context, ls providerFirewallStore, accountID string, link store.NodeProviderLink) ([]provision.FirewallRule, error) {
	links, err := ls.ListNodeProviderLinks(ctx, accountID)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		if l.NodeID == link.NodeID {
			return parseOwnedRules(l.OwnedFirewallRules)
		}
	}
	return nil, errors.New("api: provider link vanished during firewall sync")
}
