package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/cloudcontract"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	goodID     = "LTAIgoodkey1234"
	goodSecret = "goodSECRET-aaaa-bbbb"
	badID      = "BADKEYID1234"
	badSecret  = "badsecret-zzzz"
)

type fakeInst struct {
	id, region, name, status, token string
	tags                            map[string]string
	eip                             string
}

type rec struct {
	action string
	q      url.Values
	raw    string
	hdr    http.Header
}

type tmpKey struct{ secret, token string }

// fakeAPI is an in process ECS API: it verifies the V3 signature and keeps just enough state to prove request shapes.
type fakeAPI struct {
	mu       sync.Mutex
	insts    map[string]*fakeInst
	calls    []rec
	nonces   map[string]bool
	fail     map[string]int    // action -> remaining throttling answers
	override map[string]string // action -> raw 200 body
	denyPx   string            // action answering a permission error
	echoBad  bool              // RunInstances answers an error that echoes the credential
	hideTags bool              // DescribeInstances by tag finds nothing, to reach RunInstances twice
	groups   map[string]string
	rules    map[string]bool
	creates  int
	dryRuns  int
	next     int
	identity string            // IdentityType GetCallerIdentity answers, RAMUser by default
	dropSTS  bool              // STS calls break the connection
	tmp      map[string]tmpKey // issued temporary keys by id
	assumes  int
	net      fakeNet
	left     fakeLeft
}

func newFake() *fakeAPI {
	return &fakeAPI{insts: map[string]*fakeInst{}, nonces: map[string]bool{}, fail: map[string]int{}, override: map[string]string{}, groups: map[string]string{}, rules: map[string]bool{}, tmp: map[string]tmpKey{}, identity: "RAMUser"}
}

