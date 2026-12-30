package main

import (
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// The hosts and rules here match parseBucketUrl in web/src/components/backups/targetPresets.ts.

type bucketURL struct{ preset, provider, endpoint, bucket, region string }

var bucketHosts = []struct {
	preset  string
	pattern *regexp.Regexp
}{
	{"aws", regexp.MustCompile(`^(?:(.+)\.)?s3(?:[.-](?:dualstack\.)?([a-z]{2}(?:-[a-z]+)+-\d))?\.amazonaws\.com$`)},
	{"b2", regexp.MustCompile(`^(?:(.+)\.)?s3\.([a-z]+-[a-z]+-\d{3})\.backblazeb2\.com$`)},
	{"wasabi", regexp.MustCompile(`^(?:(.+)\.)?s3(?:\.([a-z0-9-]+))?\.wasabisys\.com$`)},
	{"spaces", regexp.MustCompile(`^(?:(.+)\.)?([a-z]{3}\d)(?:\.cdn)?\.digitaloceanspaces\.com$`)},
	{"hetzner", regexp.MustCompile(`^(?:(.+)\.)?([a-z]{3}\d)\.your-objectstorage\.com$`)},
	{"scaleway", regexp.MustCompile(`^(?:(.+)\.)?s3\.([a-z]{2}-[a-z]{3})\.scw\.cloud$`)},
	{"ovh", regexp.MustCompile(`^(?:(.+)\.)?s3\.([a-z-]+)\.io\.cloud\.ovh\.net$`)},
	{"vultr", regexp.MustCompile(`^(?:(.+)\.)?([a-z]{3}\d)\.vultrobjects\.com$`)},
	{"gcs", regexp.MustCompile(`^(?:(.+)\.)?storage\.googleapis\.com()$`)},
}

var (
	bucketR2Host    = regexp.MustCompile(`^(?:(.+)\.)?r2\.cloudflarestorage\.com$`)
	bucketName      = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9._-]{1,61}[a-z0-9]$`)
	bucketMinio     = regexp.MustCompile(`(^|[.-])minio([.-]|$)`)
	bucketDefRegion = map[string]string{"aws": "us-east-1", "b2": "us-west-004", "wasabi": "us-east-1", "gcs": "auto", "r2": "auto", "minio": "us-east-1",
		"spaces": "nyc3", "hetzner": "fsn1", "scaleway": "fr-par", "ovh": "gra", "vultr": "ewr1"}
)

// parseBucketURL splits a bucket address of a known provider. Errors never repeat the address.
func parseBucketURL(text string) (bucketURL, error) {
	// ref: 5101f7caa6d7
	unknown := newValidationError("cannot tell the provider from that address, pass --provider and --endpoint")
	keyed := newValidationError("the bucket address carries a key, remove it: pass keys with --access-key-id and --secret-access-key")
	raw := strings.TrimSpace(text)
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, " \t\r\n") {
		return bucketURL{}, unknown
	}
	var out bucketURL
	if len(raw) >= 5 && strings.EqualFold(raw[:5], "s3://") {
		bucket, _, _ := strings.Cut(raw[5:], "/")
		// A secret may hold a slash, so look past the first segment; no bucket name holds a colon.
		if strings.Contains(bucket, "@") || (strings.Contains(bucket, ":") && strings.Contains(raw, "@")) {
			return bucketURL{}, keyed
		}
		if bucket == "" {
			return bucketURL{}, unknown
		}
		out = bucketURL{preset: "aws", bucket: bucket}
	} else {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return bucketURL{}, unknown
		}
		if u.User != nil {
			return bucketURL{}, keyed
		}
		first, _, _ := strings.Cut(strings.TrimLeft(u.Path, "/"), "/")
		var ok bool
		if out, ok = matchBucketHost(u, first); !ok {
			return bucketURL{}, unknown
		}
	}
	if out.bucket != "" && !bucketName.MatchString(out.bucket) {
		return bucketURL{}, unknown
	}
	out.provider = "custom"
	if out.preset == "aws" || out.preset == "r2" {
		out.provider = out.preset
	}
	return out, nil
}

func matchBucketHost(u *url.URL, path string) (bucketURL, bool) {
	host := strings.ToLower(u.Hostname())
	if m := bucketR2Host.FindStringSubmatch(host); m != nil {
		var labels []string
		if m[1] != "" {
			labels = strings.Split(m[1], ".")
		}
		return r2BucketURL(labels, path)
	}
	for _, h := range bucketHosts {
		m := h.pattern.FindStringSubmatch(host)
		if m == nil {
			continue
		}
		virtual, region, origin := m[1], m[2], host
		if virtual != "" {
			origin = host[len(virtual)+1:]
		}
		if h.preset == "gcs" {
			region = "auto"
		}
		out := bucketURL{preset: h.preset, bucket: virtual, region: region}
		if out.bucket == "" {
			out.bucket = path
		}
		if h.preset != "aws" {
			out.endpoint = "https://" + strings.Replace(origin, ".cdn.", ".", 1)
		}
		return out, true
	}
	if bucketMinio.MatchString(host) {
		return bucketURL{preset: "minio", endpoint: u.Scheme + "://" + strings.ToLower(u.Host), bucket: path}, true
	}
	return bucketURL{}, false
}

func r2BucketURL(labels []string, path string) (bucketURL, bool) {
	var jurisdiction string
	if n := len(labels); n > 0 && slices.Contains([]string{"eu", "fedramp"}, labels[n-1]) {
		jurisdiction, labels = labels[n-1], labels[:n-1]
	}
	if len(labels) == 0 {
		return bucketURL{}, false
	}
	account, rest := labels[len(labels)-1], labels[:len(labels)-1]
	host := account + "."
	if jurisdiction != "" {
		host += jurisdiction + "."
	}
	bucket := strings.Join(rest, ".")
	if bucket == "" {
		bucket = path
	}
	return bucketURL{preset: "r2", endpoint: "https://" + host + "r2.cloudflarestorage.com", bucket: bucket, region: "auto"}, true
}

// fill puts what the address says into the values left empty. A flag that says something else
// is an error. assumed reports that the region is our default, not something the address said.
func (b bucketURL) fill(provider, endpoint, bucket, region *string) (assumed bool, err error) {
	// The plain Wasabi host serves us-east-1 only, so another region moves the endpoint with it.
	if b.preset == "wasabi" && b.region == "" && *region != "" && *region != bucketDefRegion["wasabi"] && *endpoint == "" {
		b.endpoint = "https://s3." + *region + ".wasabisys.com"
	}
	for _, f := range []struct {
		flag, read string
		value      *string
	}{{"provider", b.provider, provider}, {"endpoint", b.endpoint, endpoint}, {"bucket", b.bucket, bucket}, {"region", b.region, region}} {
		switch {
		case *f.value == "":
			*f.value = f.read
		case f.read != "" && strings.TrimRight(*f.value, "/") != f.read:
			return false, newValidationError("--%s %s does not fit the bucket address, drop one of them", f.flag, *f.value)
		}
	}
	if *region == "" {
		*region, assumed = bucketDefRegion[b.preset], true
	}
	return assumed, nil
}

// readBucketAddress reads the one optional address a create command takes, fills the values
// from it and says what was understood. providerOf names the provider in the caller's terms.
func readBucketAddress(command string, args []string, providerOf func(bucketURL) string, stderr io.Writer, provider, endpoint, bucket, region, name *string) error {
	if len(args) == 0 {
		return nil
	}
	if len(args) > 1 {
		return newValidationError("%s takes one bucket address", command)
	}
	read, err := parseBucketURL(args[0])
	if err != nil {
		return err
	}
	read.provider = providerOf(read)
	assumed, err := read.fill(provider, endpoint, bucket, region)
	if err != nil {
		return err
	}
	if *name == "" {
		*name = *bucket
	}
	note := ""
	if assumed {
		note = " (not in the address, pass --region if it is elsewhere)"
	}
	_, _ = fmt.Fprintf(stderr, "read the address as %s, bucket %s, region %s%s, named %s\n", read.preset, *bucket, *region, note, *name)
	return nil
}
