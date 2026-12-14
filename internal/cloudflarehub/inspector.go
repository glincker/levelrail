// Package cloudflarehub holds one Cloudflare API token and reports what it can do.
package cloudflarehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// BaseURL is Cloudflare's v4 API root.
const BaseURL = "https://api.cloudflare.com/client/v4"

// Evidence values say how a feature verdict was reached.
const (
	EvidenceGranted     = "granted"
	EvidenceProbeOK     = "probe_ok"
	EvidenceProbeDenied = "probe_denied"
	EvidenceUnknown     = "unknown"
)

// Token types and verify statuses.
const (
	TypeUser     = "user"
	TypeAccount  = "account"
	StatusActive = "active"
	// StatusInvalid means neither verify endpoint accepted the token.
	StatusInvalid = "invalid"
)

// Feature names in the matrix.
const (
	FeatureAccount = "account"
	FeatureZones   = "zones"
	FeatureDNS     = "dns"
	FeatureSSL     = "ssl"
	FeatureTunnels = "tunnels"
	FeatureR2      = "r2"
	FeaturePages   = "pages"
	FeatureWorkers = "workers"
	FeatureAccess  = "access"
	// FeatureTokenRoll is the capability to roll this token in place; it is never probed by rolling.
	FeatureTokenRoll = "token_roll"
	rollGroup        = "API Tokens Write"
	rollScope        = "User: API Tokens: Edit"
	// FeatureCachePurge has no read-only probe, so it is enabled only from the permission groups.
	FeatureCachePurge = "cache_purge"
)

const (
	profileTokensURL = "https://dash.cloudflare.com/profile/api-tokens" //nolint:gosec // a public dashboard URL, not a credential
	maxRetries       = 2
	maxRetryWait     = 30 * time.Second
	maxBody          = 1 << 20
)

// ErrUnreachable means Cloudflare could not be reached or kept rate limiting.
var ErrUnreachable = errors.New("cloudflarehub: cloudflare unreachable")

// Feature is one row of the matrix. EditProven is always false from a read-only inspection.
type Feature struct {
	Feature      string `json:"feature"`
	Enabled      bool   `json:"enabled"`
	Evidence     string `json:"evidence"`
	MissingScope string `json:"missing_scope"`
	EditURL      string `json:"edit_url"`
	EditProven   bool   `json:"edit_proven"`
}

// Check is the credential-free outcome of one inspection.
type Check struct {
	Status              string     `json:"status"`
	Valid               bool       `json:"valid"`
	TokenType           string     `json:"token_type"`
	AccountID           string     `json:"account_id"`
	ExpiresAt           *time.Time `json:"expires_at,omitempty"`
	NotBefore           *time.Time `json:"not_before,omitempty"`
	PermissionsReadable bool       `json:"permissions_readable"`
	PermissionGroups    []string   `json:"permission_groups"`
	Features            []Feature  `json:"features"`
	EditProvenNote      string     `json:"edit_proven_note"`
	CheckedAt           time.Time  `json:"checked_at"`
}

type featureDef struct {
	name   string
	scope  string
	groups []string
	// path builds the read-only probe path; zone and account scoped features use the ids.
	path func(zone, account string) string
	need string // "zone", "account" or ""
}

var featureDefs = []featureDef{
	{FeatureAccount, "Account: Account Settings: Read", []string{"Account Settings Read", "Account Settings Write"},
		func(_, _ string) string { return "/accounts?per_page=5" }, ""},
	{FeatureZones, "Zone: Zone: Read", []string{"Zone Read", "Zone Write"},
		func(_, _ string) string { return "/zones?per_page=5" }, ""},
	{FeatureDNS, "Zone: DNS: Edit", []string{"DNS Write"},
		func(z, _ string) string { return "/zones/" + z + "/dns_records?per_page=1" }, "zone"},
	{FeatureSSL, "Zone: SSL and Certificates: Edit", []string{"SSL and Certificates Write"},
		func(z, _ string) string { return "/zones/" + z + "/ssl/certificate_packs" }, "zone"},
	{FeatureTunnels, "Account: Cloudflare Tunnel: Edit", []string{"Cloudflare Tunnel Write"},
		func(_, a string) string { return "/accounts/" + a + "/cfd_tunnel?per_page=1&is_deleted=false" }, "account"},
	{FeatureR2, "Account: Workers R2 Storage: Edit", []string{"Workers R2 Storage Write"},
		func(_, a string) string { return "/accounts/" + a + "/r2/buckets" }, "account"},
	{FeaturePages, "Account: Cloudflare Pages: Edit", []string{"Pages Write", "Cloudflare Pages Write"},
		func(_, a string) string { return "/accounts/" + a + "/pages/projects" }, "account"},
	{FeatureWorkers, "Account: Workers Scripts: Edit", []string{"Workers Scripts Write"},
		func(_, a string) string { return "/accounts/" + a + "/workers/scripts" }, "account"},
	{FeatureAccess, "Account: Access: Apps and Policies: Edit", []string{"Access: Apps and Policies Write"},
		func(_, a string) string { return "/accounts/" + a + "/access/apps?per_page=1" }, "account"},
	{FeatureCachePurge, "Zone: Cache Purge: Purge", []string{"Cache Purge"}, nil, ""},
}

