package cloudflarehub

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dnszones"
)

// Import modes and formats of the DNS editor.
const (
	DNSImportMerge   = "merge"
	DNSImportReplace = "replace"
	DNSFormatBIND    = dnszones.FormatBIND
	DNSFormatJSON    = dnszones.FormatJSON
)

// DNSChange is one record an import rewrites.
type DNSChange struct {
	Before DNSRecord `json:"before"`
	After  DNSRecord `json:"after"`
}

// DNSPlan is what an import would do. The slices are never nil so the JSON keeps empty lists.
type DNSPlan struct {
	Create []DNSRecord `json:"create"`
	Update []DNSChange `json:"update"`
	Delete []DNSRecord `json:"delete"`
}

// Count is the number of writes the plan holds.
func (p DNSPlan) Count() int { return len(p.Create) + len(p.Update) + len(p.Delete) }

// DNSRecordError names a record an import or write could not handle.
type DNSRecordError struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Error string `json:"error"`
}

// dnsIdentity is what makes two records the same record. A CNAME is unique per name,
// so a new target is an update; MX and SRV include the priority.
func dnsIdentity(r DNSRecord) string {
	// ref: c96afe86849c
	if r.Type == "CNAME" {
		return "CNAME|" + r.Name
	}
	prio := ""
	if r.Priority != nil && (r.Type == "MX" || r.Type == "SRV") {
		prio = strconv.Itoa(*r.Priority)
	}
	return r.Type + "|" + r.Name + "|" + prio + "|" + r.Content
}

// apexProtected is true for the NS and SOA records a replace must leave alone.
func apexProtected(zone string, r DNSRecord) bool {
	return r.Name == zone && (r.Type == "NS" || r.Type == "SOA")
}

// PlanDNSImport diffs the wanted records against the zone. Merge never deletes; replace
// deletes what the file lacks except the apex NS and SOA. keepProxied leaves the proxy
// flag of matched records alone, for formats that cannot carry it.
func PlanDNSImport(zone string, existing, want []DNSRecord, replace, keepProxied bool) DNSPlan {
	plan := DNSPlan{Create: []DNSRecord{}, Update: []DNSChange{}, Delete: []DNSRecord{}}
	index := make(map[string]int, len(existing))
	for i, r := range existing {
		if _, dup := index[dnsIdentity(r)]; !dup {
			index[dnsIdentity(r)] = i
		}
	}
	matched := make([]bool, len(existing))
	seen := map[string]bool{}
	for _, w := range want {
		k := dnsIdentity(w)
		if seen[k] {
			continue
		}
		seen[k] = true
		i, ok := index[k]
		if !ok {
			managed := ManagedByLevelrail
			w.ID, w.ModifiedAt, w.ManagedBy = "", "", &managed
			w.Comment = WithMarker(w.Comment)
			plan.Create = append(plan.Create, w)
			continue
		}
		matched[i] = true
		after := mergeDNSAfter(existing[i], w, keepProxied)
		if !sameDNS(existing[i], after) {
			plan.Update = append(plan.Update, DNSChange{Before: existing[i], After: after})
		}
	}
	if replace {
		for i, r := range existing {
			if !matched[i] && !apexProtected(zone, r) {
				plan.Delete = append(plan.Delete, r)
			}
		}
	}
	slices.SortFunc(plan.Create, compareDNS)
	slices.SortFunc(plan.Delete, compareDNS)
	slices.SortFunc(plan.Update, func(a, b DNSChange) int { return compareDNS(a.Before, b.Before) })
	return plan
}

func compareDNS(a, b DNSRecord) int {
	if c := strings.Compare(a.Name, b.Name); c != 0 {
		return c
	}
	if c := strings.Compare(a.Type, b.Type); c != 0 {
		return c
	}
	return strings.Compare(a.Content, b.Content)
}

func mergeDNSAfter(before, want DNSRecord, keepProxied bool) DNSRecord {
	after := before
	after.Content, after.TTL, after.Priority = want.Content, want.TTL, want.Priority
	if !keepProxied {
		after.Proxied = want.Proxied
	}
	if want.Comment != "" {
		after.Comment = want.Comment
		if before.ManagedBy != nil {
			after.Comment = WithMarker(want.Comment)
		}
	}
	return after
}

func sameDNS(a, b DNSRecord) bool {
	pa, pb := -1, -1
	if a.Priority != nil {
		pa = *a.Priority
	}
	if b.Priority != nil {
		pb = *b.Priority
	}
	return a.Content == b.Content && a.TTL == b.TTL && a.Proxied == b.Proxied && pa == pb && a.Comment == b.Comment
}

// ZoneFileError is a BIND parse failure with the 1-based line the parser reported (0 when unknown).
type ZoneFileError struct {
	Line   int
	Reason string
}

func (e *ZoneFileError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("line %d: %s", e.Line, e.Reason)
	}
	return e.Reason
}

// Unwrap lets callers keep treating it as an invalid record.
func (e *ZoneFileError) Unwrap() error { return ErrInvalidRecord }

// dnsParseLine matches the position the zone parser appends to its errors.
var dnsParseLine = regexp.MustCompile(` at line: (\d+):\d+`)

