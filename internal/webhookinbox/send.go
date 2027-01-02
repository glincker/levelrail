package webhookinbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// maxTargetPath bounds a stored target path.
const maxTargetPath = 2048

// ErrBadPath means a target path could leave the app's own address.
var ErrBadPath = errors.New("the path must start with exactly one slash and stay on the app")

func parsePath(path string) (*url.URL, error) {
	// ref: 1b1abb14e84e
	if len(path) > maxTargetPath || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\#\r\n\t ") {
		return nil, ErrBadPath
	}
	u, err := url.Parse(path)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || strings.HasPrefix(u.Path, "//") {
		return nil, ErrBadPath
	}
	return u, nil
}

// ValidPath reports why path cannot be used as a target.
func ValidPath(path string) error {
	_, err := parsePath(path)
	return err
}

// TargetURL joins path onto the app's base address without changing its host.
func TargetURL(base, path string) (string, error) {
	p, err := parsePath(path)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return "", errors.New("webhookinbox: the app has no usable address")
	}
	out := url.URL{Scheme: u.Scheme, Host: u.Host, Path: p.Path, RawPath: p.RawPath, RawQuery: p.RawQuery}
	return out.String(), nil
}

// NewClient returns a client that never follows a redirect or uses an outbound proxy.
func NewClient() *http.Client {
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		direct := t.Clone()
		direct.Proxy = nil
		c.Transport = direct
	}
	return c
}

// Call is one replay of a stored webhook.
type Call struct {
	URL        string
	DeliveryID string
	Attempt    int
	Secret     []byte
	Headers    map[string][]string
	Body       []byte
}

// Send posts a stored webhook with a fresh signature, so an app that slept past
// the sender's time window can still verify it. Errors never carry the URL.
func Send(ctx context.Context, client *http.Client, c Call, now time.Time) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(c.Body))
	if err != nil {
		return 0, errors.New("webhookinbox: could not build the request")
	}
	for name, values := range c.Headers {
		for _, v := range values {
			req.Header.Add(name, v)
		}
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	req.Header.Set(HeaderReplayDelivery, c.DeliveryID)
	req.Header.Set(HeaderReplayAttempt, strconv.Itoa(c.Attempt))
	req.Header.Set(HeaderReplayTimestamp, ts)
	req.Header.Set(HeaderReplaySignature, Sign(c.Secret, ts, c.Body))
	res, err := client.Do(req) //nolint:gosec // the host is the app's own address, see TargetURL
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("webhookinbox: send: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("the app answered %d", res.StatusCode)
	}
	return res.StatusCode, nil
}
