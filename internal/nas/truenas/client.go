// Package truenas reads pools, datasets, disks and alerts over the TrueNAS JSON-RPC websocket API.
package truenas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/tlspin"
)

const maxMessage = 8 << 20

// Config is one connection, stored as one secret.
type Config struct {
	Host   string `json:"host"`
	APIKey string `json:"api_key"`
	// Fingerprint pins a self signed certificate (SHA-256, hex).
	Fingerprint string `json:"fingerprint,omitempty"`
}

// ErrInvalid marks bad input.
var ErrInvalid = errors.New("truenas: invalid input")

// ErrUnauthorized means the API key was refused.
var ErrUnauthorized = errors.New("truenas: the API key was refused")

// APIError is a method error answered by TrueNAS.
type APIError struct{ Message string }

func (e *APIError) Error() string { return "truenas: " + e.Message }

// Validate normalizes c in place.
func (c *Config) Validate() error {
	// ref: 7fbeceb9ea4e
	c.Host, c.APIKey = strings.TrimSpace(c.Host), strings.TrimSpace(c.APIKey)
	host := c.Host
	if h, _, err := net.SplitHostPort(c.Host); err == nil {
		host = h
	}
	if host == "" || strings.ContainsAny(c.Host, "/?#@ \r\n") {
		return fmt.Errorf("%w: host must be a name or IP, optionally with a port", ErrInvalid)
	}
	if c.APIKey == "" {
		return fmt.Errorf("%w: api key is required", ErrInvalid)
	}
	c.Fingerprint = tlspin.Normalize(c.Fingerprint)
	if !tlspin.Valid(c.Fingerprint) {
		return fmt.Errorf("%w: fingerprint must be a SHA-256 fingerprint", ErrInvalid)
	}
	return nil
}

// Session is one authenticated websocket.
type Session struct {
	ws *websocket.Conn
	id int
}

// Dial connects over TLS and signs in. TrueNAS revokes keys sent over plain connections, so there is no plain mode.
func Dial(ctx context.Context, cfg Config) (*Session, error) {
	hc := &http.Client{
		Transport: &http.Transport{TLSClientConfig: tlspin.Config(cfg.Fingerprint)},
		// The session stays with the configured host.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	ws, res, err := websocket.Dial(ctx, "wss://"+cfg.Host+"/api/current", &websocket.DialOptions{HTTPClient: hc})
	if res != nil && res.Body != nil {
		defer func() { _ = res.Body.Close() }()
	}
	if err != nil {
		return nil, fmt.Errorf("truenas: connect: %w", tlspin.Explain(err))
	}
	ws.SetReadLimit(maxMessage)
	s := &Session{ws: ws}
	var ok bool
	if err := s.Call(ctx, &ok, "auth.login_with_api_key", cfg.APIKey); err != nil {
		s.Close()
		return nil, err
	}
	if !ok {
		s.Close()
		return nil, ErrUnauthorized
	}
	return s, nil
}

// Close ends the session.
func (s *Session) Close() { _ = s.ws.Close(websocket.StatusNormalClosure, "") }

// Call runs one method and decodes its result into out.
func (s *Session) Call(ctx context.Context, out any, method string, params ...any) error {
	s.id++
	if params == nil {
		params = []any{}
	}
	req, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.id, "method": method, "params": params})
	if err != nil {
		return fmt.Errorf("truenas: encode %s: %w", method, err)
	}
	if err := s.ws.Write(ctx, websocket.MessageText, req); err != nil {
		return fmt.Errorf("truenas: send %s: %w", method, err)
	}
	for {
		_, raw, err := s.ws.Read(ctx)
		if err != nil {
			return fmt.Errorf("truenas: read %s: %w", method, err)
		}
		var res struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
				Data    struct {
					Reason string `json:"reason"`
				} `json:"data"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return fmt.Errorf("truenas: unreadable answer: %w", err)
		}
		// Notifications carry no id.
		if res.ID != s.id {
			continue
		}
		if res.Error != nil {
			msg := res.Error.Data.Reason
			if msg == "" {
				msg = res.Error.Message
			}
			return &APIError{Message: msg}
		}
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(res.Result, out); err != nil {
			return fmt.Errorf("truenas: decode %s: %w", method, err)
		}
		return nil
	}
}
