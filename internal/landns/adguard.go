package landns

import (
	"context"
	"encoding/base64"
	"net/http"
	"time"
)

// adGuard uses AdGuard Home's DNS rewrites with basic authentication.
type adGuard struct {
	t              *transport
	user, password string
}

type adGuardRewrite struct {
	Domain string `json:"domain"`
	Answer string `json:"answer"`
}

func (a *adGuard) header() http.Header {
	// ref: af3ff9a35d42
	return http.Header{"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(a.user+":"+a.password))}}
}

func (a *adGuard) rewrites(ctx context.Context) ([]adGuardRewrite, error) {
	var out []adGuardRewrite
	err := a.t.do(ctx, http.MethodGet, "/control/rewrite/list", a.header(), nil, &out)
	return out, err
}

func (a *adGuard) test(ctx context.Context) error {
	_, err := a.rewrites(ctx)
	return err
}

func (a *adGuard) list(ctx context.Context, _ string) ([]entry, error) {
	rows, err := a.rewrites(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]entry, 0, len(rows))
	for _, r := range rows {
		out = append(out, newEntry(r.Domain, r.Answer))
	}
	return out, nil
}

func (a *adGuard) add(ctx context.Context, e entry, _ time.Duration) error {
	return a.t.do(ctx, http.MethodPost, "/control/rewrite/add", a.header(), adGuardRewrite{Domain: e.name, Answer: e.value}, nil)
}

func (a *adGuard) remove(ctx context.Context, e entry) error {
	return a.t.do(ctx, http.MethodPost, "/control/rewrite/delete", a.header(), adGuardRewrite{Domain: e.name, Answer: e.value}, nil)
}

func (a *adGuard) close(context.Context) error { return nil }
