package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log"
	"math"
	"regexp"
	"sort"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	hoursPerMonth  = 730
	sysDiskGB      = 50
	diskType       = "CLOUD_PREMIUM"
	bandwidthOut   = 5
	pageLimit      = 100
	maxImagePages  = 5
	maxPriced      = 24
	maxTypeCPU     = 8
	maxTypeMemGiB  = 32
	provisionKey   = "levelrail-provision"
	groupName      = "levelrail-nodes"
	maxTags        = 20
	tokenHexLength = 40
	// priceCurrency is what the international site bills in. The price reply carries no currency field.
	priceCurrency = "USD"
)

var (
	imageUbuntu = regexp.MustCompile(`(?i)^ubuntu server (20|22|24)\.04 lts 64bit$`)
	imageDebian = regexp.MustCompile(`(?i)^debian (11|12|13)(?:\.\d+)? 64bit$`)
	imageOrder  = []string{"ubuntu 24.04", "ubuntu 22.04", "debian 12", "debian 13", "ubuntu 20.04", "debian 11"}
	imageLabels = map[string]string{
		"ubuntu 24.04": "Ubuntu 24.04 LTS", "ubuntu 22.04": "Ubuntu 22.04 LTS", "ubuntu 20.04": "Ubuntu 20.04 LTS",
		"debian 13": "Debian 13", "debian 12": "Debian 12", "debian 11": "Debian 11",
	}
)

type service struct {
	pluginpb.UnimplementedCloudProviderServiceServer
	cl *client
}

type filter struct {
	Name   string   `json:"Name"`
	Values []string `json:"Values"`
}

func (s *service) DescribeProvider(context.Context, *pluginpb.DescribeProviderRequest) (*pluginpb.DescribeProviderResponse, error) {
	return &pluginpb.DescribeProviderResponse{
		Id: pluginName, DisplayName: "Tencent Cloud", LogoSlug: "tencent-cloud",
		CredentialFields: []*pluginpb.CloudCredentialField{
			{Name: "secret_key", Label: "Secret key", Secret: true, Required: true},
			{Name: "secret_id", Label: "Secret ID", Required: true},
			{Name: "region_default", Label: "Default region", Placeholder: "ap-singapore"},
		},
		SupportsFirewall: true, SupportsTags: true, ContractVersion: contractVersion,
	}, nil
}

func (s *service) ValidateCredential(ctx context.Context, in *pluginpb.ValidateCredentialRequest) (*pluginpb.ValidateCredentialResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return &pluginpb.ValidateCredentialResponse{Detail: err.Error()}, nil
	}
	r, err := s.cl.call(ctx, c, svcCVM, c.home(), "DescribeRegions", nil, true)
	if err != nil {
		return nil, err
	}
	e := errOf(r)
	switch {
	case authCode(e.Code):
		return &pluginpb.ValidateCredentialResponse{Detail: "Tencent Cloud rejected the credential"}, nil
	case permCode(e.Code) || r.code == 403:
		return &pluginpb.ValidateCredentialResponse{Detail: permissionText(c, e, r.service, r.action)}, nil
	case !r.ok():
		return nil, fail(c, r)
	}
	return &pluginpb.ValidateCredentialResponse{Ok: true, Detail: "the key can read CVM regions"}, nil
}

func (s *service) ListRegions(ctx context.Context, in *pluginpb.ListCloudRegionsRequest) (*pluginpb.ListCloudRegionsResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	var body struct {
		RegionSet []struct {
			Region      string `json:"Region"`
			RegionState string `json:"RegionState"`
		} `json:"RegionSet"`
	}
	if err := s.cl.get(ctx, c, svcCVM, c.home(), "DescribeRegions", nil, &body); err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, r := range body.RegionSet {
		live[r.Region] = r.RegionState == "" || r.RegionState == "AVAILABLE"
	}
	// Only regions this plugin may reach (the egress list) and the account can use are offered.
	out := []*pluginpb.CloudRegion{}
	for _, r := range regions {
		if live[r.id] {
			out = append(out, &pluginpb.CloudRegion{Id: r.id, Name: r.name})
		}
	}
	return &pluginpb.ListCloudRegionsResponse{Regions: out}, nil
}

