package landns

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// opnsense writes Unbound host overrides. The user is the API key, the secret its API secret.
type opnsense struct {
	t           *transport
	key, secret string
}

type opnsenseHost struct {
	UUID        string `json:"uuid,omitempty"`
	Enabled     string `json:"enabled"`
	Hostname    string `json:"hostname"`
	Domain      string `json:"domain"`
	RR          string `json:"rr"`
	Server      string `json:"server"`
	Description string `json:"description,omitempty"`
}

func basicHeader(user, password string) http.Header {
	// ref: d687896ce953
	return http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))}}
}

func (o *opnsense) hosts(ctx context.Context) ([]opnsenseHost, error) {
	var out struct {
		Rows []opnsenseHost `json:"rows"`
	}
	err := o.t.do(ctx, http.MethodGet, "/api/unbound/settings/searchHostOverride?rowCount=-1", basicHeader(o.key, o.secret), nil, &out)
	return out.Rows, err
}

func (o *opnsense) test(ctx context.Context) error {
	_, err := o.hosts(ctx)
	return err
}

func (o *opnsense) list(ctx context.Context, _ string) ([]entry, error) {
	rows, err := o.hosts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(rows))
	for _, r := range rows {
		// A disabled override still holds the name, so it is listed and never replaced.
		if rr, _, _ := strings.Cut(r.RR, " "); rr == "A" || rr == "AAAA" {
			out = append(out, newEntry(r.Hostname+"."+r.Domain, r.Server))
		}
	}
	return out, nil
}

// write sends a change and then reloads Unbound, without which nothing is answered differently.
func (o *opnsense) write(ctx context.Context, path string, body any, want string) error {
	var res struct {
		Result string `json:"result"`
	}
	if err := o.t.do(ctx, http.MethodPost, path, basicHeader(o.key, o.secret), body, &res); err != nil {
		return err
	}
	if res.Result != want {
		return fmt.Errorf("%w: opnsense answered %q", errRefused, res.Result)
	}
	return o.t.do(ctx, http.MethodPost, "/api/unbound/service/reconfigure", basicHeader(o.key, o.secret), struct{}{}, nil)
}

func (o *opnsense) add(ctx context.Context, e entry, _ time.Duration) error {
	host, domain, ok := strings.Cut(e.name, ".")
	if !ok || e.typ == "CNAME" {
		return fmt.Errorf("%w: opnsense host overrides hold an address for a name with a domain", ErrInvalidRecord)
	}
	h := opnsenseHost{Enabled: "1", Hostname: host, Domain: domain, RR: e.typ, Server: e.value}
	return o.write(ctx, "/api/unbound/settings/addHostOverride", map[string]opnsenseHost{"host": h}, "saved")
}

func (o *opnsense) remove(ctx context.Context, e entry) error {
	rows, err := o.hosts(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if newEntry(r.Hostname+"."+r.Domain, r.Server) == e {
			return o.write(ctx, "/api/unbound/settings/delHostOverride/"+url.PathEscape(r.UUID), struct{}{}, "deleted")
		}
	}
	return nil
}

func (o *opnsense) close(context.Context) error { return nil }
