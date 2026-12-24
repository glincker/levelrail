package landns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/libdns/libdns"

	"github.com/glincker/levelrail/internal/dnsrecords"
)

const (
	technitiumOurs = "levelrail"
	defaultTTL     = 5 * time.Minute
)

// technitium uses the Technitium HTTP API. A name outside every existing zone
// gets its own zone, so no parent domain is taken over.
type technitium struct {
	t     *transport
	token string

	// seen are the zones of the last list. own are the zones Levelrail created, and check
	// the names among them that may be empty now.
	seen  []string
	own   []string
	check map[string]bool
	// create holds the zones the last plan showed. No other zone is ever created.
	create map[string]bool
}

type technitiumZone struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Internal bool   `json:"internal"`
}

type technitiumRecord struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	RData struct {
		IPAddress string `json:"ipAddress"`
		CNAME     string `json:"cname"`
	} `json:"rData"`
}

// call posts a form, so the token never appears in a URL or an access log.
func (s *technitium) call(ctx context.Context, path string, form url.Values, out any) error {
	// ref: 633e1148191c
	if form == nil {
		form = url.Values{}
	}
	form.Set("token", s.token)
	var env struct {
		Status   string          `json:"status"`
		Error    string          `json:"errorMessage"`
		Response json.RawMessage `json:"response"`
	}
	if err := s.t.do(ctx, http.MethodPost, path, nil, form, &env); err != nil {
		return err
	}
	switch env.Status {
	case "ok":
	case "invalid-token":
		return ErrUnauthorized
	default:
		return fmt.Errorf("%w: %s", errRefused, strings.ReplaceAll(env.Error, s.token, "[token]"))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Response, out); err != nil {
		return fmt.Errorf("landns: technitium answer: %w", err)
	}
	return nil
}

func (s *technitium) allZones(ctx context.Context) ([]technitiumZone, error) {
	var out struct {
		Zones []technitiumZone `json:"zones"`
	}
	err := s.call(ctx, "/api/zones/list", nil, &out)
	return out.Zones, err
}

func (s *technitium) records(ctx context.Context, zone string) ([]technitiumRecord, error) {
	var out struct {
		Records []technitiumRecord `json:"records"`
	}
	err := s.call(ctx, "/api/zones/records/get", url.Values{"domain": {zone}, "zone": {zone}, "listZone": {"true"}}, &out)
	return out.Records, err
}

func inZone(name, zone string) bool { return name == zone || strings.HasSuffix(name, "."+zone) }

// planZones names every zone the added records need. The connected zone is never created:
// an empty authoritative one would hide every other name under it.
func (s *technitium) planZones(connected string, p *Changes) {
	name := func(rr libdns.RR) string {
		return dnsrecords.NormalizeName(libdns.AbsoluteName(rr.Name, connected+"."))
	}
	zones := slices.Clone(s.seen)
	s.create = map[string]bool{}
	var add []libdns.RR
	for _, rr := range p.Add {
		n := name(rr)
		if !slices.ContainsFunc(zones, func(z string) bool { return inZone(n, z) }) {
			if n == connected {
				p.Conflicts = append(p.Conflicts, Conflict{Want: rr, Note: "no zone on Technitium, create it there first"})
				continue
			}
			zones, s.create[n], p.NewZones = append(zones, n), true, append(p.NewZones, n)
		}
		add = append(add, rr)
	}
	p.Add = add
}

// zoneFor returns the longest zone that holds name.
func (s *technitium) zoneFor(ctx context.Context, name string) (technitiumZone, bool, error) {
	zones, err := s.allZones(ctx)
	if err != nil {
		return technitiumZone{}, false, err
	}
	var best technitiumZone
	for _, z := range zones {
		if inZone(name, z.Name) && len(z.Name) > len(best.Name) {
			best = z
		}
	}
	return best, best.Name != "", nil
}

func (s *technitium) test(ctx context.Context) error {
	_, err := s.allZones(ctx)
	return err
}

