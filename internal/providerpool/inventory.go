// Package providerpool lists the machines a provider account owns and says which of them already back a node.
package providerpool

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/provision"
)

// ErrMachineNotFound is returned when the account lists no machine with that id.
var ErrMachineNotFound = errors.New("providerpool: machine not found")

// Match sources reported on a machine.
const (
	MatchLink = "link"
	MatchIP   = "ip"
)

// NodeRef names the node behind a machine.
type NodeRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Machine is one provider machine with its node match.
type Machine struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Region   string `json:"region"`
	State    string `json:"state"`
	RawState string `json:"raw_state"`
	Size     string `json:"size"`
	IPv4     string `json:"ipv4,omitempty"`
	IPv6     string `json:"ipv6,omitempty"`
	OS       string `json:"os,omitempty"`
	// Node is set when the machine already backs a node; MatchedBy says how it was found.
	Node      *NodeRef `json:"node,omitempty"`
	MatchedBy string   `json:"matched_by,omitempty"`
	// Ambiguous is true when several nodes share the machine address and no link settles it.
	Ambiguous  bool      `json:"ambiguous,omitempty"`
	Candidates []NodeRef `json:"candidates,omitempty"`
}

// Link is the persisted tie between a node and a machine.
type Link struct {
	NodeID       string
	AccountID    string
	MachineID    string
	MissingSince *time.Time
}

// NodeAddr is a node and the address it was enrolled with.
type NodeAddr struct {
	ID      string
	Name    string
	Address string
}

// Snapshot is one account listing.
type Snapshot struct {
	Machines  []Machine `json:"machines"`
	FetchedAt time.Time `json:"fetched_at"`
	// Cached is true when no provider call was made for this answer.
	Cached bool `json:"cached"`
}

// Sources is everything the inventory reads, injected so the package knows no provider or store.
type Sources struct {
	Resolve func(ctx context.Context, accountID string) (provision.InstanceManager, error)
	Links   func(ctx context.Context, accountID string) ([]Link, error)
	Nodes   func(ctx context.Context) ([]NodeAddr, error)
	// Touch records a sighting of a linked machine; nil skips it.
	Touch func(ctx context.Context, accountID, machineID, state string, at time.Time) error
	// Missing flags linked machines absent from a successful listing; nil skips it.
	Missing *Tracker
}

// Settings are read on every call so a change applies live.
type Settings struct {
	Interval    func(ctx context.Context) time.Duration
	MinGap      func(ctx context.Context) time.Duration
	CallTimeout func(ctx context.Context) time.Duration
}

type cachedList struct {
	at   time.Time
	rows []provision.Instance
}

// Inventory lists machines through a read cache.
type Inventory struct {
	src Sources
	set Settings
	now func() time.Time

	mu    sync.Mutex
	cache map[string]cachedList
	locks map[string]*sync.Mutex
}

// NewInventory builds an inventory over the given sources and settings.
func NewInventory(src Sources, set Settings) *Inventory {
	// ref: 9694df2c0699
	return &Inventory{src: src, set: set, now: time.Now, cache: map[string]cachedList{}, locks: map[string]*sync.Mutex{}}
}

func dur(ctx context.Context, f func(context.Context) time.Duration) time.Duration {
	if f == nil {
		return 0
	}
	return f(ctx)
}

func (inv *Inventory) accountLock(id string) *sync.Mutex {
	inv.mu.Lock()
	defer inv.mu.Unlock()
	l := inv.locks[id]
	if l == nil {
		l = &sync.Mutex{}
		inv.locks[id] = l
	}
	return l
}

// List returns the account machines. A plain read serves the cache while it is
// younger than the refresh interval; refresh forces a call unless one ran within the minimum gap.
func (inv *Inventory) List(ctx context.Context, accountID string, refresh bool) (Snapshot, error) {
	lk := inv.accountLock(accountID)
	lk.Lock()
	defer lk.Unlock()
	gap := dur(ctx, inv.set.MinGap)
	ttl := max(dur(ctx, inv.set.Interval), gap)
	inv.mu.Lock()
	hit, ok := inv.cache[accountID]
	inv.mu.Unlock()
	age := inv.now().Sub(hit.at)
	cached := ok && ((!refresh && age < ttl) || (refresh && age < gap))
	if !cached {
		rows, err := inv.fetch(ctx, accountID)
		if err != nil {
			return Snapshot{}, err
		}
		hit = cachedList{at: inv.now(), rows: rows}
		inv.mu.Lock()
		inv.cache[accountID] = hit
		inv.mu.Unlock()
	}
	machines, err := inv.annotate(ctx, accountID, hit.rows)
	if err != nil {
		return Snapshot{}, err
	}
	if !cached {
		inv.touch(ctx, accountID, machines, hit.at)
		inv.observe(ctx, accountID, machines, hit.at)
	}
	return Snapshot{Machines: machines, FetchedAt: hit.at, Cached: cached}, nil
}

