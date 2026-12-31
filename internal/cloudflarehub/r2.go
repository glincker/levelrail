package cloudflarehub

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// R2Locations are the location hints R2 accepts at bucket creation; auto leaves the choice to Cloudflare.
var R2Locations = []string{"auto", "wnam", "enam", "weur", "eeur", "apac", "oc"}

// R2StorageClasses are the classes a bucket can default to.
var R2StorageClasses = []string{"Standard", "InfrequentAccess"}

var r2BucketNameRE = lazyre.New(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)

// ValidR2BucketName reports whether name is 3 to 63 characters of lowercase letters, digits and hyphens.
func ValidR2BucketName(name string) bool {
	// ref: da00d443abf7
	return r2BucketNameRE.MatchString(name)
}

// ErrR2BucketExists means Cloudflare refused a create because the name is taken.
var ErrR2BucketExists = errors.New("an R2 bucket with that name already exists")

// ErrR2BucketNotEmpty means Cloudflare refused a delete because the bucket still holds objects.
var ErrR2BucketNotEmpty = errors.New("the R2 bucket still holds objects")

// R2Bucket is one bucket as Cloudflare lists it.
type R2Bucket struct {
	Name         string `json:"name"`
	Location     string `json:"location"`
	StorageClass string `json:"storage_class"`
	CreatedAt    string `json:"created_at"`
}

// R2Usage is a bucket's size. Nil fields mean the analytics call was not allowed or failed.
type R2Usage struct {
	Objects *int64
	Bytes   *int64
}

// R2Domain is one public custom domain of a bucket.
type R2Domain struct {
	Domain  string `json:"domain"`
	ZoneID  string `json:"zone_id"`
	Enabled bool   `json:"enabled"`
}

// R2Public is how a bucket is reachable from the internet.
type R2Public struct {
	R2Dev   bool       `json:"r2_dev"`
	Domains []R2Domain `json:"domains"`
}

// R2Client runs R2 calls for one account.
type R2Client struct {
	C         *Console
	AccountID string
}

func (r *R2Client) path(tail string) string {
	return "/accounts/" + url.PathEscape(r.AccountID) + "/r2/buckets" + tail
}

func (r *R2Client) check() error {
	if r.AccountID == "" {
		return errors.New(AccountUnknownMessage(nil))
	}
	return nil
}

type cfR2Bucket struct {
	Name         string `json:"name"`
	CreationDate string `json:"creation_date"`
	Location     string `json:"location"`
	StorageClass string `json:"storage_class"`
}

func toR2Bucket(b cfR2Bucket) R2Bucket {
	loc := strings.ToLower(b.Location)
	if loc == "" {
		loc = "auto"
	}
	sc := b.StorageClass
	if sc == "" {
		sc = "Standard"
	}
	return R2Bucket{Name: b.Name, Location: loc, StorageClass: sc, CreatedAt: b.CreationDate}
}

// List returns every bucket of the account.
func (r *R2Client) List(ctx context.Context) ([]R2Bucket, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	var res struct {
		Buckets []cfR2Bucket `json:"buckets"`
	}
	if err := r.C.Do(ctx, http.MethodGet, r.path(""), url.Values{"per_page": {"1000"}}, nil, &res); err != nil {
		return nil, err
	}
	out := make([]R2Bucket, 0, len(res.Buckets))
	for _, b := range res.Buckets {
		out = append(out, toR2Bucket(b))
	}
	return out, nil
}

// Create makes a bucket; auto or an empty location lets Cloudflare pick.
func (r *R2Client) Create(ctx context.Context, name, location, storageClass string) (R2Bucket, error) {
	if err := r.check(); err != nil {
		return R2Bucket{}, err
	}
	body := map[string]string{"name": name}
	if location != "" && location != "auto" {
		body["locationHint"] = location
	}
	if storageClass != "" {
		body["storageClass"] = storageClass
	}
	var res cfR2Bucket
	if err := r.C.Do(ctx, http.MethodPost, r.path(""), nil, body, &res); err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Status == http.StatusConflict {
			return R2Bucket{}, ErrR2BucketExists
		}
		return R2Bucket{}, err
	}
	b := toR2Bucket(res)
	if b.Name == "" {
		b.Name = name
	}
	return b, nil
}

