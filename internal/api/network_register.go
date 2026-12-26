package api

import (
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Sources an address can be known from.
const (
	addrSourceNode      = "server"
	addrSourceMesh      = "mesh"
	addrSourceGear      = "gear"
	addrSourceProvision = "provisioned"
	addrSourceInterface = "interface"
)

// Scopes an address falls in.
const (
	addrScopePublic    = "public"
	addrScopePrivate   = "private"
	addrScopeShared    = "shared"
	addrScopeLoopback  = "loopback"
	addrScopeLinkLocal = "link_local"
	addrScopeHostname  = "hostname"
)

// The range carriers and Tailscale use (RFC 6598).
var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

// registerOwner names what claims an address, so a client can link to it.
type registerOwner struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type registerAddress struct {
	Address string   `json:"address"`
	Scope   string   `json:"scope"`
	Sources []string `json:"sources"`
	Owners  []string `json:"owners"`
	// OwnerRefs is Owners with a kind (server, gear, provisioned) and id.
	OwnerRefs []registerOwner `json:"owner_refs"`
	// Conflict means two different things claim this address.
	Conflict bool `json:"conflict"`
}

type registerPort struct {
	Server    string `json:"server"`
	ServerID  string `json:"server_id,omitempty"`
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"`
	App       string `json:"app"`
	Container int    `json:"container_port"`
	Conflict  bool   `json:"conflict"`
}

type networkRegister struct {
	Addresses []registerAddress `json:"addresses"`
	Ports     []registerPort    `json:"ports"`
}

type registerClaim struct{ address, source, ownerKey, owner string }

// normalizeAddress drops a port and brackets and canonicalizes an IP, so one host compares equal.
func normalizeAddress(raw string) string {
	// ref: a6b7230f4146
	s := strings.TrimSpace(raw)
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.Trim(s, "[]")
	if ip, err := netip.ParseAddr(s); err == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(s)
}

func addressScope(a string) string {
	ip, err := netip.ParseAddr(a)
	if err != nil {
		return addrScopeHostname
	}
	switch {
	case ip.IsLoopback():
		return addrScopeLoopback
	case ip.IsLinkLocalUnicast():
		return addrScopeLinkLocal
	case ip.IsPrivate():
		return addrScopePrivate
	case sharedAddressSpace.Contains(ip):
		return addrScopeShared
	default:
		return addrScopePublic
	}
}

func ownerRef(c registerClaim) registerOwner {
	kind, id, _ := strings.Cut(c.ownerKey, ":")
	switch kind {
	case "node":
		kind = "server"
	case "provision":
		kind = "provisioned"
	}
	return registerOwner{Kind: kind, ID: id, Name: c.owner}
}

// buildAddressRegister merges claims by address. Loopback repeats on every host, so it never conflicts.
func buildAddressRegister(claims []registerClaim) []registerAddress {
	type entry struct {
		row  registerAddress
		keys map[string]bool
	}
	byAddr := map[string]*entry{}
	for _, c := range claims {
		a := normalizeAddress(c.address)
		if a == "" {
			continue
		}
		e := byAddr[a]
		if e == nil {
			e = &entry{row: registerAddress{Address: a, Scope: addressScope(a)}, keys: map[string]bool{}}
			byAddr[a] = e
		}
		// Which network a reported private address is on is unknown, so only public ones can conflict.
		if c.source != addrSourceInterface || e.row.Scope == addrScopePublic {
			e.keys[c.ownerKey] = true
		}
		if !slices.Contains(e.row.Sources, c.source) {
			e.row.Sources = append(e.row.Sources, c.source)
		}
		if !slices.Contains(e.row.Owners, c.owner) {
			e.row.Owners = append(e.row.Owners, c.owner)
		}
		if ref := ownerRef(c); !slices.Contains(e.row.OwnerRefs, ref) {
			e.row.OwnerRefs = append(e.row.OwnerRefs, ref)
		}
	}
	out := make([]registerAddress, 0, len(byAddr))
	for _, e := range byAddr {
		e.row.Conflict = len(e.keys) > 1 && e.row.Scope != addrScopeLoopback
		sort.Strings(e.row.Sources)
		sort.Strings(e.row.Owners)
		slices.SortFunc(e.row.OwnerRefs, func(a, b registerOwner) int {
			return strings.Compare(a.Name+a.ID, b.Name+b.ID)
		})
		out = append(out, e.row)
	}
	sort.Slice(out, func(i, j int) bool { return lessAddress(out[i].Address, out[j].Address) })
	return out
}

// lessAddress sorts IPs numerically and puts hostnames after them.
func lessAddress(a, b string) bool {
	x, errA := netip.ParseAddr(a)
	y, errB := netip.ParseAddr(b)
	switch {
	case errA == nil && errB == nil:
		return x.Less(y)
	case errA == nil:
		return true
	case errB == nil:
		return false
	default:
		return a < b
	}
}

func (rt *Router) networkRegister(ctx context.Context) (networkRegister, error) {
	out := networkRegister{Addresses: []registerAddress{}, Ports: []registerPort{}}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return out, err
	}
	var claims []registerClaim
	names := map[string]string{}
	for _, n := range nodes {
		names[n.ID] = n.Name
		claims = append(claims,
			registerClaim{n.Address, addrSourceNode, "node:" + n.ID, n.Name},
			registerClaim{n.MeshAddress, addrSourceMesh, "node:" + n.ID, n.Name})
	}
	if fs, ok := rt.nodes.(nodeFactsStore); ok {
		rows, err := fs.ListNodeFacts(ctx)
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			name, known := names[r.NodeID]
			if !known {
				continue
			}
			for _, i := range r.Facts.Interfaces {
				for _, a := range i.Addresses {
					claims = append(claims, registerClaim{a, addrSourceInterface, "node:" + r.NodeID, name})
				}
			}
		}
	}
	if rt.networkDevices != nil {
		devices, err := rt.networkDevices.ListNetworkDevices(ctx)
		if err != nil {
			return out, err
		}
		for _, d := range devices {
			claims = append(claims, registerClaim{d.Address, addrSourceGear, "gear:" + d.ID, d.Name})
		}
	}
	provisions, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range provisions {
		if !p.ReleasedAt.IsZero() || p.Status == store.NodeProvisionStatusDestroyed {
			continue
		}
		key, owner := "provision:"+p.ID, p.Name
		if name, ok := names[p.NodeID]; ok {
			key, owner = "node:"+p.NodeID, name
		}
		claims = append(claims, registerClaim{p.IPAddress, addrSourceProvision, key, owner})
	}
	out.Addresses = buildAddressRegister(claims)

	svcs, err := rt.listPublicApps(ctx)
	if err != nil {
		return out, err
	}
	// This server's apps are stored with node_id "" or its own id: one port space.
	for i := range svcs {
		if svcs[i].NodeID == rt.localNodeID {
			svcs[i].NodeID = ""
		}
	}
	for _, p := range buildFleetAudit(svcs).HostPorts {
		nodeID := p.Node
		if nodeID == "" {
			nodeID = rt.localNodeID
		}
		server, known := names[nodeID]
		if !known {
			nodeID = ""
		}
		out.Ports = append(out.Ports, registerPort{Server: server, ServerID: nodeID, Port: p.HostPort, Protocol: p.Protocol, App: p.App, Container: p.Container, Conflict: p.Conflict})
	}
	sort.SliceStable(out.Ports, func(i, j int) bool {
		if out.Ports[i].Server != out.Ports[j].Server {
			return out.Ports[i].Server < out.Ports[j].Server
		}
		return out.Ports[i].Port < out.Ports[j].Port
	})
	return out, nil
}

