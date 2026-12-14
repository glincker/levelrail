package cloudflarehub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dnszones"
)

// ErrInvalidRecord means a DNS record in a request is not usable; the message says why.
var ErrInvalidRecord = errors.New("invalid DNS record")

// ManagedByLevelrail is the managed_by value of records that carry the ownership marker.
const ManagedByLevelrail = "levelrail"

// DNSRecord is the console shape of one DNS record. Name is the full name, Content
// is raw text for TXT, and MX and SRV keep their priority in Priority.
type DNSRecord struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`
	Name       string  `json:"name"`
	Content    string  `json:"content"`
	TTL        int     `json:"ttl"`
	Proxied    bool    `json:"proxied"`
	Priority   *int    `json:"priority,omitempty"`
	Comment    string  `json:"comment,omitempty"`
	ManagedBy  *string `json:"managed_by"`
	ModifiedAt string  `json:"modified_at"`
}

// ZoneRef is a zone name and id, resolved without reading the zone settings.
type ZoneRef struct {
	ID   string
	Name string
}

// ResolveZoneRef finds a zone by id or by name.
func (c *Console) ResolveZoneRef(ctx context.Context, idOrName string) (ZoneRef, error) {
	// ref: 47ce6550b09a
	var z cfZone
	if zoneIDRE.MatchString(idOrName) {
		if err := c.Do(ctx, http.MethodGet, "/zones/"+idOrName, nil, nil, &z); err != nil {
			return ZoneRef{}, err
		}
		return ZoneRef{ID: z.ID, Name: dnszones.NormalizeDomain(z.Name)}, nil
	}
	found, err := ListAll[cfZone](ctx, c, "/zones", url.Values{"name": {dnszones.NormalizeDomain(idOrName)}})
	if err != nil {
		return ZoneRef{}, err
	}
	if len(found) == 0 {
		return ZoneRef{}, ErrNotFound
	}
	return ZoneRef{ID: found[0].ID, Name: dnszones.NormalizeDomain(found[0].Name)}, nil
}

func dnsPath(zoneID, id string) string {
	p := "/zones/" + url.PathEscape(zoneID) + "/dns_records"
	if id != "" {
		p += "/" + url.PathEscape(id)
	}
	return p
}

// ListDNSRecords returns every record of a zone, oldest first.
func (c *Console) ListDNSRecords(ctx context.Context, zoneID string) ([]DNSRecord, error) {
	raw, err := ListAll[cfDNSRecord](ctx, c, dnsPath(zoneID, ""), nil)
	if err != nil {
		return nil, err
	}
	out := make([]DNSRecord, 0, len(raw))
	for _, r := range raw {
		out = append(out, fromCFRecord(r))
	}
	return out, nil
}

// GetDNSRecord reads one record.
func (c *Console) GetDNSRecord(ctx context.Context, zoneID, id string) (DNSRecord, error) {
	var r cfDNSRecord
	if err := c.Do(ctx, http.MethodGet, dnsPath(zoneID, id), nil, nil, &r); err != nil {
		return DNSRecord{}, err
	}
	return fromCFRecord(r), nil
}

// CreateDNSRecord writes a new record and returns it as Cloudflare stored it.
func (c *Console) CreateDNSRecord(ctx context.Context, zoneID string, rec DNSRecord) (DNSRecord, error) {
	var r cfDNSRecord
	if err := c.Do(ctx, http.MethodPost, dnsPath(zoneID, ""), nil, dnsWriteBody(rec), &r); err != nil {
		return DNSRecord{}, err
	}
	return fromCFRecord(r), nil
}

// UpdateDNSRecord overwrites a record in place, which keeps its id.
func (c *Console) UpdateDNSRecord(ctx context.Context, zoneID, id string, rec DNSRecord) (DNSRecord, error) {
	var r cfDNSRecord
	if err := c.Do(ctx, http.MethodPatch, dnsPath(zoneID, id), nil, dnsWriteBody(rec), &r); err != nil {
		return DNSRecord{}, err
	}
	return fromCFRecord(r), nil
}

// DeleteDNSRecord removes a record.
func (c *Console) DeleteDNSRecord(ctx context.Context, zoneID, id string) error {
	return c.Do(ctx, http.MethodDelete, dnsPath(zoneID, id), nil, nil, nil)
}

func fromCFRecord(r cfDNSRecord) DNSRecord {
	out := DNSRecord{ID: r.ID, Type: strings.ToUpper(r.Type), Name: dnszones.NormalizeDomain(r.Name), Content: r.Content, TTL: r.TTL,
		Proxied: r.Proxied, Priority: r.Priority, Comment: r.Comment, ModifiedAt: r.ModifiedOn}
	if out.Type == "TXT" {
		out.Content = unquoteText(out.Content)
	}
	out.Content = hostContent(out.Type, out.Content)
	if HasMarker(r.Comment, r.Tags) {
		m := ManagedByLevelrail
		out.ManagedBy = &m
	}
	return out
}

// unquoteText joins the quoted character strings Cloudflare wraps around TXT content.
func unquoteText(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, `"`) {
		return s
	}
	var b strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && in && i+1 < len(s):
			i++
			b.WriteByte(s[i])
		case c == '"':
			in = !in
		case in:
			b.WriteByte(c)
		}
	}
	return b.String()
}

