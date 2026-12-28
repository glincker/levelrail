package landns

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// mikrotik writes static DNS entries through the RouterOS 7 REST API.
type mikrotik struct {
	t              *transport
	user, password string
}

type mikrotikRecord struct {
	ID      string `json:".id,omitempty"`
	Name    string `json:"name"`
	Type    string `json:"type,omitempty"`
	Address string `json:"address,omitempty"`
	CNAME   string `json:"cname,omitempty"`
	TTL     string `json:"ttl,omitempty"`
}

// entry is false for regexp rules and types Levelrail does not write.
func (r mikrotikRecord) entry() (entry, bool) {
	// ref: 4e6eda84365d
	switch {
	case r.Name == "":
		return entry{}, false
	case r.Type == "CNAME":
		return newEntry(r.Name, r.CNAME), true
	case r.Type == "" || r.Type == "A" || r.Type == "AAAA":
		return newEntry(r.Name, r.Address), true
	}
	return entry{}, false
}

func (m *mikrotik) records(ctx context.Context) ([]mikrotikRecord, error) {
	var out []mikrotikRecord
	err := m.t.do(ctx, http.MethodGet, "/rest/ip/dns/static", basicHeader(m.user, m.password), nil, &out)
	return out, err
}

func (m *mikrotik) test(ctx context.Context) error {
	_, err := m.records(ctx)
	return err
}

func (m *mikrotik) list(ctx context.Context, _ string) ([]entry, error) {
	rows, err := m.records(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(rows))
	for _, r := range rows {
		if e, ok := r.entry(); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *mikrotik) add(ctx context.Context, e entry, ttl time.Duration) error {
	r := mikrotikRecord{Name: e.name, Type: e.typ}
	if e.typ == "CNAME" {
		r.CNAME = e.value
	} else {
		r.Address = e.value
	}
	if ttl > 0 {
		r.TTL = strconv.Itoa(int(ttl/time.Second)) + "s"
	}
	return m.t.do(ctx, http.MethodPut, "/rest/ip/dns/static", basicHeader(m.user, m.password), r, nil)
}

func (m *mikrotik) remove(ctx context.Context, e entry) error {
	rows, err := m.records(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if got, ok := r.entry(); ok && got == e {
			if err := m.t.do(ctx, http.MethodDelete, "/rest/ip/dns/static/"+url.PathEscape(r.ID), basicHeader(m.user, m.password), nil, nil); err != nil {
				return fmt.Errorf("delete static entry: %w", err)
			}
			return nil
		}
	}
	return nil
}

func (m *mikrotik) close(context.Context) error { return nil }
