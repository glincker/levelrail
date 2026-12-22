package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	defaultBase  = "https://api.scaleway.com"
	maxBody      = 4 << 20
	readRetries  = 3
	backoffStart = 250 * time.Millisecond
	maxBackoff   = 5 * time.Second
	httpTimeout  = 60 * time.Second
)

var (
	zonePattern = regexp.MustCompile(`^[a-z]{2}-[a-z]{3}-[0-9]$`)
	uuidPattern = regexp.MustCompile(`^[0-9A-Fa-f-]{36}$`)
	errBadCred  = errors.New("credential must be JSON with secret_key and project_id")
)

// creds is the per call credential: a JSON object, never stored or logged.
type creds struct {
	SecretKey string `json:"secret_key"`
	ProjectID string `json:"project_id"`
	AccessKey string `json:"access_key"`
}

func parseCreds(raw []byte) (creds, error) {
	var c creds
	if err := json.Unmarshal(raw, &c); err != nil {
		return creds{}, errBadCred
	}
	c.SecretKey, c.ProjectID = strings.TrimSpace(c.SecretKey), strings.TrimSpace(c.ProjectID)
	if c.SecretKey == "" || !uuidPattern.MatchString(c.ProjectID) {
		return creds{}, errBadCred
	}
	return c, nil
}

// secrets lists every value that must never appear in text leaving the plugin.
func (c creds) secrets() []string { return []string{c.SecretKey, c.AccessKey} }

type client struct {
	base  string
	httpc *http.Client
	sleep func(context.Context, time.Duration) error
}

func newClient(base string) *client {
	return &client{base: strings.TrimRight(base, "/"), httpc: &http.Client{Timeout: httpTimeout}, sleep: sleepCtx}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type reply struct {
	code int
	body []byte
}

// call sends one request. Only reads (retry true) wait out a 429; a create is never repeated here.
func (cl *client) call(ctx context.Context, c creds, method, path string, q url.Values, body any, retry bool) (reply, error) {
	var payload []byte
	ctype := "application/json"
	switch b := body.(type) {
	case nil:
	case string:
		payload, ctype = []byte(b), "text/plain"
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return reply{}, status.Error(codes.Internal, "could not encode the request")
		}
		payload = raw
	}
	target := cl.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	delay := backoffStart
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
		if err != nil {
			return reply{}, status.Error(codes.Internal, "could not build the request")
		}
		req.Header.Set("X-Auth-Token", c.SecretKey)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", ctype)
		}
		resp, err := cl.httpc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return reply{}, status.FromContextError(ctx.Err()).Err()
			}
			return reply{}, status.Error(codes.Unavailable, "Scaleway could not be reached")
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		_ = resp.Body.Close()
		if rerr != nil {
			return reply{}, status.Error(codes.Unavailable, "Scaleway response was cut short")
		}
		if resp.StatusCode == http.StatusTooManyRequests && retry && attempt < readRetries {
			if err := cl.sleep(ctx, delay); err != nil {
				return reply{}, status.FromContextError(err).Err()
			}
			delay = min(delay*2, maxBackoff)
			continue
		}
		return reply{code: resp.StatusCode, body: data}, nil
	}
}

// fail maps a non success reply to a typed gRPC error whose text never carries the credential.
func fail(c creds, r reply) error {
	var e struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(r.body, &e)
	msg := pluginkit.Truncate(pluginkit.Redact(strings.Join(strings.Fields(e.Message), " "), c.secrets()...), 160)
	switch {
	case r.code == http.StatusUnauthorized:
		return status.Error(codes.Unauthenticated, "Scaleway rejected the credential")
	case r.code == http.StatusForbidden:
		return status.Error(codes.PermissionDenied, "the Scaleway key lacks the permission this call needs")
	case r.code == http.StatusNotFound:
		return status.Error(codes.NotFound, "not found")
	case r.code == http.StatusTooManyRequests:
		return status.Error(codes.ResourceExhausted, "Scaleway rate limit reached")
	case r.code >= 500:
		return status.Error(codes.Unavailable, fmt.Sprintf("Scaleway answered %d", r.code))
	}
	return status.Error(codes.InvalidArgument, fmt.Sprintf("Scaleway answered %d: %s", r.code, msg))
}

// decode parses a success body, a malformed one is an internal error.
func decode(r reply, into any) error {
	if err := json.Unmarshal(r.body, into); err != nil {
		return status.Error(codes.Internal, "unexpected response from Scaleway")
	}
	return nil
}

func okCode(code int) bool { return code >= 200 && code < 300 }

func zoneOK(z string) error {
	if !zonePattern.MatchString(z) {
		return status.Error(codes.InvalidArgument, "region must be a Scaleway zone such as fr-par-1")
	}
	return nil
}

func instPath(zone, rest string) string { return "/instance/v1/zones/" + zone + rest }
