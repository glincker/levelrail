package main

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	hoursPerMonth = 730
	currency      = "EUR"
	bytesPerGB    = 1e9
	bytesPerMB    = 1 << 20
	defaultDiskGB = 10
	pageSize      = "100"
	pageLen       = 100
	catalogPath   = "/product-catalog/v2alpha1/public-catalog/products"
	// maxCatalogPages bounds the paging loop if total_count is ever wrong.
	maxCatalogPages = 10
)

var zones = []struct{ id, name string }{
	{"fr-par-1", "Paris 1"}, {"fr-par-2", "Paris 2"}, {"fr-par-3", "Paris 3"},
	{"nl-ams-1", "Amsterdam 1"}, {"nl-ams-2", "Amsterdam 2"}, {"nl-ams-3", "Amsterdam 3"},
	{"pl-waw-1", "Warsaw 1"}, {"pl-waw-2", "Warsaw 2"}, {"pl-waw-3", "Warsaw 3"},
}

// images are Scaleway image labels, which the Instance API accepts in place of an id.
var images = []*pluginpb.CloudImage{
	{Id: "ubuntu_noble", Name: "Ubuntu 24.04 LTS"}, {Id: "ubuntu_jammy", Name: "Ubuntu 22.04 LTS"},
	{Id: "debian_bookworm", Name: "Debian 12"}, {Id: "debian_trixie", Name: "Debian 13"},
}

type service struct {
	pluginpb.UnimplementedCloudProviderServiceServer
	cl *client
}

func (s *service) DescribeProvider(context.Context, *pluginpb.DescribeProviderRequest) (*pluginpb.DescribeProviderResponse, error) {
	return &pluginpb.DescribeProviderResponse{
		Id: pluginName, DisplayName: "Scaleway", LogoSlug: "scaleway",
		CredentialFields: []*pluginpb.CloudCredentialField{
			{Name: "secret_key", Label: "Secret key", Secret: true, Required: true},
			{Name: "project_id", Label: "Project ID", Required: true},
			{Name: "access_key", Label: "Access key"},
		},
		SupportsFirewall: true, SupportsTags: true, ContractVersion: contractVersion,
	}, nil
}

func (s *service) ValidateCredential(ctx context.Context, in *pluginpb.ValidateCredentialRequest) (*pluginpb.ValidateCredentialResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return &pluginpb.ValidateCredentialResponse{Detail: err.Error()}, nil
	}
	r, err := s.cl.call(ctx, c, "GET", instPath(zones[0].id, "/servers"), url.Values{"project": {c.ProjectID}, "per_page": {"1"}}, nil, true)
	if err != nil {
		return nil, err
	}
	switch {
	case r.code == 401 || r.code == 403:
		return &pluginpb.ValidateCredentialResponse{Detail: "Scaleway rejected the credential or it lacks Instances access"}, nil
	case !okCode(r.code):
		return nil, fail(c, r)
	}
	return &pluginpb.ValidateCredentialResponse{Ok: true, Detail: "project " + c.ProjectID + " is reachable and Instances can be read"}, nil
}

