package iac

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dnszones"
)

const dnsZonesPath = "/api/v1/dns/zones"

type dnsRecordSpec struct {
	Name    string   `yaml:"name"`
	Type    string   `yaml:"type"`
	TTL     int      `yaml:"ttl"`
	Values  []string `yaml:"values"`
	Proxied *bool    `yaml:"proxied"`
}

type dnsZoneSpec struct {
	Provider  string          `yaml:"provider"`
	AccountID string          `yaml:"accountId"`
	Records   []dnsRecordSpec `yaml:"records"`
}

type wireDNSZone struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

type wireDNSZones struct {
	Zones          []wireDNSZone     `json:"zones"`
	ProviderErrors map[string]string `json:"provider_errors"`
}

type wireDNSRecord struct {
	dnszones.RecordSet
	ReadOnly           bool `json:"read_only"`
	ManagedByLevelrail bool `json:"managed_by_levelrail"`
}

// liveZone is one zone at its provider; records are read only for declared and exported zones.
type liveZone struct {
	wireDNSZone
	records []wireDNSRecord
}

func buildDNSZone(d *Document, r *Resource, s *issueSink) {
	// ref: 414399b4098c
	var sp dnsZoneSpec
	decodeSpec(d, &sp, s)
	if d.Name != dnszones.NormalizeDomain(d.Name) || !strings.Contains(d.Name, ".") {
		s.at("metadata.name", "a DNS zone is named by its domain in lower case, such as example.com")
	}
	r.Fields = map[string]any{}
	putIf(r.Fields, "provider", sp.Provider)
	putIf(r.Fields, "accountId", sp.AccountID)
	records := make([]dnsRecordSpec, 0, len(sp.Records))
	seen := map[dnszones.Key]bool{}
	for i, rec := range sp.Records {
		path := fmt.Sprintf("spec.records.%d", i)
		if len(rec.Values) == 0 {
			s.at(path, "values is required")
			continue
		}
		rs, err := dnszones.Normalize(dnszones.RecordSet{Name: rec.Name, Type: rec.Type, TTL: rec.TTL, Values: rec.Values,
			Proxied: rec.Proxied != nil && *rec.Proxied}, d.Name, dnszones.TTLMin)
		if err != nil {
			s.at(path, "%v", err)
			continue
		}
		if seen[rs.Key()] {
			s.at(path, "record %s %s is declared twice", rs.Name, rs.Type)
		}
		seen[rs.Key()] = true
		records = append(records, dnsRecordSpec{Name: rs.Name, Type: rs.Type, TTL: rec.TTL, Values: rs.Values, Proxied: rec.Proxied})
	}
	if len(records) > 0 {
		r.Fields["records"] = records
	}
}

func (l loader) listZones(ctx context.Context) (wireDNSZones, error) {
	var out wireDNSZones
	err := l.get(ctx, dnsZonesPath, &out)
	return out, err
}

func (l loader) zoneRecords(ctx context.Context, z wireDNSZone) ([]wireDNSRecord, error) {
	var all []wireDNSRecord
	cursor := ""
	for {
		q := url.Values{"provider": {z.Provider}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Records    []wireDNSRecord `json:"records"`
			NextCursor string          `json:"next_cursor"`
		}
		if err := l.get(ctx, dnsZonesPath+"/"+esc(z.ID)+"/records?"+q.Encode(), &page); err != nil {
			return nil, err
		}
		all = append(all, page.Records...)
		if page.NextCursor == "" || page.NextCursor == cursor {
			return all, nil
		}
		cursor = page.NextCursor
	}
}