type imageJSON struct {
	ImageID     string `json:"ImageId"`
	ImageName   string `json:"ImageName"`
	CreatedTime string `json:"CreatedTime"`
	State       string `json:"ImageState"`
}

func imageKey(name string) string {
	name = strings.TrimSpace(name)
	if m := imageUbuntu.FindStringSubmatch(name); m != nil {
		return "ubuntu " + m[1] + ".04"
	}
	if m := imageDebian.FindStringSubmatch(name); m != nil {
		return "debian " + m[1]
	}
	return ""
}

// systemImages returns the newest public image per curated Ubuntu LTS and Debian release, best first.
func (s *service) systemImages(ctx context.Context, c creds, region string) ([]*pluginpb.CloudImage, error) {
	newest := map[string]imageJSON{}
	for page := 0; page < maxImagePages; page++ {
		p := map[string]any{"Filters": []filter{{"image-type", []string{"PUBLIC_IMAGE"}}}, "Limit": pageLimit, "Offset": page * pageLimit}
		var body struct {
			ImageSet []imageJSON `json:"ImageSet"`
		}
		if err := s.cl.get(ctx, c, svcCVM, region, "DescribeImages", p, &body); err != nil {
			return nil, err
		}
		for _, im := range body.ImageSet {
			key := imageKey(im.ImageName)
			if key == "" || im.ImageID == "" || (im.State != "" && im.State != "NORMAL") {
				continue
			}
			if cur, ok := newest[key]; !ok || im.CreatedTime > cur.CreatedTime {
				newest[key] = im
			}
		}
		if len(body.ImageSet) < pageLimit {
			break
		}
	}
	out := []*pluginpb.CloudImage{}
	for _, key := range imageOrder {
		if im, ok := newest[key]; ok {
			out = append(out, &pluginpb.CloudImage{Id: im.ImageID, Name: imageLabels[key]})
		}
	}
	return out, nil
}

func (s *service) ListImages(ctx context.Context, in *pluginpb.ListCloudImagesRequest) (*pluginpb.ListCloudImagesResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if region == "" {
		region = c.home()
	}
	if err := regionOK(region); err != nil {
		return nil, err
	}
	imgs, err := s.systemImages(ctx, c, region)
	if err != nil {
		return nil, err
	}
	return &pluginpb.ListCloudImagesResponse{Images: imgs}, nil
}

type typeJSON struct {
	Zone   string  `json:"Zone"`
	Type   string  `json:"InstanceType"`
	CPU    uint32  `json:"CPU"`
	Memory float64 `json:"Memory"`
	GPU    int     `json:"GPU"`
	FPGA   int     `json:"FPGA"`
}

// typeConfigs lists the small CPU only types with the first zone each one is offered in, smallest first.
func (s *service) typeConfigs(ctx context.Context, c creds, region string) ([]typeJSON, error) {
	var body struct {
		InstanceTypeConfigSet []typeJSON `json:"InstanceTypeConfigSet"`
	}
	if err := s.cl.get(ctx, c, svcCVM, region, "DescribeInstanceTypeConfigs", nil, &body); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	types := []typeJSON{}
	for _, t := range body.InstanceTypeConfigSet {
		if t.Type == "" || t.Zone == "" || seen[t.Type] || t.CPU == 0 || t.CPU > maxTypeCPU || t.Memory < 1 || t.Memory > maxTypeMemGiB || t.GPU != 0 || t.FPGA != 0 {
			continue
		}
		seen[t.Type] = true
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool {
		a, b := types[i], types[j]
		if a.CPU != b.CPU {
			return a.CPU < b.CPU
		}
		if a.Memory != b.Memory {
			return a.Memory < b.Memory
		}
		return a.Type < b.Type
	})
	return types, nil
}

