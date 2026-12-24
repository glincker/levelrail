package landns

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/libdns/libdns"

	"github.com/glincker/levelrail/internal/dnsrecords"
)

const (
	secretsService = "_cp/lan-dns" //nolint:gosec // storage namespace, not a credential
	secretKey      = "credential"
	stateKey       = "lan_dns_connection"
	ownedKey       = "lan_dns_owned"
	approvedKey    = "lan_dns_approved"
	zonesKey       = "lan_dns_zones"
)

// What started a run.
const (
	TriggerConnect    = "connect"
	TriggerSync       = "sync"
	TriggerSchedule   = "schedule"
	TriggerDisconnect = "disconnect"
)

var (
	// ErrNoSecrets means no master key is configured, so the credential cannot be stored.
	ErrNoSecrets = errors.New("storing the DNS server credential needs a configured master key")
	// ErrNotConnected means no DNS server is connected.
	ErrNotConnected = errors.New("no local DNS server is connected")
	// ErrOtherServer means records on the connected server would be left behind.
	ErrOtherServer = errors.New("another local DNS server or zone still holds app names: disconnect it first")
	// ErrPlanChanged means the confirmed plan is not the current one.
	ErrPlanChanged = errors.New("the plan changed since it was shown, review it again")
	// ErrOtherCredential means the stored credential was given for another server or user.
	ErrOtherCredential = errors.New("the stored credential belongs to another DNS server or user, connect again with the credential")
	// ErrServer means the DNS server could not be read.
	ErrServer = errors.New("the DNS server did not answer as expected")
	// ErrNoAddress means there is no private address to point the names at.
	ErrNoAddress = errors.New("the private address of this server could not be detected, enter it")
)

// Settings is the saved connection without its credential. An empty Address is
// detected on every run, so a changed server address is followed.
type Settings struct {
	Kind        Kind      `json:"kind"`
	URL         string    `json:"url"`
	Username    string    `json:"username,omitempty"`
	Zone        string    `json:"zone"`
	Address     string    `json:"address,omitempty"`
	ConnectedBy string    `json:"connected_by,omitempty"`
	ConnectedAt time.Time `json:"connected_at,omitzero"`
}

func (s Settings) sameServer(o Settings) bool {
	// ref: 977b8fa1b65e
	return s.Kind == o.Kind && s.URL == o.URL && s.Username == o.Username
}

// Record is one entry with its full name.
type Record struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

func (r Record) rr() libdns.RR { return libdns.RR{Name: r.Name + ".", Type: r.Type, Data: r.Value} }

func records(rrs []libdns.RR) []Record {
	out := make([]Record, 0, len(rrs))
	for _, rr := range rrs {
		out = append(out, Record{Name: strings.TrimSuffix(rr.Name, "."), Type: rr.Type, Value: rr.Data})
	}
	return out
}

func toRRs(recs []Record) []libdns.RR {
	out := make([]libdns.RR, 0, len(recs))
	for _, r := range recs {
		out = append(out, r.rr())
	}
	return out
}

// Taken is a wanted name that holds an entry Levelrail did not make.
type Taken struct {
	Name string   `json:"name"`
	Want string   `json:"want"`
	Have []string `json:"have"`
}

// Host is one name this server answers for. Auto names were approved by a root
// setting; any other name is published only after a person confirms it.
type Host struct {
	Name, App string
	Auto      bool
}

// Held is a name that needs a confirmation, with the app that asked for it.
type Held struct {
	Name string `json:"name"`
	App  string `json:"app"`
}

// View is a plan as shown to a person. Hash binds a confirmation to it.
type View struct {
	Address   string   `json:"address,omitempty"`
	Add       []Record `json:"add"`
	Remove    []Record `json:"remove"`
	Conflicts []Taken  `json:"conflicts"`
	Present   []Record `json:"present"`
	// Skipped are app names the DNS server cannot hold as an exact entry, such as wildcards.
	Skipped []string `json:"skipped"`
	// NewZones are zones the DNS server gets for added names (Technitium only).
	NewZones []string `json:"new_zones"`
	// Pending are the names that confirming this plan approves.
	Pending []Held `json:"pending"`
	Hash    string `json:"hash"`
}

