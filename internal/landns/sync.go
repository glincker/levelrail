package landns

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/libdns/libdns"

	"github.com/glincker/levelrail/internal/dnsrecords"
)

// Conflict is a wanted name that somebody else's entry already holds, or that
// Levelrail must not write for the reason in Note.
type Conflict struct {
	Want libdns.RR
	Have []libdns.RR
	Note string
}

// Changes is what Apply would do in one zone. Owned is the list to keep
// afterwards: only records Levelrail created. Present are wanted records that
// somebody else already made, which stay theirs.
type Changes struct {
	Add       []libdns.RR
	Remove    []libdns.RR
	Conflicts []Conflict
	Present   []libdns.RR
	Owned     []libdns.RR
	// NewZones are zones the server gets for added names.
	NewZones []string
}

// recordError means some records failed and every other one was still tried.
type recordError struct{ error }

func (e recordError) Unwrap() error { return e.error }

// Plan compares the wanted records with what the server holds. owned is the
// saved list of records Levelrail created; nothing outside it is ever removed,
// and a name with any other entry is left alone.
func Plan(zone string, current []libdns.Record, want, owned []libdns.RR) (Changes, error) {
	// ref: 57110d2b7411
	var out Changes
	have := map[entry]bool{}
	var order []entry
	for _, r := range current {
		rr := r.RR()
		e, err := toEntry(zone, rr)
		if err != nil {
			// Still counts as a taken name, even if it is a form we would not write.
			e = entry{name: rr.Name, typ: rr.Type, value: rr.Data}
			if abs, aerr := toEntry(zone, libdns.RR{Name: rr.Name, Type: "CNAME", Data: "x"}); aerr == nil {
				e.name = abs.name
			}
		}
		have[e] = true
		order = append(order, e)
	}
	mine := map[entry]bool{}
	for _, rr := range owned {
		e, err := toEntry(zone, rr)
		if err != nil {
			return Changes{}, fmt.Errorf("landns: saved record: %w", err)
		}
		mine[e] = true
	}
	wanted := map[entry]bool{}
	for _, rr := range want {
		e, err := toEntry(zone, rr)
		if err != nil {
			return Changes{}, err
		}
		if wanted[e] {
			continue
		}
		wanted[e] = true
		var foreign []libdns.RR
		for _, h := range order {
			// Pi-hole and AdGuard Home accept a second value for a name, which would mix with theirs.
			if h.name == e.name && !mine[h] && h != e {
				foreign = append(foreign, relative(zone, h))
			}
		}
		switch {
		case len(foreign) > 0:
			out.Conflicts = append(out.Conflicts, Conflict{Want: rr, Have: foreign})
		case !have[e]:
			out.Add = append(out.Add, rr)
		case mine[e]:
			out.Owned = append(out.Owned, rr)
		default:
			out.Present = append(out.Present, rr)
		}
	}
	for _, rr := range owned {
		e, _ := toEntry(zone, rr)
		switch {
		case !have[e]:
		case !wanted[e]:
			out.Remove = append(out.Remove, rr)
		case !slices.Contains(out.Owned, rr):
			// Wanted but in conflict now: it stays ours so it can be removed later.
			out.Owned = append(out.Owned, rr)
		}
	}
	return out, nil
}

func relative(zone string, e entry) libdns.RR {
	return libdns.RR{Name: libdns.RelativeName(e.name+".", dnsrecords.NormalizeName(zone)+"."), Type: e.typ, Data: e.value}
}

// Apply runs a plan, removals first. save stores the owned list: before the
// first new record is written, so a crash cannot orphan one, and at the end,
// also when a write failed. A record whose write got no clear answer stays
// owned, and the next plan keeps, repeats or drops it.
func Apply(ctx context.Context, c *Client, zone string, p Changes, save func([]libdns.RR) error) (Changes, error) {
	if len(p.Add) > 0 {
		if err := save(slices.Concat(p.Owned, p.Remove, p.Add)); err != nil {
			p.Owned, p.Add, p.Remove = slices.Concat(p.Owned, p.Remove), nil, nil
			return p, err
		}
	}
	p, err := write(ctx, c, zone, p)
	if !errors.Is(err, ErrUnauthorized) {
		if serr := c.sweep(ctx); serr != nil {
			serr = fmt.Errorf("landns: remove an empty zone: %w", serr)
			if onlyThisRecord(serr) && (err == nil || errors.As(err, new(recordError))) {
				err = recordError{errors.Join(err, serr)}
			} else {
				// Text only for the first error: a recordError inside would hide the server failure.
				if err != nil {
					serr = fmt.Errorf("%w (%s)", serr, err.Error())
				}
				err = serr
			}
		}
	}
	if serr := save(p.Owned); serr != nil {
		if err != nil {
			serr = fmt.Errorf("%w (%s)", serr, err.Error())
		}
		return p, serr
	}
	return p, err
}

// write goes on after a record the server refuses and stops when the server itself fails.
func write(ctx context.Context, c *Client, zone string, p Changes) (Changes, error) {
	p.Owned = slices.Clone(p.Owned)
	var removed, added []libdns.RR
	var first error
	failed := 0
	note := func(err error) {
		if failed++; first == nil {
			first = err
		}
	}
	kept := map[string]bool{}
	for i, rr := range p.Remove {
		_, err := c.DeleteRecords(ctx, zone, []libdns.Record{rr})
		switch {
		case err == nil:
			removed = append(removed, rr)
		case onlyThisRecord(err):
			p.Owned = append(p.Owned, rr)
			kept[rr.Name] = true
			note(err)
		default:
			p.Owned = append(p.Owned, p.Remove[i:]...)
			p.Remove, p.Add = removed, nil
			return p, errors.Join(err, first)
		}
	}
	p.Remove = removed
	for _, rr := range p.Add {
		// The old value is still there, and a second one would mix with it.
		if kept[rr.Name] {
			continue
		}
		_, err := c.AppendRecords(ctx, zone, []libdns.Record{rr})
		if err == nil || !notWritten(err) {
			p.Owned = append(p.Owned, rr)
		}
		switch {
		case err == nil:
			added = append(added, rr)
		case onlyThisRecord(err):
			note(err)
		default:
			p.Add = added
			return p, errors.Join(err, first)
		}
	}
	p.Add = added
	switch {
	case failed == 0:
		return p, nil
	case failed > 1:
		first = fmt.Errorf("%w (and %d more)", first, failed-1)
	}
	return p, recordError{first}
}

func notWritten(err error) bool {
	return errors.Is(err, errRefused) || errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrInvalidRecord)
}
