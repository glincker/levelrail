package maildelivery

import (
	"context"
	"net/netip"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/mailrecords"
)

type spfVerdict int

const (
	spfDenied spfVerdict = iota
	spfAllowed
	spfUnsure
)

// maxSPFLookups is above the limit of ten that receivers use, and only ends a loop.
const maxSPFLookups = 20

// spfWalk follows one domain's SPF record for one address. It ends as unsure at
// the first part it cannot read: receivers stop there with an error too, so a
// later term that allows the address does not help.
type spfWalk struct {
	r       mailrecords.Resolver
	ip      netip.Addr
	lookups int
}

func (w *spfWalk) eval(ctx context.Context, domain string) spfVerdict {
	// ref: e21520a4ba4c
	if w.lookups++; w.lookups > maxSPFLookups {
		return spfUnsure
	}
	txts, err := w.r.LookupTXT(ctx, domain)
	if err != nil {
		return spfUnsure
	}
	record := ""
	for _, t := range txts {
		if f := strings.Fields(strings.ToLower(t)); len(f) > 0 && f[0] == "v=spf1" {
			record = strings.Join(f[1:], " ")
			break
		}
	}
	if record == "" {
		return spfUnsure
	}
	redirect := ""
	for _, term := range strings.Fields(record) {
		if v, ok := strings.CutPrefix(term, "redirect="); ok {
			redirect = v
			continue
		}
		allow := true
		if strings.ContainsRune("+-~?", rune(term[0])) {
			allow, term = term[0] == '+', term[1:]
		}
		match, known := w.matches(ctx, domain, term)
		if !known {
			return spfUnsure
		}
		if !match {
			continue
		}
		if allow {
			return spfAllowed
		}
		return spfDenied
	}
	if redirect != "" {
		return w.eval(ctx, redirect)
	}
	return spfDenied
}

func (w *spfWalk) matches(ctx context.Context, domain, term string) (match, known bool) {
	name, arg, _ := strings.Cut(term, ":")
	bits := ""
	if name != "ip4" && name != "ip6" {
		if arg == "" {
			name, bits, _ = strings.Cut(name, "/")
			arg = domain
		} else {
			arg, bits, _ = strings.Cut(arg, "/")
		}
	}
	if strings.Contains(arg, "%") {
		return false, false
	}
	switch name {
	case "all":
		return true, true
	case "ip4", "ip6":
		if p, err := netip.ParsePrefix(arg); err == nil {
			return p.Contains(w.ip), true
		}
		a, err := netip.ParseAddr(arg)
		return err == nil && a == w.ip, err == nil
	case "a":
		return w.host(ctx, arg, bits)
	case "mx":
		if w.lookups++; w.lookups > maxSPFLookups {
			return false, false
		}
		mx, err := w.r.LookupMX(ctx, arg)
		if err != nil {
			return false, !lookupFailed(err)
		}
		known = true
		for _, m := range mx {
			hit, ok := w.host(ctx, strings.TrimSuffix(m.Host, "."), bits)
			if hit {
				return true, true
			}
			known = known && ok
		}
		return false, known
	case "include":
		v := w.eval(ctx, arg)
		return v == spfAllowed, v != spfUnsure
	}
	// Modifiers such as exp= never match; ptr and exists depend on more than the address.
	return false, strings.Contains(term, "=")
}

// host reports whether one of the host's addresses, widened by the term's prefix, covers the address.
func (w *spfWalk) host(ctx context.Context, host, bits string) (match, known bool) {
	if w.lookups++; w.lookups > maxSPFLookups {
		return false, false
	}
	ips, err := w.r.LookupHost(ctx, host)
	if err != nil {
		return false, !lookupFailed(err)
	}
	// The prefix is written "24//64": IPv4 first, IPv6 after two slashes.
	v4, v6, _ := strings.Cut(bits, "//")
	if rest, ok := strings.CutPrefix(bits, "/"); ok {
		v4, v6 = "", rest
	}
	if w.ip.Is6() {
		v4 = v6
	}
	for _, s := range ips {
		a, err := netip.ParseAddr(s)
		if err != nil || a.Unmap().Is4() != w.ip.Is4() {
			continue
		}
		size := a.Unmap().BitLen()
		if n, err := strconv.Atoi(v4); err == nil && n >= 0 && n <= size {
			size = n
		}
		if p, err := a.Unmap().Prefix(size); err == nil && p.Contains(w.ip) {
			return true, true
		}
	}
	return false, true
}