func (s *service) ListSizes(ctx context.Context, in *pluginpb.ListCloudSizesRequest) (*pluginpb.ListCloudSizesResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if err := regionOK(region); err != nil {
		return nil, err
	}
	types, err := s.typeConfigs(ctx, c, region)
	if err != nil {
		return nil, err
	}
	if len(types) > maxPriced {
		types = types[:maxPriced]
	}
	imgs, err := s.systemImages(ctx, c, region)
	if err != nil {
		return nil, err
	}
	if len(imgs) == 0 {
		return &pluginpb.ListCloudSizesResponse{Sizes: []*pluginpb.CloudSize{}}, nil
	}
	out := []*pluginpb.CloudSize{}
	unpriced := 0
	for _, t := range types {
		hourly, err := s.price(ctx, c, region, t.Zone, t.Type, imgs[0].Id)
		if err != nil {
			return nil, err
		}
		if hourly <= 0 {
			unpriced++
			continue
		}
		out = append(out, &pluginpb.CloudSize{
			Id: t.Type, Name: t.Type, Vcpu: t.CPU, MemoryMb: uint64(t.Memory * 1024), DiskGb: sysDiskGB,
			MonthlyPrice: monthlyPrice(hourly), Currency: priceCurrency,
		})
	}
	if unpriced > 0 {
		log.Printf("tencent sizes: %d types skipped without a price in %s, %d offered", unpriced, region, len(out))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MonthlyPrice != out[j].MonthlyPrice {
			return out[i].MonthlyPrice < out[j].MonthlyPrice
		}
		return out[i].Id < out[j].Id
	})
	return &pluginpb.ListCloudSizesResponse{Sizes: out}, nil
}

func placement(zone string) map[string]string { return map[string]string{"Zone": zone} }

func internetParams() map[string]any {
	return map[string]any{"InternetChargeType": "TRAFFIC_POSTPAID_BY_HOUR", "InternetMaxBandwidthOut": bandwidthOut, "PublicIpAssigned": true}
}

// price asks InquiryPriceRunInstances for one hourly type. A type the zone cannot price returns 0, which the caller skips,
// but an auth, permission or throttle failure aborts so the spend lock never sees a half priced list.
func (s *service) price(ctx context.Context, c creds, region, zone, typ, image string) (float64, error) {
	p := map[string]any{
		"Placement": placement(zone), "ImageId": image, "InstanceType": typ, "InstanceChargeType": "POSTPAID_BY_HOUR",
		"InstanceCount": 1, "SystemDisk": map[string]any{"DiskType": diskType, "DiskSize": sysDiskGB}, "InternetAccessible": internetParams(),
	}
	r, err := s.cl.call(ctx, c, svcCVM, region, "InquiryPriceRunInstances", p, true)
	if err != nil {
		return 0, err
	}
	if !r.ok() {
		ferr := fail(c, r)
		if code := status.Code(ferr); code == codes.InvalidArgument || code == codes.NotFound {
			return 0, nil
		}
		return 0, ferr
	}
	var body struct {
		Price struct {
			InstancePrice struct {
				UnitPrice  float64 `json:"UnitPrice"`
				ChargeUnit string  `json:"ChargeUnit"`
			} `json:"InstancePrice"`
		} `json:"Price"`
	}
	if err := decode(r, &body); err != nil {
		return 0, err
	}
	ip := body.Price.InstancePrice
	if math.IsNaN(ip.UnitPrice) || math.IsInf(ip.UnitPrice, 0) || ip.UnitPrice <= 0 || ip.ChargeUnit != "HOUR" {
		return 0, nil
	}
	return ip.UnitPrice, nil
}

// monthlyPrice keeps the hourly rate as whole micros so the monthly figure is exact.
func monthlyPrice(hourly float64) float64 {
	return float64(int64(math.Round(hourly*1e6))*hoursPerMonth) / 1e6
}

type instJSON struct {
	ID       string   `json:"InstanceId"`
	Name     string   `json:"InstanceName"`
	State    string   `json:"InstanceState"`
	PublicIP []string `json:"PublicIpAddresses"`
}

func (v instJSON) ipv4() string {
	for _, ip := range v.PublicIP {
		if ip != "" && !strings.Contains(ip, ":") {
			return ip
		}
	}
	return ""
}

// live is false for an instance that is already being released or never started.
func (v instJSON) live() bool { return v.State != "TERMINATING" && v.State != "LAUNCH_FAILED" }