// Run is what one sync really did.
type Run struct {
	At        time.Time `json:"at"`
	Trigger   string    `json:"trigger"`
	Actor     string    `json:"actor,omitempty"`
	Added     []Record  `json:"added"`
	Removed   []Record  `json:"removed"`
	Conflicts []Taken   `json:"conflicts"`
	Skipped   []string  `json:"skipped"`
	// Pending are names a scheduled run held back until a person confirms them.
	Pending []Held `json:"pending"`
	Error   string `json:"error,omitempty"`
}

// Result is a preview (Run is nil) or the outcome of a confirmed change.
type Result struct {
	DryRun bool `json:"dry_run"`
	Plan   View `json:"plan"`
	Run    *Run `json:"run,omitempty"`
	// Leftover are records a forced disconnect could not remove.
	Leftover []Record `json:"leftover,omitempty"`
	// LeftoverZones are zones Levelrail created that a forced disconnect could not remove.
	LeftoverZones []string `json:"leftover_zones,omitempty"`
}

// Status is the saved state plus the last run since the server started.
type Status struct {
	Connected bool `json:"connected"`
	Settings
	EffectiveAddress string   `json:"effective_address,omitempty"`
	Records          []Record `json:"records"`
	LastRun          *Run     `json:"last_run,omitempty"`
}

// Confirm says whether to act, and on which shown plan.
type Confirm struct {
	Confirm bool
	Hash    string
	Actor   string
}

// Connection is a connect request. An empty Secret keeps the stored one for the same server.
type Connection struct {
	Settings
	Secret string `json:"-"`
}

// Deps are the server parts the manager works with.
type Deps struct {
	GetState func(ctx context.Context, key string) (string, bool, error)
	SetState func(ctx context.Context, key, value, actor string, now time.Time) error

	// The secret functions are nil without a master key.
	SetSecret     func(ctx context.Context, service, key, value string) error
	ResolveSecret func(ctx context.Context, service, key string) (string, error)
	DeleteSecrets func(ctx context.Context, service string) error

	// HTTP returns a guarded client for a user supplied URL.
	HTTP func() *http.Client
	// Hosts lists every host name this server answers for.
	Hosts func(ctx context.Context) ([]Host, error)
	// Address is the detected private address, "" when there is none.
	Address func(ctx context.Context) string
	// Done sees every run that changed something or failed.
	Done func(ctx context.Context, s Settings, run Run)
}

// Manager keeps the names of one DNS server in step with the apps.
type Manager struct {
	d Deps
	// busy serializes runs; a channel, so a waiting request can give up.
	busy chan struct{}

	mu   sync.Mutex
	last *Run
}

// NewManager wires a manager.
func NewManager(d Deps) *Manager { return &Manager{d: d, busy: make(chan struct{}, 1)} }

func (m *Manager) lock(ctx context.Context) (func(), error) {
	select {
	case m.busy <- struct{}{}:
		return func() { <-m.busy }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) load(ctx context.Context, key string, dst any) (bool, error) {
	raw, ok, err := m.d.GetState(ctx, key)
	if err != nil || !ok || raw == "" {
		return false, err
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return false, fmt.Errorf("landns: saved %s is unreadable: %w", key, err)
	}
	return true, nil
}

func (m *Manager) store(ctx context.Context, key string, v any, actor string) error {
	raw := ""
	if v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("landns: encode %s: %w", key, err)
		}
		raw = string(b)
	}
	// What a run did must be saved even when its request is gone.
	return m.d.SetState(context.WithoutCancel(ctx), key, raw, actor, time.Now())
}

