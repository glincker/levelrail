package lanname

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/landns"
)

// Zone is the top level name reserved for the local network (RFC 6762).
const Zone = "local"

const (
	stateKey       = "lan_names"
	refreshActor   = "lan-names"
	maxLabelLength = 63
)

var (
	// ErrNotCurrent means an approved name no longer belongs to the app it was shown with.
	ErrNotCurrent = errors.New("the name does not belong to this app any more, review the list again")
	// ErrUnsupported means the name cannot be answered on the local network.
	ErrUnsupported = errors.New("only a name with one label before .local can be answered, such as photos.local")
)

// Settings is the saved state. Approved maps each name a person allowed to its app.
type Settings struct {
	Enabled bool `json:"enabled"`
	// NewApps gives apps created without a domain the name <app>.local.
	NewApps   bool              `json:"new_apps"`
	ChangedBy string            `json:"changed_by,omitempty"`
	ChangedAt time.Time         `json:"changed_at,omitzero"`
	Approved  map[string]string `json:"approved,omitempty"`
}

// Host is one name the proxy serves. An empty App is the dashboard, which root names.
type Host struct {
	Name, App string
}

// Held binds a name to the app it was shown with.
type Held struct {
	Name string `json:"name"`
	App  string `json:"app"`
}

// Name is one .local name and what it does.
type Name struct {
	Held
	State State `json:"state"`
	// Holder is the address of the device that already uses the name.
	Holder string `json:"holder,omitempty"`
}

// Network is one private network with its last failure.
type Network struct {
	Interface string `json:"interface"`
	Address   string `json:"address"`
	Subnet    string `json:"subnet"`
	Error     string `json:"error,omitempty"`
}

