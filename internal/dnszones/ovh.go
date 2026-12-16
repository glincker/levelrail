package dnszones

import (
	"context"
	"crypto/sha1" //nolint:gosec // OVH API signatures are defined as SHA-1, not used for secrecy
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ProviderOVH names the OVHcloud DNS provider.
const ProviderOVH = "ovh"

// OVH API roots by region, keyed by the endpoint name used in the credential.
var ovhEndpoints = map[string]string{
	"eu": "https://eu.api.ovh.com/1.0",
	"ca": "https://ca.api.ovh.com/1.0",
	"us": "https://api.us.ovhcloud.com/1.0",
}

// OVHDefaultEndpoint is used when the credential names no region.
const OVHDefaultEndpoint = "eu"

// OVH implements Provider over the OVHcloud /domain/zone API. Every call is signed with the
// application secret and consumer key; the secrets only ever travel inside the signature.
type OVH struct {
	rc                         restClient
	appKey, appSecret, consKey string

	mu        sync.Mutex
	delta     int64
	deltaSync bool
}

// NewOVH parses credential: JSON {"endpoint","application_key","application_secret","consumer_key"},
// or "appkey:appsecret:consumerkey" with an optional leading "eu", "ca" or "us" region.
func NewOVH(credential string) (*OVH, error) {
	region, ak, as, ck := "", "", "", ""
	if c := strings.TrimSpace(credential); strings.HasPrefix(c, "{") {
		var j struct {
			Endpoint  string `json:"endpoint"`
			AppKey    string `json:"application_key"`
			AppSecret string `json:"application_secret"`
			ConsKey   string `json:"consumer_key"`
		}
		if err := json.Unmarshal([]byte(c), &j); err != nil {
			return nil, errors.New("ovh: credential is not valid JSON")
		}
		region, ak, as, ck = j.Endpoint, j.AppKey, j.AppSecret, j.ConsKey
	} else {
		parts := strings.Split(c, ":")
		if len(parts) == 4 {
			region, parts = parts[0], parts[1:]
		}
		if len(parts) == 3 {
			ak, as, ck = parts[0], parts[1], parts[2]
		}
	}
	region = strings.ToLower(strings.TrimSpace(region))
	if region == "" {
		region = OVHDefaultEndpoint
	}
	base, ok := ovhEndpoints[region]
	if !ok {
		return nil, errors.New("ovh: endpoint must be eu, ca or us")
	}
	ak, as, ck = strings.TrimSpace(ak), strings.TrimSpace(as), strings.TrimSpace(ck)
	if ak == "" || as == "" || ck == "" {
		return nil, errors.New("ovh: credential needs an application key, an application secret and a consumer key")
	}
	o := &OVH{appKey: ak, appSecret: as, consKey: ck}
	o.rc = restClient{provider: ProviderOVH, base: base, header: o.sign}
	return o, nil
}

// SetBaseURL points the client at another API root (tests).
func (o *OVH) SetBaseURL(base string, c *http.Client) { o.rc.base, o.rc.http = base, c }

// serverTime returns the API clock, so a skewed local clock does not break signatures.
// The offset is kept only after a successful read; until then the local clock is used.
func (o *OVH) serverTime(ctx context.Context) int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.deltaSync {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.rc.base+"/auth/time", nil)
		if err == nil {
			if resp, err := o.rc.client().Do(req); err == nil {
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				_ = resp.Body.Close()
				if n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64); err == nil && resp.StatusCode == http.StatusOK {
					o.delta, o.deltaSync = n-time.Now().Unix(), true
				}
			}
		}
	}
	return time.Now().Unix() + o.delta
}

// sign adds the OVH auth headers; the API defines the signature as SHA-1 over secret+consumer+method+url+body+timestamp.
func (o *OVH) sign(req *http.Request) {
	body := ""
	if req.GetBody != nil {
		if rc, err := req.GetBody(); err == nil {
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			body = string(b)
		}
	}
	ts := strconv.FormatInt(o.serverTime(req.Context()), 10)
	sum := sha1.Sum([]byte(strings.Join([]string{o.appSecret, o.consKey, req.Method, req.URL.String(), body, ts}, "+"))) //nolint:gosec // OVH request signature format
	req.Header.Set("X-Ovh-Application", o.appKey)
	req.Header.Set("X-Ovh-Consumer", o.consKey)
	req.Header.Set("X-Ovh-Timestamp", ts)
	req.Header.Set("X-Ovh-Signature", "$1$"+hex.EncodeToString(sum[:]))
}

// Name implements Provider.
func (o *OVH) Name() string { return ProviderOVH }

// Capabilities implements Provider.
func (o *OVH) Capabilities() Capabilities { return Capabilities{} }

// ListZones implements Provider.
func (o *OVH) ListZones(ctx context.Context) ([]Zone, error) {
	var names []string
	if err := o.rc.do(ctx, http.MethodGet, "/domain/zone", nil, &names); err != nil {
		return nil, err
	}
	out := make([]Zone, 0, len(names))
	for _, n := range names {
		n = NormalizeDomain(n)
		out = append(out, Zone{ID: n, Name: n, Provider: ProviderOVH})
	}
	return out, nil
}

