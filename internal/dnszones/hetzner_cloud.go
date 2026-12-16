package dnszones

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// HetznerCloudBaseURL is the Hetzner Cloud API root that serves DNS zones and rrsets.
const HetznerCloudBaseURL = "https://api.hetzner.cloud/v1"

// Hetzner credentials carry their API choice as a prefix. A bare token is a legacy
// DNS Console token, so rows saved before the Cloud API existed keep working.
const (
	hetznerCloudPrefix  = "cloud:"
	hetznerLegacyPrefix = "legacy:"
)

// StoreCredential returns the form of a newly entered credential to save. Hetzner
// tokens default to the Cloud API unless the owner marked them legacy.
func StoreCredential(provider, credential string) string {
	// ref: ea6569ae4489
	c := strings.TrimSpace(credential)
	if provider != ProviderHetzner || c == "" {
		return credential
	}
	if strings.HasPrefix(c, hetznerCloudPrefix) || strings.HasPrefix(c, hetznerLegacyPrefix) {
		return c
	}
	// DNS Console tokens are 32 characters and Cloud API tokens 64, so a re-entered
	// console token keeps working instead of failing against the Cloud API.
	if len(c) == hetznerLegacyTokenLen {
		return hetznerLegacyPrefix + c
	}
	return hetznerCloudPrefix + c
}

const hetznerLegacyTokenLen = 32

// NewHetznerFromCredential picks the API from the credential marker.
func NewHetznerFromCredential(credential string) Provider {
	c := strings.TrimSpace(credential)
	switch {
	case strings.HasPrefix(c, hetznerCloudPrefix):
		return NewHetznerCloud(strings.TrimPrefix(c, hetznerCloudPrefix))
	case strings.HasPrefix(c, hetznerLegacyPrefix):
		return NewHetzner(strings.TrimPrefix(c, hetznerLegacyPrefix))
	}
	return NewHetzner(c)
}

// HetznerCloud implements Provider over the Hetzner Cloud DNS zones and rrsets API.
type HetznerCloud struct {
	rc restClient
}

// NewHetznerCloud returns a client for token, sent only as a Bearer header.
func NewHetznerCloud(token string) *HetznerCloud {
	h := &HetznerCloud{}
	h.rc = restClient{provider: ProviderHetzner, base: HetznerCloudBaseURL, header: func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
	}}
	return h
}

// SetBaseURL points the client at another API root (tests).
func (h *HetznerCloud) SetBaseURL(base string, c *http.Client) { h.rc.base, h.rc.http = base, c }

// Name implements Provider.
func (h *HetznerCloud) Name() string { return ProviderHetzner }

// Capabilities implements Provider.
func (h *HetznerCloud) Capabilities() Capabilities { return Capabilities{} }

type hcZone struct {
	ID          json.Number `json:"id"`
	Name        string      `json:"name"`
	Status      string      `json:"status"`
	RecordCount int         `json:"record_count"`
	Created     string      `json:"created"`
	NS          struct {
		Assigned []string `json:"assigned"`
	} `json:"authoritative_nameservers"`
}

func (z hcZone) toZone() Zone {
	n := z.RecordCount
	return Zone{ID: z.ID.String(), Name: NormalizeDomain(z.Name), Provider: ProviderHetzner, Status: z.Status, RecordCount: &n, NameServers: normalizeAll(z.NS.Assigned), ModifiedAt: z.Created}
}

type hcPagination struct {
	Pagination struct {
		LastPage int `json:"last_page"`
	} `json:"pagination"`
}

// ListZones implements Provider.
func (h *HetznerCloud) ListZones(ctx context.Context) ([]Zone, error) {
	var out []Zone
	for page := 1; ; page++ {
		var resp struct {
			Zones []hcZone     `json:"zones"`
			Meta  hcPagination `json:"meta"`
		}
		if err := h.rc.do(ctx, http.MethodGet, fmt.Sprintf("/zones?per_page=50&page=%d", page), nil, &resp); err != nil {
			return nil, err
		}
		for _, z := range resp.Zones {
			out = append(out, z.toZone())
		}
		if len(resp.Zones) == 0 || page >= resp.Meta.Pagination.LastPage {
			return out, nil
		}
	}
}

// GetZone implements Provider.
func (h *HetznerCloud) GetZone(ctx context.Context, id string) (Zone, error) {
	var resp struct {
		Zone hcZone `json:"zone"`
	}
	if err := h.rc.do(ctx, http.MethodGet, "/zones/"+url.PathEscape(id), nil, &resp); err != nil {
		if isNotFound(err) {
			return Zone{}, ErrZoneNotFound
		}
		return Zone{}, err
	}
	return resp.Zone.toZone(), nil
}

