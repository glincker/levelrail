// Package landns writes app names into a DNS server on the user's own network:
// Pi-hole, AdGuard Home, Technitium, OPNsense, MikroTik or UniFi. A Client satisfies libdns's get, append
// and delete interfaces. It has no SetRecords on purpose: nothing here may
// replace an entry that somebody else made.
package landns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/libdns/libdns"

	"github.com/glincker/levelrail/internal/dnsrecords"
)

// Kind names one supported DNS server.
type Kind string

// Supported servers.
const (
	KindPiHole     Kind = "pihole"
	KindAdGuard    Kind = "adguard"
	KindTechnitium Kind = "technitium"
	KindOPNsense   Kind = "opnsense"
	KindMikroTik   Kind = "mikrotik"
	KindUniFi      Kind = "unifi"
)

const requestTimeout = 15 * time.Second

var (
	// ErrUnauthorized means the server refused the credential.
	ErrUnauthorized = errors.New("landns: the DNS server refused the credential")
	// ErrInvalidRecord means a record cannot be written as an exact local entry.
	ErrInvalidRecord = errors.New("landns: invalid record")
	// ErrInvalidConfig means the connection details cannot be used.
	ErrInvalidConfig = errors.New("landns: invalid connection")
	// errRefused means the server answered and did not do it.
	errRefused = errors.New("landns: refused by the server")
)

// Config is one server connection. Secret is the Pi-hole app password, the
// AdGuard Home password or the Technitium API token, read from the secrets store.
type Config struct {
	Kind     Kind
	URL      string
	Username string
	Secret   string `json:"-"`
}

// String keeps the secret out of formatted output.
func (c Config) String() string { return fmt.Sprintf("%s %s", c.Kind, c.URL) }

// LogValue keeps the secret out of structured logs.
func (c Config) LogValue() slog.Value { return slog.StringValue(c.String()) }

// entry is one local record with a normalized absolute name.
type entry struct {
	name, typ, value string
}

type backend interface {
	test(ctx context.Context) error
	// list returns every entry under zone; others may be included.
	list(ctx context.Context, zone string) ([]entry, error)
	add(ctx context.Context, e entry, ttl time.Duration) error
	remove(ctx context.Context, e entry) error
	close(ctx context.Context) error
}

// Client talks to one DNS server.
type Client struct{ b backend }

var (
	_ libdns.RecordGetter   = (*Client)(nil)
	_ libdns.RecordAppender = (*Client)(nil)
	_ libdns.RecordDeleter  = (*Client)(nil)
)

// cleanURL refuses a URL that could carry a credential into a log line.
func cleanURL(raw string) (string, error) {
	// ref: 05f02279d034
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: the server URL must be http or https without credentials or a query", ErrInvalidConfig)
	}
	return u.String(), nil
}

// New returns a client over base, which must be a guarded client: the server
// URL is user input. base is copied, never changed.
func New(cfg Config, base *http.Client) (*Client, error) {
	u, err := cleanURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	if cfg.Secret == "" {
		return nil, ErrUnauthorized
	}
	guarded := *base
	hc := &guarded
	hc.Timeout = requestTimeout
	// A redirect could carry the password or session header to another host.
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	t := &transport{base: u, http: hc}
	switch cfg.Kind {
	case KindPiHole:
		return &Client{b: &piHole{t: t, password: cfg.Secret}}, nil
	case KindAdGuard:
		return &Client{b: &adGuard{t: t, user: cfg.Username, password: cfg.Secret}}, nil
	case KindTechnitium:
		return &Client{b: &technitium{t: t, token: cfg.Secret}}, nil
	case KindOPNsense:
		return &Client{b: &opnsense{t: t, key: cfg.Username, secret: cfg.Secret}}, nil
	case KindMikroTik:
		return &Client{b: &mikrotik{t: t, user: cfg.Username, password: cfg.Secret}}, nil
	case KindUniFi:
		return &Client{b: &unifi{t: t, key: cfg.Secret}}, nil
	}
	return nil, fmt.Errorf("%w: the server kind must be pihole, adguard, technitium, opnsense, mikrotik or unifi", ErrInvalidConfig)
}

// Test checks that the server answers and accepts the credential.
func (c *Client) Test(ctx context.Context) error { return c.b.test(ctx) }

// Close ends the server session, if the server keeps one.
func (c *Client) Close(ctx context.Context) error { return c.b.close(ctx) }

// GetRecords lists the A, AAAA and CNAME entries under zone.
func (c *Client) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	all, err := c.b.list(ctx, dnsrecords.NormalizeName(zone))
	if err != nil {
		return nil, err
	}
	suffix := dnsrecords.NormalizeName(zone)
	var out []libdns.Record
	for _, e := range all {
		if e.name == suffix || strings.HasSuffix(e.name, "."+suffix) {
			out = append(out, libdns.RR{Name: libdns.RelativeName(e.name+".", suffix+"."), Type: e.typ, Data: e.value})
		}
	}
	return out, nil
}