func (f *fakeAPI) errOut(w http.ResponseWriter, status int, code, msg string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"Code": code, "Message": msg, "RequestId": "R1"})
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	action := r.Header.Get("x-acs-action")
	q := r.URL.Query()
	f.calls = append(f.calls, rec{action: action, q: q, raw: r.Method + " " + r.URL.String() + " " + fmt.Sprint(r.Header), hdr: r.Header.Clone()})
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	auth := r.Header.Get("Authorization")
	id := strings.TrimPrefix(strings.SplitN(auth, ",", 2)[0], algorithm+" Credential=")
	nonce := r.Header.Get("x-acs-signature-nonce")
	sts := action == "GetCallerIdentity" || action == "AssumeRole"
	if sts && f.dropSTS {
		panic(http.ErrAbortHandler)
	}
	version, secret, token := apiVersion, goodSecret, r.Header.Get("x-acs-security-token")
	if sts {
		version = stsVersion
	}
	if isVpcAction(action) {
		version = vpcVersion
	}
	if action == "QueryAccountBalance" {
		version = bssVersion
	}
	tk, isTmp := f.tmp[id]
	if isTmp {
		secret = tk.secret
	}
	switch {
	case id != goodID && !isTmp:
		f.errOut(w, 404, "InvalidAccessKeyId.NotFound", "Specified access key "+id+" is not found.")
		return
	case isTmp && token != tk.token:
		f.errOut(w, 400, "InvalidSecurityToken.Malformed", "bad token "+token)
		return
	case !isTmp && token != "":
		f.errOut(w, 400, "InvalidSecurityToken.Malformed", "token without a temporary key")
		return
	case r.Method != http.MethodPost || r.Header.Get("x-acs-version") != version || r.Header.Get("x-acs-content-sha256") != emptySHA:
		f.errOut(w, 400, "MissingParameter", "bad envelope")
		return
	case auth != expectedAuth(r, id, secret):
		f.errOut(w, 400, "SignatureDoesNotMatch", "signature mismatch, secret "+secret)
		return
	case f.nonces[nonce]:
		f.errOut(w, 400, "SignatureNonceUsed", "nonce reused")
		return
	}
	f.nonces[nonce] = true
	if f.fail[action] > 0 {
		f.fail[action]--
		f.errOut(w, 400, "Throttling.User", "Request was denied due to user flow control.")
		return
	}
	if f.denyPx == action {
		f.errOut(w, 403, "Forbidden.RAM", "User not authorized to operate on the specified resource.")
		return
	}
	if q.Get("DryRun") == "true" {
		f.dryRuns++
		f.errOut(w, 400, "DryRunOperation", "Request validation has been passed with DryRun flag set.")
		return
	}
	if body, ok := f.override[action]; ok {
		_, _ = w.Write([]byte(body))
		return
	}
	region := q.Get("RegionId")
	switch action {
	case "GetCallerIdentity":
		out(map[string]string{"AccountId": "1234567890123456", "IdentityType": f.identity, "Arn": "acs:ram::1234567890123456:user/levelrail-bot", "RequestId": "R"})
	case "AssumeRole":
		if q.Get("DurationSeconds") != "900" || q.Get("RoleArn") == "" || q.Get("RoleSessionName") == "" {
			f.errOut(w, 400, "MissingParameter", "bad assume")
			return
		}
		f.assumes++
		tid := fmt.Sprintf("STS.tmpkey%04d", f.assumes)
		k := tmpKey{secret: fmt.Sprintf("tmpsecret/+%04d=", f.assumes), token: fmt.Sprintf("CAIStoken/+%04d==", f.assumes)}
		f.tmp[tid] = k
		out(map[string]any{"Credentials": map[string]string{"AccessKeyId": tid, "AccessKeySecret": k.secret, "SecurityToken": k.token, "Expiration": "2026-12-21T00:15:00Z"}})
	case "RunCommand":
		f.errOut(w, 404, "InvalidInstance.NotFound", "The specified instance does not exist.")
	case "DescribeRegions":
		out(map[string]any{"Regions": map[string]any{"Region": []map[string]string{{"RegionId": "ap-southeast-1"}, {"RegionId": "ap-northeast-1"}, {"RegionId": "cn-beijing"}}}})
	case "DescribeZones":
		out(map[string]any{"Zones": map[string]any{"Zone": []map[string]string{{"ZoneId": q.Get("RegionId") + "a"}, {"ZoneId": q.Get("RegionId") + "b"}}}})
	case "DescribeImages":
		img := func(id, ct string) map[string]any {
			return map[string]any{"ImageId": id, "CreationTime": ct, "Size": f.net.imageSize[id]}
		}
		all := []map[string]any{
			img("ubuntu_24_04_x64_20G_alibase_20240101.vhd", "2024-01-01T00:00:00Z"), img("ubuntu_24_04_x64_20G_alibase_20250101.vhd", "2025-01-01T00:00:00Z"),
			img("debian_12_9_x64_20G_alibase_20250101.vhd", "2025-01-01T00:00:00Z"), img("win2019_1809_x64_dtc_en-us_40G_alibase.vhd", "2025-01-01T00:00:00Z"),
			img("centos_7_9_x64_20G_alibase.vhd", "2025-01-01T00:00:00Z"),
		}
		list := []map[string]any{}
		for _, im := range all {
			if want := q.Get("ImageId"); want == "" || want == im["ImageId"] {
				list = append(list, im)
			}
		}
		out(map[string]any{"Images": map[string]any{"Image": list}})
	case "DescribeInstanceTypes":
		t := func(id string, cpu int, mem float64, gpu int) map[string]any {
			return map[string]any{"InstanceTypeId": id, "CpuCoreCount": cpu, "MemorySize": mem, "GPUAmount": gpu}
		}
		page, next := []map[string]any{t("ecs.g6.large", 2, 8, 0), t("ecs.gpu.large", 4, 16, 1)}, "p2"
		if q.Get("NextToken") == "p2" {
			page, next = []map[string]any{t("ecs.s6-c1m1.small", 1, 1, 0), t("ecs.nopriceerr.large", 2, 4, 0), t("ecs.zero.large", 2, 4, 0)}, ""
		}
		out(map[string]any{"NextToken": next, "InstanceTypes": map[string]any{"InstanceType": page}})
	case "DescribePrice":
		prices := map[string]float64{"ecs.g6.large": 0.0965, "ecs.s6-c1m1.small": 0.0107, "ecs.zero.large": 0}
		p, ok := prices[q.Get("InstanceType")]
		if !ok {
			f.errOut(w, 400, "InvalidInstanceType.NotFound", "no such type")
			return
		}
		if !f.net.priceOK(w, f, q, region) {
			return
		}
		out(map[string]any{"PriceInfo": map[string]any{"Price": map[string]any{"Currency": f.net.cur(), "TradePrice": p, "OriginalPrice": p}}})
	case "DescribeSecurityGroups":
		var gs []map[string]string
		if gid, ok := f.groups[region+"/"+q.Get("SecurityGroupName")]; ok && (q.Get("VpcId") == "" || f.net.groupVpc[gid] == q.Get("VpcId")) {
			gs = append(gs, map[string]string{"SecurityGroupId": gid, "SecurityGroupName": q.Get("SecurityGroupName")})
		}
		out(map[string]any{"SecurityGroups": map[string]any{"SecurityGroup": gs}})
	case "CreateSecurityGroup":
		if gid, seen := f.net.sgToken[q.Get("ClientToken")]; seen {
			out(map[string]string{"SecurityGroupId": gid})
			break
		}
		gid := fmt.Sprintf("sg-%d", len(f.groups)+1)
		f.groups[region+"/"+q.Get("SecurityGroupName")] = gid
		f.net.noteGroup(gid, q)
		out(map[string]string{"SecurityGroupId": gid})
	case "AuthorizeSecurityGroup":
		k := q.Get("SecurityGroupId") + "/" + q.Get("Permissions.1.PortRange")
		if f.rules[k] {
			f.errOut(w, 400, "InvalidPermission.Duplicate", "rule exists")
			return
		}
		f.rules[k] = true
		out(map[string]string{"RequestId": "R"})
	case "RunInstances":
		f.runInstances(w, q, region)
	case "QueryAccountBalance":
		out(map[string]any{"Success": true, "Data": map[string]string{"AvailableAmount": "1.00"}})
	case "DescribeInstances":
		f.describe(w, q, region)
	case "DeleteInstance":
		if q.Get("Force") != "true" || f.insts[q.Get("InstanceId")] == nil {
			f.errOut(w, 404, "InvalidInstanceId.NotFound", "The specified InstanceId does not exist.")
			return
		}
		f.left.detach(q.Get("InstanceId"))
		delete(f.insts, q.Get("InstanceId"))
		out(map[string]string{"RequestId": "R"})
	default:
		if !f.left.serve(w, f, action, q, region) && !f.net.serve(w, f, action, q, region) {
			f.errOut(w, 400, "InvalidAction.NotFound", "no "+action)
		}
	}
}

