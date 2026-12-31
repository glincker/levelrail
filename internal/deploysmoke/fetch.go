package deploysmoke

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// ErrNotReadable means the app answers only through its server's agent, which
// returns no response body.
var ErrNotReadable = errors.New("the app's responses cannot be read from the control plane on its server")

// Fetched is one response of the app itself. Truncated says the body was cut.
type Fetched struct {
	Status    int
	Location  string
	Type      string
	Body      []byte
	Truncated bool
}

// FetchFunc gets one path of the app, reading at most maxBytes.
type FetchFunc func(ctx context.Context, path, query string, maxBytes int64) (Fetched, error)

// Fetcher resolves svc's container once and returns a reader for its own
// paths. It dials only that container and never follows a redirect.
func (r *Runner) Fetcher(ctx context.Context, svc store.DesiredService, timeout time.Duration) (FetchFunc, error) {
	// ref: 1996b2e4940a
	t, _, err := r.target(ctx, svc, timeout, "")
	if err != nil {
		return nil, err
	}
	if t.Remote != nil {
		return nil, ErrNotReadable
	}
	host := ""
	if len(svc.Domains) > 0 {
		host = svc.Domains[0]
	}
	client := &http.Client{
		Timeout:       timeout,
		Transport:     &http.Transport{DisableKeepAlives: true, DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, path, query string, maxBytes int64) (Fetched, error) {
		var lastErr error
		for _, addr := range []string{t.Addr, t.FallbackAddr} {
			if addr == "" {
				continue
			}
			u := url.URL{Scheme: "http", Host: addr, Path: path, RawQuery: query}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
			if err != nil {
				return Fetched{}, errors.New("the request could not be built")
			}
			if host != "" {
				req.Host = host
				req.Header.Set("X-Forwarded-Proto", "https")
				req.Header.Set("X-Forwarded-Host", host)
			}
			res, err := client.Do(req)
			if err != nil {
				var op *net.OpError
				lastErr = errors.New("the app did not answer")
				if errors.As(err, &op) && op.Op == "dial" {
					continue
				}
				return Fetched{}, lastErr
			}
			defer func() { _ = res.Body.Close() }()
			body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
			if err != nil {
				return Fetched{}, fmt.Errorf("the app's answer was cut off")
			}
			out := Fetched{Status: res.StatusCode, Location: res.Header.Get("Location"), Type: res.Header.Get("Content-Type"), Body: body}
			if int64(len(body)) > maxBytes {
				out.Body, out.Truncated = body[:maxBytes], true
			}
			return out, nil
		}
		if lastErr == nil {
			lastErr = errors.New("the app has no address")
		}
		return Fetched{}, lastErr
	}, nil
}