func stateOf(st string) pluginpb.CloudServerState {
	switch st {
	case "RUNNING":
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING
	case "STOPPED", "STOPPING", "SHUTDOWN":
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_ERROR
	}
	return pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING
}

func joinID(region, id string) string { return region + "/" + id }

func splitID(v string) (region, id string, ok bool) {
	region, id, found := strings.Cut(v, "/")
	return region, id, found && regionOK(region) == nil && instPattern.MatchString(id)
}

func describeInstances(ctx context.Context, cl *client, c creds, region string, p map[string]any) ([]instJSON, error) {
	p["Limit"] = pageLimit
	var body struct {
		InstanceSet []instJSON `json:"InstanceSet"`
	}
	if err := cl.get(ctx, c, svcCVM, region, "DescribeInstances", p, &body); err != nil {
		return nil, err
	}
	return body.InstanceSet, nil
}

func (s *service) findByTag(ctx context.Context, c creds, region, tag string) ([]instJSON, error) {
	all, err := describeInstances(ctx, s.cl, c, region, map[string]any{"Filters": []filter{{"tag:" + provisionKey, []string{tag}}}})
	if err != nil {
		return nil, err
	}
	out := []instJSON{}
	for _, v := range all {
		if v.live() {
			out = append(out, v)
		}
	}
	return out, nil
}

// clientToken makes RunInstances idempotent server side: one provision id always yields the same token.
func clientToken(region, provisionID string) string {
	h := sha256.Sum256([]byte(region + "/" + provisionID))
	return "lr-" + hex.EncodeToString(h[:])[:tokenHexLength]
}

type tagKV struct {
	Key   string `json:"Key"`
	Value string `json:"Value"`
}

// tagList puts the provision id first as a keyed tag, then the host tags as keys with empty values.
func tagList(provisionID string, extra []string) []tagKV {
	out := []tagKV{{provisionKey, provisionID}}
	for _, t := range extra {
		if len(out) >= maxTags || t == "" || len(t) > 127 || strings.HasPrefix(t, "qcloud") || t == provisionID {
			continue
		}
		out = append(out, tagKV{t, ""})
	}
	return out
}

// zoneOf finds the zone a size is offered in. A size the region does not list is refused before any write.
func (s *service) zoneOf(ctx context.Context, c creds, region, size string) (string, error) {
	var body struct {
		InstanceTypeConfigSet []typeJSON `json:"InstanceTypeConfigSet"`
	}
	if err := s.cl.get(ctx, c, svcCVM, region, "DescribeInstanceTypeConfigs", nil, &body); err != nil {
		return "", err
	}
	zones := []string{}
	for _, t := range body.InstanceTypeConfigSet {
		if t.Type == size && t.Zone != "" {
			zones = append(zones, t.Zone)
		}
	}
	if len(zones) == 0 {
		return "", status.Error(codes.FailedPrecondition, "this size is not offered in the region")
	}
	sort.Strings(zones)
	return zones[0], nil
}