// Inspector reads what a token is and what it can reach. Calls run one at a time.
type Inspector struct {
	BaseURL string
	HTTP    *http.Client
	// Sleep waits out a 429; tests replace it.
	Sleep func(time.Duration)
	Now   func() time.Time
}

// NewInspector returns an Inspector against the live API.
func NewInspector() *Inspector {
	// ref: 30e676ee0f83
	return &Inspector{BaseURL: BaseURL, HTTP: &http.Client{Timeout: 20 * time.Second}, Sleep: time.Sleep, Now: time.Now}
}

type envelope struct {
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
}

// get returns the HTTP status and decoded envelope, retrying a 429 per Retry-After.
func (in *Inspector) get(ctx context.Context, token, path string) (int, envelope, error) {
	var env envelope
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(in.BaseURL, "/")+path, nil)
		if err != nil {
			return 0, env, fmt.Errorf("cloudflarehub: build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := in.HTTP.Do(req)
		if err != nil {
			return 0, env, fmt.Errorf("%w: %s", ErrUnreachable, urlErrorKind(err))
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			wait := retryAfter(resp.Header.Get("Retry-After"))
			if attempt >= maxRetries || wait > maxRetryWait {
				return resp.StatusCode, env, fmt.Errorf("%w: rate limited", ErrUnreachable)
			}
			in.Sleep(wait)
			continue
		}
		_ = json.Unmarshal(body, &env)
		return resp.StatusCode, env, nil
	}
}

// urlErrorKind drops the URL and any wrapped detail so no request data reaches a message.
func urlErrorKind(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Timeout() {
		return "timeout"
	}
	return "network error"
}

func retryAfter(h string) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	return time.Second
}

type verifyResult struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	ExpiresOn *time.Time `json:"expires_on"`
	NotBefore *time.Time `json:"not_before"`
}

func ok(code int, env envelope) bool { return code == http.StatusOK && env.Success }

// Inspect verifies the token, reads its details when allowed, then probes each feature.
func (in *Inspector) Inspect(ctx context.Context, token string) (Check, error) {
	chk := Check{Status: StatusInvalid, PermissionGroups: []string{}, Features: []Feature{}, CheckedAt: in.Now().UTC(),
		EditProvenNote: "read probes cannot prove edit rights; a feature marked enabled may still refuse writes"}
	var vr verifyResult
	code, env, err := in.get(ctx, token, "/user/tokens/verify")
	if err != nil {
		return chk, err
	}
	if ok(code, env) && json.Unmarshal(env.Result, &vr) == nil {
		chk.TokenType = TypeUser
	} else {
		acct, err := in.firstAccount(ctx, token)
		if err != nil {
			return chk, err
		}
		if acct == "" {
			return chk, nil
		}
		code, env, err = in.get(ctx, token, "/accounts/"+acct+"/tokens/verify")
		if err != nil {
			return chk, err
		}
		if !ok(code, env) || json.Unmarshal(env.Result, &vr) != nil {
			return chk, nil
		}
		chk.TokenType, chk.AccountID = TypeAccount, acct
	}
	chk.Status, chk.ExpiresAt, chk.NotBefore = vr.Status, vr.ExpiresOn, vr.NotBefore
	chk.Valid = vr.Status == StatusActive
	if !chk.Valid {
		return chk, nil
	}
	groups, readable, err := in.permissionGroups(ctx, token, chk.TokenType, chk.AccountID, vr.ID)
	if err != nil {
		return chk, err
	}
	chk.PermissionsReadable, chk.PermissionGroups = readable, groups
	return chk, in.probeFeatures(ctx, token, &chk)
}

