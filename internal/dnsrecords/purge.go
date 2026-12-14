package dnsrecords

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/cdn"
)

// cloudflarePurgeBatch is the documented cap on hostnames per purge call.
const cloudflarePurgeBatch = 30

// PurgeHosts clears Cloudflare's edge cache for every URL under each host in
// zone. It needs a token with the Cache Purge permission.
func (c *CloudflareAPI) PurgeHosts(ctx context.Context, zone string, hosts []string) error {
	if len(hosts) == 0 {
		return nil
	}
	z, ok, err := c.zoneByName(ctx, strings.TrimSuffix(zone, "."))
	if err != nil {
		return err
	}
	if !ok {
		return ErrZoneNotFound
	}
	for len(hosts) > 0 {
		n := min(len(hosts), cloudflarePurgeBatch)
		body := map[string][]string{"hosts": hosts[:n]}
		if err := c.do(ctx, http.MethodPost, "/zones/"+z.ID+"/purge_cache", body, nil); err != nil {
			return err
		}
		hosts = hosts[n:]
	}
	return nil
}

// Name identifies this provider in edge status and purge history.
func (c *CloudflareAPI) Name() string { return "cloudflare" }

// SSLMode reads the zone's SSL/TLS encryption mode: off, flexible, full or
// strict. It needs a token with Zone Settings read.
func (c *CloudflareAPI) SSLMode(ctx context.Context, zone string) (string, error) {
	z, ok, err := c.zoneByName(ctx, strings.TrimSuffix(zone, "."))
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrZoneNotFound
	}
	var setting struct {
		Value string `json:"value"`
	}
	if err := c.do(ctx, http.MethodGet, "/zones/"+z.ID+"/settings/ssl", nil, &setting); err != nil {
		return "", err
	}
	return setting.Value, nil
}

var purgeZoneIDRE = regexp.MustCompile(`^[a-f0-9]{32}$`)

// purgeBodyKey maps a purge kind to the field Cloudflare reads it from.
var purgeBodyKey = map[string]string{cdn.KindURLs: "files", cdn.KindTags: "tags", cdn.KindHosts: "hosts", cdn.KindPrefixes: "prefixes"}

// PurgeSpec clears one batch of a purge kind in the zone with the given id. Callers split batches with cdn.Spec.
func (c *CloudflareAPI) PurgeSpec(ctx context.Context, zoneID, kind string, batch []string) error {
	if !purgeZoneIDRE.MatchString(zoneID) {
		return errors.New("dnsrecords: invalid zone id")
	}
	var body any
	if kind == cdn.KindEverything {
		body = map[string]bool{"purge_everything": true}
	} else {
		key, ok := purgeBodyKey[kind]
		if !ok || len(batch) == 0 {
			return errors.New("dnsrecords: unsupported purge kind")
		}
		body = map[string][]string{key: batch}
	}
	return c.do(ctx, http.MethodPost, "/zones/"+zoneID+"/purge_cache", body, nil)
}
