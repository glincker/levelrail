package webhookrelay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ErrTarget means the local address to forward to is not usable.
var ErrTarget = errors.New("the target must be a port, host:port or an http or https URL")

// ParseTarget reads "3000", "localhost:3000" or "http://localhost:3000/hooks".
func ParseTarget(s string) (*url.URL, error) {
	// ref: 3b325384d005
	s = strings.TrimSpace(s)
	if s != "" && strings.Trim(s, "0123456789") == "" {
		s = net.JoinHostPort("localhost", s)
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, ErrTarget
	}
	return u, nil
}

// Forward sends a captured request to the local target and returns its status.
// Redirects are not followed, so the request never leaves the chosen target.
func Forward(ctx context.Context, client *http.Client, target *url.URL, e Entry) (int, error) {
	u := *target
	escaped := strings.TrimSuffix(target.EscapedPath(), "/")
	if p := strings.TrimPrefix(e.Path, "/"); p != "" || e.Path == "/" {
		escaped += "/" + p
	}
	path, err := url.PathUnescape(escaped)
	if err != nil {
		return 0, fmt.Errorf("forward webhook: %w", err)
	}
	u.Path, u.RawPath, u.RawQuery, u.Fragment = path, escaped, e.Query, ""
	req, err := http.NewRequestWithContext(ctx, e.Method, u.String(), bytes.NewReader(e.Body))
	if err != nil {
		return 0, fmt.Errorf("forward webhook: %w", err)
	}
	req.Header = e.Header.Clone()
	if req.Header == nil {
		req.Header = http.Header{}
	}
	if _, ok := req.Header["User-Agent"]; !ok {
		req.Header["User-Agent"] = []string{""} // stops Go adding its own
	}
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return 0, fmt.Errorf("forward webhook: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, nil
}