// Get returns one machine from the listing.
func (inv *Inventory) Get(ctx context.Context, accountID, machineID string, refresh bool) (Machine, error) {
	snap, err := inv.List(ctx, accountID, refresh)
	if err != nil {
		return Machine{}, err
	}
	for _, m := range snap.Machines {
		if m.ID == machineID {
			return m, nil
		}
	}
	return Machine{}, ErrMachineNotFound
}

// Forget drops the cached listing of an account, for example after a power action.
func (inv *Inventory) Forget(accountID string) {
	inv.mu.Lock()
	delete(inv.cache, accountID)
	inv.mu.Unlock()
}

func (inv *Inventory) fetch(ctx context.Context, accountID string) ([]provision.Instance, error) {
	im, err := inv.src.Resolve(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if t := dur(ctx, inv.set.CallTimeout); t > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	return im.ListInstances(ctx, provision.InstanceScope{})
}

func (inv *Inventory) annotate(ctx context.Context, accountID string, rows []provision.Instance) ([]Machine, error) {
	links, err := inv.src.Links(ctx, accountID)
	if err != nil {
		return nil, err
	}
	nodes, err := inv.src.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Machine, 0, len(rows))
	for _, in := range rows {
		out = append(out, Match(in, accountID, links, nodes))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (inv *Inventory) touch(ctx context.Context, accountID string, machines []Machine, at time.Time) {
	if inv.src.Touch == nil {
		return
	}
	for _, m := range machines {
		// A leaving machine keeps its mark, so a sighting must not clear it.
		if m.MatchedBy == MatchLink && GoneState(m) == "" {
			// A failed bookkeeping write must not hide a good listing.
			_ = inv.src.Touch(ctx, accountID, m.ID, m.State, at)
		}
	}
}

func (inv *Inventory) observe(ctx context.Context, accountID string, machines []Machine, at time.Time) {
	if inv.src.Missing == nil {
		return
	}
	links, err := inv.src.Links(ctx, accountID)
	if err != nil {
		return
	}
	inv.src.Missing.Observe(ctx, accountID, machines, links, at)
}

// Match builds the row for one instance: a link wins, then the node address, and
// several address matches are flagged instead of guessed.
func Match(in provision.Instance, accountID string, links []Link, nodes []NodeAddr) Machine {
	m := Machine{ID: in.ID, Name: in.Name, Region: in.Region, State: string(in.State), RawState: in.RawState,
		Size: in.Shape, IPv4: in.PublicIPv4, IPv6: in.PublicIPv6, OS: in.OS}
	byID := map[string]NodeAddr{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	linked := map[string]bool{}
	for _, l := range links {
		linked[l.NodeID] = true
		if l.AccountID == accountID && l.MachineID == in.ID {
			n := byID[l.NodeID]
			m.Node, m.MatchedBy = &NodeRef{ID: l.NodeID, Name: n.Name}, MatchLink
			return m
		}
	}
	var cands []NodeRef
	for _, n := range nodes {
		// A node linked to another machine is already settled, so its address never matches here.
		if !linked[n.ID] && addrMatches(n.Address, in.PublicIPv4, in.PublicIPv6) {
			cands = append(cands, NodeRef{ID: n.ID, Name: n.Name})
		}
	}
	switch len(cands) {
	case 0:
	case 1:
		m.Node, m.MatchedBy = &cands[0], MatchIP
	default:
		m.Ambiguous, m.Candidates = true, cands
	}
	return m
}

func addrMatches(address string, ips ...string) bool {
	host := strings.TrimSpace(address)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	a, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	for _, s := range ips {
		if b, err := netip.ParseAddr(s); err == nil && a.Unmap() == b.Unmap() {
			return true
		}
	}
	return false
}