func newZoneFileError(err error) *ZoneFileError {
	msg := err.Error()
	out := &ZoneFileError{}
	if m := dnsParseLine.FindStringSubmatch(msg); m != nil {
		out.Line, _ = strconv.Atoi(m[1])
		msg = dnsParseLine.ReplaceAllString(msg, "")
	}
	msg = strings.TrimPrefix(msg, "dnszones: parse zone file: ")
	out.Reason = strings.TrimSpace(strings.TrimPrefix(msg, "dns: "))
	return out
}

// AsZoneFileError reports the zone file error inside err, if any.
func AsZoneFileError(err error) (*ZoneFileError, bool) {
	var z *ZoneFileError
	return z, errors.As(err, &z)
}

// DNSConflict reports whether rec collides with another existing record: the same record
// again, or a CNAME next to any other record at the name. A record never conflicts with itself.
func DNSConflict(existing []DNSRecord, rec DNSRecord) bool {
	for _, e := range existing {
		if e.ID != "" && e.ID == rec.ID {
			continue
		}
		if dnsIdentity(e) == dnsIdentity(rec) {
			return true
		}
		if e.Name == rec.Name && (e.Type == "CNAME") != (rec.Type == "CNAME") {
			return true
		}
	}
	return false
}

// ParseDNSImport reads BIND or JSON text into normalized records. Records that fail
// validation come back as errors and the rest still parse. A malformed file is an error
// that names the line for BIND.
func ParseDNSImport(format, content, zone string) ([]DNSRecord, []DNSRecordError, error) {
	var raw []DNSRecord
	switch format {
	case DNSFormatBIND:
		sets, _, err := dnszones.ParseBIND(content, zone, dnszones.TTLAuto)
		if err != nil {
			return nil, nil, newZoneFileError(err)
		}
		raw = setsToDNS(zone, sets)
	case DNSFormatJSON:
		var err error
		if raw, err = parseDNSJSON(content); err != nil {
			return nil, nil, err
		}
	default:
		return nil, nil, fmt.Errorf("%w: format must be bind or json", ErrInvalidRecord)
	}
	var recs []DNSRecord
	var errs []DNSRecordError
	for _, r := range raw {
		n, err := NormalizeDNSRecord(zone, r)
		if err != nil {
			errs = append(errs, DNSRecordError{Name: r.Name, Type: r.Type, Error: err.Error()})
			continue
		}
		recs = append(recs, n)
	}
	return recs, errs, nil
}

func parseDNSJSON(content string) ([]DNSRecord, error) {
	data := []byte(strings.TrimSpace(content))
	if strings.HasPrefix(string(data), "[") {
		var recs []DNSRecord
		if err := json.Unmarshal(data, &recs); err != nil {
			return nil, fmt.Errorf("%w: json: %s", ErrInvalidRecord, err.Error())
		}
		return recs, nil
	}
	var doc struct {
		Records []DNSRecord `json:"records"`
		Items   []DNSRecord `json:"items"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: json: %s", ErrInvalidRecord, err.Error())
	}
	return append(doc.Records, doc.Items...), nil
}

// setsToDNS splits record sets into one record per value; MX and SRV lead with their priority.
func setsToDNS(zone string, sets []dnszones.RecordSet) []DNSRecord {
	var out []DNSRecord
	for _, rs := range sets {
		for _, v := range rs.Values {
			r := DNSRecord{Type: rs.Type, Name: dnszones.FQDN(rs.Name, zone), Content: v, TTL: rs.TTL}
			if rs.Type == "MX" || rs.Type == "SRV" {
				head, rest, _ := strings.Cut(strings.TrimSpace(v), " ")
				if p, err := strconv.Atoi(head); err == nil {
					r.Priority, r.Content = &p, strings.TrimSpace(rest)
				}
			}
			out = append(out, r)
		}
	}
	return out
}

// dnsToSets groups records into the record sets the zone file writer takes.
func dnsToSets(zone string, recs []DNSRecord) []dnszones.RecordSet {
	var sets []dnszones.RecordSet
	index := map[dnszones.Key]int{}
	for _, r := range recs {
		v := r.Content
		if r.Priority != nil && (r.Type == "MX" || r.Type == "SRV") {
			v = strconv.Itoa(*r.Priority) + " " + r.Content
		}
		k := dnszones.Key{Name: dnszones.RelativeName(r.Name, zone), Type: r.Type}
		if i, ok := index[k]; ok {
			sets[i].Values = append(sets[i].Values, v)
			continue
		}
		index[k] = len(sets)
		sets = append(sets, dnszones.RecordSet{Name: k.Name, Type: r.Type, TTL: r.TTL, Values: []string{v}})
	}
	return sets
}

// ExportDNSBIND renders records as a BIND zone file.
func ExportDNSBIND(zone string, recs []DNSRecord) string {
	return dnszones.ExportBIND(zone, dnsToSets(zone, recs))
}

// ExportDNSJSON renders records as an indented document.
func ExportDNSJSON(zone string, recs []DNSRecord) ([]byte, error) {
	if recs == nil {
		recs = []DNSRecord{}
	}
	out, err := json.MarshalIndent(struct {
		Zone    string      `json:"zone"`
		Records []DNSRecord `json:"records"`
	}{dnszones.NormalizeDomain(zone), recs}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("cloudflarehub: export dns json: %w", err)
	}
	return out, nil
}