func (f *fakeAPI) runInstances(w http.ResponseWriter, q url.Values, region string) {
	f.creates++
	if !f.net.vswitchOK(q) {
		f.errOut(w, 400, "InvalidSecurityGroupId.NotFound", "no usable vSwitch and security group")
		return
	}
	if f.echoBad {
		f.errOut(w, 400, "InvalidParameter", "bad value near "+goodSecret+" for "+goodID)
		return
	}
	for _, in := range f.insts {
		if in.token == q.Get("ClientToken") {
			_ = json.NewEncoder(w).Encode(map[string]any{"InstanceIdSets": map[string]any{"InstanceIdSet": []string{in.id}}})
			return
		}
	}
	f.next++
	in := &fakeInst{id: fmt.Sprintf("i-fake%04d", f.next), region: region, name: q.Get("InstanceName"), status: "Running", token: q.Get("ClientToken"), tags: map[string]string{}}
	for i := 1; q.Get(fmt.Sprintf("Tag.%d.Key", i)) != ""; i++ {
		in.tags[q.Get(fmt.Sprintf("Tag.%d.Key", i))] = q.Get(fmt.Sprintf("Tag.%d.Value", i))
	}
	f.insts[in.id] = in
	_ = json.NewEncoder(w).Encode(map[string]any{"InstanceIdSets": map[string]any{"InstanceIdSet": []string{in.id}}})
}

