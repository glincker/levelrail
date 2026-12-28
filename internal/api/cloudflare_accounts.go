package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/store"
)

const cloudflareAccountBodyLimit = 1 << 14

// cloudflareAccountHub is the part of the hub service that knows more than one account.
type cloudflareAccountHub interface {
	Accounts(ctx context.Context) ([]cloudflarehub.Account, error)
	AddAccount(ctx context.Context, name, token string) (cloudflarehub.Account, error)
	RenameAccount(ctx context.Context, id, name string) error
	RemoveAccount(ctx context.Context, id string) error
	AccountsWith(ctx context.Context, feature string) ([]cloudflarehub.ZoneAccount, error)
	AccountForZone(ctx context.Context, feature, domain string) (cloudflarehub.ZoneAccount, error)
	StoredAccountForZone(ctx context.Context, feature, domain string) (cloudflarehub.ZoneAccount, error)
	AccountByID(ctx context.Context, feature, id string) (cloudflarehub.ZoneAccount, error)
}

type cloudflareAccountsResponse struct {
	Accounts []cloudflarehub.Account `json:"accounts"`
}

type cloudflareAccountAddRequest struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

type cloudflareAccountRenameRequest struct {
	Name string `json:"name"`
}

func (rt *Router) cloudflareAccountsOr501(w http.ResponseWriter) (cloudflareAccountHub, bool) {
	// ref: 3590586f10ee
	hub, ok := rt.cloudflareHubOr501(w)
	if !ok {
		return nil, false
	}
	accounts, ok := hub.(cloudflareAccountHub)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this control plane holds one cloudflare account only")
	}
	return accounts, ok
}

func (rt *Router) cloudflareAccountError(w http.ResponseWriter, msg string, err error) {
	switch {
	case errors.Is(err, cloudflarehub.ErrInvalidAccountName):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrCloudflareAccountExists):
		writeError(w, http.StatusConflict, "a cloudflare account with this name already exists")
	case errors.Is(err, store.ErrCloudflareAccountNotFound):
		writeError(w, http.StatusNotFound, "no such cloudflare account")
	default:
		rt.cloudflareHubError(w, msg, err)
	}
}

func (rt *Router) handleListCloudflareAccounts(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareAccountsOr501(w)
	if !ok {
		return
	}
	accounts, err := hub.Accounts(r.Context())
	if err != nil {
		rt.cloudflareAccountError(w, "api: list cloudflare accounts", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareAccountsResponse{Accounts: accounts})
}

func (rt *Router) handleAddCloudflareAccount(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareAccountsOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareAccountAddRequest](w, r, cloudflareAccountBodyLimit)
	if !ok {
		return
	}
	account, err := hub.AddAccount(r.Context(), req.Name, req.Token)
	if err != nil {
		rt.cloudflareAccountError(w, "api: add cloudflare account", err)
		return
	}
	rt.auditCloud(r, "cloudflare.account.add", map[string]any{"account": account.ID, "name": account.Name})
	writeJSON(w, http.StatusCreated, account)
}

func (rt *Router) handleRenameCloudflareAccount(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareAccountsOr501(w)
	if !ok {
		return
	}
	req, ok := decodeJSON[cloudflareAccountRenameRequest](w, r, cloudflareAccountBodyLimit)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := hub.RenameAccount(r.Context(), id, req.Name); err != nil {
		rt.cloudflareAccountError(w, "api: rename cloudflare account", err)
		return
	}
	rt.auditCloud(r, "cloudflare.account.rename", map[string]any{"account": id, "name": strings.TrimSpace(req.Name)})
	accounts, err := hub.Accounts(r.Context())
	if err != nil {
		rt.cloudflareAccountError(w, "api: rename cloudflare account: read back", err)
		return
	}
	writeJSON(w, http.StatusOK, cloudflareAccountsResponse{Accounts: accounts})
}

