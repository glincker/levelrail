package dohub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Provider is the provider name every DigitalOcean row carries.
const Provider = "digitalocean"

// Inventory kinds the hub reads.
const (
	KindDroplets          = "droplets"
	KindRegions           = "regions"
	KindSizes             = "sizes"
	KindDomains           = "domains"
	KindDomainRecords     = "domain_records"
	KindVolumes           = "volumes"
	KindFirewalls         = "firewalls"
	KindLoadBalancers     = "load_balancers"
	KindKubernetesCluster = "kubernetes_clusters"
	KindSpaces            = "spaces"
)

// Kinds lists the kinds in display order; spaces is listed but never read with an API token.
func Kinds() []string {
	// ref: e16260abb59a
	return []string{KindDroplets, KindRegions, KindSizes, KindDomains, KindDomainRecords, KindVolumes, KindFirewalls, KindLoadBalancers, KindKubernetesCluster, KindSpaces}
}

// ValidKind reports whether kind is one the hub can serve rows for.
func ValidKind(kind string) bool { return slices.Contains(Kinds(), kind) && kind != KindSpaces }

// kindPath lists the endpoints the check probes; domain_records and spaces have no list of their own.
var kindPath = map[string]string{
	KindDroplets: "/v2/droplets", KindRegions: "/v2/regions", KindSizes: "/v2/sizes", KindDomains: "/v2/domains",
	KindVolumes: "/v2/volumes", KindFirewalls: "/v2/firewalls", KindLoadBalancers: "/v2/load_balancers",
	KindKubernetesCluster: "/v2/kubernetes/clusters",
}

// Item is one provider-neutral inventory row. Attrs holds the kind specific facts as text.
type Item struct {
	Provider  string            `json:"provider"`
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Region    string            `json:"region"`
	Size      string            `json:"size"`
	IPs       []string          `json:"ips"`
	Tags      []string          `json:"tags"`
	CreatedAt string            `json:"created_at"`
	Attrs     map[string]string `json:"attrs"`
}

func newItem(kind, id, name string) Item {
	return Item{Provider: Provider, Kind: kind, ID: id, Name: name, IPs: []string{}, Tags: []string{}, Attrs: map[string]string{}}
}

