package landns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type transport struct {
	base string
	http *http.Client
}

// statusError never carries the request URL, header or body.
type statusError struct {
	code    int
	message string
}

func (e *statusError) Error() string { return fmt.Sprintf("landns: http %d: %s", e.code, e.message) }

func (e *statusError) Unwrap() error {
	// ref: 22c9382bf33d
	if e.code == http.StatusUnauthorized || e.code == http.StatusForbidden {
		return ErrUnauthorized
	}
	// A 5xx can come from a proxy after the server did the work.
	if e.code >= 400 && e.code < 500 && e.code != http.StatusRequestTimeout {
		return errRefused
	}
	return nil
}

// onlyThisRecord reports whether err is about one record, so the next one is worth a try.
// A refused credential, a busy or absent server and a transport error are not.
func onlyThisRecord(err error) bool {
	if errors.Is(err, ErrUnauthorized) {
		return false
	}
	var se *statusError
	if errors.As(err, &se) {
		switch se.code {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return false
		}
		return true
	}
	return errors.Is(err, errRefused) || errors.Is(err, ErrInvalidRecord)
}

// do sends a url.Values body as a form and anything else as JSON.
func (t *transport) do(ctx context.Context, method, path string, header http.Header, body, out any) error {
	var rdr io.Reader
	contentType := "application/json"
	switch b := body.(type) {
	case nil:
	case url.Values:
		rdr, contentType = strings.NewReader(b.Encode()), "application/x-www-form-urlencoded"
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return fmt.Errorf("landns: encode request: %w", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, t.base+path, rdr)
	if err != nil {
		return fmt.Errorf("landns: build request: %w", err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if rdr != nil {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := t.http.Do(req)
	if err != nil {
		return fmt.Errorf("landns: reach the DNS server: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("landns: read answer: %w", err)
	}
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return &statusError{code: resp.StatusCode, message: msg}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("landns: the server answer is not the expected JSON, check the URL: %w", err)
		}
	}
	return nil
}
