package cloudflarehub

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// TokenNamePrefix marks tokens Levelrail minted. The prefix lives on the Cloudflare side, so it
// survives audit retention and works on a fresh install pointed at an old account.
const TokenNamePrefix = "levelrail-"

// Resource key roots Cloudflare policies use.
const (
	resourceAccountRoot = "com.cloudflare.api.account."
	resourceZoneRoot    = "com.cloudflare.api.account.zone."
	scopeZone           = "com.cloudflare.api.account.zone"
	scopeAccount        = "com.cloudflare.api.account"
	tokensPerPage       = 20
)

// ErrHubTokenInUse means the token asked to be revoked is the one the hub itself runs on.
var ErrHubTokenInUse = errors.New("this is the token Levelrail uses for Cloudflare")

// ErrInvalidResource means a resource is neither "account" nor "zone/<id>", or no permission group fits it.
var ErrInvalidResource = errors.New("invalid resource")

// ErrForbiddenGroup means the group manages API tokens, which a minted token must never hold.
var ErrForbiddenGroup = errors.New("token management groups cannot be minted")

// ErrInvalidPermissionGroup means a name is not in Cloudflare's permission group list.
var ErrInvalidPermissionGroup = errors.New("unknown permission group")

// HubToken returns the stored hub token whatever the feature matrix says. The caller must never log or return it.
func (s *Service) HubToken(ctx context.Context) (string, error) {
	// ref: 60c266508a6c
	if s == nil {
		return "", nil
	}
	if _, err := s.store.GetCloudflareHub(ctx); err != nil {
		return "", nil
	}
	return s.secrets.Resolve(ctx, SecretService, SecretKey)
}

// TokenPolicy is one policy of an API token.
type TokenPolicy struct {
	Effect           string   `json:"effect"`
	PermissionGroups []string `json:"permission_groups"`
	Resources        []string `json:"resources"`
}

// TokenInfo is a token without its value.
type TokenInfo struct {
	ID         string
	Name       string
	Status     string
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	Policies   []TokenPolicy
}

type cfTokenPolicy struct {
	Effect           string         `json:"effect"`
	PermissionGroups []cfPermGroup  `json:"permission_groups"`
	Resources        map[string]any `json:"resources"`
}