func (f *fakeAPI) describe(w http.ResponseWriter, q url.Values, region string) {
	var ids []string
	if raw := q.Get("InstanceIds"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &ids)
	}
	list := []map[string]any{}
	for _, in := range f.insts {
		if in.region != region || (len(ids) > 0 && !contains(ids, in.id)) {
			continue
		}
		if k := q.Get("Tag.1.Key"); k != "" {
			if f.hideTags {
				continue
			}
			if v, ok := in.tags[k]; !ok || (q.Get("Tag.1.Value") != "" && v != q.Get("Tag.1.Value")) {
				continue
			}
		}
		tags := []map[string]string{}
		for k, v := range in.tags {
			tags = append(tags, map[string]string{"TagKey": k, "TagValue": v})
		}
		list = append(list, map[string]any{"InstanceId": in.id, "InstanceName": in.name, "Status": in.status, "Tags": map[string]any{"Tag": tags}, "PublicIpAddress": map[string]any{"IpAddress": []string{"203.0.113.7"}}, "EipAddress": map[string]any{"AllocationId": in.eip}})
	}
	sort.Slice(list, func(i, j int) bool { return list[i]["InstanceId"].(string) < list[j]["InstanceId"].(string) })
	total := len(list)
	if pn, ps := atoiOr(q.Get("PageNumber")), atoiOr(q.Get("PageSize")); pn > 0 && ps > 0 {
		lo := min((pn-1)*ps, total)
		list = list[lo:min(lo+ps, total)]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"TotalCount": total, "Instances": map[string]any{"Instance": list}})
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func (f *fakeAPI) actions(name string) []rec {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []rec
	for _, c := range f.calls {
		if c.action == name {
			out = append(out, c)
		}
	}
	return out
}

func credJSON(id, secret string) []byte {
	b, _ := json.Marshal(map[string]string{"access_key_id": id, "access_key_secret": secret})
	return b
}

func setup(t *testing.T) (*fakeAPI, pluginpb.CloudProviderServiceClient) {
	t.Helper()
	f := newFake()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	cl := newClient(hs.URL)
	cl.sleep = func(context.Context, time.Duration) error { return nil }
	return f, cloudcontract.Dial(t, &service{cl: cl})
}

func good() []byte { return credJSON(goodID, goodSecret) }

func TestContractKit(t *testing.T) {
	f, c := setup(t)
	cloudcontract.Run(t, cloudcontract.Target{
		Client: c, Credential: good(), BadCredential: credJSON(badID, badSecret),
		CreateCalls: func() int { f.mu.Lock(); defer f.mu.Unlock(); return f.creates },
	})
}

// The vector is the worked example in the official V3 signature guide.
func TestSignatureMatchesDocumentedVector(t *testing.T) {
	c := creds{AccessKeyID: "YourAccessKeyId", AccessKeySecret: "YourAccessKeySecret"}
	q := url.Values{"RegionId": {"cn-shanghai"}, "ImageId": {"win2019_1809_x64_dtc_zh-cn_40G_alibase_20230811.vhd"}}
	got := signV3(c, "ecs.cn-shanghai.aliyuncs.com", "RunInstances", canonicalQuery(q), "2023-10-26T10:22:32Z", "3156853299f313e23d1673dc12e1703d")
	want := "ACS3-HMAC-SHA256 Credential=YourAccessKeyId,SignedHeaders=host;x-acs-action;x-acs-content-sha256;x-acs-date;x-acs-signature-nonce;x-acs-version,Signature=06563a9e1b43f5dfe96b81484da74bceab24a1d853912eee15083a6f0f3283c0"
	if got != want {
		t.Fatalf("signature\n got %s\nwant %s", got, want)
	}
}

