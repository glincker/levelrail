package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	hoursPerMonth  = 730
	sysDiskGB      = 40
	bandwidthOut   = "5"
	pageSize       = "100"
	maxImagePages  = 5
	maxTypePages   = 20
	maxPriced      = 24
	maxTypeCPU     = "8"
	maxTypeMemGiB  = "32"
	provisionKey   = "levelrail-provision"
	groupName      = "levelrail-nodes"
	maxTags        = 20
	tokenHexLength = 40
)

var (
	imagePattern = regexp.MustCompile(`^(ubuntu_(?:20|22|24)_04|debian_(?:11|12|13))(?:_[0-9]+)?_x64_`)
	curPattern   = regexp.MustCompile(`^[A-Z]{3}$`)
	imageLabels  = map[string]string{
		"ubuntu_24_04": "Ubuntu 24.04 LTS", "ubuntu_22_04": "Ubuntu 22.04 LTS", "ubuntu_20_04": "Ubuntu 20.04 LTS",
		"debian_13": "Debian 13", "debian_12": "Debian 12", "debian_11": "Debian 11",
	}
	imageOrder = []string{"ubuntu_24_04", "ubuntu_22_04", "debian_12", "debian_13", "ubuntu_20_04", "debian_11"}
)

type service struct {
	pluginpb.UnimplementedCloudProviderServiceServer
	cl *client
}

func (s *service) DescribeProvider(context.Context, *pluginpb.DescribeProviderRequest) (*pluginpb.DescribeProviderResponse, error) {
	return &pluginpb.DescribeProviderResponse{
		Id: pluginName, DisplayName: "Alibaba Cloud", LogoSlug: "alibaba-cloud",
		CredentialFields: []*pluginpb.CloudCredentialField{
			{Name: "access_key_secret", Label: "Access key secret", Secret: true, Required: true},
			{Name: "access_key_id", Label: "Access key ID", Required: true},
			{Name: "region_default", Label: "Default region", Placeholder: "ap-southeast-1"},
			{Name: "role_arn", Label: "RAM role ARN (optional)", Placeholder: "acs:ram::<account id>:role/<role name>"},
		},
		SupportsFirewall: true, SupportsTags: true, ContractVersion: contractVersion,
	}, nil
}

const rootKeyMessage = "This is a main account key. Create a RAM user with the ECS policy and use its AccessKey"

type callerIdentity struct {
	AccountID    string `json:"AccountId"`
	IdentityType string `json:"IdentityType"`
	Arn          string `json:"Arn"`
}

// identityName is the RAM user or role name from the caller ARN, safe to show.
func identityName(c creds, arn string) string {
	i := strings.LastIndex(arn, "/")
	if i < 0 || i == len(arn)-1 {
		return ""
	}
	return pluginkit.Truncate(pluginkit.Redact(arn[i+1:], c.secrets()...), 64)
}

func last4(s string) string {
	if len(s) > 4 {
		return s[len(s)-4:]
	}
	return s
}