// Status is the settings with what is happening on the network now.
type Status struct {
	Enabled   bool      `json:"enabled"`
	NewApps   bool      `json:"new_apps"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt time.Time `json:"changed_at,omitzero"`
	Networks  []Network `json:"networks"`
	Names     []Name    `json:"names"`
}

// Deps are the server parts the manager works with.
type Deps struct {
	GetState func(ctx context.Context, key string) (string, bool, error)
	SetState func(ctx context.Context, key, value, actor string, now time.Time) error
	// Hosts lists every host name this server serves.
	Hosts func(ctx context.Context) ([]Host, error)
	// Links lists the private networks of this server.
	Links func() []Link
	// Retry is how long a name held by another device rests before the next try.
	Retry func(ctx context.Context) time.Duration
	// Listen opens the multicast socket of a link, nil means a real one.
	Listen func(Link) (net.PacketConn, error)
}

// Manager keeps the answered names in step with the apps.
type Manager struct {
	d Deps
	r *responder
	// mu covers every read and write of the saved state.
	mu sync.Mutex
}

// NewManager wires a manager. Nothing is opened until the feature is on.
func NewManager(d Deps) *Manager {
	// ref: 03b31742bac9
	if d.Listen == nil {
		d.Listen = listenMulticast
	}
	return &Manager{d: d, r: newResponder(d.Listen)}
}

// Supported reports a name every resolver looks up on the local network: one label before .local.
func Supported(name string) bool {
	label, zone, _ := strings.Cut(name, ".")
	return zone == Zone && label != "" && len(label) <= maxLabelLength &&
		strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" && strings.Trim(label, "-") == label
}

// InZone reports a name under .local, also one that cannot be answered.
func InZone(name string) bool { return strings.HasSuffix(key(name), "."+Zone) }

// reserved reports a name that always needs a person: devices look some up on their own to find a
// proxy or a tunnel, and people type the others to reach a device of the network.
func reserved(name string) bool {
	switch label, _, _ := strings.Cut(name, "."); label {
	case "router", "nas", "gateway", "printer":
		return true
	}
	return landns.TakesOver(name)
}

// Settings returns the saved state.
func (m *Manager) Settings(ctx context.Context) (Settings, error) {
	raw, ok, err := m.d.GetState(ctx, stateKey)
	if err != nil {
		return Settings{}, fmt.Errorf("lanname: read the saved state: %w", err)
	}
	var s Settings
	if ok && raw != "" {
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			return Settings{}, fmt.Errorf("lanname: the saved state is unreadable: %w", err)
		}
	}
	return s, nil
}

func (m *Manager) save(ctx context.Context, s Settings, actor string) error {
	raw, err := json.Marshal(s)
	if err == nil {
		err = m.d.SetState(ctx, stateKey, string(raw), actor, time.Now())
	}
	if err != nil {
		return fmt.Errorf("lanname: save the state: %w", err)
	}
	return nil
}

// hosts returns the names under .local, each once.
func (m *Manager) hosts(ctx context.Context) ([]Host, error) {
	all, err := m.d.Hosts(ctx)
	if err != nil {
		return nil, fmt.Errorf("lanname: list app names: %w", err)
	}
	out := []Host{}
	for _, h := range all {
		h.Name = key(h.Name)
		if InZone(h.Name) {
			out = append(out, h)
		}
	}
	slices.SortStableFunc(out, func(a, b Host) int { return strings.Compare(a.Name, b.Name) })
	return slices.CompactFunc(out, func(a, b Host) bool { return a.Name == b.Name }), nil
}

// allowed reports whether the name is approved. Whoever deploys an app picks its domain, so a typed
// name waits. Only root names the dashboard, so that name is answered unless it is reserved.
func (s Settings) allowed(h Host) bool {
	if app, ok := s.Approved[h.Name]; ok && app == h.App {
		return true
	}
	return h.App == "" && !reserved(h.Name)
}

// Refresh brings the network in step with the settings and the apps. When either cannot be read,
// the names stay as they are.
func (m *Manager) Refresh(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.refresh(ctx)
}

func (m *Manager) refresh(ctx context.Context) error {
	s, err := m.Settings(ctx)
	if err != nil {
		return err
	}
	if !s.Enabled {
		m.r.apply(nil, nil, 0)
	}
	hosts, err := m.hosts(ctx)
	if err != nil {
		return err
	}
	approved := map[string]string{}
	names := []string{}
	for _, h := range hosts {
		if app, ok := s.Approved[h.Name]; ok && app == h.App {
			approved[h.Name] = app
		}
		if Supported(h.Name) && s.allowed(h) {
			names = append(names, h.Name)
		}
	}
	// An app that gave a name up has to be approved again to get it back, also when that
	// happened while the feature was off.
	if !maps.Equal(approved, s.Approved) {
		s.Approved = approved
		if err := m.save(ctx, s, refreshActor); err != nil {
			return err
		}
	}
	if s.Enabled {
		m.r.apply(m.d.Links(), names, m.d.Retry(ctx))
	}
	return nil
}

// Change is an update; nil fields stay as they are.
type Change struct {
	Enabled *bool `json:"enabled,omitempty"`
	NewApps *bool `json:"new_apps,omitempty"`
}

// Update saves the switches and applies them at once.
func (m *Manager) Update(ctx context.Context, c Change, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.Settings(ctx)
	if err != nil {
		return err
	}
	if c.Enabled != nil {
		s.Enabled = *c.Enabled
	}
	if c.NewApps != nil {
		s.NewApps = *c.NewApps
	}
	s.ChangedBy, s.ChangedAt = actor, time.Now().UTC()
	if err := m.save(ctx, s, actor); err != nil {
		return err
	}
	return m.refresh(ctx)
}

// Approve allows names for the apps they were shown with, all of them or none.
func (m *Manager) Approve(ctx context.Context, held []Held, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.Settings(ctx)
	if err != nil {
		return err
	}
	return m.approve(ctx, s, held, actor)
}

// ApproveCreated allows the name this server itself gave to an app it just created. A reserved name
// still waits, and so does every name once root turned names for new apps off.
func (m *Manager) ApproveCreated(ctx context.Context, h Held, actor string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.Settings(ctx)
	if err != nil || !s.Enabled || !s.NewApps || reserved(key(h.Name)) {
		return err
	}
	return m.approve(ctx, s, []Held{h}, actor)
}

func (m *Manager) approve(ctx context.Context, s Settings, held []Held, actor string) error {
	hosts, err := m.hosts(ctx)
	if err != nil {
		return err
	}
	approved := maps.Clone(s.Approved)
	if approved == nil {
		approved = map[string]string{}
	}
	for _, h := range held {
		name := key(h.Name)
		if !Supported(name) {
			return fmt.Errorf("%w: %s", ErrUnsupported, name)
		}
		if !slices.ContainsFunc(hosts, func(have Host) bool { return have.Name == name && have.App == h.App }) {
			return fmt.Errorf("%w: %s", ErrNotCurrent, name)
		}
		approved[name] = h.App
	}
	s.Approved = approved
	if err := m.save(ctx, s, actor); err != nil {
		return err
	}
	return m.refresh(ctx)
}

// Status never waits for the network.
func (m *Manager) Status(ctx context.Context) (Status, error) {
	s, err := m.Settings(ctx)
	if err != nil {
		return Status{}, err
	}
	hosts, err := m.hosts(ctx)
	if err != nil {
		return Status{}, err
	}
	links, live := m.d.Links(), m.r.names()
	st := Status{Enabled: s.Enabled, NewApps: s.NewApps, ChangedBy: s.ChangedBy, ChangedAt: s.ChangedAt, Networks: []Network{}, Names: []Name{}}
	for _, l := range links {
		n := Network{Interface: l.Interface, Address: l.Address.String(), Subnet: l.Subnet.String()}
		if err := m.r.linkError(l); err != nil {
			n.Error = err.Error()
		}
		st.Networks = append(st.Networks, n)
	}
	for _, h := range hosts {
		n := Name{Held: Held(h), State: StateChecking}
		c, running := live[h.Name]
		switch {
		case !Supported(h.Name):
			n.State = StateUnsupported
		case !s.allowed(h):
			n.State = StatePending
		case !s.Enabled:
			n.State = StateOff
		case len(links) == 0:
			n.State = StateNoNetwork
		case running:
			n.State, n.Holder = c.state, c.holder
		}
		st.Names = append(st.Names, n)
	}
	return st, nil
}

// Close withdraws every name.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.r.apply(nil, nil, 0)
}