// Connected returns the saved connection.
func (m *Manager) Connected(ctx context.Context) (Settings, bool, error) {
	var s Settings
	ok, err := m.load(ctx, stateKey, &s)
	return s, ok, err
}

// Status never contacts the DNS server.
func (m *Manager) Status(ctx context.Context) (Status, error) {
	s, ok, err := m.Connected(ctx)
	if err != nil {
		return Status{}, err
	}
	st := Status{Connected: ok, Settings: s, EffectiveAddress: m.address(ctx, s), Records: []Record{}}
	if _, err := m.load(ctx, ownedKey, &st.Records); err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	st.LastRun = m.last
	m.mu.Unlock()
	return st, nil
}

func (m *Manager) address(ctx context.Context, s Settings) string {
	if s.Address != "" {
		return s.Address
	}
	return m.d.Address(ctx)
}

// takesOver reports a name that devices look up on their own, as a proxy or a tunnel.
// Whoever holds it can redirect the traffic of the network, so it always needs a person.
func takesOver(name string) bool {
	label, _, _ := strings.Cut(name, ".")
	return label == "wpad" || label == "isatap"
}

type wantedHost struct {
	Host
	rr libdns.RR
}

// wanted returns every host under the zone with its record, and the names that cannot be written.
func (m *Manager) wanted(ctx context.Context, s Settings, addr string) (want []wantedHost, skipped []string, err error) {
	hosts, err := m.d.Hosts(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("landns: list app names: %w", err)
	}
	for i := range hosts {
		hosts[i].Name = dnsrecords.NormalizeName(hosts[i].Name)
		hosts[i].Auto = hosts[i].Auto && !takesOver(hosts[i].Name)
	}
	slices.SortStableFunc(hosts, func(a, b Host) int { return strings.Compare(a.Name, b.Name) })
	skipped = []string{}
	for _, h := range hosts {
		if h.Name != s.Zone && !strings.HasSuffix(h.Name, "."+s.Zone) {
			continue
		}
		rr := Record{Name: h.Name, Type: "A", Value: addr}.rr()
		if _, err := toEntry(s.Zone, rr); err != nil {
			skipped = append(skipped, h.Name)
			continue
		}
		if n := len(want); n > 0 && want[n-1].Name == h.Name {
			want[n-1].Auto = want[n-1].Auto || h.Auto
			continue
		}
		want = append(want, wantedHost{Host: h, rr: rr})
	}
	return want, slices.Compact(skipped), nil
}

// job is one planned run against an open client.
type job struct {
	s       Settings
	c       *Client
	changes Changes
	view    View
	// approved maps each published name to its app. It is saved when the plan is applied.
	approved map[string]string
}

type planMode int

const (
	// planReview is for a person: it holds every name and lists the ones a confirmation approves.
	planReview planMode = iota
	// planSchedule leaves out names nobody approved.
	planSchedule
	planRemove
)

func (j *job) close(ctx context.Context) {
	// Pi-hole caps open sessions, so end this one even after a cancelled request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
	defer cancel()
	_ = j.c.Close(ctx)
}

