package proxmox

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"
)

// Guest and resource types.
const (
	TypeQEMU    = "qemu"
	TypeLXC     = "lxc"
	typeNode    = "node"
	typeStorage = "storage"
	running     = "running"
)

// Resource is one row of /cluster/resources.
type Resource struct {
	Type     string  `json:"type"`
	VMID     int     `json:"vmid,omitempty"`
	Name     string  `json:"name,omitempty"`
	Node     string  `json:"node"`
	Storage  string  `json:"storage,omitempty"`
	Status   string  `json:"status"`
	CPU      float64 `json:"cpu,omitempty"`
	MaxCPU   float64 `json:"maxcpu,omitempty"`
	Mem      int64   `json:"mem,omitempty"`
	MaxMem   int64   `json:"maxmem,omitempty"`
	Disk     int64   `json:"disk,omitempty"`
	MaxDisk  int64   `json:"maxdisk,omitempty"`
	Template int     `json:"template,omitempty"`
}

// Server is a Levelrail server to match guests against.
type Server struct{ ID, Name, Address string }

// Guest is one VM or container.
type Guest struct {
	Resource
	ServerID   string `json:"server_id,omitempty"`
	ServerName string `json:"server_name,omitempty"`
}

// Inventory is what the cluster holds.
type Inventory struct {
	Nodes   []Resource `json:"nodes"`
	Guests  []Guest    `json:"guests"`
	Storage []Resource `json:"storage"`
}

// Resources reads every cluster resource.
func (c *Client) Resources(ctx context.Context) ([]Resource, error) {
	// ref: 15d3b5132eef
	var out []Resource
	err := c.get(ctx, "/cluster/resources", &out)
	return out, err
}

// Inventory groups the resources and matches guests to servers by name, then by guest address.
// maxLookups bounds the per guest address calls.
func (c *Client) Inventory(ctx context.Context, servers []Server, maxLookups int) (Inventory, error) {
	rows, err := c.Resources(ctx)
	if err != nil {
		return Inventory{}, err
	}
	inv := Inventory{Nodes: []Resource{}, Guests: []Guest{}, Storage: []Resource{}}
	for _, r := range rows {
		switch r.Type {
		case typeNode:
			inv.Nodes = append(inv.Nodes, r)
		case typeStorage:
			inv.Storage = append(inv.Storage, r)
		case TypeQEMU, TypeLXC:
			if r.Template == 0 {
				inv.Guests = append(inv.Guests, Guest{Resource: r})
			}
		}
	}
	sort.Slice(inv.Guests, func(i, j int) bool { return inv.Guests[i].VMID < inv.Guests[j].VMID })
	matched := map[string]bool{}
	for i := range inv.Guests {
		g := &inv.Guests[i]
		for _, s := range servers {
			if !matched[s.ID] && g.Name != "" && strings.EqualFold(g.Name, s.Name) {
				g.ServerID, g.ServerName, matched[s.ID] = s.ID, s.Name, true
				break
			}
		}
	}
	for i := range inv.Guests {
		g := &inv.Guests[i]
		if maxLookups <= 0 || len(matched) == len(servers) {
			break
		}
		if g.ServerID != "" || g.Status != running {
			continue
		}
		maxLookups--
		// A guest without the agent answers with an error, which only means no match.
		ips, err := c.addresses(ctx, g.Resource)
		if err != nil {
			continue
		}
		for _, s := range servers {
			if !matched[s.ID] && hasAddress(ips, s.Address) {
				g.ServerID, g.ServerName, matched[s.ID] = s.ID, s.Name, true
				break
			}
		}
	}
	return inv, nil
}

func (c *Client) addresses(ctx context.Context, r Resource) ([]string, error) {
	base := "/nodes/" + r.Node + "/" + r.Type + "/" + strconv.Itoa(r.VMID)
	var out []string
	if r.Type == TypeQEMU {
		var res struct {
			Result []struct {
				Addresses []struct {
					IP string `json:"ip-address"`
				} `json:"ip-addresses"`
			} `json:"result"`
		}
		if err := c.get(ctx, base+"/agent/network-get-interfaces", &res); err != nil {
			return nil, err
		}
		for _, i := range res.Result {
			for _, a := range i.Addresses {
				out = append(out, a.IP)
			}
		}
		return out, nil
	}
	var res []struct {
		Inet string `json:"inet"`
	}
	if err := c.get(ctx, base+"/interfaces", &res); err != nil {
		return nil, err
	}
	for _, i := range res {
		ip, _, _ := strings.Cut(i.Inet, "/")
		out = append(out, ip)
	}
	return out, nil
}

func hasAddress(ips []string, address string) bool {
	host := address
	if h, _, err := net.SplitHostPort(address); err == nil {
		host = h
	}
	want := net.ParseIP(host)
	if want == nil || want.IsLoopback() {
		return false
	}
	for _, ip := range ips {
		if want.Equal(net.ParseIP(ip)) {
			return true
		}
	}
	return false
}
