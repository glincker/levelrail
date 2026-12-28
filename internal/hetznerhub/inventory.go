package hetznerhub

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Provider is the provider name every Hetzner row carries.
const Provider = "hetzner"

// Inventory kinds the hub reads.
const (
	KindServers     = "servers"
	KindFirewalls   = "firewalls"
	KindVolumes     = "volumes"
	KindFloatingIPs = "floating_ips"
	KindPrimaryIPs  = "primary_ips"
)

// Kinds lists the readable kinds in display order.
func Kinds() []string {
	// ref: 7eabaf52063c
	return []string{KindServers, KindFirewalls, KindVolumes, KindFloatingIPs, KindPrimaryIPs}
}

// ValidKind reports whether kind is one the hub reads.
func ValidKind(kind string) bool { return slices.Contains(Kinds(), kind) }

var kindPath = map[string]string{
	KindServers: "/servers", KindFirewalls: "/firewalls", KindVolumes: "/volumes",
	KindFloatingIPs: "/floating_ips", KindPrimaryIPs: "/primary_ips",
}

// Item is one provider-neutral inventory row. Attrs holds the kind specific facts as text.
type Item struct {
	Provider  string            `json:"provider"`
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Location  string            `json:"location"`
	Labels    map[string]string `json:"labels"`
	CreatedAt string            `json:"created_at"`
	Attrs     map[string]string `json:"attrs"`
}

type named struct {
	Name     string `json:"name"`
	Location struct {
		Name string `json:"name"`
	} `json:"location"`
}

type base struct {
	ID      int64             `json:"id"`
	Name    string            `json:"name"`
	Labels  map[string]string `json:"labels"`
	Created string            `json:"created"`
}

func (b base) item(kind string) Item {
	labels := b.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	return Item{Provider: Provider, Kind: kind, ID: strconv.FormatInt(b.ID, 10), Name: b.Name, Labels: labels, CreatedAt: b.Created, Attrs: map[string]string{}}
}

func setIf(m map[string]string, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func idText(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}

// Fetch reads every row of one kind.
func (c *Client) Fetch(ctx context.Context, kind string) ([]Item, error) {
	switch kind {
	case KindServers:
		return fetchServers(ctx, c)
	case KindFirewalls:
		return fetchFirewalls(ctx, c)
	case KindVolumes:
		return fetchVolumes(ctx, c)
	case KindFloatingIPs:
		return fetchFloatingIPs(ctx, c)
	case KindPrimaryIPs:
		return fetchPrimaryIPs(ctx, c)
	}
	return nil, fmt.Errorf("hetznerhub: unknown kind %q", kind)
}

type serverRow struct {
	base
	Status     string `json:"status"`
	ServerType named  `json:"server_type"`
	Datacenter named  `json:"datacenter"`
	Image      *named `json:"image"`
	PublicNet  struct {
		IPv4 struct {
			IP string `json:"ip"`
		} `json:"ipv4"`
		IPv6 struct {
			IP string `json:"ip"`
		} `json:"ipv6"`
		Firewalls []struct {
			ID int64 `json:"id"`
		} `json:"firewalls"`
	} `json:"public_net"`
	PrivateNet []struct {
		IP string `json:"ip"`
	} `json:"private_net"`
	Volumes []int64 `json:"volumes"`
}

func (r serverRow) toItem() Item {
	it := r.item(KindServers)
	it.Status, it.Location = r.Status, r.Datacenter.Location.Name
	setIf(it.Attrs, "server_type", r.ServerType.Name)
	setIf(it.Attrs, "datacenter", r.Datacenter.Name)
	setIf(it.Attrs, "ipv4", r.PublicNet.IPv4.IP)
	setIf(it.Attrs, "ipv6", r.PublicNet.IPv6.IP)
	if r.Image != nil {
		setIf(it.Attrs, "image", r.Image.Name)
	}
	if len(r.PrivateNet) > 0 {
		setIf(it.Attrs, "private_ip", r.PrivateNet[0].IP)
	}
	it.Attrs["volumes"] = strconv.Itoa(len(r.Volumes))
	it.Attrs["firewalls"] = strconv.Itoa(len(r.PublicNet.Firewalls))
	ids := make([]string, 0, len(r.PublicNet.Firewalls))
	for _, f := range r.PublicNet.Firewalls {
		ids = append(ids, strconv.FormatInt(f.ID, 10))
	}
	setIf(it.Attrs, "firewall_ids", strings.Join(ids, ","))
	return it
}

func fetchServers(ctx context.Context, c *Client) ([]Item, error) {
	rows, err := collect[serverRow](ctx, c, kindPath[KindServers], "servers")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toItem())
	}
	return out, nil
}