func TestCanonicalQueryIsSortedAndStrictlyEncoded(t *testing.T) {
	got := canonicalQuery(url.Values{"b": {"x y"}, "a": {"1*2~3/4"}, "Tag.1.Key": {"é"}})
	if want := "Tag.1.Key=%C3%A9&a=1%2A2~3%2F4&b=x%20y"; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestCreateRequestShape(t *testing.T) {
	f, c := setup(t)
	resp, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{
		Credential: good(), Region: "ap-southeast-1", Size: "ecs.g6.large", Name: "node-1", UserData: "#cloud-config\nx: 1",
		ProvisionId: "prov-1", Tags: []string{"levelrail"}, AllowSshInbound: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.GetServerId(), "ap-southeast-1/i-") {
		t.Fatalf("resp %+v", resp)
	}
	run := f.actions("RunInstances")
	if len(run) != 1 {
		t.Fatalf("RunInstances calls: %d", len(run))
	}
	q := run[0].q
	ud, _ := base64.StdEncoding.DecodeString(q.Get("UserData"))
	checks := map[string]string{
		"InstanceType": "ecs.g6.large", "ImageId": "ubuntu_24_04_x64_20G_alibase_20250101.vhd", "InstanceChargeType": "PostPaid",
		"InternetChargeType": "PayByTraffic", "Tag.1.Key": provisionKey, "Tag.1.Value": "prov-1",
		"Tag.2.Key": "levelrail", "ClientToken": clientToken("ap-southeast-1", "prov-1"), "RegionId": "ap-southeast-1", "UserData": q.Get("UserData"),
	}
	for k, v := range checks {
		if q.Get(k) != v {
			t.Errorf("%s = %q want %q", k, q.Get(k), v)
		}
	}
	if string(ud) != "#cloud-config\nx: 1" || q.Get("SecurityGroupId") == "" || q.Get("EipAddress") != "" {
		t.Fatalf("query %v", q)
	}
	if n := len(f.actions("AuthorizeSecurityGroup")); n != 3 {
		t.Fatalf("authorize calls %d", n)
	}
	for _, call := range f.calls {
		if strings.Contains(call.raw, goodSecret) {
			t.Fatalf("the secret was sent in %s", call.action)
		}
	}
}

func TestClientTokenIsStablePerTagAndCreateIsIdempotent(t *testing.T) {
	again := clientToken("r", "a")
	if clientToken("r", "a") != again || again == clientToken("r", "b") || len(again) > 64 {
		t.Fatal("token must be stable, distinct per tag and at most 64 characters")
	}
	f, c := setup(t)
	f.hideTags = true // the lookup misses, so only the ClientToken can stop a duplicate
	req := &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-southeast-1", Size: "ecs.g6.large", ProvisionId: "prov-x"}
	a, err := c.CreateServer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.CreateServer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	run := f.actions("RunInstances")
	if a.GetServerId() != b.GetServerId() || len(f.insts) != 1 || len(run) != 2 || run[0].q.Get("ClientToken") != run[1].q.Get("ClientToken") {
		t.Fatalf("ids %s %s insts %d runs %d", a.GetServerId(), b.GetServerId(), len(f.insts), len(run))
	}
}

func TestDeleteIsForcedAndGoneIsSuccess(t *testing.T) {
	f, c := setup(t)
	made, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-southeast-1", Size: "ecs.g6.large", ProvisionId: "p-del"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: made.GetServerId()}); err != nil {
			t.Fatalf("delete %d: %v", i, err)
		}
	}
	del := f.actions("DeleteInstance")
	if len(del) != 1 || del[0].q.Get("Force") != "true" {
		t.Fatalf("delete calls %v", del)
	}
	g, err := c.GetServer(context.Background(), &pluginpb.GetCloudServerRequest{Credential: good(), ServerId: made.GetServerId()})
	if err != nil || g.GetState() != pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE {
		t.Fatalf("get after delete: %v %v", g, err)
	}
	if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: "not-an-id"}); err != nil || len(f.actions("DeleteInstance")) != 1 {
		t.Fatalf("a malformed id must succeed without a call: %v", err)
	}
}

func TestAuthFailureIsTypedAndNeverEchoed(t *testing.T) {
	_, c := setup(t)
	_, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: credJSON(badID, badSecret)})
	if status.Code(err) != codes.Unauthenticated || strings.Contains(err.Error(), badID) || strings.Contains(err.Error(), badSecret) {
		t.Fatalf("bad id: %v", err)
	}
	_, err = c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: credJSON(goodID, "wrong-secret-9999")})
	if status.Code(err) != codes.Unauthenticated || strings.Contains(err.Error(), "wrong-secret-9999") || strings.Contains(err.Error(), goodSecret) {
		t.Fatalf("bad secret: %v", err)
	}
	v, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: credJSON(goodID, "wrong-secret-9999")})
	if err != nil || v.GetOk() {
		t.Fatalf("validate: %v %v", v, err)
	}
}