func (in *Inspector) firstAccount(ctx context.Context, token string) (string, error) {
	code, env, err := in.get(ctx, token, "/accounts?per_page=5")
	if err != nil || !ok(code, env) {
		return "", err
	}
	var accts []struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(env.Result, &accts) != nil || len(accts) == 0 {
		return "", nil
	}
	return accts[0].ID, nil
}

// permissionGroups reads the token's own policies; it needs User API Tokens Read.
func (in *Inspector) permissionGroups(ctx context.Context, token, typ, acct, id string) ([]string, bool, error) {
	path := "/user/tokens/" + url.PathEscape(id)
	if typ == TypeAccount {
		path = "/accounts/" + acct + "/tokens/" + url.PathEscape(id)
	}
	code, env, err := in.get(ctx, token, path)
	if err != nil || !ok(code, env) {
		return []string{}, false, err
	}
	var det struct {
		Policies []struct {
			Effect           string `json:"effect"`
			PermissionGroups []struct {
				Name string `json:"name"`
			} `json:"permission_groups"`
		} `json:"policies"`
	}
	if json.Unmarshal(env.Result, &det) != nil {
		return []string{}, false, nil
	}
	seen := map[string]bool{}
	out := []string{}
	for _, p := range det.Policies {
		if p.Effect != "allow" {
			continue
		}
		for _, g := range p.PermissionGroups {
			if g.Name != "" && !seen[g.Name] {
				seen[g.Name] = true
				out = append(out, g.Name)
			}
		}
	}
	return out, true, nil
}

func hasGroup(groups, want []string) bool {
	for _, g := range groups {
		for _, w := range want {
			if strings.EqualFold(g, w) {
				return true
			}
		}
	}
	return false
}

func (in *Inspector) probeFeatures(ctx context.Context, token string, chk *Check) error {
	zone, acct := "", chk.AccountID
	for _, def := range featureDefs {
		f := Feature{Feature: def.name, Evidence: EvidenceUnknown}
		granted := chk.PermissionsReadable && hasGroup(chk.PermissionGroups, def.groups)
		alwaysProbe := def.name == FeatureAccount || def.name == FeatureZones
		switch {
		case granted && !alwaysProbe:
			f.Enabled, f.Evidence = true, EvidenceGranted
		case def.path == nil:
			f.Evidence = EvidenceUnknown
		case (def.need == "zone" && zone == "") || (def.need == "account" && acct == ""):
			f.Evidence = EvidenceUnknown
		default:
			code, env, err := in.get(ctx, token, def.path(zone, acct))
			if err != nil {
				return err
			}
			switch {
			case ok(code, env):
				f.Enabled, f.Evidence = true, EvidenceProbeOK
				if def.name == FeatureAccount && acct == "" {
					acct = firstID(env.Result, "id")
				}
				if def.name == FeatureZones {
					zone = firstID(env.Result, "id")
					if acct == "" {
						acct = firstNestedAccount(env.Result)
					}
				}
			case code == http.StatusUnauthorized || code == http.StatusForbidden:
				f.Evidence = EvidenceProbeDenied
			}
		}
		if !f.Enabled || (chk.PermissionsReadable && !granted) {
			f.MissingScope = def.scope
		}
		chk.Features = append(chk.Features, f)
	}
	if chk.AccountID == "" {
		chk.AccountID = acct
	}
	chk.Features = append(chk.Features, rollFeature(chk))
	editURL := profileTokensURL
	if chk.TokenType == TypeAccount && chk.AccountID != "" {
		editURL = "https://dash.cloudflare.com/" + chk.AccountID + "/api-tokens"
	}
	for i := range chk.Features {
		chk.Features[i].EditURL = editURL
	}
	return nil
}

func firstID(raw json.RawMessage, key string) string {
	var rows []map[string]json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
		return ""
	}
	var s string
	_ = json.Unmarshal(rows[0][key], &s)
	return s
}

func firstNestedAccount(raw json.RawMessage) string {
	var rows []struct {
		Account struct {
			ID string `json:"id"`
		} `json:"account"`
	}
	if json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
		return ""
	}
	return rows[0].Account.ID
}

// rollFeature reads the roll capability from the permission groups only.
func rollFeature(chk *Check) Feature {
	f := Feature{Feature: FeatureTokenRoll, Evidence: EvidenceUnknown, MissingScope: rollScope}
	if chk.TokenType != TypeUser || !chk.PermissionsReadable {
		return f
	}
	if hasGroup(chk.PermissionGroups, []string{rollGroup}) {
		f.Enabled, f.Evidence, f.MissingScope = true, EvidenceGranted, ""
	}
	return f
}