func (s *service) ValidateCredential(ctx context.Context, in *pluginpb.ValidateCredentialRequest) (*pluginpb.ValidateCredentialResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return &pluginpb.ValidateCredentialResponse{Detail: err.Error()}, nil
	}
	// A transport failure returns the retryable Unavailable error, so an unknown identity is never accepted.
	r, err := s.cl.stsCall(ctx, c, "GetCallerIdentity")
	if err != nil {
		return nil, err
	}
	if e := errOf(r); authCode(e.Code) || strings.HasPrefix(e.Code, "Forbidden") || strings.HasPrefix(e.Code, "NoPermission") {
		return &pluginpb.ValidateCredentialResponse{Detail: "Alibaba Cloud rejected the credential"}, nil
	}
	if !okCode(r.code) {
		return nil, fail(c, r)
	}
	var id callerIdentity
	if err := decode(r, &id); err != nil {
		return nil, err
	}
	switch id.IdentityType {
	case "RAMUser", "AssumedRoleUser":
	case "Account":
		return nil, status.Error(codes.PermissionDenied, rootKeyMessage)
	default:
		return nil, status.Error(codes.InvalidArgument, "the access key identity type is not one this plugin accepts")
	}
	if c.sess != nil {
		// Assuming the role proves the role works before the first server call.
		if _, _, err := s.cl.signer(ctx, c); err != nil {
			return nil, err
		}
	}
	r, err = s.cl.call(ctx, c, c.home(), "DescribeRegions", nil, true)
	if err != nil {
		return nil, err
	}
	e := errOf(r)
	switch {
	case authCode(e.Code) || strings.HasPrefix(e.Code, "Forbidden") || strings.HasPrefix(e.Code, "NoPermission"):
		return &pluginpb.ValidateCredentialResponse{Detail: "Alibaba Cloud rejected the credential or it lacks ECS access"}, nil
	case !okCode(r.code):
		return nil, fail(c, r)
	}
	detail := "identity " + id.IdentityType
	if n := identityName(c, id.Arn); n != "" {
		detail += " " + n
	}
	if id.AccountID != "" {
		detail += ", account ending " + last4(id.AccountID)
	}
	return &pluginpb.ValidateCredentialResponse{Ok: true, Detail: detail + ", the access key can read ECS regions"}, nil
}