func TestUpstreamMessageIsRedacted(t *testing.T) {
	f, c := setup(t)
	f.echoBad = true
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-southeast-1", Size: "ecs.g6.large", ProvisionId: "p-echo"})
	if err == nil || strings.Contains(err.Error(), goodSecret) || strings.Contains(err.Error(), goodID) || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("err %v", err)
	}
}

func TestReadsBackOffOnThrottlingButCreateDoesNot(t *testing.T) {
	f, c := setup(t)
	f.fail["DescribeRegions"] = 2
	if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: good()}); err != nil || len(f.actions("DescribeRegions")) != 3 {
		t.Fatalf("read retry: %v calls %d", err, len(f.actions("DescribeRegions")))
	}
	f.fail["RunInstances"] = 1
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-southeast-1", Size: "ecs.g6.large", ProvisionId: "p-thr"})
	if status.Code(err) != codes.ResourceExhausted || len(f.actions("RunInstances")) != 1 {
		t.Fatalf("create must not retry: %v calls %d", err, len(f.actions("RunInstances")))
	}
}

func listSizes(c pluginpb.CloudProviderServiceClient) ([]*pluginpb.CloudSize, error) {
	z, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: good(), Region: "ap-southeast-1"})
	return z.GetSizes(), err
}

func TestSizesAreHourlyPricedAndUnpricedAreSkipped(t *testing.T) {
	f, c := setup(t)
	sizes, err := listSizes(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 2 || sizes[0].GetId() != "ecs.s6-c1m1.small" || sizes[1].GetId() != "ecs.g6.large" {
		t.Fatalf("sizes %v", sizes)
	}
	if sizes[0].GetMonthlyPrice() != 7.811 || sizes[0].GetCurrency() != "USD" || sizes[1].GetMemoryMb() != 8192 || sizes[0].GetDiskGb() != sysDiskGB {
		t.Fatalf("size %v", sizes[0])
	}
	if p := f.actions("DescribePrice"); len(p) != 4 || p[0].q.Get("PriceUnit") != "Hour" || p[0].q.Get("ImageId") == "" {
		t.Fatalf("price calls %d", len(p))
	}
	f.denyPx = "DescribePrice"
	if _, err := listSizes(c); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a permission failure must abort, got %v", err)
	}
}

func TestImagesAreCuratedNewestFirst(t *testing.T) {
	_, c := setup(t)
	r, err := c.ListImages(context.Background(), &pluginpb.ListCloudImagesRequest{Credential: good(), Region: "ap-southeast-1"})
	if err != nil || len(r.GetImages()) != 2 || r.GetImages()[0].GetId() != "ubuntu_24_04_x64_20G_alibase_20250101.vhd" || r.GetImages()[1].GetName() != "Debian 12" {
		t.Fatalf("images %v %v", r.GetImages(), err)
	}
}

func TestRegionsAreIntersectedWithOffered(t *testing.T) {
	_, c := setup(t)
	r, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: good()})
	if err != nil || len(r.GetRegions()) != 2 || r.GetRegions()[0].GetId() != "ap-southeast-1" {
		t.Fatalf("regions %v %v", r.GetRegions(), err)
	}
}

func TestMalformedResponses(t *testing.T) {
	f, c := setup(t)
	f.override["DescribeInstanceTypes"] = "{not json"
	if _, err := listSizes(c); status.Code(err) != codes.Internal {
		t.Fatalf("malformed sizes: %v", err)
	}
	f.override["RunInstances"] = `{"InstanceIdSets":{"InstanceIdSet":[]}}`
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-southeast-1", Size: "ecs.g6.large", ProvisionId: "p-bad"})
	if status.Code(err) != codes.Internal {
		t.Fatalf("empty create answer: %v", err)
	}
	if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: []byte("{")}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("bad credential json: %v", err)
	}
}