// CreateZone implements Provider.
func (h *HetznerCloud) CreateZone(ctx context.Context, name string) (Zone, error) {
	var resp struct {
		Zone hcZone `json:"zone"`
	}
	body := map[string]any{"name": NormalizeDomain(name), "mode": "primary"}
	if err := h.rc.do(ctx, http.MethodPost, "/zones", body, &resp); err != nil {
		return Zone{}, err
	}
	return resp.Zone.toZone(), nil
}

// DeleteZone implements Provider.
func (h *HetznerCloud) DeleteZone(ctx context.Context, id string) error {
	return h.rc.do(ctx, http.MethodDelete, "/zones/"+url.PathEscape(id), nil, nil)
}

type hcRecord struct {
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

type hcRRSet struct {
	Name    string     `json:"name"`
	Type    string     `json:"type"`
	TTL     *int       `json:"ttl"`
	Records []hcRecord `json:"records"`
}

// toSet maps one rrset to the flat-value model: one value per record, TTL kept.
func (r hcRRSet) toSet(zone Zone) RecordSet {
	ttl := 0
	if r.TTL != nil {
		ttl = *r.TTL
	}
	vals := make([]string, 0, len(r.Records))
	for _, rec := range r.Records {
		if r.Type == "TXT" {
			vals = append(vals, unquoteTXT(rec.Value))
			continue
		}
		vals = append(vals, rec.Value)
	}
	return RecordSet{Name: RelativeName(r.Name, zone.Name), Type: r.Type, TTL: ttl, Values: vals, Routing: RoutingSimple}
}

func hcRecords(rs RecordSet) []hcRecord {
	out := make([]hcRecord, 0, len(rs.Values))
	for _, v := range rs.Values {
		if rs.Type == "TXT" {
			v = quoteTXT(v)
		}
		out = append(out, hcRecord{Value: v})
	}
	return out
}

func hcRRSetPath(zone Zone, name, typ string) string {
	return "/zones/" + url.PathEscape(zone.ID) + "/rrsets/" + url.PathEscape(name) + "/" + url.PathEscape(typ)
}

// ListRecordSets implements Provider.
func (h *HetznerCloud) ListRecordSets(ctx context.Context, zone Zone) ([]RecordSet, error) {
	var out []RecordSet
	for page := 1; ; page++ {
		var resp struct {
			RRSets []hcRRSet    `json:"rrsets"`
			Meta   hcPagination `json:"meta"`
		}
		path := fmt.Sprintf("/zones/%s/rrsets?per_page=50&page=%d", url.PathEscape(zone.ID), page)
		if err := h.rc.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.RRSets {
			out = append(out, r.toSet(zone))
		}
		if len(resp.RRSets) == 0 || page >= resp.Meta.Pagination.LastPage {
			SortSets(out)
			return out, nil
		}
	}
}

func (h *HetznerCloud) getSet(ctx context.Context, zone Zone, name, typ string) (*RecordSet, error) {
	var resp struct {
		RRSet hcRRSet `json:"rrset"`
	}
	if err := h.rc.do(ctx, http.MethodGet, hcRRSetPath(zone, name, typ), nil, &resp); err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	s := resp.RRSet.toSet(zone)
	return &s, nil
}

// UpsertRecordSet implements Provider. It replaces the values of an existing rrset in one call
// so a live value is never absent, and sends the TTL only when it differs.
func (h *HetznerCloud) UpsertRecordSet(ctx context.Context, zone Zone, rs RecordSet) error {
	cur, err := h.getSet(ctx, zone, rs.Name, rs.Type)
	if err != nil {
		return err
	}
	var ttl any
	if rs.TTL > 0 {
		ttl = rs.TTL
	}
	if cur == nil {
		body := map[string]any{"name": rs.Name, "type": rs.Type, "ttl": ttl, "records": hcRecords(rs)}
		return h.rc.do(ctx, http.MethodPost, "/zones/"+url.PathEscape(zone.ID)+"/rrsets", body, nil)
	}
	want := slices.Clone(rs.Values)
	have := slices.Clone(cur.Values)
	slices.Sort(want)
	slices.Sort(have)
	base := hcRRSetPath(zone, rs.Name, rs.Type) + "/actions/"
	if !slices.Equal(want, have) {
		if err := h.rc.do(ctx, http.MethodPost, base+"set_records", map[string]any{"records": hcRecords(rs)}, nil); err != nil {
			return err
		}
	}
	if rs.TTL > 0 && rs.TTL != cur.TTL {
		return h.rc.do(ctx, http.MethodPost, base+"change_ttl", map[string]any{"ttl": rs.TTL}, nil)
	}
	return nil
}

// DeleteRecordSet implements Provider.
func (h *HetznerCloud) DeleteRecordSet(ctx context.Context, zone Zone, k Key) error {
	err := h.rc.do(ctx, http.MethodDelete, hcRRSetPath(zone, k.Name, k.Type), nil, nil)
	if isNotFound(err) {
		return nil
	}
	return err
}