func (l loader) dnsZones(ctx context.Context, res []*Resource) error {
	declared := map[string]string{}
	for _, r := range res {
		if r.Kind == KindDNSZone {
			declared[r.Name] = stringField(r.Fields, "provider")
		}
	}
	if len(declared) == 0 {
		return nil
	}
	list, err := l.listZones(ctx)
	if err != nil {
		return l.st.note("dns-zones", fmt.Errorf("list dns zones: %w", err))
	}
	l.st.zoneProviderErrors = list.ProviderErrors
	for _, z := range list.Zones {
		want, ok := declared[z.Name]
		if !ok || (want != "" && want != z.Provider) {
			continue
		}
		records, err := l.zoneRecords(ctx, z)
		if err != nil {
			if err := l.st.note(resourceKey(KindDNSZone, "", z.Name), fmt.Errorf("list records of %s: %w", z.Name, err)); err != nil {
				return err
			}
		}
		l.st.zones[z.Name] = append(l.st.zones[z.Name], &liveZone{wireDNSZone: z, records: records})
	}
	return nil
}

func recordText(rs dnszones.RecordSet) string {
	out := strings.Join(slices.Sorted(slices.Values(rs.Values)), " ") + " ttl=" + strconv.Itoa(rs.TTL)
	if rs.Proxied {
		out += " proxied"
	}
	return out
}

// recordWrite is one declared record that differs from the provider.
type recordWrite struct {
	want dnszones.RecordSet
	live *dnszones.RecordSet
}

// planDNSZone creates a missing zone and adds or changes declared records. Neither a
// zone nor a record is ever deleted from files.
func (p *planner) planDNSZone(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "dns-zones") || p.deniedItem(r, r.Key()) {
		return
	}
	matches := p.st.zones[r.Name]
	if len(matches) > 1 {
		p.fail(r, "zone %s exists at more than one provider; set spec.provider", r.Name)
		return
	}
	if len(matches) == 0 && len(p.st.zoneProviderErrors) > 0 {
		p.failCode(r, CodeReadFailed, "a DNS provider did not answer, so it is unknown whether zone %s exists", r.Name)
		return
	}
	var live *liveZone
	if len(matches) == 1 {
		live = matches[0]
	}
	declared, _ := r.Fields["records"].([]dnsRecordSpec)
	var writes []recordWrite
	var changes []FieldChange
	for _, rec := range declared {
		w := recordWrite{want: dnszones.RecordSet{Name: rec.Name, Type: rec.Type, TTL: rec.TTL, Values: rec.Values, Proxied: rec.Proxied != nil && *rec.Proxied}}
		var have []wireDNSRecord
		if live != nil {
			for _, x := range live.records {
				if dnszones.RelativeName(x.Name, r.Name) == rec.Name && strings.EqualFold(x.Type, rec.Type) {
					have = append(have, x)
				}
			}
		}
		path := "records[" + rec.Name + " " + rec.Type + "]"
		switch {
		case len(have) == 0:
			c := FieldChange{Path: path, Op: OpAdd}
			c.New, c.newSum = cutValue(recordText(w.want))
			changes = append(changes, c)
		case len(have) > 1 || have[0].ReadOnly || have[0].SetIdentifier != "" || have[0].Alias != nil:
			p.fail(r, "record %s %s is managed by the provider or uses a routing policy, so files cannot change it", rec.Name, rec.Type)
			return
		default:
			old := have[0].RecordSet
			if n, err := dnszones.Normalize(old, r.Name, old.TTL); err == nil {
				old.Values = n.Values
			}
			// What the file leaves out keeps its live value.
			if w.want.TTL == 0 {
				w.want.TTL = old.TTL
			}
			if rec.Proxied == nil {
				w.want.Proxied = old.Proxied
			}
			w.want.Comment = old.Comment
			if recordText(old) == recordText(w.want) {
				continue
			}
			w.live = &have[0].RecordSet
			c := FieldChange{Path: path, Op: OpChange}
			c.Old, c.oldSum = cutValue(recordText(old))
			c.New, c.newSum = cutValue(recordText(w.want))
			changes = append(changes, c)
		}
		writes = append(writes, w)
	}
	exec := func(ctx context.Context, x *executor) error {
		zone := live
		if zone == nil {
			body := map[string]any{"name": r.Name}
			if account := stringField(r.Fields, "accountId"); account != "" {
				body["account_id"] = account
			}
			var made wireDNSZone
			if err := x.do(ctx, http.MethodPost, dnsZonesPath+providerQuery(stringField(r.Fields, "provider")), body, &made); err != nil {
				return err
			}
			zone = &liveZone{wireDNSZone: made}
		}
		path := dnsZonesPath + "/" + esc(zone.ID) + "/records" + providerQuery(zone.Provider)
		for _, w := range writes {
			method, body := http.MethodPost, any(w.want)
			if w.live != nil {
				method, body = http.MethodPut, map[string]any{"original": w.live.Key(), "record": w.want, "expected_values": w.live.Values}
			}
			if err := x.do(ctx, method, path, body, nil); err != nil {
				return fmt.Errorf("record %s %s: %w", w.want.Name, w.want.Type, err)
			}
		}
		return nil
	}
	switch {
	case live == nil:
		created := []FieldChange{{Path: "zone", Op: OpAdd, New: r.Name}}
		// Where the zone is created is part of what an approver reviews.
		for _, k := range []string{"provider", "accountId"} {
			if v := stringField(r.Fields, k); v != "" {
				c := FieldChange{Path: k, Op: OpAdd}
				c.New, c.newSum = cutValue(v)
				created = append(created, c)
			}
		}
		p.add(r, ActionCreate, append(created, changes...), nil, exec)
	case len(changes) > 0:
		p.add(r, ActionUpdate, changes, nil, exec)
	default:
		p.add(r, ActionNoop, nil, nil, nil)
	}
}

