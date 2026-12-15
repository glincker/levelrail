package cloudflarehub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
)

// ErrInvalidSetting means a zone setting value is outside what Cloudflare accepts.
var ErrInvalidSetting = errors.New("invalid zone setting")

// ZoneSettings are the zone settings the console shows and edits. Empty means unset or unreadable.
type ZoneSettings struct {
	SSL             string `json:"ssl,omitempty"`
	AlwaysUseHTTPS  string `json:"always_use_https,omitempty"`
	MinTLSVersion   string `json:"min_tls_version,omitempty"`
	DevelopmentMode string `json:"development_mode,omitempty"`
	CacheLevel      string `json:"cache_level,omitempty"`
}

// Zone is one zone with its plan and the console settings.
type Zone struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Status      string       `json:"status"`
	Plan        string       `json:"plan"`
	NameServers []string     `json:"nameservers"`
	Settings    ZoneSettings `json:"settings"`
	// Favicon is true when the control plane holds the zone icon bytes.
	Favicon bool `json:"favicon"`
}

// ZoneSettingsPatch holds the wanted values; nil leaves a setting alone.
type ZoneSettingsPatch struct {
	SSL             *string `json:"ssl"`
	AlwaysUseHTTPS  *string `json:"always_use_https"`
	MinTLSVersion   *string `json:"min_tls_version"`
	DevelopmentMode *string `json:"development_mode"`
	CacheLevel      *string `json:"cache_level"`
}

var zoneSettingEnums = map[string][]string{
	"ssl":              {"off", "flexible", "full", "strict"},
	"always_use_https": {"on", "off"},
	"min_tls_version":  {"1.0", "1.1", "1.2", "1.3"},
	"development_mode": {"on", "off"},
	"cache_level":      {"aggressive", "basic", "simplified"},
}

// Wanted returns the setting id to value pairs the patch sets, after validating the enums.
func (p ZoneSettingsPatch) Wanted() (map[string]any, error) {
	// ref: 590d4cb3bd87
	in := map[string]*string{"ssl": p.SSL, "always_use_https": p.AlwaysUseHTTPS, "min_tls_version": p.MinTLSVersion,
		"development_mode": p.DevelopmentMode, "cache_level": p.CacheLevel}
	out := map[string]any{}
	for k, v := range in {
		if v == nil {
			continue
		}
		if !slices.Contains(zoneSettingEnums[k], *v) {
			return nil, fmt.Errorf("%w: %s must be one of %v", ErrInvalidSetting, k, zoneSettingEnums[k])
		}
		out[k] = *v
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no setting given", ErrInvalidSetting)
	}
	return out, nil
}

type cfZone struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Status      string   `json:"status"`
	NameServers []string `json:"name_servers"`
	Plan        struct {
		Name string `json:"name"`
	} `json:"plan"`
}

type cfSetting struct {
	ID    string `json:"id"`
	Value any    `json:"value"`
}

var zoneIDRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Zones lists the zones the token sees, each with the console settings.
func (c *Console) Zones(ctx context.Context) ([]Zone, error) {
	raw, err := ListAll[cfZone](ctx, c, "/zones", nil)
	if err != nil {
		return nil, err
	}
	out := make([]Zone, len(raw))
	errs := make([]error, len(raw))
	// Settings are read in parallel up to the fan-out cap so listing many zones is not a serial chain.
	ForEachLimited(ctx, len(raw), func(ctx context.Context, i int) {
		out[i] = toZone(raw[i])
		// A token without Zone Settings Read still lists zones, just without settings.
		if s, serr := c.ZoneSettings(ctx, raw[i].ID); serr == nil {
			out[i].Settings = s
		} else {
			errs[i] = serr
		}
	})
	for _, serr := range errs {
		if errors.Is(serr, ErrRateLimited) || errors.Is(serr, ErrNotConnected) {
			return nil, serr
		}
	}
	return out, nil
}

