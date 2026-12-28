package landns

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// unifiPath is the static DNS list of the default site. UniFi does not document it, so it can change with an update.
const unifiPath = "/proxy/network/v2/api/site/default/static-dns"

// unifi writes static DNS entries on a UniFi OS gateway with an API key.
type unifi struct {
	t   *transport
	key string
}

type unifiRecord struct {
	ID      string `json:"_id,omitempty"`
	Key     string `json:"key"`
	Type    string `json:"record_type"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

func (u *unifi) header() http.Header { return http.Header{"X-Api-Key": {u.key}} }

func (u *unifi) records(ctx context.Context) ([]unifiRecord, error) {
	// ref: da30feba3963
	var out []unifiRecord
	err := u.t.do(ctx, http.MethodGet, unifiPath, u.header(), nil, &out)
	return out, err
}

func (u *unifi) test(ctx context.Context) error {
	_, err := u.records(ctx)
	return err
}

func (u *unifi) list(ctx context.Context, _ string) ([]entry, error) {
	rows, err := u.records(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(rows))
	for _, r := range rows {
		if r.Type == "A" || r.Type == "AAAA" || r.Type == "CNAME" {
			out = append(out, newEntry(r.Key, r.Value))
		}
	}
	return out, nil
}

func (u *unifi) add(ctx context.Context, e entry, _ time.Duration) error {
	return u.t.do(ctx, http.MethodPost, unifiPath, u.header(), unifiRecord{Key: e.name, Type: e.typ, Value: e.value, Enabled: true}, nil)
}

func (u *unifi) remove(ctx context.Context, e entry) error {
	rows, err := u.records(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if newEntry(r.Key, r.Value) == e {
			if err := u.t.do(ctx, http.MethodDelete, unifiPath+"/"+url.PathEscape(r.ID), u.header(), nil, nil); err != nil {
				return fmt.Errorf("delete static entry: %w", err)
			}
			return nil
		}
	}
	return nil
}

func (u *unifi) close(context.Context) error { return nil }