// CreateServer looks the host tag up first, then calls RunInstances once with a derived ClientToken. It never retries.
func (s *service) CreateServer(ctx context.Context, in *pluginpb.CreateCloudServerRequest) (*pluginpb.CreateCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if err := regionOK(region); err != nil {
		return nil, err
	}
	if in.GetProvisionId() == "" || in.GetSize() == "" {
		return nil, status.Error(codes.InvalidArgument, "provision id and size are required")
	}
	if found, err := s.findByTag(ctx, c, region, in.GetProvisionId()); err != nil {
		return nil, err
	} else if len(found) > 0 {
		return &pluginpb.CreateCloudServerResponse{ServerId: joinID(region, found[0].ID), Ipv4: found[0].ipv4()}, nil
	}
	image := in.GetImage()
	if image == "" {
		imgs, err := s.systemImages(ctx, c, region)
		if err != nil {
			return nil, err
		}
		if len(imgs) == 0 {
			return nil, status.Error(codes.FailedPrecondition, "no supported image is available in this region")
		}
		image = imgs[0].Id
	}
	zone, err := s.zoneOf(ctx, c, region, in.GetSize())
	if err != nil {
		return nil, err
	}
	group, err := s.ensureGroup(ctx, c, region, groupName, in.GetAllowSshInbound())
	if err != nil {
		return nil, err
	}
	name := in.GetName()
	if name == "" {
		name = in.GetProvisionId()
	}
	p := map[string]any{
		"Placement": placement(zone), "ImageId": image, "InstanceType": in.GetSize(), "InstanceName": pluginTrim(name, 60),
		"InstanceChargeType": "POSTPAID_BY_HOUR", "InstanceCount": 1, "SecurityGroupIds": []string{group},
		"SystemDisk": map[string]any{"DiskType": diskType, "DiskSize": sysDiskGB}, "InternetAccessible": internetParams(),
		"ClientToken":      clientToken(region, in.GetProvisionId()),
		"TagSpecification": []map[string]any{{"ResourceType": "instance", "Tags": tagList(in.GetProvisionId(), in.GetTags())}},
	}
	if ud := in.GetUserData(); ud != "" {
		p["UserData"] = base64.StdEncoding.EncodeToString([]byte(ud))
	}
	r, err := s.cl.call(ctx, c, svcCVM, region, "RunInstances", p, false)
	if err != nil {
		return nil, err
	}
	if !r.ok() {
		return nil, fail(c, r)
	}
	var made struct {
		IDs []string `json:"InstanceIdSet"`
	}
	if err := decode(r, &made); err != nil {
		return nil, err
	}
	if len(made.IDs) != 1 || !instPattern.MatchString(made.IDs[0]) {
		return nil, status.Error(codes.Internal, "unexpected response from Tencent Cloud")
	}
	// The public address is assigned after boot, so it is empty here and GetServer reports it.
	return &pluginpb.CreateCloudServerResponse{ServerId: joinID(region, made.IDs[0])}, nil
}

func pluginTrim(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s *service) GetServer(ctx context.Context, in *pluginpb.GetCloudServerRequest) (*pluginpb.GetCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region, id, ok := splitID(in.GetServerId())
	if !ok {
		return &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}, nil
	}
	found, err := describeInstances(ctx, s.cl, c, region, map[string]any{"InstanceIds": []string{id}})
	if err != nil {
		return nil, err
	}
	for _, v := range found {
		if v.ID == id && v.live() {
			return &pluginpb.GetCloudServerResponse{State: stateOf(v.State), Ipv4: v.ipv4(), Detail: "state " + v.State}, nil
		}
	}
	return &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}, nil
}

// DeleteServer terminates the pay as you go instance, which the service releases at once (only prepaid ones wait in the recycle bin).
// Its system disk goes with it and no EIP or data disk is ever created, so nothing keeps billing.
func (s *service) DeleteServer(ctx context.Context, in *pluginpb.DeleteCloudServerRequest) (*pluginpb.DeleteCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region, id, ok := splitID(in.GetServerId())
	if !ok {
		return &pluginpb.DeleteCloudServerResponse{}, nil
	}
	p := map[string]any{"InstanceIds": []string{id}, "ReleaseAddress": true, "ReleasePrepaidDataDisks": true}
	r, err := s.cl.call(ctx, c, svcCVM, region, "TerminateInstances", p, false)
	if err != nil {
		return nil, err
	}
	e := errOf(r)
	// A server already gone or already being released counts as deleted.
	if !r.ok() && !notFound(e.Code) && !strings.Contains(e.Code, "Terminating") {
		return nil, fail(c, r)
	}
	return &pluginpb.DeleteCloudServerResponse{}, nil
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
	for _, rg := range regions {
		found, err := s.findByTag(ctx, c, rg.id, in.GetTag())
		if err != nil {
			return nil, err
		}
		for _, v := range found {
			out = append(out, &pluginpb.CloudServerRef{ServerId: joinID(rg.id, v.ID), Name: v.Name, Ipv4: v.ipv4(), State: stateOf(v.State)})
		}
	}
	return &pluginpb.ListCloudServersByTagResponse{Servers: out}, nil
}