// zonePlanner is a backend that may have to create a zone to hold a name.
type zonePlanner interface {
	planZones(connected string, p *Changes)
	// ownZones sets the zones created earlier, before the first list; zones returns those that still exist.
	ownZones(zones []string)
	zones() []string
	// sweep deletes own zones that hold no record any more.
	sweep(ctx context.Context) error
}

// OwnZones tells the client which zones Levelrail created on this server.
func (c *Client) OwnZones(zones []string) {
	if zp, ok := c.b.(zonePlanner); ok {
		zp.ownZones(zones)
	}
}

// Zones returns the zones Levelrail created that are still on the server.
func (c *Client) Zones() []string {
	if zp, ok := c.b.(zonePlanner); ok {
		return zp.zones()
	}
	return nil
}

// sweep also runs for a cancelled request: an empty zone would answer for its name with nothing.
func (c *Client) sweep(ctx context.Context) error {
	zp, ok := c.b.(zonePlanner)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), requestTimeout)
	defer cancel()
	return zp.sweep(ctx)
}

// Plan is the package Plan plus the zones this server would need. current must come from GetRecords.
func (c *Client) Plan(zone string, current []libdns.Record, want, owned []libdns.RR) (Changes, error) {
	p, err := Plan(zone, current, want, owned)
	if zp, ok := c.b.(zonePlanner); ok && err == nil {
		zp.planZones(dnsrecords.NormalizeName(zone), &p)
	}
	return p, err
}

// AppendRecords adds exact entries and returns those it added before any error.
// It does not look for existing names: use Plan and Apply to stay clear of other entries.
func (c *Client) AppendRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	var done []libdns.Record
	for _, r := range recs {
		e, err := toEntry(zone, r)
		if err != nil {
			return done, err
		}
		if err := c.b.add(ctx, e, r.RR().TTL); err != nil {
			return done, fmt.Errorf("landns: add %s: %w", e.name, err)
		}
		done = append(done, r)
	}
	return done, nil
}

// DeleteRecords removes exact name, type and value matches only: the libdns
// "empty means any" form is refused.
func (c *Client) DeleteRecords(ctx context.Context, zone string, recs []libdns.Record) ([]libdns.Record, error) {
	var done []libdns.Record
	for _, r := range recs {
		e, err := toEntry(zone, r)
		if err != nil {
			return done, err
		}
		if err := c.b.remove(ctx, e); err != nil {
			return done, fmt.Errorf("landns: remove %s: %w", e.name, err)
		}
		done = append(done, r)
	}
	return done, nil
}

func toEntry(zone string, r libdns.Record) (entry, error) {
	rr := r.RR()
	z := dnsrecords.NormalizeName(zone)
	e := entry{
		name:  dnsrecords.NormalizeName(libdns.AbsoluteName(rr.Name, z+".")),
		typ:   strings.ToUpper(rr.Type),
		value: normalizeValue(rr.Type, rr.Data),
	}
	if !validName(e.name) {
		return entry{}, fmt.Errorf("%w: %q is not an exact host name (wildcards are not supported)", ErrInvalidRecord, e.name)
	}
	ip, ipErr := netip.ParseAddr(e.value)
	switch {
	case e.typ == "A" && ipErr == nil && ip.Is4():
	case e.typ == "AAAA" && ipErr == nil && ip.Is6() && ip.Zone() == "":
	case e.typ == "CNAME" && ipErr != nil && validName(e.value):
	default:
		return entry{}, fmt.Errorf("%w: %s %q", ErrInvalidRecord, e.typ, e.value)
	}
	return e, nil
}

// validName also keeps spaces, commas and slashes out of the list formats.
func validName(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return false
		}
	}
	return true
}

func normalizeValue(typ, v string) string {
	if ip, err := netip.ParseAddr(strings.TrimSpace(v)); err == nil {
		return ip.String()
	}
	if strings.EqualFold(typ, "CNAME") {
		return dnsrecords.NormalizeName(v)
	}
	return strings.TrimSpace(v)
}

// valueType reads the record type from a value, for servers that store none.
func valueType(v string) string {
	ip, err := netip.ParseAddr(v)
	switch {
	case err != nil:
		return "CNAME"
	case ip.Is4():
		return "A"
	}
	return "AAAA"
}

func newEntry(name, value string) entry {
	typ := valueType(value)
	return entry{name: dnsrecords.NormalizeName(name), typ: typ, value: normalizeValue(typ, value)}
}
