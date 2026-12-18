package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// The names this machine's local login is saved and found again under.
const (
	LocalProfile         = "this-mac"
	LocalLoginTokenName  = "this-mac vm login" //nolint:gosec // a token label, not a credential
	LocalLoginPolicyName = "this-mac-database-access"
)

// localLoginPolicy grants only the tunnel and new database users, and takes back the write
// ability on existing databases, so the token cannot delete or reconfigure one.
const localLoginPolicy = `{"Statement":[{"Effect":"Allow","Action":["db:tunnel","db:user-create"],"Resource":["database:*"]},{"Effect":"Deny","Action":["write"],"Resource":["database:*"]}]}`

const (
	tokensPath      = "/api/v1/auth/tokens" //nolint:gosec // a route, not a credential
	logoutPath      = "/api/v1/auth/logout"
	principalToken  = "token"
	localLoginGrant = "database tunnel and database user creation only; no changes to existing databases"
)

// LocalLoginAbilities are the flat abilities of the local login token.
func LocalLoginAbilities() []string { return []string{"read", "write", "deploy"} }

// WithSessionCookie authenticates requests with a dashboard session instead of a token.
func WithSessionCookie(c *http.Cookie) Option {
	// ref: 56e62d54e17c
	return func(cl *Client) { cl.session = &http.Cookie{Name: c.Name, Value: c.Value} } //nolint:gosec // a request cookie
}

// LocalLoginRequest is what IssueLocalLogin needs. Save persists the credentials; the token
// reaches the caller only through it. PreviousTokenID is the one token it replaces.
type LocalLoginRequest struct {
	BaseURL   string
	Session   *http.Cookie
	Days      int
	UserAgent string
	Save      func(Credentials) error

	PreviousTokenID string
}

// LocalLogin describes the issued login without any secret.
type LocalLogin struct {
	TokenID   string
	ExpiresAt string
	Abilities []string
	Grant     string
	Revoked   int
	Warnings  []string
}

type issuedToken struct {
	ID        string     `json:"id"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at"`
}

type issueTokenRequest struct {
	Name          string   `json:"name"`
	Abilities     []string `json:"abilities"`
	ExpiresInDays int      `json:"expires_in_days"`
}

