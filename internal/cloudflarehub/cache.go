package cloudflarehub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// analyticsPermission is the token permission a zone analytics read needs.
const analyticsPermission = "Zone: Analytics: Read"

// CacheSettings is what the cache view shows of a zone besides its purge history.
type CacheSettings struct {
	CacheLevel     string
	BrowserTTL     int
	DevMode        bool
	DevModeExpires time.Time
	AlwaysOnline   bool
}

type cfCacheSetting struct {
	ID            string  `json:"id"`
	Value         any     `json:"value"`
	TimeRemaining float64 `json:"time_remaining"`
}

// ZoneName returns the name of a zone from its id.
func (c *Console) ZoneName(ctx context.Context, zoneID string) (string, error) {
	// ref: c23250b813da
	var z struct {
		Name string `json:"name"`
	}
	if err := c.Do(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID), nil, nil, &z); err != nil {
		return "", err
	}
	return strings.ToLower(z.Name), nil
}

// CacheSettings reads the cache related settings of a zone; now anchors the development mode expiry.
func (c *Console) CacheSettings(ctx context.Context, zoneID string, now time.Time) (CacheSettings, error) {
	var all []cfCacheSetting
	if err := c.Do(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/settings", nil, nil, &all); err != nil {
		return CacheSettings{}, err
	}
	var s CacheSettings
	for _, it := range all {
		switch it.ID {
		case "cache_level":
			s.CacheLevel, _ = it.Value.(string)
		case "browser_cache_ttl":
			if n, ok := it.Value.(float64); ok {
				s.BrowserTTL = int(n)
			}
		case "always_online":
			s.AlwaysOnline = it.Value == "on"
		case "development_mode":
			if s.DevMode = it.Value == "on"; s.DevMode && it.TimeRemaining > 0 {
				s.DevModeExpires = now.UTC().Add(time.Duration(it.TimeRemaining) * time.Second)
			}
		}
	}
	return s, nil
}

// TieredCache reports whether tiered cache is on; a zone or plan without it reads as off.
func (c *Console) TieredCache(ctx context.Context, zoneID string) bool {
	var v struct {
		Value string `json:"value"`
	}
	if err := c.Do(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/cache/tiered_cache_smart_topology_enable", nil, nil, &v); err != nil {
		return false
	}
	return v.Value == "on"
}

// SetDevelopmentMode turns the zone's development mode on or off; Cloudflare switches it off by itself after three hours.
func (c *Console) SetDevelopmentMode(ctx context.Context, zoneID string, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	return c.Do(ctx, http.MethodPatch, "/zones/"+url.PathEscape(zoneID)+"/settings/development_mode", nil, map[string]string{"value": v}, nil)
}

// AnalyticsPoint is one bucket of zone traffic.
type AnalyticsPoint struct {
	T              string `json:"t"`
	Requests       int64  `json:"requests"`
	CachedRequests int64  `json:"cached_requests"`
	Bytes          int64  `json:"bytes"`
	CachedBytes    int64  `json:"cached_bytes"`
	Threats        int64  `json:"threats"`
	Status4xx      int64  `json:"status_4xx"`
	Status5xx      int64  `json:"status_5xx"`
}

const analyticsSum = `sum{requests cachedRequests bytes cachedBytes threats responseStatusMap{edgeResponseStatus requests}}`

// The range travels as variables, never inside the query text.
const analyticsHourQuery = `query($zone:String!,$since:Time!,$until:Time!){viewer{zones(filter:{zoneTag:$zone}){groups:httpRequests1hGroups(limit:` +
	`10000,orderBy:[datetime_ASC],filter:{datetime_geq:$since,datetime_lt:$until}){dimensions{t:datetime}` + analyticsSum + `}}}}`

const analyticsDayQuery = `query($zone:String!,$since:Date!,$until:Date!){viewer{zones(filter:{zoneTag:$zone}){groups:httpRequests1dGroups(limit:` +
	`10000,orderBy:[date_ASC],filter:{date_geq:$since,date_leq:$until}){dimensions{t:date}` + analyticsSum + `}}}}`

type gqlGroup struct {
	Dimensions struct {
		T string `json:"t"`
	} `json:"dimensions"`
	Sum struct {
		Requests       int64 `json:"requests"`
		CachedRequests int64 `json:"cachedRequests"`
		Bytes          int64 `json:"bytes"`
		CachedBytes    int64 `json:"cachedBytes"`
		Threats        int64 `json:"threats"`
		StatusMap      []struct {
			Status   int   `json:"edgeResponseStatus"`
			Requests int64 `json:"requests"`
		} `json:"responseStatusMap"`
	} `json:"sum"`
}

// Analytics reads zone traffic from the GraphQL Analytics API in hourly or daily buckets, oldest first.
func (c *Console) Analytics(ctx context.Context, zoneID string, since, until time.Time, hourly bool) ([]AnalyticsPoint, error) {
	query, vars := analyticsDayQuery, map[string]any{"zone": zoneID, "since": since.UTC().Format("2006-01-02"), "until": until.UTC().Format("2006-01-02")}
	if hourly {
		query = analyticsHourQuery
		vars = map[string]any{"zone": zoneID, "since": since.UTC().Format(time.RFC3339), "until": until.UTC().Format(time.RFC3339)}
	}
	var res struct {
		Data struct {
			Viewer struct {
				Zones []struct {
					Groups []gqlGroup `json:"groups"`
				} `json:"zones"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.graphQL(ctx, query, vars, &res); err != nil {
		return nil, err
	}
	if len(res.Errors) > 0 {
		msg := res.Errors[0].Message
		if strings.Contains(msg, "does not have access") || strings.Contains(msg, "authz") {
			return nil, &ForbiddenError{Permission: analyticsPermission, Message: msg}
		}
		return nil, &APIError{Status: http.StatusBadGateway, Message: msg}
	}
	out := []AnalyticsPoint{}
	for _, z := range res.Data.Viewer.Zones {
		for _, g := range z.Groups {
			out = append(out, toAnalyticsPoint(g))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T < out[j].T })
	return out, nil
}

func toAnalyticsPoint(g gqlGroup) AnalyticsPoint {
	p := AnalyticsPoint{T: g.Dimensions.T, Requests: g.Sum.Requests, CachedRequests: g.Sum.CachedRequests, Bytes: g.Sum.Bytes, CachedBytes: g.Sum.CachedBytes, Threats: g.Sum.Threats}
	for _, s := range g.Sum.StatusMap {
		switch {
		case s.Status >= 400 && s.Status < 500:
			p.Status4xx += s.Requests
		case s.Status >= 500 && s.Status < 600:
			p.Status5xx += s.Requests
		}
	}
	return p
}

// graphQL posts one query; the GraphQL answer has no success envelope, so it cannot go through Do.
func (c *Console) graphQL(ctx context.Context, query string, vars map[string]any, out any) (rerr error) {
	if c == nil || c.token == "" {
		return ErrNotConnected
	}
	g, cfg := guardFor(c.token), currentGuardConfig()
	if err := g.admit(ctx, cfg, c.sleeper(ctx)); err != nil {
		return err
	}
	defer func() { g.record(ctx, cfg, rerr) }()
	b, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return fmt.Errorf("cloudflarehub: encode graphql request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/graphql", bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("cloudflarehub: build graphql request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return ErrInvalidToken
	case http.StatusForbidden:
		return &ForbiddenError{Permission: analyticsPermission}
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, consoleMaxBody))
	if err != nil {
		return ErrUnreachable
	}
	if resp.StatusCode >= 300 {
		return &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("cloudflarehub: decode graphql result: %w", err)
	}
	return nil
}