func setIf(m map[string]string, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

type slugRef struct {
	Slug string `json:"slug"`
}

// Fetch reads every row of one kind. domain is only used by domain_records.
func (c *Client) Fetch(ctx context.Context, kind, domain string) ([]Item, error) {
	switch kind {
	case KindDroplets:
		return fetchDroplets(ctx, c)
	case KindRegions:
		return fetchRegions(ctx, c)
	case KindSizes:
		return fetchSizes(ctx, c)
	case KindDomains:
		return fetchDomains(ctx, c)
	case KindDomainRecords:
		return fetchDomainRecords(ctx, c, domain)
	case KindVolumes:
		return fetchVolumes(ctx, c)
	case KindFirewalls:
		return fetchFirewalls(ctx, c)
	case KindLoadBalancers:
		return fetchLoadBalancers(ctx, c)
	case KindKubernetesCluster:
		return fetchClusters(ctx, c)
	}
	return nil, fmt.Errorf("dohub: unknown kind %q", kind)
}

type dropletRow struct {
	ID     int64   `json:"id"`
	Name   string  `json:"name"`
	Status string  `json:"status"`
	Size   string  `json:"size_slug"`
	Region slugRef `json:"region"`
	Image  struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"image"`
	Networks struct {
		V4 []struct {
			IP   string `json:"ip_address"`
			Type string `json:"type"`
		} `json:"v4"`
		V6 []struct {
			IP string `json:"ip_address"`
		} `json:"v6"`
	} `json:"networks"`
	Tags      []string `json:"tags"`
	VCPUs     int      `json:"vcpus"`
	Memory    int      `json:"memory"`
	Disk      int      `json:"disk"`
	Volumes   []string `json:"volume_ids"`
	CreatedAt string   `json:"created_at"`
}

func (r dropletRow) item() Item {
	it := newItem(KindDroplets, strconv.FormatInt(r.ID, 10), r.Name)
	it.Status, it.Region, it.Size, it.CreatedAt = r.Status, r.Region.Slug, r.Size, r.CreatedAt
	if r.Tags != nil {
		it.Tags = r.Tags
	}
	for _, n := range r.Networks.V4 {
		it.IPs = append(it.IPs, n.IP)
		if n.Type == "public" {
			setIf(it.Attrs, "public_ipv4", n.IP)
		}
	}
	for _, n := range r.Networks.V6 {
		it.IPs = append(it.IPs, n.IP)
	}
	it.Attrs["vcpus"], it.Attrs["memory_mb"], it.Attrs["disk_gb"] = itoa(r.VCPUs), itoa(r.Memory), itoa(r.Disk)
	it.Attrs["volumes"] = itoa(len(r.Volumes))
	setIf(it.Attrs, "image", firstNonEmpty(r.Image.Slug, r.Image.Name))
	return it
}

func fetchDroplets(ctx context.Context, c *Client) ([]Item, error) {
	rows, err := collect[dropletRow](ctx, c, "/v2/droplets", nil, "droplets")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.item())
	}
	return out, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func fetchRegions(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		Slug      string   `json:"slug"`
		Name      string   `json:"name"`
		Available bool     `json:"available"`
		Sizes     []string `json:"sizes"`
		Features  []string `json:"features"`
	}
	rows, err := collect[row](ctx, c, "/v2/regions", nil, "regions")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindRegions, r.Slug, r.Name)
		it.Status, it.Region = "unavailable", r.Slug
		if r.Available {
			it.Status = "available"
		}
		it.Attrs["sizes"] = itoa(len(r.Sizes))
		setIf(it.Attrs, "features", strings.Join(r.Features, ","))
		out = append(out, it)
	}
	return out, nil
}

func fetchSizes(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		Slug         string   `json:"slug"`
		Memory       int      `json:"memory"`
		VCPUs        int      `json:"vcpus"`
		Disk         int      `json:"disk"`
		Transfer     float64  `json:"transfer"`
		PriceMonthly float64  `json:"price_monthly"`
		PriceHourly  float64  `json:"price_hourly"`
		Regions      []string `json:"regions"`
		Available    bool     `json:"available"`
	}
	rows, err := collect[row](ctx, c, "/v2/sizes", nil, "sizes")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindSizes, r.Slug, r.Slug)
		it.Status, it.Size = "unavailable", r.Slug
		if r.Available {
			it.Status = "available"
		}
		it.Attrs["vcpus"], it.Attrs["memory_mb"], it.Attrs["disk_gb"] = itoa(r.VCPUs), itoa(r.Memory), itoa(r.Disk)
		it.Attrs["price_monthly"] = strconv.FormatFloat(r.PriceMonthly, 'f', -1, 64)
		it.Attrs["price_hourly"] = strconv.FormatFloat(r.PriceHourly, 'f', -1, 64)
		it.Attrs["transfer_tb"] = strconv.FormatFloat(r.Transfer, 'f', -1, 64)
		it.Attrs["regions"] = itoa(len(r.Regions))
		out = append(out, it)
	}
	return out, nil
}

func fetchDomains(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		Name string `json:"name"`
		TTL  int    `json:"ttl"`
	}
	rows, err := collect[row](ctx, c, "/v2/domains", nil, "domains")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindDomains, r.Name, r.Name)
		it.Status = "active"
		it.Attrs["ttl"] = itoa(r.TTL)
		out = append(out, it)
	}
	return out, nil
}

// fetchDomainRecords reads the records of one domain; the domain is a path segment so it is escaped.
func fetchDomainRecords(ctx context.Context, c *Client, domain string) ([]Item, error) {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return nil, ErrDomainRequired
	}
	if !ValidDomain(domain) {
		return nil, ErrInvalidRequest
	}
	type row struct {
		ID       int64  `json:"id"`
		Type     string `json:"type"`
		Name     string `json:"name"`
		Data     string `json:"data"`
		Priority *int   `json:"priority"`
		Port     *int   `json:"port"`
		TTL      int    `json:"ttl"`
		Weight   *int   `json:"weight"`
		Flags    *int   `json:"flags"`
		Tag      string `json:"tag"`
	}
	rows, err := collect[row](ctx, c, "/v2/domains/"+url.PathEscape(domain)+"/records", nil, "domain_records")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindDomainRecords, strconv.FormatInt(r.ID, 10), r.Name)
		it.Status, it.Size = "active", r.Type
		it.Attrs["domain"], it.Attrs["type"], it.Attrs["data"], it.Attrs["ttl"] = domain, r.Type, r.Data, itoa(r.TTL)
		for k, p := range map[string]*int{"priority": r.Priority, "port": r.Port, "weight": r.Weight, "flags": r.Flags} {
			if p != nil {
				it.Attrs[k] = itoa(*p)
			}
		}
		setIf(it.Attrs, "tag", r.Tag)
		out = append(out, it)
	}
	return out, nil
}

func fetchVolumes(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Region    slugRef  `json:"region"`
		Size      int      `json:"size_gigabytes"`
		Droplets  []int64  `json:"droplet_ids"`
		FSType    string   `json:"filesystem_type"`
		Tags      []string `json:"tags"`
		CreatedAt string   `json:"created_at"`
	}
	rows, err := collect[row](ctx, c, "/v2/volumes", nil, "volumes")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindVolumes, r.ID, r.Name)
		it.Region, it.CreatedAt = r.Region.Slug, r.CreatedAt
		it.Status = "unattached"
		if len(r.Droplets) > 0 {
			it.Status = "attached"
			it.Attrs["droplet_id"] = strconv.FormatInt(r.Droplets[0], 10)
		}
		if r.Tags != nil {
			it.Tags = r.Tags
		}
		it.Attrs["size_gb"] = itoa(r.Size)
		setIf(it.Attrs, "filesystem", r.FSType)
		out = append(out, it)
	}
	return out, nil
}

func fetchFirewalls(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		ID        string            `json:"id"`
		Name      string            `json:"name"`
		Status    string            `json:"status"`
		Inbound   []json.RawMessage `json:"inbound_rules"`
		Outbound  []json.RawMessage `json:"outbound_rules"`
		Droplets  []int64           `json:"droplet_ids"`
		Tags      []string          `json:"tags"`
		CreatedAt string            `json:"created_at"`
	}
	rows, err := collect[row](ctx, c, "/v2/firewalls", nil, "firewalls")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindFirewalls, r.ID, r.Name)
		it.Status, it.CreatedAt = r.Status, r.CreatedAt
		if r.Tags != nil {
			it.Tags = r.Tags
		}
		it.Attrs["rules_in"], it.Attrs["rules_out"] = itoa(len(r.Inbound)), itoa(len(r.Outbound))
		it.Attrs["droplets"] = itoa(len(r.Droplets))
		out = append(out, it)
	}
	return out, nil
}

func fetchLoadBalancers(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		IP        string  `json:"ip"`
		Status    string  `json:"status"`
		Size      string  `json:"size"`
		SizeUnit  int     `json:"size_unit"`
		Region    slugRef `json:"region"`
		Algorithm string  `json:"algorithm"`
		Droplets  []int64 `json:"droplet_ids"`
		Tag       string  `json:"tag"`
		CreatedAt string  `json:"created_at"`
	}
	rows, err := collect[row](ctx, c, "/v2/load_balancers", nil, "load_balancers")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindLoadBalancers, r.ID, r.Name)
		it.Status, it.Region, it.CreatedAt = r.Status, r.Region.Slug, r.CreatedAt
		it.Size = firstNonEmpty(r.Size, "lb-"+itoa(r.SizeUnit))
		if r.IP != "" {
			it.IPs = append(it.IPs, r.IP)
		}
		if r.Tag != "" {
			it.Tags = append(it.Tags, r.Tag)
		}
		setIf(it.Attrs, "algorithm", r.Algorithm)
		it.Attrs["droplets"] = itoa(len(r.Droplets))
		out = append(out, it)
	}
	return out, nil
}

// fetchClusters never asks for or returns the kubeconfig.
func fetchClusters(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Region  string `json:"region"`
		Version string `json:"version"`
		IPv4    string `json:"ipv4"`
		Status  struct {
			State string `json:"state"`
		} `json:"status"`
		NodePools []struct {
			Size  string `json:"size"`
			Count int    `json:"count"`
		} `json:"node_pools"`
		Tags      []string `json:"tags"`
		CreatedAt string   `json:"created_at"`
	}
	rows, err := collect[row](ctx, c, "/v2/kubernetes/clusters", nil, "kubernetes_clusters")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := newItem(KindKubernetesCluster, r.ID, r.Name)
		it.Status, it.Region, it.CreatedAt = r.Status.State, r.Region, r.CreatedAt
		if r.Tags != nil {
			it.Tags = r.Tags
		}
		if r.IPv4 != "" {
			it.IPs = append(it.IPs, r.IPv4)
		}
		nodes := 0
		for _, p := range r.NodePools {
			nodes += p.Count
			if it.Size == "" {
				it.Size = p.Size
			}
		}
		setIf(it.Attrs, "version", r.Version)
		it.Attrs["node_pools"], it.Attrs["nodes"] = itoa(len(r.NodePools)), itoa(nodes)
		out = append(out, it)
	}
	return out, nil
}