var (
	srvContentRE = regexp.MustCompile(`^(\d+)\s+(\d+)\s+(\S+)$`)
	caaContentRE = regexp.MustCompile(`^(\d+)\s+(\S+)\s+"?(.*?)"?$`)
)

// dnsWriteBody is the Cloudflare request body; SRV and CAA go through the data object.
func dnsWriteBody(rec DNSRecord) map[string]any {
	body := map[string]any{"type": rec.Type, "name": rec.Name, "ttl": rec.TTL, "comment": rec.Comment}
	switch rec.Type {
	case "A", "AAAA", "CNAME":
		body["proxied"] = rec.Proxied
	}
	if rec.Priority != nil && (rec.Type == "MX" || rec.Type == "SRV") {
		body["priority"] = *rec.Priority
	}
	if m := srvContentRE.FindStringSubmatch(rec.Content); rec.Type == "SRV" && m != nil {
		w, _ := strconv.Atoi(m[1])
		port, _ := strconv.Atoi(m[2])
		prio := 0
		if rec.Priority != nil {
			prio = *rec.Priority
		}
		body["data"] = map[string]any{"priority": prio, "weight": w, "port": port, "target": m[3]}
		return body
	}
	if m := caaContentRE.FindStringSubmatch(rec.Content); rec.Type == "CAA" && m != nil {
		flags, _ := strconv.Atoi(m[1])
		body["data"] = map[string]any{"flags": flags, "tag": m[2], "value": m[3]}
		return body
	}
	body["content"] = rec.Content
	return body
}

// NormalizeDNSRecord validates rec and returns its canonical form for a zone: full
// lower case name, upper case type, a defaulted TTL and no proxying where it cannot apply.
func NormalizeDNSRecord(zone string, rec DNSRecord) (DNSRecord, error) {
	rec.Type = strings.ToUpper(strings.TrimSpace(rec.Type))
	if !slices.Contains(dnszones.RecordTypes, rec.Type) {
		return rec, fmt.Errorf("%w: type %q is not supported", ErrInvalidRecord, rec.Type)
	}
	if strings.TrimSpace(rec.Name) == "" {
		return rec, fmt.Errorf("%w: name is required", ErrInvalidRecord)
	}
	rec.Name = dnszones.FQDN(rec.Name, zone)
	rec.Content = strings.TrimSpace(rec.Content)
	if rec.Content == "" {
		return rec, fmt.Errorf("%w: content is required", ErrInvalidRecord)
	}
	rec.Content = hostContent(rec.Type, rec.Content)
	if (rec.Type == "MX" || rec.Type == "SRV") && rec.Priority == nil {
		return rec, fmt.Errorf("%w: %s needs a priority", ErrInvalidRecord, rec.Type)
	}
	if rec.Type != "MX" && rec.Type != "SRV" {
		rec.Priority = nil
	}
	if rec.TTL == 0 {
		rec.TTL = dnszones.TTLAuto
	}
	if rec.TTL != dnszones.TTLAuto && (rec.TTL < dnszones.TTLMin || rec.TTL > dnszones.TTLMax) {
		return rec, fmt.Errorf("%w: ttl %d is out of range", ErrInvalidRecord, rec.TTL)
	}
	if rec.Type != "A" && rec.Type != "AAAA" && rec.Type != "CNAME" {
		rec.Proxied = false
	}
	return rec, nil
}

// hostContent lower cases the types whose content is a host name, so equal names compare equal.
func hostContent(typ, content string) string {
	switch typ {
	case "CNAME", "NS", "MX", "SRV":
		return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(content), "."))
	}
	return content
}