func providerQuery(provider string) string {
	if provider == "" {
		return ""
	}
	return "?" + url.Values{"provider": {provider}}.Encode()
}

// dnsZoneDocs writes each zone with the records an operator owns.
func (e *exporter) dnsZoneDocs(ctx context.Context, l loader) error {
	const unknown = "DNS zones are not exported; how many exist is unknown"
	list, err := l.listZones(ctx)
	switch {
	case IsNotFound(err) || IsUnavailable(err):
		return nil
	case IsDenied(err):
		e.warns = append(e.warns, unknown)
		return nil
	case err != nil:
		return fmt.Errorf("list dns zones: %w", err)
	}
	if len(list.ProviderErrors) > 0 {
		e.warns = append(e.warns, unknown)
	}
	seen := map[string]bool{}
	for _, z := range list.Zones {
		if seen[z.Name] || !channelNameRe.MatchString(z.Name) {
			e.warns = append(e.warns, fmt.Sprintf("DNS zone %s at %s was not exported: a file holds one zone of each name", z.Name, z.Provider))
			continue
		}
		seen[z.Name] = true
		records, err := l.zoneRecords(ctx, z)
		if err != nil {
			e.warns = append(e.warns, fmt.Sprintf("DNS zone %s was not exported: its records could not be read", z.Name))
			continue
		}
		var out []map[string]any
		for _, x := range records {
			if x.ReadOnly || x.ManagedByLevelrail || x.SetIdentifier != "" || x.Alias != nil || dnszones.IsManagedApexType(x.RecordSet) {
				continue
			}
			rec := map[string]any{"name": x.Name, "type": x.Type, "ttl": x.TTL, "values": slices.Sorted(slices.Values(x.Values))}
			if x.Proxied {
				rec["proxied"] = true
			}
			out = append(out, rec)
		}
		slices.SortFunc(out, func(a, b map[string]any) int {
			return strings.Compare(fmt.Sprint(a["name"], " ", a["type"]), fmt.Sprint(b["name"], " ", b["type"]))
		})
		spec := map[string]any{"provider": z.Provider}
		if len(out) > 0 {
			spec["records"] = out
		}
		e.docs = append(e.docs, outDoc{Version: SchemaVersion, Kind: KindDNSZone, Metadata: outMeta{Name: z.Name}, Spec: spec})
	}
	return nil
}