// GetZone implements Provider.
func (o *OVH) GetZone(ctx context.Context, id string) (Zone, error) {
	zones, err := o.ListZones(ctx)
	if err != nil {
		return Zone{}, err
	}
	return FindZone(zones, id)
}

// CreateZone implements Provider.
func (o *OVH) CreateZone(context.Context, string) (Zone, error) {
	return Zone{}, errors.New("ovh: order the domain or zone at OVHcloud; zones cannot be created here")
}

// DeleteZone implements Provider.
func (o *OVH) DeleteZone(context.Context, string) error {
	return errors.New("ovh: a DNS zone cannot be deleted through this API")
}

type ovhRecord struct {
	ID        int64  `json:"id"`
	FieldType string `json:"fieldType"`
	SubDomain string `json:"subDomain"`
	Target    string `json:"target"`
	TTL       int    `json:"ttl"`
}

func ovhPath(zone Zone, tail string) string {
	return "/domain/zone/" + url.PathEscape(zone.Name) + tail
}

// ovhSub sends the apex as an empty subDomain, which is how the API addresses it.
func ovhSub(name string) string {
	if name == Apex {
		return ""
	}
	return name
}

func (o *OVH) list(ctx context.Context, zone Zone) ([]flatRecord, error) {
	var ids []int64
	if err := o.rc.do(ctx, http.MethodGet, ovhPath(zone, "/record"), nil, &ids); err != nil {
		return nil, err
	}
	out := make([]flatRecord, 0, len(ids))
	for _, id := range ids {
		var r ovhRecord
		if err := o.rc.do(ctx, http.MethodGet, ovhPath(zone, "/record/"+strconv.FormatInt(id, 10)), nil, &r); err != nil {
			if isNotFound(err) {
				continue
			}
			return nil, err
		}
		if r.FieldType == "SOA" || (r.FieldType == "NS" && r.SubDomain == "") {
			continue
		}
		out = append(out, flatRecord{ID: strconv.FormatInt(r.ID, 10), Name: RelativeName(r.SubDomain, zone.Name), Type: r.FieldType, TTL: r.TTL, Value: r.Target})
	}
	return out, nil
}

func (o *OVH) create(ctx context.Context, zone Zone, rs RecordSet, value string) error {
	body := map[string]any{"fieldType": rs.Type, "subDomain": ovhSub(rs.Name), "target": value, "ttl": rs.TTL}
	return o.rc.do(ctx, http.MethodPost, ovhPath(zone, "/record"), body, nil)
}

func (o *OVH) update(ctx context.Context, zone Zone, id string, rs RecordSet, value string) error {
	body := map[string]any{"subDomain": ovhSub(rs.Name), "target": value, "ttl": rs.TTL}
	return o.rc.do(ctx, http.MethodPut, ovhPath(zone, "/record/"+url.PathEscape(id)), body, nil)
}

func (o *OVH) remove(ctx context.Context, zone Zone, id string) error {
	return o.rc.do(ctx, http.MethodDelete, ovhPath(zone, "/record/"+url.PathEscape(id)), nil, nil)
}

// refresh applies pending record changes to the live zone; OVH serves nothing new until then.
func (o *OVH) refresh(ctx context.Context, zone Zone) error {
	return o.rc.do(ctx, http.MethodPost, ovhPath(zone, "/refresh"), nil, nil)
}

// ListRecordSets implements Provider.
func (o *OVH) ListRecordSets(ctx context.Context, zone Zone) ([]RecordSet, error) {
	recs, err := o.list(ctx, zone)
	if err != nil {
		return nil, err
	}
	return groupFlat(recs), nil
}

// UpsertRecordSet implements Provider.
func (o *OVH) UpsertRecordSet(ctx context.Context, zone Zone, rs RecordSet) error {
	if err := upsertFlat(ctx, o, zone, rs); err != nil {
		return err
	}
	return o.refresh(ctx, zone)
}

// DeleteRecordSet implements Provider.
func (o *OVH) DeleteRecordSet(ctx context.Context, zone Zone, k Key) error {
	if err := deleteFlat(ctx, o, zone, k); err != nil {
		return err
	}
	return o.refresh(ctx, zone)
}

// classifyOVH separates a bad or expired credential, which OVH answers with 403, from a
// credential that lacks a route (the same status, different wording).
func classifyOVH(he *HTTPError) classified {
	msg := strings.ToLower(he.Message)
	if he.Status == http.StatusForbidden {
		switch {
		case strings.Contains(msg, "not valid"), strings.Contains(msg, "invalid"), strings.Contains(msg, "expired"):
			return classified{outcome: OutcomeInvalid}
		case strings.Contains(msg, "not been granted"):
			return classified{OutcomeDenied, "OVHcloud has not granted this consumer key access to the DNS routes. Create a new key with GET, POST, PUT and DELETE on /domain/zone/*."}
		}
	}
	return classifyStatus(he.Status)
}
