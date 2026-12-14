package cloudflarehub

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RegistrarDomain is one domain registered through Cloudflare.
type RegistrarDomain struct {
	Name      string
	ZoneID    string
	ExpiresAt time.Time
	AutoRenew bool
	Locked    bool
	Privacy   bool
	Status    string
}

type cfRegistrarDomain struct {
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expires_at"`
	AutoRenew bool      `json:"auto_renew"`
	Locked    bool      `json:"locked"`
	Privacy   bool      `json:"privacy"`
	Status    string    `json:"status"`
}

// RegistrarPatch changes only the fields that are set; there are no transfers or purchases here.
type RegistrarPatch struct {
	AutoRenew *bool `json:"auto_renew,omitempty"`
	Locked    *bool `json:"locked,omitempty"`
}

// Registrar runs registrar calls for one account.
type Registrar struct {
	C         *Console
	AccountID string
}

func (r *Registrar) path(tail string) string {
	// ref: abefcf94939a
	return "/accounts/" + url.PathEscape(r.AccountID) + "/registrar/domains" + tail
}

func toRegistrarDomain(d cfRegistrarDomain) RegistrarDomain {
	status := d.Status
	if status == "" {
		status = "active"
		if !d.ExpiresAt.IsZero() && d.ExpiresAt.Before(time.Now()) {
			status = "expired"
		}
	}
	return RegistrarDomain{Name: d.Name, ExpiresAt: d.ExpiresAt, AutoRenew: d.AutoRenew, Locked: d.Locked, Privacy: d.Privacy, Status: status}
}

// List returns the account's domains. The registrar list is not paged, so no per_page is sent.
func (r *Registrar) List(ctx context.Context) ([]RegistrarDomain, error) {
	var raw []cfRegistrarDomain
	if err := r.C.Do(ctx, http.MethodGet, r.path(""), nil, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]RegistrarDomain, 0, len(raw))
	for _, d := range raw {
		out = append(out, toRegistrarDomain(d))
	}
	return out, nil
}

// Get returns one domain.
func (r *Registrar) Get(ctx context.Context, name string) (RegistrarDomain, error) {
	var d cfRegistrarDomain
	if err := r.C.Do(ctx, http.MethodGet, r.path("/"+url.PathEscape(name)), nil, nil, &d); err != nil {
		return RegistrarDomain{}, err
	}
	return toRegistrarDomain(d), nil
}

// Update applies the patch and returns the domain as Cloudflare now reports it.
func (r *Registrar) Update(ctx context.Context, name string, p RegistrarPatch) (RegistrarDomain, error) {
	var d cfRegistrarDomain
	if err := r.C.Do(ctx, http.MethodPut, r.path("/"+url.PathEscape(name)), nil, p, &d); err != nil {
		return RegistrarDomain{}, err
	}
	return toRegistrarDomain(d), nil
}

// ZoneIDs maps lower case zone names to ids so domains can link to their zone.
func (c *Console) ZoneIDs(ctx context.Context) (map[string]string, error) {
	zones, err := ListAll[struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}](ctx, c, "/zones", nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(zones))
	for _, z := range zones {
		out[strings.ToLower(z.Name)] = z.ID
	}
	return out, nil
}
