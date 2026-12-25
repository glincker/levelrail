package mailrecords

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dnsstatus"
	"github.com/glincker/levelrail/internal/dnszones"
)

// Plan actions.
const (
	ActionAdd       = "add"
	ActionUnchanged = "unchanged"
	ActionReplace   = "replace"
	ActionRefused   = "refused"
)

// Errors Apply returns so callers can map them to a status.
var (
	ErrStalePlan = errors.New("the zone or the request changed since the plan was made; run plan again")
	ErrBlocked   = errors.New("the plan is blocked; fix the refusals or list the record types in replace_existing")
)

// PlanOptions controls what a plan may overwrite. The default is add-only.
type PlanOptions struct {
	ReplaceExisting []string `json:"replace_existing,omitempty"`
	// Only limits the plan to these record kinds and makes it a repair: an
	// existing SPF record keeps every term it has.
	Only []string `json:"only,omitempty"`
}

// Change is one record set in a plan. Set is the full desired content.
type Change struct {
	Action  string              `json:"action"`
	Kind    string              `json:"kind"`
	Set     dnszones.RecordSet  `json:"set"`
	Before  *dnszones.RecordSet `json:"before,omitempty"`
	Removed []string            `json:"removed,omitempty"`
	Reason  string              `json:"reason,omitempty"`
}

// PlanResult is the dry-run diff. Hash pins it so a stale plan cannot be applied.
type PlanResult struct {
	Domain    string   `json:"domain"`
	Provider  string   `json:"provider,omitempty"`
	Hash      string   `json:"hash"`
	Changes   []Change `json:"changes"`
	Notes     []Note   `json:"notes,omitempty"`
	Refusals  []string `json:"refusals,omitempty"`
	Replacing []string `json:"replacing,omitempty"`
	Only      []string `json:"only,omitempty"`
	// Shadowed lists proxied records that would hide a mail host; they also block the plan.
	Shadowed []string       `json:"shadowed,omitempty"`
	Summary  map[string]int `json:"summary"`
	Blocked  bool           `json:"blocked"`
	// ToAdd holds the status ids an apply writes; live records are never in it.
	ToAdd []string `json:"to_add"`
	dnsstatus.Status
}

// NormalizeReplace validates and canonicalizes the record kinds a caller may replace.
func NormalizeReplace(in []string) ([]string, error) { return normalizeKinds("replace_existing", in) }

// NormalizeOnly validates and canonicalizes the record kinds a plan is limited to.
func NormalizeOnly(in []string) ([]string, error) { return normalizeKinds("only", in) }