// Delete removes an empty bucket; the server never deletes objects.
func (r *R2Client) Delete(ctx context.Context, name string) error {
	if err := r.check(); err != nil {
		return err
	}
	err := r.C.Do(ctx, http.MethodDelete, r.path("/"+url.PathEscape(name)), nil, nil, nil)
	var api *APIError
	if errors.As(err, &api) && api.Status == http.StatusConflict {
		return ErrR2BucketNotEmpty
	}
	return err
}

type cfR2Usage struct {
	ObjectCount string `json:"objectCount"`
	PayloadSize string `json:"payloadSize"`
}

// Usage reads a bucket's object count and payload size. Any failure is nil usage, never an error.
func (r *R2Client) Usage(ctx context.Context, name string) R2Usage {
	var u cfR2Usage
	if r.check() != nil || r.C.Do(ctx, http.MethodGet, r.path("/"+url.PathEscape(name)+"/usage"), nil, nil, &u) != nil {
		return R2Usage{}
	}
	var out R2Usage
	if n, err := strconv.ParseInt(u.ObjectCount, 10, 64); err == nil {
		out.Objects = &n
	}
	if n, err := strconv.ParseInt(u.PayloadSize, 10, 64); err == nil {
		out.Bytes = &n
	}
	return out
}

// Public reads the r2.dev and custom domain exposure of a bucket. A failed read is the zero value.
func (r *R2Client) Public(ctx context.Context, name string) R2Public {
	pub := R2Public{Domains: []R2Domain{}}
	if r.check() != nil {
		return pub
	}
	var managed struct {
		Enabled bool `json:"enabled"`
	}
	if err := r.C.Do(ctx, http.MethodGet, r.path("/"+url.PathEscape(name)+"/domains/managed"), nil, nil, &managed); err == nil {
		pub.R2Dev = managed.Enabled
	}
	var custom struct {
		Domains []struct {
			Domain  string `json:"domain"`
			ZoneID  string `json:"zoneId"`
			Enabled bool   `json:"enabled"`
		} `json:"domains"`
	}
	if err := r.C.Do(ctx, http.MethodGet, r.path("/"+url.PathEscape(name)+"/domains/custom"), nil, nil, &custom); err == nil {
		for _, d := range custom.Domains {
			pub.Domains = append(pub.Domains, R2Domain{Domain: d.Domain, ZoneID: d.ZoneID, Enabled: d.Enabled})
		}
	}
	return pub
}

// SetR2Dev turns the managed r2.dev URL on or off.
func (r *R2Client) SetR2Dev(ctx context.Context, name string, enabled bool) error {
	if err := r.check(); err != nil {
		return err
	}
	return r.C.Do(ctx, http.MethodPut, r.path("/"+url.PathEscape(name)+"/domains/managed"), nil, map[string]bool{"enabled": enabled}, nil)
}

// SetDomain attaches a custom domain, or flips an attached one on or off.
func (r *R2Client) SetDomain(ctx context.Context, name string, d R2Domain) error {
	if err := r.check(); err != nil {
		return err
	}
	base := r.path("/" + url.PathEscape(name) + "/domains/custom")
	if d.Enabled {
		err := r.C.Do(ctx, http.MethodPost, base, nil, map[string]any{"domain": d.Domain, "zoneId": d.ZoneID, "enabled": true}, nil)
		var api *APIError
		if err == nil || !errors.As(err, &api) || api.Status != http.StatusConflict {
			return err
		}
	}
	return r.C.Do(ctx, http.MethodPut, base+"/"+url.PathEscape(d.Domain), nil, map[string]bool{"enabled": d.Enabled}, nil)
}

// RemoveDomain detaches a custom domain. A domain that is already gone is not an error.
func (r *R2Client) RemoveDomain(ctx context.Context, name, domain string) error {
	if err := r.check(); err != nil {
		return err
	}
	err := r.C.Do(ctx, http.MethodDelete, r.path("/"+url.PathEscape(name)+"/domains/custom/"+url.PathEscape(domain)), nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