func fetchFirewalls(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		base
		Rules []struct {
			Direction string `json:"direction"`
		} `json:"rules"`
		AppliedTo []struct {
			Type string `json:"type"`
		} `json:"applied_to"`
	}
	rows, err := collect[row](ctx, c, kindPath[KindFirewalls], "firewalls")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := r.item(KindFirewalls)
		in := 0
		for _, ru := range r.Rules {
			if ru.Direction == "in" {
				in++
			}
		}
		it.Status = "applied"
		if len(r.AppliedTo) == 0 {
			it.Status = "unused"
		}
		it.Attrs["rules_in"] = strconv.Itoa(in)
		it.Attrs["rules_out"] = strconv.Itoa(len(r.Rules) - in)
		it.Attrs["applied_to"] = strconv.Itoa(len(r.AppliedTo))
		out = append(out, it)
	}
	return out, nil
}

func fetchVolumes(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		base
		Status   string `json:"status"`
		Size     int    `json:"size"`
		Server   *int64 `json:"server"`
		Format   string `json:"format"`
		Location struct {
			Name string `json:"name"`
		} `json:"location"`
	}
	rows, err := collect[row](ctx, c, kindPath[KindVolumes], "volumes")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := r.item(KindVolumes)
		it.Status, it.Location = r.Status, r.Location.Name
		it.Attrs["size_gb"] = strconv.Itoa(r.Size)
		setIf(it.Attrs, "format", r.Format)
		setIf(it.Attrs, "server_id", idText(r.Server))
		out = append(out, it)
	}
	return out, nil
}

func fetchFloatingIPs(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		base
		IP           string `json:"ip"`
		Type         string `json:"type"`
		Server       *int64 `json:"server"`
		Blocked      bool   `json:"blocked"`
		HomeLocation struct {
			Name string `json:"name"`
		} `json:"home_location"`
	}
	rows, err := collect[row](ctx, c, kindPath[KindFloatingIPs], "floating_ips")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := r.item(KindFloatingIPs)
		it.Location = r.HomeLocation.Name
		it.Status = ipStatus(r.Server != nil, r.Blocked)
		it.Attrs["ip"], it.Attrs["type"] = r.IP, r.Type
		setIf(it.Attrs, "server_id", idText(r.Server))
		out = append(out, it)
	}
	return out, nil
}

func fetchPrimaryIPs(ctx context.Context, c *Client) ([]Item, error) {
	type row struct {
		base
		IP           string `json:"ip"`
		Type         string `json:"type"`
		AssigneeID   *int64 `json:"assignee_id"`
		AssigneeType string `json:"assignee_type"`
		Blocked      bool   `json:"blocked"`
		AutoDelete   bool   `json:"auto_delete"`
		Datacenter   named  `json:"datacenter"`
	}
	rows, err := collect[row](ctx, c, kindPath[KindPrimaryIPs], "primary_ips")
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		it := r.item(KindPrimaryIPs)
		it.Location = r.Datacenter.Location.Name
		it.Status = ipStatus(r.AssigneeID != nil, r.Blocked)
		it.Attrs["ip"], it.Attrs["type"] = r.IP, r.Type
		it.Attrs["auto_delete"] = strconv.FormatBool(r.AutoDelete)
		setIf(it.Attrs, "assignee_type", r.AssigneeType)
		setIf(it.Attrs, "assignee_id", idText(r.AssigneeID))
		out = append(out, it)
	}
	return out, nil
}

func ipStatus(assigned, blocked bool) string {
	switch {
	case blocked:
		return "blocked"
	case assigned:
		return "assigned"
	}
	return "unassigned"
}