func TestEnsureFirewallConvergesAndSkipsSSHByDefault(t *testing.T) {
	f, c := setup(t)
	req := &pluginpb.EnsureCloudFirewallRequest{Credential: good(), Region: "ap-southeast-1", Name: "fw"}
	a, err := c.EnsureFirewall(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.AllowSshInbound = true
	b, err := c.EnsureFirewall(context.Background(), req)
	if err != nil || a.GetFirewallId() != b.GetFirewallId() || len(f.actions("CreateSecurityGroup")) != 1 {
		t.Fatalf("ensure: %v %v %v", a, b, err)
	}
	if !f.rules[a.GetFirewallId()+"/22/22"] || !f.rules[a.GetFirewallId()+"/443/443"] {
		t.Fatalf("rules %v", f.rules)
	}
}

func TestManifestMatchesCode(t *testing.T) {
	raw, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := string(raw)
	for _, want := range []string{"kind: cloud_provider", "version: " + pluginVersion, "https://home.console.alibabacloud.com/", "https://www.alibabacloud.com/help/en/ecs"} {
		if !strings.Contains(m, want) {
			t.Errorf("manifest lacks %q", want)
		}
	}
	for _, r := range regions {
		for _, pre := range []string{"ecs.", "vpc."} {
			if !strings.Contains(m, "  - "+pre+r.id+".aliyuncs.com\n") {
				t.Errorf("manifest lacks the %s host for %s", pre, r.id)
			}
		}
	}
	if !strings.Contains(m, "  - sts.aliyuncs.com\n") || !strings.Contains(m, "name: role_arn") {
		t.Error("manifest lacks the STS host or the role_arn field")
	}
	if !strings.Contains(m, "  - business.ap-southeast-1.aliyuncs.com\n") {
		t.Error("manifest lacks the billing host")
	}
	if strings.Count(m, "aliyuncs.com\n") != 2*len(regions)+2 || strings.Contains(m, "*") {
		t.Error("egress must list exactly the offered regions, no wildcard")
	}
	d, _ := (&service{}).DescribeProvider(context.Background(), nil)
	if d.GetId() != pluginName || d.GetContractVersion() != contractVersion {
		t.Errorf("describe %+v", d)
	}
}

const rootMsg = "This is a main account key. Create a RAM user with the ECS policy and use its AccessKey"

const roleARN = "acs:ram::1234567890123456:role/levelrail-ecs"

func roleJSON(arn string) []byte {
	b, _ := json.Marshal(map[string]string{"access_key_id": goodID, "access_key_secret": goodSecret, "role_arn": arn})
	return b
}

func TestRootKeyIsRefusedWithoutEcho(t *testing.T) {
	f, c := setup(t)
	f.identity = "Account"
	_, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: good()})
	if status.Code(err) != codes.PermissionDenied || status.Convert(err).Message() != rootMsg || strings.Contains(err.Error(), goodSecret) || strings.Contains(err.Error(), goodID) {
		t.Fatalf("root key: %v", err)
	}
	if len(f.actions("DescribeRegions")) != 0 {
		t.Fatal("a refused key must not reach ECS")
	}
}

func TestRAMUserAndAssumedRoleAreAcceptedWithSafeDetail(t *testing.T) {
	f, c := setup(t)
	for _, kind := range []string{"RAMUser", "AssumedRoleUser"} {
		f.identity = kind
		v, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: good()})
		if err != nil || !v.GetOk() || !strings.Contains(v.GetDetail(), kind) || !strings.Contains(v.GetDetail(), "3456") ||
			strings.Contains(v.GetDetail(), "1234567890123456") || strings.Contains(v.GetDetail(), goodSecret) || strings.Contains(v.GetDetail(), goodID) {
			t.Fatalf("%s: %v %v", kind, v, err)
		}
	}
	f.identity = "Mystery"
	if _, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: good()}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("unknown identity must be refused: %v", err)
	}
}

func TestIdentityTransportErrorFailsClosedAndRetryable(t *testing.T) {
	f, c := setup(t)
	f.dropSTS = true
	v, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: good()})
	if status.Code(err) != codes.Unavailable || v.GetOk() {
		t.Fatalf("want retryable Unavailable, got %v %v", v, err)
	}
}