func normalizeKinds(field string, in []string) ([]string, error) {
	var out []string
	for _, k := range in {
		k = strings.ToUpper(strings.TrimSpace(k))
		if k == "" {
			continue
		}
		if !slices.Contains(kindOrder, k) {
			return nil, fmt.Errorf("%s %q is not one of %s", field, k, strings.Join(kindOrder, ", "))
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out, nil
}

// ownedValue reports whether an existing value belongs to the record kind, so a
// shared TXT set (apex SPF next to verification tokens) is edited, not replaced.
func ownedValue(kind, typ, v string) bool {
	if typ != "TXT" {
		return true
	}
	l := strings.ToLower(strings.TrimSpace(v))
	switch kind {
	case KindSPF:
		return strings.HasPrefix(l, "v=spf1")
	case KindDMARC:
		return strings.HasPrefix(l, "v=dmarc1")
	case KindMTASTS:
		return strings.HasPrefix(l, "v=stsv1")
	case KindTLSRPT:
		return strings.HasPrefix(l, "v=tlsrptv1")
	}
	return true
}

func sameValue(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// Plan reads the zone and diffs the desired records against it without writing.
func Plan(ctx context.Context, p dnszones.Provider, zone dnszones.Zone, spec Spec, opts PlanOptions) (PlanResult, error) {
	if dnszones.NormalizeDomain(zone.Name) != spec.Domain {
		return PlanResult{}, fmt.Errorf("zone %q does not match domain %q", zone.Name, spec.Domain)
	}
	replace, err := NormalizeReplace(opts.ReplaceExisting)
	if err != nil {
		return PlanResult{}, err
	}
	only, err := NormalizeOnly(opts.Only)
	if err != nil {
		return PlanResult{}, err
	}
	desired, notes, err := Build(spec)
	if err != nil {
		return PlanResult{}, err
	}
	existing, err := p.ListRecordSets(ctx, zone)
	if err != nil {
		return PlanResult{}, fmt.Errorf("list records: %w", err)
	}
	if len(only) > 0 {
		desired = slices.DeleteFunc(desired, func(d Record) bool { return !slices.Contains(only, d.Kind) })
		for i := range desired {
			if desired[i].Kind == KindSPF {
				desired[i].Set.Values = keepSPFTerms(desired[i].Set, existing)
			}
		}
	}
	res := PlanResult{Domain: spec.Domain, Provider: p.Name(), Notes: notes, Replacing: replace, Only: only, Summary: map[string]int{}}
	res.Shadowed = proxiedShadows(desired, existing, zone.Name)
	res.Refusals = append(res.Refusals, res.Shadowed...)
	var writes []dnszones.RecordSet
	for _, d := range desired {
		// Mail never works through an HTTP proxy, so every record is DNS only.
		d.Set.Proxied = false
		d.Set.Comment = ManagedComment
		ch := diffOne(d, existing, replace)
		if ch.Action == ActionRefused {
			res.Refusals = append(res.Refusals, ch.Reason)
		}
		if ch.Action == ActionAdd || ch.Action == ActionReplace {
			writes = append(writes, ch.Set)
		}
		res.Changes = append(res.Changes, ch)
	}
	for _, c := range dnszones.BuildPlan(existing, writes, false, p.Capabilities()).Changes {
		for _, is := range c.Issues {
			if is.Severity == dnszones.SeverityError {
				res.Refusals = append(res.Refusals, fmt.Sprintf("%s %s: %s", c.Set.Name, c.Set.Type, is.Message))
			}
		}
	}
	for _, ch := range res.Changes {
		res.Summary[ch.Action]++
	}
	res.Blocked = len(res.Refusals) > 0
	res.Hash = planHash(res)
	zopts := dnsstatus.ZoneOptions{Shadow: ShadowNames(desired, spec.Domain), ProxyAware: p.Capabilities().Proxied}
	res.Status = dnsstatus.FromZone(Wants(desired, spec.Domain), ZoneSets(existing, zone.Name), zopts, time.Now())
	res.ToAdd = toAdd(res)
	return res, nil
}

// keepSPFTerms adds the wanted terms to the SPF record that is already there.
// Other senders of the domain stay allowed: only a record that lets everyone
// send gets a stricter ending.
func keepSPFTerms(want dnszones.RecordSet, existing []dnszones.RecordSet) []string {
	i := slices.IndexFunc(existing, func(e dnszones.RecordSet) bool { return e.Key() == want.Key() })
	if i < 0 || len(want.Values) != 1 {
		return want.Values
	}
	var kept, redirects []string
	all, exp := "", ""
	keep := func(term string) {
		if !slices.ContainsFunc(kept, func(k string) bool { return strings.EqualFold(k, term) }) {
			kept = append(kept, term)
		}
	}
	for _, v := range existing[i].Values {
		if !ownedValue(KindSPF, "TXT", v) {
			continue
		}
		ended, redirect := false, ""
		for _, term := range strings.Fields(v)[1:] {
			low := strings.ToLower(term)
			switch {
			case strings.HasPrefix(low, "exp="):
				exp = cmp.Or(exp, term)
			case ended:
				// Receivers read nothing after all, so neither may the new record.
			case strings.TrimLeft(low, "+-~?") == "all":
				ended = true
				if low == "all" || low == "+all" {
					term = "~all"
				}
				all = cmp.Or(all, term)
			case strings.HasPrefix(low, "redirect="):
				redirect = term[len("redirect="):]
			default:
				keep(term)
			}
		}
		if !ended && redirect != "" {
			redirects = append(redirects, redirect)
		}
	}
	if len(kept) == 0 && len(redirects) == 0 && all == "" {
		return want.Values
	}
	// One redirect can end the record, but only without an all. Any other becomes an include.
	last := all
	if last == "" && len(redirects) > 0 {
		last, redirects = "redirect="+redirects[0], redirects[1:]
	}
	for _, r := range redirects {
		keep("include:" + r)
	}
	last = cmp.Or(last, "~all")
	terms := strings.Fields(want.Values[0])
	hasIP := slices.ContainsFunc(terms, func(t string) bool { return strings.HasPrefix(t, "ip") })
	var added []string
	for _, t := range terms[1:] {
		// The address says the same as mx without using one of the ten lookups.
		if t == "~all" || (t == "mx" && hasIP) || slices.ContainsFunc(kept, func(k string) bool { return strings.EqualFold(strings.TrimPrefix(k, "+"), t) }) {
			continue
		}
		added = append(added, t)
	}
	out := append([]string{"v=spf1"}, added...)
	out = append(append(out, kept...), last)
	if exp != "" {
		out = append(out, exp)
	}
	return []string{strings.Join(out, " ")}
}

func diffOne(d Record, existing []dnszones.RecordSet, replace []string) Change {
	ch := Change{Action: ActionAdd, Kind: d.Kind, Set: d.Set}
	i := slices.IndexFunc(existing, func(e dnszones.RecordSet) bool { return e.Key() == d.Set.Key() })
	if i < 0 {
		return ch
	}
	before := existing[i]
	ch.Before = &before
	var owned, others []string
	for _, v := range before.Values {
		if ownedValue(d.Kind, d.Set.Type, v) {
			owned = append(owned, v)
		} else {
			others = append(others, v)
		}
	}
	if d.Set.Type == "TXT" {
		if len(owned) == 0 {
			ch.Set.Values = append(slices.Clone(others), d.Set.Values...)
			return ch
		}
		if len(owned) == len(d.Set.Values) && sameValue(owned[0], d.Set.Values[0]) {
			ch.Action = ActionUnchanged
			return ch
		}
	} else if allPresent(d.Set.Values, owned) {
		ch.Action = ActionUnchanged
		return ch
	}
	for _, v := range owned {
		if !slices.ContainsFunc(d.Set.Values, func(x string) bool { return sameValue(x, v) }) {
			ch.Removed = append(ch.Removed, v)
		}
	}
	if d.Set.Type == "TXT" {
		ch.Set.Values = append(slices.Clone(others), d.Set.Values...)
	}
	where := fmt.Sprintf("%s %s", d.Set.Name, d.Set.Type)
	if slices.Contains(replace, d.Kind) {
		ch.Action = ActionReplace
		ch.Reason = fmt.Sprintf("replaces %s", strings.Join(ch.Removed, " | "))
		return ch
	}
	ch.Action = ActionRefused
	ch.Reason = fmt.Sprintf("%s already has %s; add-only mode will not overwrite it. Add %q to replace_existing to replace it.", where, strings.Join(ch.Removed, " | "), d.Kind)
	if d.Kind == KindMX {
		ch.Reason = fmt.Sprintf("the domain already has MX records pointing elsewhere (%s); changing them reroutes live mail. Add MX to replace_existing only when you mean to move mail.", strings.Join(ch.Removed, " | "))
	}
	return ch
}

func allPresent(want, have []string) bool {
	for _, w := range want {
		if !slices.ContainsFunc(have, func(h string) bool { return sameValue(w, h) }) {
			return false
		}
	}
	return true
}

func planHash(r PlanResult) string {
	type pin struct {
		Action, Kind, Name, Type string
		Values, Before, Removed  []string
	}
	pins := make([]pin, 0, len(r.Changes))
	for _, c := range r.Changes {
		// Live records stay out, so the hash changes when one flips to live.
		if c.Action == ActionUnchanged {
			continue
		}
		p := pin{c.Action, c.Kind, c.Set.Name, c.Set.Type, c.Set.Values, nil, c.Removed}
		if c.Before != nil {
			p.Before = c.Before.Values
		}
		pins = append(pins, p)
	}
	raw, _ := json.Marshal(struct {
		Domain  string
		Replace []string
		Pins    []pin
		Only    []string `json:",omitempty"`
	}{r.Domain, r.Replacing, pins, r.Only})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// Apply recomputes the plan, refuses it when the hash differs from the one the
// caller confirmed, and writes the add and replace changes.
func Apply(ctx context.Context, p dnszones.Provider, zone dnszones.Zone, spec Spec, opts PlanOptions, hash string) (int, PlanResult, error) {
	res, err := Plan(ctx, p, zone, spec, opts)
	if err != nil {
		return 0, res, err
	}
	if hash == "" || res.Hash != hash {
		return 0, res, ErrStalePlan
	}
	if res.Blocked {
		return 0, res, ErrBlocked
	}
	var writes []dnszones.RecordSet
	for _, c := range res.Changes {
		if c.Action == ActionAdd || c.Action == ActionReplace {
			writes = append(writes, c.Set)
		}
	}
	existing, err := p.ListRecordSets(ctx, zone)
	if err != nil {
		return 0, res, fmt.Errorf("list records: %w", err)
	}
	n, err := dnszones.ApplyPlan(ctx, p, zone, dnszones.BuildPlan(existing, writes, false, p.Capabilities()))
	return n, res, err
}

// AuditSubject lists record names and types only, never values.
func (r PlanResult) AuditSubject(applied int) string {
	var parts []string
	for _, c := range r.Changes {
		if c.Action == ActionAdd || c.Action == ActionReplace {
			parts = append(parts, c.Action+":"+c.Set.Name+"/"+c.Set.Type)
		}
	}
	return fmt.Sprintf("mail_dns applied=%d %s", applied, strings.Join(parts, ","))
}

// mailHostNames are the names mail clients and servers must reach directly.
func mailHostNames(desired []Record, zone string) map[string]bool {
	out := map[string]bool{}
	for _, d := range desired {
		// MTA-STS and autoconfig names only serve HTTPS, which a proxy carries fine.
		if d.Kind == KindMTASTS || d.Kind == KindAutoconfig {
			continue
		}
		switch d.Set.Type {
		case "A", "AAAA", "CNAME":
			out[dnszones.FQDN(d.Set.Name, zone)] = true
		case "MX", "SRV":
			for _, v := range d.Set.Values {
				if f := strings.Fields(v); len(f) > 0 {
					out[dnszones.NormalizeDomain(f[len(f)-1])] = true
				}
			}
		}
	}
	return out
}

// proxiedShadows refuses a proxied A, AAAA or CNAME at a mail host name: the
// proxy carries only HTTP, so SMTP and IMAP would silently stop working.
func proxiedShadows(desired []Record, existing []dnszones.RecordSet, zone string) []string {
	names := mailHostNames(desired, dnszones.NormalizeDomain(zone))
	var out []string
	for _, e := range existing {
		if !e.Proxied || (e.Type != "A" && e.Type != "AAAA" && e.Type != "CNAME") {
			continue
		}
		if fq := dnszones.FQDN(e.Name, zone); names[fq] {
			out = append(out, fmt.Sprintf("%s %s is proxied (orange cloud), so mail cannot reach it. Switch it to DNS only at the DNS provider, then plan again.", fq, e.Type))
		}
	}
	return out
}

// RecordIDer is implemented by providers that expose per-record ids (Cloudflare).
type RecordIDer interface {
	RecordIDs(ctx context.Context, zone dnszones.Zone, k dnszones.Key, values []string) ([]string, error)
}

// AppliedRecord is one record set mail DNS wrote, with the provider ids of the values it added.
type AppliedRecord struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Action string   `json:"action"`
	IDs    []string `json:"ids"`
}

// AppliedRecords lists what an applied plan added; ids stay empty when the provider has none.
func AppliedRecords(ctx context.Context, p dnszones.Provider, zone dnszones.Zone, res PlanResult) []AppliedRecord {
	ider, _ := p.(RecordIDer)
	var out []AppliedRecord
	for _, c := range res.Changes {
		if c.Action != ActionAdd && c.Action != ActionReplace {
			continue
		}
		a := AppliedRecord{Name: c.Set.Name, Type: c.Set.Type, Action: c.Action, IDs: []string{}}
		if ider != nil {
			var ours []string
			for _, v := range c.Set.Values {
				if c.Before == nil || !slices.Contains(c.Before.Values, v) {
					ours = append(ours, v)
				}
			}
			if ids, err := ider.RecordIDs(ctx, zone, c.Set.Key(), ours); err == nil && ids != nil {
				a.IDs = ids
			}
		}
		out = append(out, a)
	}
	return out
}
