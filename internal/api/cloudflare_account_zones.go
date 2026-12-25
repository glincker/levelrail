package api

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dnszones"
)

var errNoPrimaryCloudflare = errors.New("connect a primary Cloudflare account that may edit DNS to create a zone")

// accountZones is the Cloudflare provider over several connected accounts. Every call goes to the
// account that listed the zone, and a listing that fails for one account fails as a whole.
type accountZones struct {
	primary  *dnszones.Cloudflare
	accounts []*dnszones.Cloudflare

	mu    sync.Mutex
	owner map[string]*dnszones.Cloudflare
}

func newZoneClient(token string) *dnszones.Cloudflare {
	// ref: cb2c5b054697
	c := dnszones.NewCloudflare(token)
	if cloudflareConsoleBase != "" {
		c.BaseURL = cloudflareConsoleBase
	}
	return c
}

// hubZoneProvider is the hub's DNS provider, nil when no account may edit DNS. Only root reaches added accounts.
func (rt *Router) hubZoneProvider(ctx context.Context) dnszones.Provider {
	accounts, err := rt.usableDNSAccounts(ctx)
	if err != nil {
		// Cloudflare is left out, so an unreadable token does not take the other providers down.
		rt.logger.Warn("api: cloudflare accounts could not be read, their zones are unavailable")
		return nil
	}
	if len(accounts) == 0 {
		return nil
	}
	if len(accounts) == 1 && accounts[0].Primary {
		return newZoneClient(accounts[0].Token)
	}
	p := &accountZones{}
	for _, a := range accounts {
		c := newZoneClient(a.Token)
		if a.Primary {
			p.primary = c
		}
		p.accounts = append(p.accounts, c)
	}
	return p
}

func (rt *Router) usableDNSAccounts(ctx context.Context) ([]cloudflarehub.ZoneAccount, error) {
	hub, ok := rt.cloudflareHub.(cloudflareAccountHub)
	if !ok {
		if tok := rt.hubTokenFallback(ctx, cloudflarehub.FeatureDNS); tok != "" {
			return []cloudflarehub.ZoneAccount{{Primary: true, Token: tok}}, nil
		}
		return nil, nil
	}
	accounts, err := hub.AccountsWith(ctx, cloudflarehub.FeatureDNS)
	if err != nil {
		return nil, err
	}
	added := func(a cloudflarehub.ZoneAccount) bool { return !a.Primary }
	if slices.ContainsFunc(accounts, added) && !mayUseAddedAccounts(ctx) {
		accounts = slices.DeleteFunc(accounts, added)
	}
	return accounts, nil
}

// addedAccountZones lists the zones of every account but the primary, without those already in have.
func (rt *Router) addedAccountZones(ctx context.Context, have []dnszones.Zone) ([]dnszones.Zone, error) {
	accounts, err := rt.usableDNSAccounts(ctx)
	if err != nil {
		return nil, err
	}
	p := &accountZones{}
	for _, a := range accounts {
		if !a.Primary {
			p.accounts = append(p.accounts, newZoneClient(a.Token))
		}
	}
	zones, err := p.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(zones, func(z dnszones.Zone) bool {
		return slices.ContainsFunc(have, func(h dnszones.Zone) bool { return h.ID == z.ID })
	}), nil
}

// createZoneClient is the client that creates zones, nil when p is not Cloudflare.
func createZoneClient(p dnszones.Provider) *dnszones.Cloudflare {
	switch c := p.(type) {
	case *dnszones.Cloudflare:
		return c
	case *accountZones:
		return c.primary
	}
	return nil
}

// Name implements dnszones.Provider.
func (a *accountZones) Name() string { return dnszones.ProviderCloudflare }

// Capabilities implements dnszones.Provider.
func (a *accountZones) Capabilities() dnszones.Capabilities {
	return (&dnszones.Cloudflare{}).Capabilities()
}

// ListZones implements dnszones.Provider. When two accounts hold a zone of the same name, the active one wins.
func (a *accountZones) ListZones(ctx context.Context) ([]dnszones.Zone, error) {
	owner := map[string]*dnszones.Cloudflare{}
	byName := map[string]int{}
	out := []dnszones.Zone{}
	for _, c := range a.accounts {
		zones, err := c.ListZones(ctx)
		if err != nil {
			return nil, err
		}
		for _, z := range zones {
			if _, seen := owner[z.ID]; seen {
				continue
			}
			owner[z.ID] = c
			i, dup := byName[z.Name]
			if !dup {
				byName[z.Name] = len(out)
				out = append(out, z)
			} else if out[i].Status != "active" && z.Status == "active" {
				out[i] = z
			}
		}
	}
	a.mu.Lock()
	a.owner = owner
	a.mu.Unlock()
	return out, nil
}

func (a *accountZones) ownerOf(ctx context.Context, id string) (*dnszones.Cloudflare, error) {
	a.mu.Lock()
	c := a.owner[id]
	a.mu.Unlock()
	if c != nil {
		return c, nil
	}
	if _, err := a.ListZones(ctx); err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if c = a.owner[id]; c == nil {
		return nil, dnszones.ErrZoneNotFound
	}
	return c, nil
}

// GetZone implements dnszones.Provider.
func (a *accountZones) GetZone(ctx context.Context, id string) (dnszones.Zone, error) {
	c, err := a.ownerOf(ctx, id)
	if err != nil {
		return dnszones.Zone{}, err
	}
	return c.GetZone(ctx, id)
}

// CreateZone implements dnszones.Provider in the primary account, since no account holds the zone yet.
func (a *accountZones) CreateZone(ctx context.Context, name string) (dnszones.Zone, error) {
	if a.primary == nil {
		return dnszones.Zone{}, errNoPrimaryCloudflare
	}
	return a.primary.CreateZone(ctx, name)
}

// DeleteZone implements dnszones.Provider.
func (a *accountZones) DeleteZone(ctx context.Context, id string) error {
	c, err := a.ownerOf(ctx, id)
	if err != nil {
		return err
	}
	return c.DeleteZone(ctx, id)
}

// ListRecordSets implements dnszones.Provider.
func (a *accountZones) ListRecordSets(ctx context.Context, zone dnszones.Zone) ([]dnszones.RecordSet, error) {
	c, err := a.ownerOf(ctx, zone.ID)
	if err != nil {
		return nil, err
	}
	return c.ListRecordSets(ctx, zone)
}

// UpsertRecordSet implements dnszones.Provider.
func (a *accountZones) UpsertRecordSet(ctx context.Context, zone dnszones.Zone, rs dnszones.RecordSet) error {
	c, err := a.ownerOf(ctx, zone.ID)
	if err != nil {
		return err
	}
	return c.UpsertRecordSet(ctx, zone, rs)
}

// DeleteRecordSet implements dnszones.Provider.
func (a *accountZones) DeleteRecordSet(ctx context.Context, zone dnszones.Zone, key dnszones.Key) error {
	c, err := a.ownerOf(ctx, zone.ID)
	if err != nil {
		return err
	}
	return c.DeleteRecordSet(ctx, zone, key)
}
