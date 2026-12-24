package cloudflarehub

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

// ErrCannotRoll means the stored token cannot roll itself; the person should use Replace.
var ErrCannotRoll = errors.New("this token cannot roll itself (account tokens, and user tokens without API Tokens Write, cannot); create a new token and use Replace (cloudflare connect)")

// rollValue asks Cloudflare for a new value of the user token and returns it.
// The caller must never log or return the result.
func (in *Inspector) rollValue(ctx context.Context, token string) (string, error) {
	// ref: 0c70efb149ab
	code, env, err := in.get(ctx, token, "/user/tokens/verify")
	if err != nil {
		return "", err
	}
	var vr verifyResult
	if !ok(code, env) || json.Unmarshal(env.Result, &vr) != nil || vr.ID == "" {
		return "", ErrCannotRoll
	}
	path := "/user/tokens/" + url.PathEscape(vr.ID) + "/value"
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(in.BaseURL, "/")+path, bytes.NewReader([]byte("{}")))
	if err != nil {
		return "", fmt.Errorf("cloudflarehub: build roll request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := in.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrUnreachable, urlErrorKind(err))
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return "", ErrCannotRoll
	}
	var res envelope
	var value string
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &res) != nil || !res.Success ||
		json.Unmarshal(res.Result, &value) != nil || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: roll was not accepted (status %d)", ErrUnreachable, resp.StatusCode)
	}
	return strings.TrimSpace(value), nil
}

// Roll replaces the stored user token's value in place, then re-runs the check.
func (s *Service) Roll(ctx context.Context) (Status, error) {
	st, err := s.roll(ctx)
	if err == nil {
		s.listNewAccounts(ctx)
	}
	return st, err
}

func (s *Service) roll(ctx context.Context) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.store.GetCloudflareHub(ctx); err != nil {
		return Status{}, mapNotFound(err)
	}
	token, err := s.secrets.Resolve(ctx, SecretService, SecretKey)
	if err != nil || token == "" {
		return Status{}, ErrNotConnected
	}
	fresh, err := s.inspector.rollValue(ctx, token)
	if err != nil {
		return Status{}, err
	}
	// The old value is dead at Cloudflare now, so a failed save here needs a Replace.
	if err := s.secrets.SetValue(ctx, SecretService, SecretKey, fresh); err != nil {
		return Status{}, fmt.Errorf("cloudflarehub: save rolled token (the old value no longer works, use Replace): %w", err)
	}
	st, err := s.recheckLocked(ctx)
	st.Rotated = true
	return st, err
}
