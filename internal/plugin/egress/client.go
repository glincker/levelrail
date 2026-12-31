// Package egress holds what the control plane and the egress proxy program
// share: policy types, credentials and the policy channel client.
package egress

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// PushPolicy sends a policy to a sidecar over its Unix socket.
func PushPolicy(ctx context.Context, socketPath string, p Policy) error {
	body, err := EncodePolicy(p)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socketPath)
			},
			DisableKeepAlives: true,
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, "http://policy/policy", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("push policy: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("push policy: status %d: %s", resp.StatusCode, string(msg))
	}
	return nil
}

// maxDenialsBody caps what a sidecar may return so a bad peer cannot bloat memory.
const maxDenialsBody = 1 << 20

// FetchDenials reads the denial tally from a sidecar's policy socket. It is read-only.
func FetchDenials(ctx context.Context, socketPath string, timeout time.Duration) ([]DenialCount, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socketPath)
			},
			DisableKeepAlives: true,
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://policy/denials", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read denials: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("read denials: status %d", resp.StatusCode)
	}
	var out []DenialCount
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxDenialsBody)).Decode(&out); err != nil {
		return nil, fmt.Errorf("read denials: %w", err)
	}
	return out, nil
}