func (s *service) EnsureFirewall(ctx context.Context, in *pluginpb.EnsureCloudFirewallRequest) (*pluginpb.EnsureCloudFirewallResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	region := in.GetRegion()
	if err := regionOK(region); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.GetName())
	if name == "" {
		return nil, status.Error(codes.InvalidArgument, "firewall name is required")
	}
	id, err := s.ensureGroup(ctx, c, region, pluginTrim(name, 60), in.GetAllowSshInbound())
	if err != nil {
		return nil, err
	}
	return &pluginpb.EnsureCloudFirewallResponse{FirewallId: id}, nil
}

type policy struct {
	Protocol          string `json:"Protocol"`
	Port              string `json:"Port,omitempty"`
	CidrBlock         string `json:"CidrBlock"`
	Action            string `json:"Action"`
	PolicyDescription string `json:"PolicyDescription"`
}

// ensureGroup finds or creates a security group, then adds each allow rule. A rule that already exists is not an error.
// Outbound is opened too because a group made through the API starts with no rules.
func (s *service) ensureGroup(ctx context.Context, c creds, region, name string, ssh bool) (string, error) {
	id, err := s.findGroup(ctx, c, region, name)
	if err != nil {
		return "", err
	}
	if id == "" {
		if id, err = s.createGroup(ctx, c, region, name); err != nil {
			return "", err
		}
	}
	return s.allowRules(ctx, c, region, id, ssh)
}

// findGroup returns the id of the group with this exact name, or an empty string.
func (s *service) findGroup(ctx context.Context, c creds, region, name string) (string, error) {
	var found struct {
		SecurityGroupSet []struct {
			ID   string `json:"SecurityGroupId"`
			Name string `json:"SecurityGroupName"`
		} `json:"SecurityGroupSet"`
	}
	q := map[string]any{"Filters": []filter{{"security-group-name", []string{name}}}, "Limit": "50"}
	if err := s.cl.get(ctx, c, svcVPC, region, "DescribeSecurityGroups", q, &found); err != nil {
		return "", err
	}
	for _, g := range found.SecurityGroupSet {
		if g.Name == name && g.ID != "" {
			return g.ID, nil
		}
	}
	return "", nil
}

func (s *service) createGroup(ctx context.Context, c creds, region, name string) (string, error) {
	r, err := s.cl.call(ctx, c, svcVPC, region, "CreateSecurityGroup", map[string]string{"GroupName": name, "GroupDescription": "Managed by Levelrail"}, false)
	if err != nil {
		return "", err
	}
	if !r.ok() {
		return "", fail(c, r)
	}
	var made struct {
		SecurityGroup struct {
			ID string `json:"SecurityGroupId"`
		} `json:"SecurityGroup"`
	}
	if err := decode(r, &made); err != nil {
		return "", err
	}
	if made.SecurityGroup.ID == "" {
		return "", status.Error(codes.Internal, "unexpected response from Tencent Cloud")
	}
	return made.SecurityGroup.ID, nil
}

// allowRules adds the rules this plugin needs to one group.
func (s *service) allowRules(ctx context.Context, c creds, region, id string, ssh bool) (string, error) {
	allow := func(port string) policy {
		return policy{Protocol: "TCP", Port: port, CidrBlock: "0.0.0.0/0", Action: "ACCEPT", PolicyDescription: "Levelrail"}
	}
	in := []policy{allow("80"), allow("443")}
	if ssh {
		in = append([]policy{allow("22")}, in...)
	}
	// The API accepts one direction per request.
	for _, set := range []map[string]any{
		{"Ingress": in},
		{"Egress": []policy{{Protocol: "ALL", Port: "all", CidrBlock: "0.0.0.0/0", Action: "ACCEPT", PolicyDescription: "Levelrail"}}},
	} {
		r, err := s.cl.call(ctx, c, svcVPC, region, "CreateSecurityGroupPolicies", map[string]any{"SecurityGroupId": id, "SecurityGroupPolicySet": set}, false)
		if err != nil {
			return "", err
		}
		code := errOf(r).Code
		if !r.ok() && !strings.Contains(code, "Duplicate") && !strings.Contains(code, "Exist") {
			return "", fail(c, r)
		}
	}
	return id, nil
}
