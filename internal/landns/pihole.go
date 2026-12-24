package landns

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	piHoleHosts  = "/api/config/dns/hosts"
	piHoleCNAMEs = "/api/config/dns/cnameRecords"
)

// piHole uses the Pi-hole v6 API. It keeps one session, because the server caps them.
type piHole struct {
	t        *transport
	password string
	sid      string
}

func (p *piHole) login(ctx context.Context) error {
	// ref: 54af8d27c2c1
	var out struct {
		Session struct {
			Valid bool   `json:"valid"`
			SID   string `json:"sid"`
		} `json:"session"`
	}
	if err := p.t.do(ctx, http.MethodPost, "/api/auth", nil, map[string]string{"password": p.password}, &out); err != nil {
		return err
	}
	if !out.Session.Valid {
		return ErrUnauthorized
	}
	p.sid = out.Session.SID
	return nil
}

func (p *piHole) header() http.Header {
	h := http.Header{}
	// A server without a password answers valid with no session id.
	if p.sid != "" {
		h.Set("X-FTL-SID", p.sid)
	}
	return h
}

// call signs in when needed and once more if the session has expired. A 403 is a missing
// right (see app_sudo), which a new session does not change.
func (p *piHole) call(ctx context.Context, method, path string, out any) error {
	fresh := p.sid == ""
	if fresh {
		if err := p.login(ctx); err != nil {
			return err
		}
	}
	err := p.t.do(ctx, method, path, p.header(), nil, out)
	var se *statusError
	if !fresh && errors.As(err, &se) && se.code == http.StatusUnauthorized {
		if err := p.login(ctx); err != nil {
			return err
		}
		err = p.t.do(ctx, method, path, p.header(), nil, out)
	}
	return err
}

type piHoleConfig struct {
	Config struct {
		DNS struct {
			Hosts  []string `json:"hosts"`
			CNAMEs []string `json:"cnameRecords"`
		} `json:"dns"`
	} `json:"config"`
}

func (p *piHole) test(ctx context.Context) error {
	return p.call(ctx, http.MethodGet, piHoleHosts, &piHoleConfig{})
}

func (p *piHole) list(ctx context.Context, _ string) ([]entry, error) {
	var hosts, cnames piHoleConfig
	if err := p.call(ctx, http.MethodGet, piHoleHosts, &hosts); err != nil {
		return nil, err
	}
	if err := p.call(ctx, http.MethodGet, piHoleCNAMEs, &cnames); err != nil {
		return nil, err
	}
	var out []entry
	for _, line := range hosts.Config.DNS.Hosts {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(line)
		for i := 1; i < len(f); i++ {
			out = append(out, newEntry(f[i], f[0]))
		}
	}
	for _, line := range cnames.Config.DNS.CNAMEs {
		// "name[,name...],target[,ttl]"
		f := strings.Split(line, ",")
		if len(f) > 2 && strings.Trim(f[len(f)-1], "0123456789") == "" {
			f = f[:len(f)-1]
		}
		for i := 0; i+1 < len(f); i++ {
			out = append(out, newEntry(f[i], f[len(f)-1]))
		}
	}
	return out, nil
}

func piHoleItem(e entry) string {
	if e.typ == "CNAME" {
		return piHoleCNAMEs + "/" + url.PathEscape(e.name+","+e.value)
	}
	return piHoleHosts + "/" + url.PathEscape(e.value+" "+e.name)
}

func (p *piHole) add(ctx context.Context, e entry, _ time.Duration) error {
	return p.call(ctx, http.MethodPut, piHoleItem(e), nil)
}

func (p *piHole) remove(ctx context.Context, e entry) error {
	err := p.call(ctx, http.MethodDelete, piHoleItem(e), nil)
	var se *statusError
	if errors.As(err, &se) && se.code == http.StatusNotFound {
		return nil
	}
	return err
}

func (p *piHole) close(ctx context.Context) error {
	if p.sid == "" {
		return nil
	}
	err := p.t.do(ctx, http.MethodDelete, "/api/auth", p.header(), nil, nil)
	p.sid = ""
	return err
}