// IssueLocalLogin trades a root session for a short lived token limited to read, write, deploy,
// database tunnels and database users, saves it, revokes the previous one and ends the session.
func IssueLocalLogin(ctx context.Context, req LocalLoginRequest) (LocalLogin, error) {
	if req.Session == nil || req.Save == nil || req.Days < 1 {
		return LocalLogin{}, errors.New("local login needs a session, a save function and a lifetime of at least one day")
	}
	c := NewClient(req.BaseURL, "", WithSessionCookie(req.Session), WithUserAgent(req.UserAgent), WithTimeout(time.Minute))
	defer func() {
		// The session is root: end it as soon as the narrower token exists or the attempt failed.
		_ = c.do(context.WithoutCancel(ctx), http.MethodPost, logoutPath, nil, nil)
	}()
	info, err := FetchInstanceInfo(ctx, &http.Client{Timeout: time.Minute, Transport: UserAgentTransport(LocalPinTransport(), req.UserAgent)}, req.BaseURL)
	if err != nil {
		return LocalLogin{}, err
	}
	policyID, err := c.ensureLocalPolicy(ctx)
	if err != nil {
		return LocalLogin{}, fmt.Errorf("prepare the database access policy: %w", err)
	}
	var tok issuedToken
	body := issueTokenRequest{Name: LocalLoginTokenName, Abilities: LocalLoginAbilities(), ExpiresInDays: req.Days}
	if err := c.do(ctx, http.MethodPost, tokensPath, body, &tok); err != nil {
		return LocalLogin{}, fmt.Errorf("create the local token: %w", err)
	}
	if tok.ID == "" || tok.Token == "" {
		return LocalLogin{}, errors.New("the control plane returned no token")
	}
	undo := func(cause error) error {
		if rerr := c.revokeToken(context.WithoutCancel(ctx), tok.ID); rerr != nil {
			return errors.Join(cause, fmt.Errorf("the new token %s could not be revoked and stays valid until it expires: %w", tok.ID, rerr))
		}
		return cause
	}
	if err := c.AttachPolicy(ctx, policyID, AttachPolicyRequest{PrincipalType: principalToken, PrincipalID: tok.ID}); err != nil {
		return LocalLogin{}, undo(fmt.Errorf("grant database access: %w", err))
	}
	creds := Credentials{APIURL: req.BaseURL, Token: tok.Token, TokenID: tok.ID}
	if tok.ExpiresAt != nil {
		creds.TokenExpiresAt = tok.ExpiresAt.UTC().Format(time.RFC3339)
	}
	if info != nil {
		creds.InstanceID, creds.Fingerprint, creds.ServerName = info.InstanceID, info.Fingerprint, info.Name
	}
	if err := req.Save(creds); err != nil {
		return LocalLogin{}, undo(fmt.Errorf("save the login: %w", err))
	}
	out := LocalLogin{TokenID: tok.ID, ExpiresAt: creds.TokenExpiresAt, Abilities: LocalLoginAbilities(), Grant: localLoginGrant}
	keep := []string{tok.ID}
	if prev := req.PreviousTokenID; prev != "" && prev != tok.ID {
		var apiErr *APIError
		switch err := c.revokeToken(ctx, prev); {
		case err == nil:
			out.Revoked = 1
		case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound:
		default:
			// Its attachment stays, because the Deny in the policy still limits it.
			keep = append(keep, prev)
			out.Warnings = append(out.Warnings, fmt.Sprintf("the previous token %s could not be revoked and stays valid until it expires: %v", prev, err))
		}
	}
	out.Warnings = append(out.Warnings, c.detachOtherPrincipals(ctx, policyID, keep)...)
	return out, nil
}

// ensureLocalPolicy resets an edited policy of the reserved name, so it never grants more than intended.
func (c *Client) ensureLocalPolicy(ctx context.Context) (string, error) {
	want := PolicyRequest{Name: LocalLoginPolicyName, Description: "Database tunnel and database users for the local desktop login.", Document: json.RawMessage(localLoginPolicy)}
	all, err := c.ListPolicies(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(all, func(p PolicyResource) bool { return p.Name == LocalLoginPolicyName })
	if i < 0 {
		p, err := c.CreatePolicy(ctx, want)
		return p.ID, err
	}
	var have bytes.Buffer
	if json.Compact(&have, all[i].Document) == nil && have.String() == localLoginPolicy {
		return all[i].ID, nil
	}
	_, err = c.UpdatePolicy(ctx, all[i].ID, want)
	return all[i].ID, err
}

func (c *Client) revokeToken(ctx context.Context, tokenID string) error {
	return c.do(ctx, http.MethodDelete, tokensPath+"/"+url.PathEscape(tokenID), nil, nil)
}

// detachOtherPrincipals is best effort: the new login already works, so a failure only warns.
func (c *Client) detachOtherPrincipals(ctx context.Context, policyID string, keep []string) []string {
	all, err := c.ListPolicyAttachments(ctx, policyID)
	if err != nil {
		return []string{fmt.Sprintf("could not list who else holds the %s policy: %v", LocalLoginPolicyName, err)}
	}
	var warnings []string
	for _, a := range all {
		if a.PrincipalType == principalToken && slices.Contains(keep, a.PrincipalID) {
			continue
		}
		if err := c.DetachPolicy(ctx, policyID, a.PrincipalType, a.PrincipalID); err != nil {
			warnings = append(warnings, fmt.Sprintf("could not detach %s %s from the %s policy: %v", a.PrincipalType, a.PrincipalID, LocalLoginPolicyName, err))
		}
	}
	return warnings
}