// plan reads the server and compares. planRemove takes every own record out.
func (m *Manager) plan(ctx context.Context, s Settings, secret string, mode planMode) (*job, error) {
	j := &job{s: s, view: View{Skipped: []string{}, NewZones: []string{}, Pending: []Held{}}, approved: map[string]string{}}
	var want []wantedHost
	if mode != planRemove {
		if j.view.Address = m.address(ctx, s); j.view.Address == "" {
			return nil, ErrNoAddress
		}
		var err error
		if want, j.view.Skipped, err = m.wanted(ctx, s, j.view.Address); err != nil {
			return nil, err
		}
	}
	var owned []Record
	if _, err := m.load(ctx, ownedKey, &owned); err != nil {
		return nil, err
	}
	zones, err := m.savedZones(ctx)
	if err != nil {
		return nil, err
	}
	c, err := New(Config{Kind: s.Kind, URL: s.URL, Username: s.Username, Secret: secret}, m.d.HTTP())
	if err != nil {
		return nil, err
	}
	j.c = c
	c.OwnZones(zones)
	current, err := c.GetRecords(ctx, s.Zone)
	if err != nil {
		err = fmt.Errorf("%w: %w", ErrServer, err)
	} else {
		err = m.compare(ctx, j, current, want, toRRs(owned), mode)
	}
	if err != nil {
		j.close(ctx)
		return nil, err
	}
	j.view.Add, j.view.Remove, j.view.Present = records(j.changes.Add), records(j.changes.Remove), records(j.changes.Present)
	j.view.Conflicts = taken(j.changes.Conflicts)
	j.view.NewZones = append(j.view.NewZones, j.changes.NewZones...)
	j.view.Hash = viewHash(s, mode == planRemove, j.view)
	return j, nil
}

// compare fills the changes, the held names and the approvals of j. A name stays approved
// for as long as the same app keeps it.
func (m *Manager) compare(ctx context.Context, j *job, current []libdns.Record, want []wantedHost, owned []libdns.RR, mode planMode) error {
	var saved map[string]string
	if _, err := m.load(ctx, approvedKey, &saved); err != nil {
		return err
	}
	rrs := make([]libdns.RR, 0, len(want))
	for _, w := range want {
		rrs = append(rrs, w.rr)
	}
	var err error
	if j.changes, err = j.c.Plan(j.s.Zone, current, rrs, owned); err != nil {
		return err
	}
	written := slices.Concat(j.changes.Add, j.changes.Owned)
	rrs = rrs[:0]
	for _, w := range want {
		app, known := saved[w.Name]
		approved := w.Auto || (known && app == w.App)
		if !approved && slices.ContainsFunc(written, func(rr libdns.RR) bool { return rr.Name == w.rr.Name }) {
			j.view.Pending = append(j.view.Pending, Held{Name: w.Name, App: w.App})
			if mode == planSchedule {
				continue
			}
			approved = true
		}
		if approved {
			j.approved[w.Name] = w.App
		}
		rrs = append(rrs, w.rr)
	}
	if mode == planSchedule && len(j.view.Pending) > 0 {
		j.changes, err = j.c.Plan(j.s.Zone, current, rrs, owned)
	}
	return err
}

func taken(cs []Conflict) []Taken {
	out := make([]Taken, 0, len(cs))
	for _, c := range cs {
		t := Taken{Name: strings.TrimSuffix(c.Want.Name, "."), Want: c.Want.Data, Have: []string{}}
		for _, h := range c.Have {
			t.Have = append(t.Have, h.Type+" "+h.Data)
		}
		if c.Note != "" {
			t.Have = append(t.Have, c.Note)
		}
		out = append(out, t)
	}
	return out
}

func viewHash(s Settings, remove bool, v View) string {
	v.Hash = ""
	s.ConnectedAt, s.ConnectedBy = time.Time{}, ""
	raw, _ := json.Marshal(struct {
		Settings Settings
		Remove   bool
		View     View
	}{s, remove, v})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:32]
}

// apply writes the planned changes and records the run.
func (m *Manager) apply(ctx context.Context, j *job, trigger, actor string) (Run, error) {
	run := Run{Trigger: trigger, Actor: actor, Added: []Record{}, Removed: []Record{}, Conflicts: j.view.Conflicts, Skipped: j.view.Skipped, Pending: []Held{}}
	if trigger == TriggerSchedule {
		run.Pending = j.view.Pending
	}
	if err := m.saveApproved(ctx, j.approved, actor); err != nil {
		return m.finish(ctx, j.s, run, err), err
	}
	// Like the owned records, a zone is on the list before it exists.
	if err := m.saveZones(ctx, slices.Concat(j.c.Zones(), j.changes.NewZones), actor); err != nil {
		return m.finish(ctx, j.s, run, err), err
	}
	done, err := Apply(ctx, j.c, j.s.Zone, j.changes, func(owned []libdns.RR) error {
		return m.saveOwned(ctx, records(owned), actor)
	})
	if serr := m.saveZones(ctx, j.c.Zones(), actor); serr != nil {
		err = errors.Join(serr, err)
	}
	run.Added, run.Removed = records(done.Add), records(done.Remove)
	return m.finish(ctx, j.s, run, err), err
}