func (rt *Router) handleRemoveCloudflareAccount(w http.ResponseWriter, r *http.Request) {
	hub, ok := rt.cloudflareAccountsOr501(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if err := hub.RemoveAccount(r.Context(), id); err != nil {
		rt.cloudflareAccountError(w, "api: remove cloudflare account", err)
		return
	}
	rt.auditCloud(r, "cloudflare.account.remove", map[string]any{"account": id})
	w.WriteHeader(http.StatusNoContent)
}

type cloudflareCallerKey struct{}

// withCloudflareCaller records whether the request's caller is root, so code that only gets a
// context can keep the added accounts from everyone else.
func withCloudflareCaller(ctx context.Context, root func() bool) context.Context {
	return context.WithValue(ctx, cloudflareCallerKey{}, root)
}

// asCloudflareSystem reads as the server itself, for answers that are cached for every caller.
func asCloudflareSystem(ctx context.Context) context.Context {
	return withCloudflareCaller(ctx, func() bool { return true })
}

// mayUseAddedAccounts is true for root and for work no request started, such as certificates and syncs.
func mayUseAddedAccounts(ctx context.Context) bool {
	root, ok := ctx.Value(cloudflareCallerKey{}).(func() bool)
	return !ok || root()
}

// cloudflareAccountFor returns the account that holds host's zone, with an empty token when nothing
// usable is connected. Added accounts are root only: grant scopes name no account, so to anyone else
// their zones look unconnected. Callers must not fall back to the primary account on an error.
func (rt *Router) cloudflareAccountFor(ctx context.Context, feature, host string) (cloudflarehub.ZoneAccount, error) {
	if rt.cloudflareHub == nil {
		return cloudflarehub.ZoneAccount{Primary: true}, nil
	}
	hub, ok := rt.cloudflareHub.(cloudflareAccountHub)
	if !ok {
		tok, err := rt.cloudflareHub.TokenFor(ctx, feature)
		return cloudflarehub.ZoneAccount{Primary: true, Token: tok}, err
	}
	mayAdded := mayUseAddedAccounts(ctx)
	lookup := hub.AccountForZone
	if !mayAdded {
		lookup = hub.StoredAccountForZone
	}
	acct, err := lookup(ctx, feature, strings.TrimSuffix(host, "."))
	if err != nil {
		return cloudflarehub.ZoneAccount{}, err
	}
	// Checked without a token too, or the answer would tell that an added account holds the zone.
	if acct.ID != "" && !acct.Primary && !mayAdded {
		return cloudflarehub.ZoneAccount{}, cloudflarehub.ErrNoAccountForZone
	}
	return acct, nil
}

// hubDNSTokenForDomain is the hub's DNS token for domain; a zone no account holds is ErrZoneNotFound.
func (rt *Router) hubDNSTokenForDomain(ctx context.Context, domain string) (string, error) {
	acct, err := rt.cloudflareAccountFor(ctx, cloudflarehub.FeatureDNS, domain)
	if errors.Is(err, cloudflarehub.ErrNoAccountForZone) {
		return "", fmt.Errorf("%w: %w", dnsrecords.ErrZoneNotFound, err)
	}
	if err != nil {
		return "", fmt.Errorf("api: choose cloudflare account: %w", err)
	}
	return acct.Token, nil
}

func cloudflareConsoleWith(token string) *cloudflarehub.Console {
	c := cloudflarehub.NewConsole(token)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	return c
}

// cloudflareHostAccount is cloudflareAccountFor that writes the answer when there is no usable account.
func (rt *Router) cloudflareHostAccount(w http.ResponseWriter, r *http.Request, feature, host string) (cloudflarehub.ZoneAccount, bool) {
	if _, ok := rt.cloudflareHubOr501(w); !ok {
		return cloudflarehub.ZoneAccount{}, false
	}
	acct, err := rt.cloudflareAccountFor(r.Context(), feature, host)
	return acct, rt.cloudflareAccountUsable(w, feature, acct, err)
}

// cloudflareAccountUsable writes the answer for a failed account choice or a missing token.
func (rt *Router) cloudflareAccountUsable(w http.ResponseWriter, feature string, acct cloudflarehub.ZoneAccount, err error) bool {
	switch {
	case errors.Is(err, cloudflarehub.ErrNoAccountForZone):
		writeCloudflareError(w, http.StatusBadRequest, "invalid_hostname", "no zone of a connected Cloudflare account holds this hostname")
		return false
	case err != nil:
		rt.cloudflareConsoleError(w, "api: choose cloudflare account", err)
		return false
	case acct.Token == "":
		writeError(w, http.StatusNotFound, cloudflarehub.ErrNotConnected.Error()+" or the token cannot use "+feature)
		return false
	}
	return true
}

// cloudflareConsoleFor is cloudflareConsole on the account that holds host's zone.
func (rt *Router) cloudflareConsoleFor(w http.ResponseWriter, r *http.Request, feature, host string) (*cloudflarehub.Console, bool) {
	acct, ok := rt.cloudflareHostAccount(w, r, feature, host)
	if !ok {
		return nil, false
	}
	return cloudflareConsoleWith(acct.Token), true
}

// cloudflareTunnelClientFor is cloudflareTunnelClient on the account that holds host's zone, since a
// tunnel only answers for names in its own account.
func (rt *Router) cloudflareTunnelClientFor(w http.ResponseWriter, r *http.Request, host string, dns bool) (*cloudflarehub.TunnelClient, bool) {
	tc, _, ok := rt.cloudflareTunnelAccountFor(w, r, host, dns)
	return tc, ok
}

// cloudflareTunnelAccountFor is cloudflareTunnelClientFor that also names the account.
func (rt *Router) cloudflareTunnelAccountFor(w http.ResponseWriter, r *http.Request, host string, dns bool) (*cloudflarehub.TunnelClient, string, bool) {
	acct, ok := rt.cloudflareHostAccount(w, r, cloudflarehub.FeatureTunnels, host)
	if !ok {
		return nil, "", false
	}
	if dns {
		if _, ok := rt.cloudflareHostAccount(w, r, cloudflarehub.FeatureDNS, host); !ok {
			return nil, "", false
		}
	}
	tc, ok := rt.tunnelClientOf(w, r, acct, dns)
	return tc, acct.ID, ok
}

// cloudflareTunnelClientByID is the tunnel client of the account a route was made in, which may no
// longer be the one that holds the hostname's zone. Rows from before accounts name none: the primary.
func (rt *Router) cloudflareTunnelClientByID(w http.ResponseWriter, r *http.Request, id string) (*cloudflarehub.TunnelClient, bool) {
	if id == "" || id == store.CloudflarePrimaryAccountID {
		return rt.cloudflareTunnelClient(w, r, false)
	}
	hub, ok := rt.cloudflareAccountsOr501(w)
	if !ok {
		return nil, false
	}
	acct, err := cloudflarehub.ZoneAccount{}, cloudflarehub.ErrNoAccountForZone
	if mayUseAddedAccounts(r.Context()) {
		acct, err = hub.AccountByID(r.Context(), cloudflarehub.FeatureTunnels, id)
	}
	if errors.Is(err, cloudflarehub.ErrNoAccountForZone) || errors.Is(err, store.ErrCloudflareAccountNotFound) {
		writeCloudflareError(w, http.StatusConflict, "account_unavailable", "the Cloudflare account this hostname was published with is not connected here")
		return nil, false
	}
	if !rt.cloudflareAccountUsable(w, cloudflarehub.FeatureTunnels, acct, err) {
		return nil, false
	}
	return rt.tunnelClientOf(w, r, acct, false)
}

func (rt *Router) tunnelClientOf(w http.ResponseWriter, r *http.Request, acct cloudflarehub.ZoneAccount, dns bool) (*cloudflarehub.TunnelClient, bool) {
	if acct.Primary {
		return rt.cloudflareTunnelClient(w, r, dns)
	}
	if acct.AccountID == "" {
		writeCloudflareTunnelError(w, http.StatusNotFound, "no_account", "the token of this Cloudflare account does not reveal its account, add Account Settings Read to it")
		return nil, false
	}
	return &cloudflarehub.TunnelClient{C: cloudflareConsoleWith(acct.Token), AccountID: acct.AccountID, Owned: rt.cloudflareOwnership()}, true
}

// cloudflareZoneFor finds the zone holding host in the account chosen for it. The primary account
// answers from the read cache the caller's grants filter.
func (rt *Router) cloudflareZoneFor(r *http.Request, host string) (cloudflarehub.Zone, bool, error) {
	ctx := r.Context()
	acct, err := rt.cloudflareAccountFor(ctx, cloudflarehub.FeatureDNS, host)
	if errors.Is(err, cloudflarehub.ErrNoAccountForZone) {
		return cloudflarehub.Zone{}, false, nil
	}
	if err != nil {
		return cloudflarehub.Zone{}, false, err
	}
	// Without a usable token the caller's own client lookup names the missing permission.
	if acct.Primary || acct.Token == "" {
		zones, meta, err := rt.visibleCloudflareZones(r, "dns")
		if err != nil {
			return cloudflarehub.Zone{}, false, err
		}
		// The cached list never waits, so while it loads an empty answer is not a "no".
		if z, ok := matchCloudflareZone(host, zones); ok || !meta.Pending || acct.Token == "" {
			return z, ok, nil
		}
		z, ok, err := liveCloudflareZone(ctx, acct.Token, host)
		if err != nil {
			// Cloudflare being unreachable leaves the manual path open, as before.
			rt.logger.Warn("api: live cloudflare zone lookup failed", "error", err.Error())
		}
		if err != nil || !ok {
			return cloudflarehub.Zone{}, false, nil
		}
		view, err := rt.cloudflareViewFilter(r, "dns")
		if err != nil || !view(z.ID) {
			return cloudflarehub.Zone{}, false, err
		}
		return z, true, nil
	}
	return liveCloudflareZone(ctx, acct.Token, host)
}

// liveCloudflareZone asks Cloudflare for the longest zone holding host.
func liveCloudflareZone(ctx context.Context, token, host string) (cloudflarehub.Zone, bool, error) {
	c := cloudflareConsoleWith(token)
	for name := strings.TrimPrefix(host, "*."); strings.Contains(name, "."); _, name, _ = strings.Cut(name, ".") {
		ref, err := c.ResolveZoneRef(ctx, name)
		if errors.Is(err, cloudflarehub.ErrNotFound) {
			continue
		}
		if err != nil {
			return cloudflarehub.Zone{}, false, err
		}
		if !strings.EqualFold(ref.Name, name) {
			continue
		}
		return cloudflarehub.Zone{ID: ref.ID, Name: ref.Name}, true, nil
	}
	return cloudflarehub.Zone{}, false, nil
}

// certZoneHost is a hostname whose zone the certificate belongs to; they all share one.
func certZoneHost(hosts []string) string {
	if len(hosts) == 0 {
		return ""
	}
	return hosts[0]
}