type cfPermGroup struct {
	ID     string   `json:"id"`
	Name   string   `json:"name,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
}

type cfToken struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Status     string          `json:"status"`
	ExpiresOn  *time.Time      `json:"expires_on"`
	LastUsedOn *time.Time      `json:"last_used_on"`
	Policies   []cfTokenPolicy `json:"policies"`
}

// Tokens manages API tokens through the hub token. Account tokens use the account routes, user tokens the user routes.
type Tokens struct {
	C         *Console
	AccountID string
	// Account is true when the hub token is an account token.
	Account bool
}

func (t *Tokens) base() string {
	if t.Account {
		return "/accounts/" + url.PathEscape(t.AccountID) + "/tokens"
	}
	return "/user/tokens"
}

func toTokenInfo(c cfToken) TokenInfo {
	out := TokenInfo{ID: c.ID, Name: c.Name, Status: c.Status, ExpiresAt: c.ExpiresOn, LastUsedAt: c.LastUsedOn, Policies: []TokenPolicy{}}
	for _, p := range c.Policies {
		tp := TokenPolicy{Effect: p.Effect, PermissionGroups: []string{}, Resources: []string{}}
		for _, g := range p.PermissionGroups {
			tp.PermissionGroups = append(tp.PermissionGroups, g.Name)
		}
		for k := range p.Resources {
			tp.Resources = append(tp.Resources, k)
		}
		sort.Strings(tp.Resources)
		out.Policies = append(out.Policies, tp)
	}
	return out
}

// VerifyID returns the id of the token the client runs on.
func (t *Tokens) VerifyID(ctx context.Context) (string, error) {
	var v struct {
		ID string `json:"id"`
	}
	if err := t.C.Do(ctx, http.MethodGet, t.base()+"/verify", nil, nil, &v); err != nil {
		return "", err
	}
	return v.ID, nil
}

// Get reads one token's details, never its value.
func (t *Tokens) Get(ctx context.Context, id string) (TokenInfo, error) {
	var c cfToken
	if err := t.C.Do(ctx, http.MethodGet, t.base()+"/"+url.PathEscape(id), nil, nil, &c); err != nil {
		return TokenInfo{}, err
	}
	return toTokenInfo(c), nil
}

// List returns every token of the account or user.
func (t *Tokens) List(ctx context.Context) ([]TokenInfo, error) {
	raw, err := ListAll[cfToken](ctx, t.C, t.base(), url.Values{"per_page": {strconv.Itoa(tokensPerPage)}})
	if err != nil {
		return nil, err
	}
	out := make([]TokenInfo, 0, len(raw))
	for _, c := range raw {
		out = append(out, toTokenInfo(c))
	}
	return out, nil
}

// PermissionGroups lists Cloudflare's groups; each answers to its name and its id.
func (t *Tokens) PermissionGroups(ctx context.Context) ([]PermissionGroup, error) {
	var raw []cfPermGroup
	if err := t.C.Do(ctx, http.MethodGet, t.base()+"/permission_groups", nil, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]PermissionGroup, 0, len(raw))
	for _, g := range raw {
		out = append(out, PermissionGroup(g))
	}
	return out, nil
}

// PermissionGroup is one entry of Cloudflare's permission group list.
type PermissionGroup struct {
	ID     string
	Name   string
	Scopes []string
}

// MintSpec is a validated token request.
type MintSpec struct {
	Name      string
	Groups    []string
	Resources []string
	ExpiresAt *time.Time
}

// MintPlan is the credential-free outline of a mint.
type MintPlan struct {
	Name      string   `json:"name"`
	Groups    []string `json:"permission_groups"`
	Resources []string `json:"resources"`
	ExpiresAt *string  `json:"expires_at"`
}

// Minted is the one time result of a mint. Value is a secret: never log, audit, cache or store it.
type Minted struct {
	ID    string
	Value string
}

// PrefixedName adds the Levelrail prefix once.
func PrefixedName(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, TokenNamePrefix) {
		return name
	}
	return TokenNamePrefix + name
}

// ParseResources splits the request resources into the account flag and the zone ids; anything else is invalid.
func ParseResources(in []string, zoneOK func(string) bool) (account bool, zones []string, err error) {
	seen := map[string]bool{}
	for _, r := range in {
		switch {
		case r == "account":
			account = true
		case strings.HasPrefix(r, "zone/") && zoneOK(strings.TrimPrefix(r, "zone/")):
			id := strings.TrimPrefix(r, "zone/")
			if !seen[id] {
				seen[id] = true
				zones = append(zones, id)
			}
		default:
			return false, nil, ErrInvalidResource
		}
	}
	if !account && len(zones) == 0 {
		return false, nil, ErrInvalidResource
	}
	return account, zones, nil
}

// ResolveGroups maps names or ids to Cloudflare groups and refuses unknown ones.
func ResolveGroups(want []string, all []PermissionGroup) ([]PermissionGroup, error) {
	byKey := make(map[string]PermissionGroup, len(all)*2)
	for _, g := range all {
		byKey[g.ID] = g
		byKey[g.Name] = g
	}
	out := make([]PermissionGroup, 0, len(want))
	seen := map[string]bool{}
	for _, w := range want {
		g, ok := byKey[strings.TrimSpace(w)]
		if !ok {
			return nil, ErrInvalidPermissionGroup
		}
		if strings.Contains(strings.ToLower(g.Name), "api tokens") {
			return nil, ErrForbiddenGroup
		}
		if !seen[g.ID] {
			seen[g.ID] = true
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return nil, ErrInvalidPermissionGroup
	}
	return out, nil
}

func hasScope(g PermissionGroup, scope string) bool {
	for _, s := range g.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// buildPolicies splits groups by scope so account groups never share a policy with zone groups.
func (t *Tokens) buildPolicies(groups []PermissionGroup, account bool, zones []string) ([]map[string]any, error) {
	var acct, zone []map[string]string
	for _, g := range groups {
		ref := map[string]string{"id": g.ID}
		switch {
		case hasScope(g, scopeZone):
			zone = append(zone, ref)
		case hasScope(g, scopeAccount):
			acct = append(acct, ref)
		default:
			return nil, ErrInvalidResource
		}
	}
	acctKey := resourceAccountRoot + t.AccountID
	var policies []map[string]any
	if len(acct) > 0 {
		if !account {
			return nil, ErrInvalidResource
		}
		policies = append(policies, map[string]any{"effect": "allow", "permission_groups": acct, "resources": map[string]string{acctKey: "*"}})
	}
	if len(zone) > 0 {
		res := map[string]string{}
		switch {
		case account:
			res[acctKey] = "*"
		case len(zones) > 0:
			for _, z := range zones {
				res[resourceZoneRoot+z] = "*"
			}
		default:
			return nil, ErrInvalidResource
		}
		policies = append(policies, map[string]any{"effect": "allow", "permission_groups": zone, "resources": res})
	}
	return policies, nil
}

// Mint creates a token. The value in the result must go to the caller once and nowhere else.
func (t *Tokens) Mint(ctx context.Context, name string, groups []PermissionGroup, account bool, zones []string, expires *time.Time) (Minted, error) {
	policies, err := t.buildPolicies(groups, account, zones)
	if err != nil {
		return Minted{}, err
	}
	body := map[string]any{"name": name, "policies": policies}
	if expires != nil {
		body["expires_on"] = expires.UTC().Format(time.RFC3339)
	}
	var res struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}
	if err := t.C.Do(ctx, http.MethodPost, t.base(), nil, body, &res); err != nil {
		return Minted{}, err
	}
	return Minted{ID: res.ID, Value: res.Value}, nil
}

// Revoke deletes a token at Cloudflare.
func (t *Tokens) Revoke(ctx context.Context, id string) error {
	return t.C.Do(ctx, http.MethodDelete, t.base()+"/"+url.PathEscape(id), nil, nil, nil)
}