func (s *technitium) list(ctx context.Context, connected string) ([]entry, error) {
	zones, err := s.allZones(ctx)
	if err != nil {
		return nil, err
	}
	var out []entry
	s.seen, s.check = nil, map[string]bool{}
	for _, z := range zones {
		s.seen = append(s.seen, z.Name)
	}
	s.own = slices.DeleteFunc(s.own, func(z string) bool { return !slices.Contains(s.seen, z) })
	for _, z := range zones {
		if z.Internal || z.Type != "Primary" || (!inZone(z.Name, connected) && !inZone(connected, z.Name)) {
			continue
		}
		recs, err := s.records(ctx, z.Name)
		if err != nil {
			return nil, err
		}
		s.check[z.Name] = emptyZone(recs)
		for _, r := range recs {
			switch r.Type {
			case "A", "AAAA":
				out = append(out, newEntry(r.Name, r.RData.IPAddress))
			case "CNAME":
				out = append(out, newEntry(r.Name, r.RData.CNAME))
			}
		}
	}
	return out, nil
}

func technitiumForm(zone string, e entry) url.Values {
	form := url.Values{"zone": {zone}, "domain": {e.name}, "type": {e.typ}}
	if e.typ == "CNAME" {
		form.Set("cname", e.value)
	} else {
		form.Set("ipAddress", e.value)
	}
	return form
}

func (s *technitium) add(ctx context.Context, e entry, ttl time.Duration) error {
	zone, ok, err := s.zoneFor(ctx, e.name)
	if err != nil {
		return err
	}
	switch {
	case !ok:
		if e.typ == "CNAME" {
			return fmt.Errorf("%w: a CNAME needs an existing zone on Technitium", ErrInvalidRecord)
		}
		if !s.create[e.name] {
			return fmt.Errorf("%w: this name needs a new zone that the plan did not show", errRefused)
		}
		if err := s.call(ctx, "/api/zones/create", url.Values{"zone": {e.name}, "type": {"Primary"}}, nil); err != nil {
			if !notWritten(err) {
				s.created(e.name)
			}
			return err
		}
		s.created(e.name)
		zone = technitiumZone{Name: e.name}
	case zone.Internal || zone.Type != "Primary":
		return fmt.Errorf("%w: the zone for this name on Technitium is not a primary zone", errRefused)
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	form := technitiumForm(zone.Name, e)
	form.Set("ttl", strconv.Itoa(int(ttl.Seconds())))
	form.Set("comments", technitiumOurs)
	return s.call(ctx, "/api/zones/records/add", form, nil)
}

func (s *technitium) created(zone string) {
	s.own = append(s.own, zone)
	s.check[zone] = true
}

func emptyZone(recs []technitiumRecord) bool {
	return !slices.ContainsFunc(recs, func(r technitiumRecord) bool { return r.Type != "SOA" && r.Type != "NS" })
}

func (s *technitium) ownZones(zones []string) { s.own = slices.Clone(zones) }

func (s *technitium) zones() []string { return slices.Clone(s.own) }

func (s *technitium) sweep(ctx context.Context) error {
	var errs error
	for _, z := range slices.Clone(s.own) {
		if !s.check[z] {
			continue
		}
		recs, err := s.records(ctx, z)
		if err == nil && emptyZone(recs) {
			if err = s.call(ctx, "/api/zones/delete", url.Values{"zone": {z}}, nil); err == nil {
				s.own = slices.DeleteFunc(s.own, func(o string) bool { return o == z })
			}
		}
		if err != nil && !onlyThisRecord(err) {
			return err
		}
		errs = errors.Join(errs, err)
	}
	return errs
}

func (s *technitium) remove(ctx context.Context, e entry) error {
	zone, ok, err := s.zoneFor(ctx, e.name)
	if err != nil || !ok {
		return err
	}
	before, err := s.records(ctx, zone.Name)
	if err != nil {
		return err
	}
	found := false
	for _, r := range before {
		value := r.RData.IPAddress
		if r.Type == "CNAME" {
			value = r.RData.CNAME
		}
		found = found || (r.Type == e.typ && newEntry(r.Name, value) == e)
	}
	if !found {
		return nil
	}
	s.check[zone.Name] = true
	return s.call(ctx, "/api/zones/records/delete", technitiumForm(zone.Name, e), nil)
}

func (s *technitium) close(context.Context) error { return nil }
