package dnszones

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ProviderInfomaniak names the Infomaniak DNS provider.
const ProviderInfomaniak = "infomaniak"

// InfomaniakBaseURL is the Infomaniak API root.
const InfomaniakBaseURL = "https://api.infomaniak.com"

// Infomaniak accepts record TTLs from 60 seconds to one day and spells the apex ".".
const (
	infomaniakMinTTL   = 60
	infomaniakMaxTTL   = 86400
	infomaniakApex     = "."
	infomaniakPageSize = 100
)

// Infomaniak implements Provider over the Infomaniak domain and zone API with a bearer token.
type Infomaniak struct {
	rc restClient
}

// NewInfomaniak returns a client for token, sent only as a Bearer header.
func NewInfomaniak(token string) (*Infomaniak, error) {
	t := strings.TrimSpace(token)
	if t == "" {
		return nil, errors.New("infomaniak: credential needs an API token")
	}
	i := &Infomaniak{}
	i.rc = restClient{provider: ProviderInfomaniak, base: InfomaniakBaseURL, header: func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+t)
	}}
	return i, nil
}

// SetBaseURL points the client at another API root (tests).
func (i *Infomaniak) SetBaseURL(base string, c *http.Client) { i.rc.base, i.rc.http = base, c }

// Name implements Provider.
func (i *Infomaniak) Name() string { return ProviderInfomaniak }

// Capabilities implements Provider.
func (i *Infomaniak) Capabilities() Capabilities { return Capabilities{} }

// ikEnvelope is the wrapper every Infomaniak answer carries.
type ikEnvelope struct {
	Result string          `json:"result"`
	Data   json.RawMessage `json:"data"`
	Pages  int             `json:"pages"`
}

// call sends one request and decodes the envelope's data into out. It returns the page count
// the API reports (zero when the answer is not paginated).
func (i *Infomaniak) call(ctx context.Context, method, path string, body, out any) (int, error) {
	var env ikEnvelope
	if err := i.rc.do(ctx, method, path, body, &env); err != nil {
		return 0, err
	}
	if env.Result != "" && env.Result != "success" {
		return 0, fmt.Errorf("%s: %s %s: result %q", ProviderInfomaniak, method, strings.SplitN(path, "?", 2)[0], env.Result)
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return 0, fmt.Errorf("%s: decode response: %w", ProviderInfomaniak, err)
		}
	}
	return env.Pages, nil
}

type ikDomain struct {
	Name string `json:"name"`
}

// ListZones implements Provider. Every domain of the account has a zone named after it.
func (i *Infomaniak) ListZones(ctx context.Context) ([]Zone, error) {
	var out []Zone
	for page := 1; ; page++ {
		var ds []ikDomain
		pages, err := i.call(ctx, http.MethodGet, fmt.Sprintf("/2/domains/domains?page=%d&per_page=%d", page, infomaniakPageSize), nil, &ds)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			n := NormalizeDomain(d.Name)
			out = append(out, Zone{ID: n, Name: n, Provider: ProviderInfomaniak})
		}
		if len(ds) == 0 || page >= pages {
			return out, nil
		}
	}
}

// GetZone implements Provider.
func (i *Infomaniak) GetZone(ctx context.Context, id string) (Zone, error) {
	zones, err := i.ListZones(ctx)
	if err != nil {
		return Zone{}, err
	}
	return FindZone(zones, id)
}

// CreateZone implements Provider.
func (i *Infomaniak) CreateZone(context.Context, string) (Zone, error) {
	return Zone{}, errors.New("infomaniak: order the domain at Infomaniak; zones cannot be created here")
}

// DeleteZone implements Provider.
func (i *Infomaniak) DeleteZone(context.Context, string) error {
	return errors.New("infomaniak: a DNS zone cannot be deleted through this provider")
}

type ikRecord struct {
	ID     int64  `json:"id"`
	Source string `json:"source"`
	Type   string `json:"type"`
	TTL    int    `json:"ttl"`
	Target string `json:"target"`
}

func ikRecordsPath(zone Zone, tail string) string {
	return "/2/zones/" + url.PathEscape(zone.Name) + "/records" + tail
}

func ikSource(name string) string {
	if name == Apex {
		return infomaniakApex
	}
	return name
}

func ikTTL(ttl int) int {
	return min(max(ttl, infomaniakMinTTL), infomaniakMaxTTL)
}

func (i *Infomaniak) list(ctx context.Context, zone Zone) ([]flatRecord, error) {
	var out []flatRecord
	for page := 1; ; page++ {
		var rs []ikRecord
		pages, err := i.call(ctx, http.MethodGet, ikRecordsPath(zone, fmt.Sprintf("?page=%d&per_page=%d", page, infomaniakPageSize)), nil, &rs)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			if r.Type == "SOA" || (r.Type == "NS" && r.Source == infomaniakApex) {
				continue
			}
			v := r.Target
			if r.Type == "TXT" {
				v = unquoteTXT(v)
			}
			name := Apex
			if r.Source != infomaniakApex {
				name = RelativeName(r.Source, zone.Name)
			}
			out = append(out, flatRecord{ID: strconv.FormatInt(r.ID, 10), Name: name, Type: r.Type, TTL: r.TTL, Value: v})
		}
		if len(rs) == 0 || page >= pages {
			return out, nil
		}
	}
}

func (i *Infomaniak) create(ctx context.Context, zone Zone, rs RecordSet, value string) error {
	body := map[string]any{"source": ikSource(rs.Name), "type": rs.Type, "target": value, "ttl": ikTTL(rs.TTL)}
	_, err := i.call(ctx, http.MethodPost, ikRecordsPath(zone, ""), body, nil)
	return err
}

// update changes target and TTL only; the API keeps the source and type of a record fixed.
func (i *Infomaniak) update(ctx context.Context, zone Zone, id string, rs RecordSet, value string) error {
	_, err := i.call(ctx, http.MethodPut, ikRecordsPath(zone, "/"+url.PathEscape(id)), map[string]any{"target": value, "ttl": ikTTL(rs.TTL)}, nil)
	return err
}

func (i *Infomaniak) remove(ctx context.Context, zone Zone, id string) error {
	_, err := i.call(ctx, http.MethodDelete, ikRecordsPath(zone, "/"+url.PathEscape(id)), nil, nil)
	if isNotFound(err) {
		return nil
	}
	return err
}

// ListRecordSets implements Provider.
func (i *Infomaniak) ListRecordSets(ctx context.Context, zone Zone) ([]RecordSet, error) {
	recs, err := i.list(ctx, zone)
	if err != nil {
		return nil, err
	}
	return groupFlat(recs), nil
}

// UpsertRecordSet implements Provider.
func (i *Infomaniak) UpsertRecordSet(ctx context.Context, zone Zone, rs RecordSet) error {
	return upsertFlat(ctx, i, zone, rs)
}

// DeleteRecordSet implements Provider.
func (i *Infomaniak) DeleteRecordSet(ctx context.Context, zone Zone, k Key) error {
	return deleteFlat(ctx, i, zone, k)
}