func (m *Manager) saveApproved(ctx context.Context, approved map[string]string, actor string) error {
	var saved map[string]string
	if _, err := m.load(context.WithoutCancel(ctx), approvedKey, &saved); err == nil && maps.Equal(saved, approved) {
		return nil
	}
	return m.store(ctx, approvedKey, approved, actor)
}

func (m *Manager) savedZones(ctx context.Context) (zones []string, err error) {
	_, err = m.load(ctx, zonesKey, &zones)
	return zones, err
}

func (m *Manager) saveZones(ctx context.Context, zones []string, actor string) error {
	if saved, err := m.savedZones(context.WithoutCancel(ctx)); err == nil && slices.Equal(saved, zones) {
		return nil
	}
	return m.store(ctx, zonesKey, zones, actor)
}

// saveOwned skips the write when nothing changed, which is the normal scheduled run.
func (m *Manager) saveOwned(ctx context.Context, owned []Record, actor string) error {
	var saved []Record
	if _, err := m.load(context.WithoutCancel(ctx), ownedKey, &saved); err == nil && slices.Equal(saved, owned) {
		return nil
	}
	return m.store(ctx, ownedKey, owned, actor)
}

func (m *Manager) finish(ctx context.Context, s Settings, run Run, err error) Run {
	run.At = time.Now().UTC()
	if err != nil {
		run.Error = err.Error()
	}
	m.mu.Lock()
	repeated := run.Trigger == TriggerSchedule && m.last != nil && m.last.Error == run.Error
	m.last = &run
	m.mu.Unlock()
	if len(run.Added)+len(run.Removed) > 0 || (run.Error != "" && !repeated) {
		m.d.Done(context.WithoutCancel(ctx), s, run)
	}
	return run
}