// handleNetworkRegister handles GET /api/v1/network-register, ?format=csv for a file.
func (rt *Router) handleNetworkRegister(w http.ResponseWriter, r *http.Request) {
	out, err := rt.networkRegister(r.Context())
	if err != nil {
		rt.internalError(w, "api: network register", err)
		return
	}
	if r.URL.Query().Get("format") != "csv" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="network-register.csv"`)
	if err := writeRegisterCSV(w, out); err != nil {
		rt.logger.Warn("api: network register: write csv failed", slog.String("error", err.Error()))
	}
}

func writeRegisterCSV(w io.Writer, reg networkRegister) error {
	cw := csv.NewWriter(w)
	write := func(row ...string) {
		for i := range row {
			row[i] = csvSafeField(row[i])
		}
		_ = cw.Write(row)
	}
	write("kind", "address_or_server", "port", "protocol", "scope", "sources", "owners_or_app", "conflict")
	for _, a := range reg.Addresses {
		write("address", a.Address, "", "", a.Scope, strings.Join(a.Sources, " "), strings.Join(a.Owners, "; "), strconv.FormatBool(a.Conflict))
	}
	for _, p := range reg.Ports {
		write("port", p.Server, strconv.Itoa(p.Port), p.Protocol, "", "", p.App, strconv.FormatBool(p.Conflict))
	}
	cw.Flush()
	return cw.Error()
}