func (s *service) ListRegions(_ context.Context, in *pluginpb.ListCloudRegionsRequest) (*pluginpb.ListCloudRegionsResponse, error) {
	if _, err := parseCreds(in.GetCredential()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	out := make([]*pluginpb.CloudRegion, 0, len(zones))
	for _, z := range zones {
		out = append(out, &pluginpb.CloudRegion{Id: z.id, Name: z.name})
	}
	return &pluginpb.ListCloudRegionsResponse{Regions: out}, nil
}

func (s *service) ListImages(_ context.Context, in *pluginpb.ListCloudImagesRequest) (*pluginpb.ListCloudImagesResponse, error) {
	if _, err := parseCreds(in.GetCredential()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &pluginpb.ListCloudImagesResponse{Images: images}, nil
}

type serverType struct {
	Ncpus        uint32 `json:"ncpus"`
	RAM          uint64 `json:"ram"`
	Arch         string `json:"arch"`
	EndOfService bool   `json:"end_of_service"`
	Volumes      struct {
		Max uint64 `json:"max_size"`
	} `json:"volumes_constraint"`
}

func (s *service) ListSizes(ctx context.Context, in *pluginpb.ListCloudSizesRequest) (*pluginpb.ListCloudSizesResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := zoneOK(in.GetRegion()); err != nil {
		return nil, err
	}
	types, err := s.serverTypes(ctx, c, in.GetRegion())
	if err != nil {
		return nil, err
	}
	prices, err := s.catalogPrices(ctx, c, in.GetRegion())
	if err != nil {
		return nil, err
	}
	out := []*pluginpb.CloudSize{}
	unpriced := 0
	for id, t := range types {
		if t.Arch != "" && t.Arch != "x86_64" || t.Ncpus == 0 || t.RAM == 0 || t.EndOfService {
			continue
		}
		hourly, ok := prices[id]
		if !ok {
			unpriced++
			continue
		}
		disk := uint64(defaultDiskGB)
		if t.Volumes.Max > 0 {
			disk = max(t.Volumes.Max/bytesPerGB, 1)
		}
		out = append(out, &pluginpb.CloudSize{
			Id: id, Name: id, Vcpu: t.Ncpus, MemoryMb: t.RAM / bytesPerMB, DiskGb: disk,
			MonthlyPrice: monthlyPrice(hourly), Currency: currency,
		})
	}
	if unpriced > 0 {
		log.Printf("scaleway sizes: %d x86 types skipped without a catalog price in %s, %d offered", unpriced, in.GetRegion(), len(out))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MonthlyPrice != out[j].MonthlyPrice {
			return out[i].MonthlyPrice < out[j].MonthlyPrice
		}
		return out[i].Id < out[j].Id
	})
	return &pluginpb.ListCloudSizesResponse{Sizes: out}, nil
}

// serverTypes reads every page of the zone types. The endpoint reports 0.0 prices now, so it only supplies specs.
func (s *service) serverTypes(ctx context.Context, c creds, zone string) (map[string]serverType, error) {
	out := map[string]serverType{}
	for page := 1; page <= maxCatalogPages; page++ {
		r, err := s.cl.call(ctx, c, "GET", instPath(zone, "/products/servers"), url.Values{"per_page": {pageSize}, "page": {strconv.Itoa(page)}}, nil, true)
		if err != nil {
			return nil, err
		}
		if !okCode(r.code) {
			return nil, fail(c, r)
		}
		var body struct {
			Servers map[string]serverType `json:"servers"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		for id, t := range body.Servers {
			out[id] = t
		}
		if len(body.Servers) < pageLen {
			break
		}
	}
	return out, nil
}

// flexInt reads a protobuf JSON int64 that may arrive as a number or a string.
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	v, err := strconv.ParseInt(strings.Trim(string(b), `"`), 10, 64)
	if err != nil {
		return err
	}
	*f = flexInt(v)
	return nil
}

type catalogProduct struct {
	Product    string `json:"product"`
	Properties struct {
		Instance struct {
			OfferID string `json:"offer_id"`
		} `json:"instance"`
	} `json:"properties"`
	Status    string `json:"status"`
	EndOfLife string `json:"end_of_life_at"`
	Locality  struct {
		Zone string `json:"zone"`
	} `json:"locality"`
	Unit struct {
		Unit string  `json:"unit"`
		Size float64 `json:"size"`
	} `json:"unit_of_measure"`
	Price struct {
		Retail struct {
			Currency string  `json:"currency_code"`
			Units    flexInt `json:"units"`
			Nanos    int64   `json:"nanos"`
		} `json:"retail_price"`
	} `json:"price"`
}

// hourly returns the EUR hourly retail price, or false when the entry is not a live, hourly, EUR price.
func (p catalogProduct) hourly(now time.Time) (float64, bool) {
	if p.Product == "" || p.Status == "retired" || p.Unit.Unit != "hour" || p.Unit.Size != 1 || p.Price.Retail.Currency != currency {
		return 0, false
	}
	if p.EndOfLife != "" {
		eol, err := time.Parse(time.RFC3339, p.EndOfLife)
		if err != nil || !eol.After(now) {
			return 0, false
		}
	}
	h := float64(p.Price.Retail.Units) + float64(p.Price.Retail.Nanos)/1e9
	if math.IsNaN(h) || h <= 0 {
		return 0, false
	}
	return h, true
}

// catalogPrices maps a commercial type to its hourly EUR price. When a type has several entries the highest wins, so the spend lock never undercounts.
func (s *service) catalogPrices(ctx context.Context, c creds, zone string) (map[string]float64, error) {
	prices := map[string]float64{}
	now := time.Now()
	seen := 0
	for page := 1; page <= maxCatalogPages; page++ {
		q := url.Values{"product_types": {"instance"}, "zone": {zone}, "page_size": {pageSize}, "page": {strconv.Itoa(page)}}
		r, err := s.cl.call(ctx, c, "GET", catalogPath, q, nil, true)
		if err != nil {
			return nil, err
		}
		if !okCode(r.code) {
			return nil, fail(c, r)
		}
		var body struct {
			Products   []catalogProduct `json:"products"`
			TotalCount flexInt          `json:"total_count"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		for _, p := range body.Products {
			if p.Locality.Zone != "" && p.Locality.Zone != zone {
				continue
			}
			h, ok := p.hourly(now)
			if !ok {
				continue
			}
			// The docs do not say which field holds the commercial type, so both are keys.
			for _, k := range []string{p.Properties.Instance.OfferID, p.Product} {
				if k != "" && h > prices[k] {
					prices[k] = h
				}
			}
		}
		seen += len(body.Products)
		if len(body.Products) == 0 || seen >= int(body.TotalCount) {
			break
		}
	}
	return prices, nil
}

// monthlyPrice keeps the hourly rate as whole micros so the monthly figure is exact.
func monthlyPrice(hourly float64) float64 {
	return float64(int64(math.Round(hourly*1e6))*hoursPerMonth) / 1e6
}

type srvJSON struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	State     string   `json:"state"`
	PublicIP  *ipJSON  `json:"-"`
	PublicIPs []ipJSON `json:"public_ips"`
	Volumes   map[string]struct {
		ID   string `json:"id"`
		Type string `json:"volume_type"`
	} `json:"volumes"`
}

type ipJSON struct {
	ID      string `json:"id"`
	Address string `json:"address"`
	Dynamic bool   `json:"dynamic"`
}

func (v *srvJSON) UnmarshalJSON(b []byte) error {
	type plain srvJSON
	aux := struct {
		*plain
		Legacy *ipJSON `json:"public_ip"`
	}{plain: (*plain)(v)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	v.PublicIP = aux.Legacy
	return nil
}

func (v srvJSON) ipv4() string {
	all := append([]ipJSON{}, v.PublicIPs...)
	if v.PublicIP != nil {
		all = append(all, *v.PublicIP)
	}
	for _, ip := range all {
		if ip.Address != "" && !strings.Contains(ip.Address, ":") {
			return ip.Address
		}
	}
	return ""
}

func stateOf(st string) pluginpb.CloudServerState {
	switch st {
	case "running":
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING
	case "stopped", "stopped in place", "stopping", "locked":
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_ERROR
	}
	return pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING
}

func joinID(zone, id string) string { return zone + "/" + id }

func splitID(v string) (zone, id string, ok bool) {
	zone, id, found := strings.Cut(v, "/")
	return zone, id, found && zonePattern.MatchString(zone) && uuidPattern.MatchString(id)
}

func (s *service) findByTag(ctx context.Context, c creds, zone, tag string) ([]srvJSON, error) {
	var out []srvJSON
	for page := 1; page <= maxCatalogPages; page++ {
		q := url.Values{"project": {c.ProjectID}, "tags": {tag}, "per_page": {pageSize}, "page": {strconv.Itoa(page)}}
		r, err := s.cl.call(ctx, c, "GET", instPath(zone, "/servers"), q, nil, true)
		if err != nil {
			return nil, err
		}
		if !okCode(r.code) {
			return nil, fail(c, r)
		}
		var body struct {
			Servers []srvJSON `json:"servers"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		out = append(out, body.Servers...)
		if len(body.Servers) < pageLen {
			break
		}
	}
	return out, nil
}

// CreateServer looks the host tag up first, then creates once and powers on. It never retries.
func (s *service) CreateServer(ctx context.Context, in *pluginpb.CreateCloudServerRequest) (*pluginpb.CreateCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	zone := in.GetRegion()
	if err := zoneOK(zone); err != nil {
		return nil, err
	}
	if in.GetProvisionId() == "" || in.GetSize() == "" {
		return nil, status.Error(codes.InvalidArgument, "provision id and size are required")
	}
	if found, err := s.findByTag(ctx, c, zone, in.GetProvisionId()); err != nil {
		return nil, err
	} else if len(found) > 0 {
		return &pluginpb.CreateCloudServerResponse{ServerId: joinID(zone, found[0].ID), Ipv4: found[0].ipv4()}, nil
	}
	image := in.GetImage()
	if image == "" {
		image = images[0].Id
	}
	name := in.GetName()
	if name == "" {
		name = in.GetProvisionId()
	}
	tags := append([]string{in.GetProvisionId()}, in.GetTags()...)
	body := map[string]any{"name": name, "commercial_type": in.GetSize(), "image": image, "project": c.ProjectID, "tags": tags, "dynamic_ip_required": true}
	r, err := s.cl.call(ctx, c, "POST", instPath(zone, "/servers"), nil, body, false)
	if err != nil {
		return nil, err
	}
	if !okCode(r.code) {
		return nil, fail(c, r)
	}
	var made struct {
		Server srvJSON `json:"server"`
	}
	if err := decode(r, &made); err != nil {
		return nil, err
	}
	if !uuidPattern.MatchString(made.Server.ID) {
		return nil, status.Error(codes.Internal, "unexpected response from Scaleway")
	}
	path := instPath(zone, "/servers/"+made.Server.ID)
	if ud := in.GetUserData(); ud != "" {
		if u, err := s.cl.call(ctx, c, "PATCH", path+"/user_data/cloud-init", nil, ud, false); err != nil {
			return nil, err
		} else if !okCode(u.code) {
			return nil, fail(c, u)
		}
	}
	on, err := s.cl.call(ctx, c, "POST", path+"/action", nil, map[string]string{"action": "poweron"}, false)
	if err != nil {
		return nil, err
	}
	if !okCode(on.code) {
		return nil, fail(c, on)
	}
	return &pluginpb.CreateCloudServerResponse{ServerId: joinID(zone, made.Server.ID), Ipv4: made.Server.ipv4()}, nil
}

func (s *service) fetch(ctx context.Context, c creds, zone, id string) (*srvJSON, error) {
	r, err := s.cl.call(ctx, c, "GET", instPath(zone, "/servers/"+id), nil, nil, true)
	if err != nil {
		return nil, err
	}
	if r.code == 404 {
		return nil, nil //nolint:nilnil // nil means the server is gone
	}
	if !okCode(r.code) {
		return nil, fail(c, r)
	}
	var body struct {
		Server srvJSON `json:"server"`
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return &body.Server, nil
}

func (s *service) GetServer(ctx context.Context, in *pluginpb.GetCloudServerRequest) (*pluginpb.GetCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	zone, id, ok := splitID(in.GetServerId())
	if !ok {
		return &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}, nil
	}
	v, err := s.fetch(ctx, c, zone, id)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}, nil
	}
	return &pluginpb.GetCloudServerResponse{State: stateOf(v.State), Ipv4: v.ipv4(), Detail: "state " + v.State}, nil
}

// DeleteServer terminates the server, releases a reserved IP and deletes the block volumes that terminate only detaches.
func (s *service) DeleteServer(ctx context.Context, in *pluginpb.DeleteCloudServerRequest) (*pluginpb.DeleteCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	zone, id, ok := splitID(in.GetServerId())
	if !ok {
		return &pluginpb.DeleteCloudServerResponse{}, nil
	}
	v, err := s.fetch(ctx, c, zone, id)
	if err != nil {
		return nil, err
	}
	var own, shared []string
	if v != nil {
		v.ID = id
		// Volumes are recorded first: a failure here leaves the server intact to retry.
		if own, shared, err = s.markVolumes(ctx, c, zone, v); err != nil {
			return nil, err
		}
		if err := s.terminate(ctx, c, zone, v); err != nil {
			return nil, err
		}
	}
	marked, err := s.markedVolumes(ctx, c, zone, id)
	// A live server without block volumes needs no block access to be destroyed.
	if err != nil && (v == nil || len(own) > 0 || status.Code(err) != codes.PermissionDenied) {
		return nil, err
	}
	for _, m := range marked {
		if !slices.Contains(own, m) {
			own = append(own, m)
		}
	}
	left := s.deleteVolumes(ctx, c, zone, id, own)
	for _, vol := range shared {
		left = append(left, zone+"/"+vol+" ("+attachedElse+")")
	}
	if len(left) > 0 {
		return nil, leftError(left)
	}
	return &pluginpb.DeleteCloudServerResponse{}, nil
}

func (s *service) terminate(ctx context.Context, c creds, zone string, v *srvJSON) error {
	t, err := s.cl.call(ctx, c, "POST", instPath(zone, "/servers/"+v.ID+"/action"), nil, map[string]string{"action": "terminate"}, false)
	if err != nil {
		return err
	}
	if !okCode(t.code) && t.code != 404 {
		return fail(c, t)
	}
	all := append([]ipJSON{}, v.PublicIPs...)
	if v.PublicIP != nil {
		all = append(all, *v.PublicIP)
	}
	for _, ip := range all {
		if ip.Dynamic || !uuidPattern.MatchString(ip.ID) {
			continue
		}
		d, err := s.cl.call(ctx, c, "DELETE", instPath(zone, "/ips/"+ip.ID), nil, nil, false)
		if err != nil {
			return err
		}
		if !okCode(d.code) && d.code != 404 {
			return fail(c, d)
		}
	}
	return nil
}

func (s *service) ListServersByTag(ctx context.Context, in *pluginpb.ListCloudServersByTagRequest) (*pluginpb.ListCloudServersByTagResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if in.GetTag() == "" {
		return nil, status.Error(codes.InvalidArgument, "tag is required")
	}
	out := []*pluginpb.CloudServerRef{}
	for _, z := range zones {
		found, err := s.findByTag(ctx, c, z.id, in.GetTag())
		if err != nil {
			return nil, err
		}
		for _, v := range found {
			out = append(out, &pluginpb.CloudServerRef{ServerId: joinID(z.id, v.ID), Name: v.Name, Ipv4: v.ipv4(), State: stateOf(v.State)})
		}
	}
	return &pluginpb.ListCloudServersByTagResponse{Servers: out}, nil
}

type rule struct {
	Protocol  string `json:"protocol"`
	Direction string `json:"direction"`
	Action    string `json:"action"`
	IPRange   string `json:"ip_range"`
	From      int    `json:"dest_port_from"`
	To        int    `json:"dest_port_to"`
	Position  int    `json:"position"`
	Editable  bool   `json:"editable"`
}

// EnsureFirewall finds or creates a default drop group, then sets its whole rule list so a repeat call converges.
func (s *service) EnsureFirewall(ctx context.Context, in *pluginpb.EnsureCloudFirewallRequest) (*pluginpb.EnsureCloudFirewallResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	zone := in.GetRegion()
	if err := zoneOK(zone); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.GetName())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "firewall name is required")
	}
	id, err := s.findGroup(ctx, c, zone, name)
	if err != nil {
		return nil, err
	}
	if id == "" {
		body := map[string]any{"name": name, "project": c.ProjectID, "stateful": true, "inbound_default_policy": "drop", "outbound_default_policy": "accept", "project_default": false}
		r, err := s.cl.call(ctx, c, "POST", instPath(zone, "/security_groups"), nil, body, false)
		if err != nil {
			return nil, err
		}
		if !okCode(r.code) {
			return nil, fail(c, r)
		}
		var made struct {
			SecurityGroup struct {
				ID string `json:"id"`
			} `json:"security_group"`
		}
		if err := decode(r, &made); err != nil {
			return nil, err
		}
		if id = made.SecurityGroup.ID; !uuidPattern.MatchString(id) {
			return nil, status.Error(codes.Internal, "unexpected response from Scaleway")
		}
	}
	rules := []rule{{From: 80, To: 80}, {From: 443, To: 443}}
	if in.GetAllowSshInbound() {
		rules = append([]rule{{From: 22, To: 22}}, rules...)
	}
	for i := range rules {
		rules[i].Protocol, rules[i].Direction, rules[i].Action = "TCP", "inbound", "accept"
		rules[i].IPRange, rules[i].Position, rules[i].Editable = "0.0.0.0/0", i+1, true
	}
	r, err := s.cl.call(ctx, c, "PUT", instPath(zone, "/security_groups/"+id+"/rules"), nil, map[string]any{"rules": rules}, false)
	if err != nil {
		return nil, err
	}
	if !okCode(r.code) {
		return nil, fail(c, r)
	}
	return &pluginpb.EnsureCloudFirewallResponse{FirewallId: id}, nil
}

func (s *service) findGroup(ctx context.Context, c creds, zone, name string) (string, error) {
	r, err := s.cl.call(ctx, c, "GET", instPath(zone, "/security_groups"), url.Values{"project": {c.ProjectID}, "name": {name}, "per_page": {pageSize}}, nil, true)
	if err != nil {
		return "", err
	}
	if !okCode(r.code) {
		return "", fail(c, r)
	}
	var body struct {
		Groups []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"security_groups"`
	}
	if err := decode(r, &body); err != nil {
		return "", err
	}
	for _, g := range body.Groups {
		if g.Name == name && uuidPattern.MatchString(g.ID) {
			return g.ID, nil
		}
	}
	return "", nil
}