func (s *service) ListRegions(ctx context.Context, in *pluginpb.ListCloudRegionsRequest) (*pluginpb.ListCloudRegionsResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	var body struct {
		Regions struct {
			Region []struct {
				RegionID string `json:"RegionId"`
			} `json:"Region"`
		} `json:"Regions"`
	}
	if err := s.cl.get(ctx, c, c.home(), "DescribeRegions", nil, &body); err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for _, r := range body.Regions.Region {
		live[r.RegionID] = true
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
	ImageID      string `json:"ImageId"`
	CreationTime string `json:"CreationTime"`
	Size         int    `json:"Size"`
}

// systemImages returns the newest public image per curated Ubuntu LTS and Debian release, best first.
func (s *service) systemImages(ctx context.Context, c creds, region string) ([]*pluginpb.CloudImage, error) {
	newest := map[string]imageJSON{}
	for page := 1; page <= maxImagePages; page++ {
		q := url.Values{"ImageOwnerAlias": {"system"}, "OSType": {"linux"}, "Architecture": {"x86_64"}, "Status": {"Available"}, "PageSize": {pageSize}, "PageNumber": {strconv.Itoa(page)}}
		var body struct {
			Images struct {
				Image []imageJSON `json:"Image"`
			} `json:"Images"`
		}
		if err := s.cl.get(ctx, c, region, "DescribeImages", q, &body); err != nil {
			return nil, err
		}
		for _, im := range body.Images.Image {
			m := imagePattern.FindStringSubmatch(im.ImageID)
			if m == nil {
				continue
			}
			if cur, ok := newest[m[1]]; !ok || im.CreationTime > cur.CreationTime {
				newest[m[1]] = im
			}
		}
		if len(body.Images.Image) < 100 {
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
	ID        string  `json:"InstanceTypeId"`
	CPU       uint32  `json:"CpuCoreCount"`
	MemoryGiB float64 `json:"MemorySize"`
	GPU       int     `json:"GPUAmount"`
}

// instanceTypes follows NextToken, since one page does not hold every small type.
func (s *service) instanceTypes(ctx context.Context, c creds, region string, q url.Values) ([]typeJSON, error) {
	var all []typeJSON
	for range maxTypePages {
		var body struct {
			NextToken     string `json:"NextToken"`
			InstanceTypes struct {
				InstanceType []typeJSON `json:"InstanceType"`
			} `json:"InstanceTypes"`
		}
		if err := s.cl.get(ctx, c, region, "DescribeInstanceTypes", q, &body); err != nil {
			return nil, err
		}
		all = append(all, body.InstanceTypes.InstanceType...)
		if body.NextToken == "" {
			break
		}
		q.Set("NextToken", body.NextToken)
	}
	return all, nil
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
	q := url.Values{"CpuArchitecture": {"X86"}, "MinimumCpuCoreCount": {"1"}, "MaximumCpuCoreCount": {maxTypeCPU}, "MinimumMemorySize": {"1"}, "MaximumMemorySize": {maxTypeMemGiB}, "MaxResults": {pageSize}}
	all, err := s.instanceTypes(ctx, c, region, q)
	if err != nil {
		return nil, err
	}
	types := []typeJSON{}
	for _, t := range all {
		if t.ID != "" && t.CPU > 0 && t.MemoryGiB >= 1 && t.GPU == 0 {
			types = append(types, t)
		}
	}
	sort.Slice(types, func(i, j int) bool {
		a, b := types[i], types[j]
		if a.CPU != b.CPU {
			return a.CPU < b.CPU
		}
		if a.MemoryGiB != b.MemoryGiB {
			return a.MemoryGiB < b.MemoryGiB
		}
		return a.ID < b.ID
	})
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
	diskGiB, err := s.systemDiskGiB(ctx, c, region, imgs[0].Id)
	if err != nil {
		return nil, err
	}
	out := []*pluginpb.CloudSize{}
	unpriced := 0
	for _, t := range types {
		// A type with no system disk category the account can use is skipped, never priced with a guess.
		pl, ok, err := s.place(ctx, c, region, t.ID)
		if err != nil {
			return nil, err
		}
		if !ok {
			unpriced++
			continue
		}
		hourly, cur, err := s.price(ctx, c, region, t.ID, imgs[0].Id, pl.category, diskGiB)
		if err != nil {
			return nil, err
		}
		if hourly <= 0 {
			unpriced++
			continue
		}
		out = append(out, &pluginpb.CloudSize{
			Id: t.ID, Name: t.ID, Vcpu: t.CPU, MemoryMb: uint64(t.MemoryGiB * 1024), DiskGb: diskGiB,
			MonthlyPrice: monthlyPrice(hourly), Currency: cur,
		})
	}
	if unpriced > 0 {
		log.Printf("alibaba sizes: %d types skipped without a price in %s, %d offered", unpriced, region, len(out))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MonthlyPrice != out[j].MonthlyPrice {
			return out[i].MonthlyPrice < out[j].MonthlyPrice
		}
		return out[i].Id < out[j].Id
	})
	return &pluginpb.ListCloudSizesResponse{Sizes: out}, nil
}

// price asks DescribePrice for one pay as you go type. A type the region cannot price returns 0, which the caller skips,
// but an auth, permission or throttle failure aborts so the spend lock never sees a half priced list.
func (s *service) price(ctx context.Context, c creds, region, typ, image, category string, diskGiB uint64) (float64, string, error) {
	q := url.Values{
		"ResourceType": {"instance"}, "InstanceType": {typ}, "ImageId": {image}, "PriceUnit": {"Hour"}, "Period": {"1"},
		"SystemDisk.Category": {category}, "SystemDisk.Size": {strconv.FormatUint(diskGiB, 10)},
		"InternetChargeType": {"PayByTraffic"}, "InternetMaxBandwidthOut": {bandwidthOut},
	}
	r, err := s.cl.call(ctx, c, region, "DescribePrice", q, true)
	if err != nil {
		return 0, "", err
	}
	if !okCode(r.code) {
		ferr := fail(c, r)
		if code := status.Code(ferr); code == codes.InvalidArgument || code == codes.NotFound {
			return 0, "", nil
		}
		return 0, "", ferr
	}
	var body struct {
		PriceInfo struct {
			Price struct {
				Currency   string  `json:"Currency"`
				TradePrice float64 `json:"TradePrice"`
			} `json:"Price"`
		} `json:"PriceInfo"`
	}
	if err := decode(r, &body); err != nil {
		return 0, "", err
	}
	p := body.PriceInfo.Price
	if math.IsNaN(p.TradePrice) || math.IsInf(p.TradePrice, 0) || p.TradePrice <= 0 || !curPattern.MatchString(p.Currency) {
		return 0, "", nil
	}
	return p.TradePrice, p.Currency, nil
}

// monthlyPrice keeps the hourly rate as whole micros so the monthly figure is exact.
func monthlyPrice(hourly float64) float64 {
	return float64(int64(math.Round(hourly*1e6))*hoursPerMonth) / 1e6
}

type instJSON struct {
	ID       string `json:"InstanceId"`
	Name     string `json:"InstanceName"`
	Status   string `json:"Status"`
	PublicIP struct {
		IP []string `json:"IpAddress"`
	} `json:"PublicIpAddress"`
	Eip struct {
		IP string `json:"IpAddress"`
	} `json:"EipAddress"`
	Tags tagList `json:"Tags"`
}

func (v instJSON) ipv4() string {
	for _, ip := range append(append([]string{}, v.PublicIP.IP...), v.Eip.IP) {
		if ip != "" && !strings.Contains(ip, ":") {
			return ip
		}
	}
	return ""
}

func stateOf(st string) pluginpb.CloudServerState {
	switch st {
	case "Running":
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING
	case "Stopped", "Stopping":
		return pluginpb.CloudServerState_CLOUD_SERVER_STATE_ERROR
	}
	return pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING
}

func joinID(region, id string) string { return region + "/" + id }

func splitID(v string) (region, id string, ok bool) {
	region, id, found := strings.Cut(v, "/")
	return region, id, found && regionOK(region) == nil && instPattern.MatchString(id)
}

func describeInstances(ctx context.Context, cl *client, c creds, region string, q url.Values) ([]instJSON, error) {
	q.Set("PageSize", pageSize)
	var body struct {
		Instances struct {
			Instance []instJSON `json:"Instance"`
		} `json:"Instances"`
	}
	if err := cl.get(ctx, c, region, "DescribeInstances", q, &body); err != nil {
		return nil, err
	}
	return body.Instances.Instance, nil
}

func (s *service) findByTag(ctx context.Context, c creds, region, tag string) ([]instJSON, error) {
	return describeInstances(ctx, s.cl, c, region, url.Values{"Tag.1.Key": {provisionKey}, "Tag.1.Value": {tag}})
}

// clientToken makes RunInstances idempotent server side: one provision id always yields the same token.
func clientToken(region, provisionID string) string {
	h := sha256.Sum256([]byte(region + "/" + provisionID))
	return "lr-" + hex.EncodeToString(h[:])[:tokenHexLength]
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
	diskGiB, err := s.systemDiskGiB(ctx, c, region, image)
	if err != nil {
		return nil, err
	}
	pl, ok, err := s.place(ctx, c, region, in.GetSize())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, status.Error(codes.FailedPrecondition, "no system disk type is available for this size in this region")
	}
	net, err := s.ensureNetwork(ctx, c, region, pl.zone, in.GetAllowSshInbound(), in.GetTags())
	if err != nil {
		return nil, err
	}
	name := in.GetName()
	if name == "" {
		name = in.GetProvisionId()
	}
	q := url.Values{
		"ImageId": {image}, "InstanceType": {in.GetSize()}, "SecurityGroupId": {net.GroupID}, "VSwitchId": {net.VSwitchID}, "InstanceName": {pluginTrim(name, 128)},
		"InstanceChargeType": {"PostPaid"}, "InternetChargeType": {"PayByTraffic"}, "InternetMaxBandwidthOut": {bandwidthOut},
		"SystemDisk.Category": {pl.category}, "SystemDisk.Size": {strconv.FormatUint(diskGiB, 10)},
		"Amount": {"1"}, "ClientToken": {clientToken(region, in.GetProvisionId())},
	}
	if ud := in.GetUserData(); ud != "" {
		q.Set("UserData", base64.StdEncoding.EncodeToString([]byte(ud)))
	}
	tagParams(q, in.GetProvisionId(), in.GetTags())
	r, err := s.cl.call(ctx, c, region, "RunInstances", q, false)
	if err != nil {
		return nil, err
	}
	if !okCode(r.code) {
		return nil, fail(c, r)
	}
	var made struct {
		IDs struct {
			ID []string `json:"InstanceIdSet"`
		} `json:"InstanceIdSets"`
	}
	if err := decode(r, &made); err != nil {
		return nil, err
	}
	if len(made.IDs.ID) != 1 || !instPattern.MatchString(made.IDs.ID[0]) {
		return nil, status.Error(codes.Internal, "unexpected response from Alibaba Cloud")
	}
	// The public address is assigned after boot, so it is empty here and GetServer reports it.
	return &pluginpb.CreateCloudServerResponse{ServerId: joinID(region, made.IDs.ID[0])}, nil
}

func pluginTrim(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// tagParams puts the provision id first as a keyed tag, then the host tags as keys with empty values.
func tagParams(q url.Values, provisionID string, extra []string) {
	applyTags(q, provisionKey, provisionID, extra)
}

func applyTags(q url.Values, key, value string, extra []string) {
	q.Set("Tag.1.Key", key)
	q.Set("Tag.1.Value", value)
	n := 1
	for _, t := range extra {
		if n >= maxTags || t == "" || len(t) > 128 || strings.HasPrefix(t, "aliyun") || strings.HasPrefix(t, "acs:") || t == value || t == key {
			continue
		}
		n++
		q.Set("Tag."+strconv.Itoa(n)+".Key", t)
		q.Set("Tag."+strconv.Itoa(n)+".Value", "")
	}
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
	found, err := describeInstances(ctx, s.cl, c, region, url.Values{"InstanceIds": {`["` + id + `"]`}})
	if err != nil {
		return nil, err
	}
	for _, v := range found {
		if v.ID == id {
			return &pluginpb.GetCloudServerResponse{State: stateOf(v.Status), Ipv4: v.ipv4(), Detail: "state " + v.Status}, nil
		}
	}
	return &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}, nil
}

// DeleteServer force deletes the instance. Its system disk goes with it and no EIP or extra disk is ever created, so nothing keeps billing.
func (s *service) DeleteServer(ctx context.Context, in *pluginpb.DeleteCloudServerRequest) (*pluginpb.DeleteCloudServerResponse, error) {
	c, err := parseCreds(in.GetCredential())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if prefix, rg, rid, isRes := resourceID(in.GetServerId()); prefix != "" {
		if !isRes {
			return &pluginpb.DeleteCloudServerResponse{}, nil
		}
		if err := s.deleteLeftover(ctx, c, prefix, rg, rid); err != nil {
			return nil, err
		}
		return &pluginpb.DeleteCloudServerResponse{}, nil
	}
	region, id, ok := splitID(in.GetServerId())
	if !ok {
		return &pluginpb.DeleteCloudServerResponse{}, nil
	}
	present, err := s.verifyInstanceTag(ctx, c, region, id)
	if err != nil || !present {
		return &pluginpb.DeleteCloudServerResponse{}, err
	}
	r, err := s.cl.call(ctx, c, region, "DeleteInstance", url.Values{"InstanceId": {id}, "Force": {"true"}}, false)
	if err != nil {
		return nil, err
	}
	if !okCode(r.code) && !notFound(errOf(r).Code) {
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
	if in.GetTag() == leftoverTag {
		for _, rg := range regions {
			refs, err := s.leftovers(ctx, c, rg.id)
			if err != nil {
				return nil, err
			}
			out = append(out, refs...)
		}
		return &pluginpb.ListCloudServersByTagResponse{Servers: out}, nil
	}
	for _, rg := range regions {
		found, err := s.findByTag(ctx, c, rg.id, in.GetTag())
		if err != nil {
			return nil, err
		}
		for _, v := range found {
			out = append(out, &pluginpb.CloudServerRef{ServerId: joinID(rg.id, v.ID), Name: v.Name, Ipv4: v.ipv4(), State: stateOf(v.Status)})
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
	net := network{}
	if err := s.ensureVpc(ctx, c, region, nil, &net); err != nil {
		return nil, err
	}
	id, _, err := s.ensureGroup(ctx, c, region, pluginTrim(name, 128), in.GetAllowSshInbound(), net.VpcID, nil)
	if err != nil {
		return nil, err
	}
	return &pluginpb.EnsureCloudFirewallResponse{FirewallId: id}, nil
}

// ensureGroup finds or creates a security group inside the VPC, then adds each inbound allow rule. A rule that already exists is not an error.
func (s *service) ensureGroup(ctx context.Context, c creds, region, name string, ssh bool, vpcID string, tags []string) (string, bool, error) {
	find := func() (string, error) {
		var found struct {
			Groups flex[struct {
				ID   string `json:"SecurityGroupId"`
				Name string `json:"SecurityGroupName"`
			}] `json:"SecurityGroups"`
		}
		if err := s.cl.get(ctx, c, region, "DescribeSecurityGroups", url.Values{"SecurityGroupName": {name}, "VpcId": {vpcID}, "PageSize": {"50"}}, &found); err != nil {
			return "", err
		}
		for _, g := range found.Groups.Items {
			if g.Name == name && g.ID != "" {
				return g.ID, nil
			}
		}
		return "", nil
	}
	id, err := find()
	if err != nil {
		return "", false, err
	}
	created := false
	if id == "" {
		q := url.Values{"SecurityGroupName": {name}, "VpcId": {vpcID}, "Description": {"Managed by Levelrail"}, "ClientToken": {clientToken(region, "sg/"+vpcID+"/"+name)}}
		applyTags(q, managedTagKey, managedTagValue, tags)
		r, err := s.cl.call(ctx, c, region, "CreateSecurityGroup", q, false)
		if err != nil {
			return "", false, err
		}
		if !okCode(r.code) {
			// A concurrent create may have won: reuse it when it is now visible.
			if again, ferr := find(); ferr == nil && again != "" {
				return s.openPorts(ctx, c, region, again, ssh, false)
			}
			return "", false, fail(c, r)
		}
		var made struct {
			ID string `json:"SecurityGroupId"`
		}
		if err := decode(r, &made); err != nil {
			return "", false, err
		}
		if id = made.ID; id == "" {
			return "", false, status.Error(codes.Internal, "unexpected response from Alibaba Cloud")
		}
		created = true
	}
	return s.openPorts(ctx, c, region, id, ssh, created)
}

func (s *service) openPorts(ctx context.Context, c creds, region, id string, ssh, created bool) (string, bool, error) {
	ports := []string{"80/80", "443/443"}
	if ssh {
		ports = append([]string{"22/22"}, ports...)
	}
	for _, p := range ports {
		q := url.Values{
			"SecurityGroupId": {id}, "Permissions.1.IpProtocol": {"TCP"}, "Permissions.1.PortRange": {p},
			"Permissions.1.SourceCidrIp": {"0.0.0.0/0"}, "Permissions.1.Policy": {"accept"}, "Permissions.1.Priority": {"1"},
		}
		r, err := s.cl.call(ctx, c, region, "AuthorizeSecurityGroup", q, false)
		if err != nil {
			return "", false, err
		}
		if !okCode(r.code) && !strings.Contains(errOf(r).Code, "Duplicate") {
			return "", false, fail(c, r)
		}
	}
	return id, created, nil
}