// boundSecret is the stored form of a credential. It names its server, so a half saved
// connection cannot send it anywhere else.
type boundSecret struct {
	Kind     Kind   `json:"kind"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Value    string `json:"value"`
}

func (m *Manager) saveSecret(ctx context.Context, s Settings, value string) error {
	raw, err := json.Marshal(boundSecret{Kind: s.Kind, URL: s.URL, Username: s.Username, Value: value})
	if err == nil {
		err = m.d.SetSecret(ctx, secretsService, secretKey, string(raw))
	}
	if err != nil {
		return fmt.Errorf("landns: store the credential: %w", err)
	}
	return nil
}

// secret returns the stored credential only for the server and user it was given for.
func (m *Manager) secret(ctx context.Context, s Settings) (string, error) {
	if m.d.ResolveSecret == nil {
		return "", ErrNoSecrets
	}
	v, err := m.d.ResolveSecret(ctx, secretsService, secretKey)
	if err != nil {
		return "", fmt.Errorf("landns: read the stored credential: %w", err)
	}
	var b boundSecret
	// The decode error is dropped: it could quote the stored value.
	if json.Unmarshal([]byte(v), &b) != nil || !s.sameServer(Settings{Kind: b.Kind, URL: b.URL, Username: b.Username}) {
		return "", ErrOtherCredential
	}
	return b.Value, nil
}

// Connect previews or saves a connection and writes the app names.
func (m *Manager) Connect(ctx context.Context, in Connection, ok Confirm) (Result, error) {
	if m.d.SetSecret == nil {
		return Result{}, ErrNoSecrets
	}
	s := in.Settings
	url, err := cleanURL(s.URL)
	if err != nil {
		return Result{}, err
	}
	s.URL, s.Zone, s.Username = url, dnsrecords.NormalizeName(s.Zone), strings.TrimSpace(s.Username)
	if !validName(s.Zone) || !strings.Contains(s.Zone, ".") {
		return Result{}, fmt.Errorf("%w: the zone must be a name such as home.arpa", ErrInvalidConfig)
	}
	unlock, err := m.lock(ctx)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	prev, connected, err := m.Connected(ctx)
	if err != nil {
		return Result{}, err
	}
	var owned []Record
	if _, err := m.load(ctx, ownedKey, &owned); err != nil {
		return Result{}, err
	}
	zones, err := m.savedZones(ctx)
	if err != nil {
		return Result{}, err
	}
	if len(owned)+len(zones) > 0 && (prev.Kind != s.Kind || prev.URL != s.URL || prev.Zone != s.Zone) {
		return Result{}, ErrOtherServer
	}
	secret := in.Secret
	// The stored credential is only ever sent to the server it was given for.
	if secret == "" && connected && prev.sameServer(s) {
		if secret, err = m.secret(ctx, s); err != nil {
			return Result{}, err
		}
	}
	j, err := m.plan(ctx, s, secret, planReview)
	if err != nil {
		return Result{}, err
	}
	defer j.close(ctx)
	out := Result{DryRun: !ok.Confirm, Plan: j.view}
	if !ok.Confirm {
		return out, nil
	}
	if ok.Hash != j.view.Hash {
		out.DryRun = true
		return out, ErrPlanChanged
	}
	j.s.ConnectedBy, j.s.ConnectedAt = ok.Actor, time.Now().UTC()
	if err := m.saveSecret(ctx, s, secret); err != nil {
		return Result{}, err
	}
	if err := m.store(ctx, stateKey, j.s, ok.Actor); err != nil {
		return Result{}, err
	}
	// A failed write is part of the run: the connection is saved and the schedule tries again.
	run, _ := m.apply(ctx, j, TriggerConnect, ok.Actor)
	out.Run = &run
	return out, nil
}

// Sync previews or runs one sync for a person.
func (m *Manager) Sync(ctx context.Context, ok Confirm) (Result, error) {
	unlock, err := m.lock(ctx)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	j, err := m.planSaved(ctx, planReview)
	if err != nil {
		return Result{}, err
	}
	defer j.close(ctx)
	out := Result{DryRun: !ok.Confirm, Plan: j.view}
	if !ok.Confirm {
		return out, nil
	}
	if ok.Hash != j.view.Hash {
		out.DryRun = true
		return out, ErrPlanChanged
	}
	run, _ := m.apply(ctx, j, TriggerSync, ok.Actor)
	out.Run = &run
	return out, nil
}

func (m *Manager) planSaved(ctx context.Context, mode planMode) (*job, error) {
	s, connected, err := m.Connected(ctx)
	if err != nil {
		return nil, err
	}
	if !connected {
		return nil, ErrNotConnected
	}
	secret, err := m.secret(ctx, s)
	if err != nil {
		return nil, err
	}
	return m.plan(ctx, s, secret, mode)
}

// Tick is one scheduled sync, on behalf of the person who connected the server.
func (m *Manager) Tick(ctx context.Context) error {
	unlock, err := m.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	j, err := m.planSaved(ctx, planSchedule)
	if errors.Is(err, ErrNotConnected) {
		return nil
	}
	if err != nil {
		if s, connected, lerr := m.Connected(ctx); lerr == nil && connected && ctx.Err() == nil {
			m.finish(ctx, s, Run{Trigger: TriggerSchedule, Actor: s.ConnectedBy, Added: []Record{}, Removed: []Record{}, Conflicts: []Taken{}, Skipped: []string{}, Pending: []Held{}}, err)
		}
		return err
	}
	defer j.close(ctx)
	_, err = m.apply(ctx, j, TriggerSchedule, j.s.ConnectedBy)
	// One refused record is in the run; it must not slow the schedule for the other names.
	if errors.As(err, new(recordError)) {
		return nil
	}
	return err
}

// Disconnect previews or removes every own record, then the credential. With
// force it forgets a server that no longer answers or refuses a removal, and reports
// what stays on it.
func (m *Manager) Disconnect(ctx context.Context, ok Confirm, force bool) (Result, error) {
	unlock, err := m.lock(ctx)
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	s, connected, err := m.Connected(ctx)
	if err != nil {
		return Result{}, err
	}
	if !connected {
		return Result{}, ErrNotConnected
	}
	j, err := m.planSaved(ctx, planRemove)
	if err != nil {
		if !force {
			return Result{}, err
		}
		return m.forget(ctx, s, ok)
	}
	defer j.close(ctx)
	out := Result{DryRun: !ok.Confirm, Plan: j.view}
	if !ok.Confirm {
		return out, nil
	}
	if ok.Hash != j.view.Hash {
		out.DryRun = true
		return out, ErrPlanChanged
	}
	run, err := m.apply(ctx, j, TriggerDisconnect, ok.Actor)
	out.Run = &run
	if err != nil && !force {
		return out, nil //nolint:nilerr // the run carries the error and the connection stays
	}
	if err != nil {
		if out.Leftover, out.LeftoverZones, err = m.leftover(ctx); err != nil {
			return out, err
		}
	}
	return out, m.clear(ctx, ok.Actor)
}

// leftover is what Levelrail still has on the server.
func (m *Manager) leftover(ctx context.Context) ([]Record, []string, error) {
	ctx = context.WithoutCancel(ctx)
	left := []Record{}
	if _, err := m.load(ctx, ownedKey, &left); err != nil {
		return nil, nil, err
	}
	zones, err := m.savedZones(ctx)
	return left, zones, err
}

// forget drops the connection without reaching the server; the plan lists what stays behind.
func (m *Manager) forget(ctx context.Context, s Settings, ok Confirm) (Result, error) {
	left, zones, err := m.leftover(ctx)
	if err != nil {
		return Result{}, err
	}
	view := View{Add: []Record{}, Remove: []Record{}, Conflicts: []Taken{}, Present: left, Skipped: []string{}, NewZones: []string{}, Pending: []Held{}}
	view.Hash = viewHash(s, true, view)
	out := Result{DryRun: !ok.Confirm, Plan: view, Leftover: left, LeftoverZones: zones}
	if !ok.Confirm {
		return out, nil
	}
	if ok.Hash != view.Hash {
		out.DryRun = true
		return out, ErrPlanChanged
	}
	run := m.finish(ctx, s, Run{Trigger: TriggerDisconnect, Actor: ok.Actor, Added: []Record{}, Removed: []Record{}, Conflicts: []Taken{}, Skipped: []string{}, Pending: []Held{}}, nil)
	out.Run = &run
	return out, m.clear(ctx, ok.Actor)
}

func (m *Manager) clear(ctx context.Context, actor string) error {
	// The list goes first: a list without a connection would block the next connect.
	if err := m.store(ctx, ownedKey, nil, actor); err != nil {
		return err
	}
	for _, key := range []string{approvedKey, zonesKey} {
		if err := m.store(ctx, key, nil, actor); err != nil {
			return err
		}
	}
	// The connection goes last, so a credential that could not be deleted can be tried again.
	if m.d.DeleteSecrets != nil {
		if err := m.d.DeleteSecrets(context.WithoutCancel(ctx), secretsService); err != nil {
			return fmt.Errorf("landns: delete the stored credential: %w", err)
		}
	}
	return m.store(ctx, stateKey, nil, actor)
}