func TestAssumeRoleShapeAndSecurityTokenOnEcsCalls(t *testing.T) {
	f, c := setup(t)
	if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: roleJSON(roleARN)}); err != nil {
		t.Fatal(err)
	}
	as := f.actions("AssumeRole")
	if len(as) != 1 || as[0].q.Get("RoleArn") != roleARN || as[0].q.Get("DurationSeconds") != "900" || as[0].q.Get("RoleSessionName") != "levelrail" ||
		as[0].hdr.Get("x-acs-version") != stsVersion || as[0].hdr.Get("x-acs-security-token") != "" || !strings.Contains(as[0].hdr.Get("Authorization"), "Credential="+goodID) {
		t.Fatalf("assume request %+v", as)
	}
	dr := f.actions("DescribeRegions")
	if len(dr) != 1 || dr[0].hdr.Get("x-acs-security-token") != "CAIStoken/+0001==" || !strings.Contains(dr[0].hdr.Get("Authorization"), "Credential=STS.tmpkey0001") ||
		!strings.Contains(dr[0].hdr.Get("Authorization"), "x-acs-security-token") {
		t.Fatalf("ecs call %+v", dr)
	}
}

func TestTemporaryKeyIsNotKeptAcrossCalls(t *testing.T) {
	f, c := setup(t)
	for range 2 {
		if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: roleJSON(roleARN)}); err != nil {
			t.Fatal(err)
		}
	}
	if f.assumes != 2 {
		t.Fatalf("each call must assume again, got %d", f.assumes)
	}
	// Several ECS calls in one RPC share one assumption.
	if _, err := c.EnsureFirewall(context.Background(), &pluginpb.EnsureCloudFirewallRequest{Credential: roleJSON(roleARN), Region: "ap-southeast-1", Name: "fw"}); err != nil {
		t.Fatal(err)
	}
	if f.assumes != 3 {
		t.Fatalf("one call must assume once, got %d", f.assumes)
	}
}

func TestTemporaryKeyIsRedactedInEveryEncoding(t *testing.T) {
	c := creds{AccessKeyID: goodID, AccessKeySecret: goodSecret, sess: &session{id: "STS.abc", secret: "tmp/+secret=", token: "tok/+en=="}} //nolint:gosec // fake test values
	for _, v := range []string{"STS.abc", "tmp/+secret=", "tok/+en=="} {
		for _, form := range []string{v, pctEncode(v), url.QueryEscape(v), base64.StdEncoding.EncodeToString([]byte(v)), base64.RawURLEncoding.EncodeToString([]byte(v))} {
			if got := pluginkit.Redact("echo "+form+" end", c.secrets()...); strings.Contains(got, form) {
				t.Errorf("%q survived: %s", form, got)
			}
		}
	}
	// An upstream error that echoes the temporary key must not reach the caller.
	msg, _ := json.Marshal(map[string]string{"Code": "InvalidParameter", "Message": "bad " + url.QueryEscape("tok/+en==") + " and tmp/+secret= for STS.abc"})
	err := fail(c, reply{code: 400, body: msg})
	for _, leak := range []string{"tok", "tmp/", "STS.abc", "%2B"} {
		if strings.Contains(err.Error(), leak) {
			t.Fatalf("%q leaked: %v", leak, err)
		}
	}
}

func TestBadRoleIsRejectedBeforeAnyCall(t *testing.T) {
	f, c := setup(t)
	for _, arn := range []string{"arn:aws:iam::1:role/x", "acs:ram::12:user/bob", "acs:ram::x:role/a", "acs:ram::1:role/a b"} {
		if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: roleJSON(arn)}); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("%q: %v", arn, err)
		}
		v, err := c.ValidateCredential(context.Background(), &pluginpb.ValidateCredentialRequest{Credential: roleJSON(arn)})
		if err != nil || v.GetOk() {
			t.Fatalf("%q validate: %v %v", arn, v, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("no call may be made: %d", len(f.calls))
	}
}