// Zone returns one zone by id or by name, with its settings.
func (c *Console) Zone(ctx context.Context, idOrName string) (Zone, error) {
	var z cfZone
	if zoneIDRE.MatchString(idOrName) {
		if err := c.Do(ctx, http.MethodGet, "/zones/"+idOrName, nil, nil, &z); err != nil {
			return Zone{}, err
		}
	} else {
		found, err := ListAll[cfZone](ctx, c, "/zones", url.Values{"name": {idOrName}})
		if err != nil {
			return Zone{}, err
		}
		if len(found) == 0 {
			return Zone{}, ErrNotFound
		}
		z = found[0]
	}
	zone := toZone(z)
	s, err := c.ZoneSettings(ctx, z.ID)
	if err != nil {
		return Zone{}, err
	}
	zone.Settings = s
	return zone, nil
}

func toZone(z cfZone) Zone {
	ns := z.NameServers
	if ns == nil {
		ns = []string{}
	}
	return Zone{ID: z.ID, Name: z.Name, Status: z.Status, Plan: z.Plan.Name, NameServers: ns}
}

// ZoneSettings reads all settings of a zone with one call and keeps the console ones.
func (c *Console) ZoneSettings(ctx context.Context, zoneID string) (ZoneSettings, error) {
	var all []cfSetting
	if err := c.Do(ctx, http.MethodGet, "/zones/"+zoneID+"/settings", nil, nil, &all); err != nil {
		return ZoneSettings{}, err
	}
	var s ZoneSettings
	for _, it := range all {
		v, ok := it.Value.(string)
		if !ok {
			continue
		}
		switch it.ID {
		case "ssl":
			s.SSL = v
		case "always_use_https":
			s.AlwaysUseHTTPS = v
		case "min_tls_version":
			s.MinTLSVersion = v
		case "development_mode":
			s.DevelopmentMode = v
		case "cache_level":
			s.CacheLevel = v
		}
	}
	return s, nil
}

func (s ZoneSettings) asMap() map[string]any {
	return map[string]any{"ssl": s.SSL, "always_use_https": s.AlwaysUseHTTPS, "min_tls_version": s.MinTLSVersion,
		"development_mode": s.DevelopmentMode, "cache_level": s.CacheLevel}
}

// ZoneSource serves zone reads; a later inventory cache can implement it from our own tables.
type ZoneSource interface {
	List(ctx context.Context) ([]Zone, error)
	Get(ctx context.Context, idOrName string) (Zone, error)
}

// LiveZones reads zones from Cloudflare.
type LiveZones struct{ C *Console }

// List returns every visible zone.
func (l LiveZones) List(ctx context.Context) ([]Zone, error) { return l.C.Zones(ctx) }

// Get returns one zone by id or name.
func (l LiveZones) Get(ctx context.Context, idOrName string) (Zone, error) {
	return l.C.Zone(ctx, idOrName)
}

// PlanZoneSettings builds the change plan without writing. SSL mode changes are critical.
func (c *Console) PlanZoneSettings(ctx context.Context, zone string, p ZoneSettingsPatch) (Plan, error) {
	want, err := p.Wanted()
	if err != nil {
		return Plan{}, err
	}
	z, err := c.Zone(ctx, zone)
	if err != nil {
		return Plan{}, err
	}
	plan := BuildPlan("zone_settings", z.ID, "update", z.Settings.asMap(), want)
	for _, d := range plan.Diff {
		if d.Field == "ssl" {
			plan.Critical = true
			plan.Reason = "changing the SSL mode can break HTTPS for every visitor of the zone"
		}
	}
	return plan, nil
}

// ApplyZoneSettings returns the plan on a dry run, otherwise writes only the settings that differ.
// Settings are not created resources, so no ownership check applies; the plan is still always built.
func (c *Console) ApplyZoneSettings(ctx context.Context, plan Plan, dryRun bool) (Outcome, error) {
	return Run(ctx, plan, dryRun, func(ctx context.Context) (any, error) {
		for _, d := range plan.Diff {
			body := map[string]any{"value": d.After}
			if err := c.Do(ctx, http.MethodPatch, "/zones/"+plan.ID+"/settings/"+d.Field, nil, body, nil); err != nil {
				return nil, err
			}
		}
		return c.ZoneSettings(ctx, plan.ID)
	})
}

// PatchZoneSettings plans and applies in one call.
func (c *Console) PatchZoneSettings(ctx context.Context, zone string, p ZoneSettingsPatch, dryRun bool) (Outcome, error) {
	plan, err := c.PlanZoneSettings(ctx, zone, p)
	if err != nil {
		return Outcome{}, err
	}
	return c.ApplyZoneSettings(ctx, plan, dryRun)
}
