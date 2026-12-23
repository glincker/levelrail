package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/cloudcontract"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	goodID     = "AKIDgoodkey1234567890"
	goodSecret = "goodSECRETkeyAAAA1111bbbb"
	badID      = "AKIDbadkey0987654321"
	badSecret  = "badsecretZZZZ9999"
)

type fakeInst struct {
	id, region, name, state, token string
	tags                           map[string]string
	disks                          []string
}

type rec struct {
	service, action string
	p               map[string]any
	raw             string
}

// fakeAPI is an in process CVM and VPC API: it verifies the TC3 signature and keeps just enough state to prove request shapes.
type fakeAPI struct {
	mu       sync.Mutex
	insts    map[string]*fakeInst
	calls    []rec
	fail     map[string]int    // action -> remaining throttling answers
	override map[string]string // action -> raw 200 body
	denyPx   string            // action answering a permission error
	echoBad  bool              // RunInstances answers an error that echoes the credential
	hideTags bool              // DescribeInstances by tag finds nothing, to reach RunInstances twice
	groups   map[string]string
	rules    map[string]bool
	creates  int
	next     int
	disks    map[string]*fakeDisk
	eips     map[string]*fakeEIP
}

func newFake() *fakeAPI {
	return &fakeAPI{insts: map[string]*fakeInst{}, fail: map[string]int{}, override: map[string]string{}, groups: map[string]string{}, rules: map[string]bool{}}
}

func (f *fakeAPI) errOut(w http.ResponseWriter, code, msg string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"Response": map[string]any{"Error": map[string]string{"Code": code, "Message": msg}, "RequestId": "R1"}})
}

func ok(w http.ResponseWriter, v map[string]any) {
	v["RequestId"] = "R"
	_ = json.NewEncoder(w).Encode(map[string]any{"Response": v})
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	action := r.Header.Get("X-TC-Action")
	svc, _, _ := strings.Cut(r.Host, ".")
	var p map[string]any
	_ = json.Unmarshal(body, &p)
	f.calls = append(f.calls, rec{service: svc, action: action, p: p, raw: r.Method + " " + r.URL.String() + " " + fmt.Sprint(r.Header) + string(body)})
	auth := r.Header.Get("Authorization")
	ts, _ := strconv.ParseInt(r.Header.Get("X-TC-Timestamp"), 10, 64)
	id := strings.TrimPrefix(strings.SplitN(auth, "/", 2)[0], algorithm+" Credential=")
	switch {
	case id != goodID:
		f.errOut(w, "AuthFailure.SecretIdNotFound", "The SecretId "+id+" is not found.")
		return
	case r.Method != http.MethodPost || r.Header.Get("X-TC-Version") != versionFor(svc) || r.Header.Get("Content-Type") != contentType:
		f.errOut(w, "InvalidParameter", "bad envelope")
		return
	case auth != signTC3(creds{SecretID: goodID, SecretKey: goodSecret}, svc, r.Host, ts, body):
		f.errOut(w, "AuthFailure.SignatureFailure", "signature mismatch, key "+goodSecret)
		return
	case time.Since(time.Unix(ts, 0)) > 5*time.Minute || time.Until(time.Unix(ts, 0)) > 5*time.Minute:
		f.errOut(w, "AuthFailure.SignatureExpire", "timestamp expired")
		return
	}
	if f.fail[action] > 0 {
		f.fail[action]--
		f.errOut(w, "RequestLimitExceeded", "Request limit exceeded.")
		return
	}
	if f.denyPx == action {
		f.errOut(w, "UnauthorizedOperation", "not authorized")
		return
	}
	if raw, found := f.override[action]; found {
		_, _ = w.Write([]byte(raw))
		return
	}
	region := r.Header.Get("X-TC-Region")
	if f.probeAnswer(w, action, p) || f.serveStorage(w, action, p) {
		return
	}
	switch action {
	case "DescribeRegions":
		ok(w, map[string]any{"RegionSet": []map[string]string{
			{"Region": "ap-singapore", "RegionState": "AVAILABLE"}, {"Region": "ap-tokyo", "RegionState": "AVAILABLE"},
			{"Region": "ap-guangzhou", "RegionState": "AVAILABLE"}, {"Region": "ap-seoul", "RegionState": "UNAVAILABLE"},
		}})
	case "DescribeImages":
		img := func(id, name, ct string) map[string]string {
			return map[string]string{"ImageId": id, "ImageName": name, "CreatedTime": ct, "ImageState": "NORMAL"}
		}
		ok(w, map[string]any{"ImageSet": []map[string]string{
			img("img-ub24old", "Ubuntu Server 24.04 LTS 64bit", "2024-01-01 00:00:00"), img("img-ub24new", "Ubuntu Server 24.04 LTS 64bit", "2025-01-01 00:00:00"),
			img("img-deb12", "Debian 12.5 64bit", "2025-01-01 00:00:00"), img("img-win", "Windows Server 2022 64bit", "2025-01-01 00:00:00"),
			img("img-docker", "Ubuntu Server 22.04 LTS 64bit with Docker", "2025-01-01 00:00:00"),
		}})
	case "DescribeInstanceTypeConfigs":
		t := func(zone, id string, cpu int, mem float64, gpu int) map[string]any {
			return map[string]any{"Zone": zone, "InstanceType": id, "CPU": cpu, "Memory": mem, "GPU": gpu, "FPGA": 0}
		}
		ok(w, map[string]any{"InstanceTypeConfigSet": []map[string]any{
			t("ap-singapore-3", "S5.LARGE8", 2, 8, 0), t("ap-singapore-1", "S5.LARGE8", 2, 8, 0), t("ap-singapore-1", "SA2.SMALL1", 1, 1, 0),
			t("ap-singapore-1", "S5.NOPRICE", 2, 4, 0), t("ap-singapore-1", "S5.ZERO", 2, 4, 0), t("ap-singapore-1", "GN7.GPU", 4, 16, 1), t("ap-singapore-1", "S5.HUGE", 64, 256, 0),
		}})
	case "InquiryPriceRunInstances":
		prices := map[string]float64{"S5.LARGE8": 0.0965, "SA2.SMALL1": 0.0107, "S5.ZERO": 0}
		price, found := prices[p["InstanceType"].(string)]
		if !found {
			f.errOut(w, "InvalidParameterValue.InstanceTypeNotSupported", "no such type")
			return
		}
		ok(w, map[string]any{"Price": map[string]any{"InstancePrice": map[string]any{"UnitPrice": price, "ChargeUnit": "HOUR"}}})
	case "DescribeSecurityGroups":
		var gs []map[string]string
		name := p["Filters"].([]any)[0].(map[string]any)["Values"].([]any)[0].(string)
		if gid, found := f.groups[region+"/"+name]; found {
			gs = append(gs, map[string]string{"SecurityGroupId": gid, "SecurityGroupName": name})
		}
		ok(w, map[string]any{"SecurityGroupSet": gs})
	case "CreateSecurityGroup":
		gid := fmt.Sprintf("sg-%08d", len(f.groups)+1)
		f.groups[region+"/"+p["GroupName"].(string)] = gid
		ok(w, map[string]any{"SecurityGroup": map[string]string{"SecurityGroupId": gid}})
	case "CreateSecurityGroupPolicies":
		gid := p["SecurityGroupId"].(string)
		set := p["SecurityGroupPolicySet"].(map[string]any)
		if len(set) != 1 {
			f.errOut(w, "InvalidParameter.Coexist", "one direction per request")
			return
		}
		dir := "Ingress"
		if set[dir] == nil {
			dir = "Egress"
		}
		dup := false
		for _, x := range set[dir].([]any) {
			k := gid + "/" + dir + "/" + x.(map[string]any)["Port"].(string)
			dup = dup || f.rules[k]
			f.rules[k] = true
		}
		if dup {
			f.errOut(w, "InvalidParameterValue.Duplicate", "rule exists")
			return
		}
		ok(w, map[string]any{})
	case "RunInstances":
		f.runInstances(w, p, region)
	case "DescribeInstances":
		f.describe(w, p, region)
	case "TerminateInstances":
		ids := p["InstanceIds"].([]any)
		if f.insts[ids[0].(string)] == nil {
			f.errOut(w, "InvalidInstanceId.NotFound", "The instance does not exist.")
			return
		}
		f.detach(ids[0].(string))
		delete(f.insts, ids[0].(string))
		ok(w, map[string]any{})
	default:
		f.errOut(w, "InvalidAction", "no "+action)
	}
}

func (f *fakeAPI) runInstances(w http.ResponseWriter, p map[string]any, region string) {
	f.creates++
	if f.echoBad {
		f.errOut(w, "InvalidParameter", "bad value near "+goodSecret+" for "+goodID)
		return
	}
	for _, in := range f.insts {
		if in.token == p["ClientToken"] {
			ok(w, map[string]any{"InstanceIdSet": []string{in.id}})
			return
		}
	}
	f.next++
	in := &fakeInst{id: fmt.Sprintf("ins-fake%04d", f.next), region: region, name: p["InstanceName"].(string), state: "RUNNING", token: p["ClientToken"].(string), tags: map[string]string{}}
	for _, ts := range p["TagSpecification"].([]any) {
		for _, tg := range ts.(map[string]any)["Tags"].([]any) {
			m := tg.(map[string]any)
			in.tags[m["Key"].(string)] = m["Value"].(string)
		}
	}
	f.insts[in.id] = in
	ok(w, map[string]any{"InstanceIdSet": []string{in.id}})
}

func (f *fakeAPI) describe(w http.ResponseWriter, p map[string]any, region string) {
	ids, _ := p["InstanceIds"].([]any)
	var tagKey, tagVal string
	if fl, found := p["Filters"].([]any); found {
		m := fl[0].(map[string]any)
		tagKey, tagVal = strings.TrimPrefix(m["Name"].(string), "tag:"), m["Values"].([]any)[0].(string)
	}
	list := []map[string]any{}
	for _, in := range f.insts {
		if in.region != region || (len(ids) > 0 && ids[0] != in.id) {
			continue
		}
		if tagKey != "" {
			if v, found := in.tags[tagKey]; f.hideTags || !found || v != tagVal {
				continue
			}
		}
		data := []map[string]any{}
		for _, d := range in.disks {
			data = append(data, map[string]any{"DiskId": d})
		}
		list = append(list, map[string]any{"DataDisks": data, "InstanceId": in.id, "InstanceName": in.name, "InstanceState": in.state, "PublicIpAddresses": []string{"203.0.113.7"}})
	}
	ok(w, map[string]any{"InstanceSet": list})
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
	b, _ := json.Marshal(map[string]string{"secret_id": id, "secret_key": secret})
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

// The steps are written out again here from the documented algorithm: canonical request, string to sign, then the
// TC3 key chain over date, service and tc3_request. The guide masks its example key, so no published vector is checked.
func TestSignatureFollowsTheDocumentedSteps(t *testing.T) {
	c := creds{SecretID: "AKIDexample12345", SecretKey: "keyexample"}
	payload := []byte(`{"Limit": 1}`)
	canon := "POST\n/\n\ncontent-type:application/json; charset=utf-8\nhost:cvm.tencentcloudapi.com\n\ncontent-type;host\n" + sha256Hex(payload)
	toSign := "TC3-HMAC-SHA256\n1551113065\n2019-02-25/cvm/tc3_request\n" + sha256Hex([]byte(canon))
	k := hmacSHA256(hmacSHA256(hmacSHA256([]byte("TC3keyexample"), "2019-02-25"), "cvm"), "tc3_request")
	want := "TC3-HMAC-SHA256 Credential=AKIDexample12345/2019-02-25/cvm/tc3_request, SignedHeaders=content-type;host, Signature=" + hex.EncodeToString(hmacSHA256(k, toSign))
	if got := signTC3(c, "cvm", "cvm.tencentcloudapi.com", 1551113065, payload); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestSignatureIsDeterministicAndUsesOnlyTheKey(t *testing.T) {
	c := creds{SecretID: "AKIDexample12345", SecretKey: "keyexample"}
	a := signTC3(c, "cvm", "cvm.ap-singapore.tencentcloudapi.com", 1551113065, []byte("{}"))
	if a != signTC3(c, "cvm", "cvm.ap-singapore.tencentcloudapi.com", 1551113065, []byte("{}")) {
		t.Fatal("signature must be deterministic")
	}
	if !strings.HasPrefix(a, "TC3-HMAC-SHA256 Credential=AKIDexample12345/2019-02-25/cvm/tc3_request, SignedHeaders=content-type;host, Signature=") || strings.Contains(a, "keyexample") {
		t.Fatalf("header %s", a)
	}
	for _, other := range []string{
		signTC3(creds{SecretID: c.SecretID, SecretKey: "other"}, "cvm", "cvm.ap-singapore.tencentcloudapi.com", 1551113065, []byte("{}")),
		signTC3(c, "vpc", "cvm.ap-singapore.tencentcloudapi.com", 1551113065, []byte("{}")),
		signTC3(c, "cvm", "cvm.ap-singapore.tencentcloudapi.com", 1551113066, []byte("{}")),
		signTC3(c, "cvm", "cvm.ap-singapore.tencentcloudapi.com", 1551113065, []byte(`{"a":1}`)),
	} {
		if other == a {
			t.Fatal("signature must change with key, service, time and body")
		}
	}
}

func TestCreateRequestShape(t *testing.T) {
	f, c := setup(t)
	resp, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{
		Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", Name: "node-1", UserData: "#cloud-config\nx: 1",
		ProvisionId: "prov-1", Tags: []string{"levelrail"}, AllowSshInbound: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.GetServerId(), "ap-singapore/ins-") {
		t.Fatalf("resp %+v", resp)
	}
	run := f.actions("RunInstances")
	if len(run) != 1 {
		t.Fatalf("RunInstances calls: %d", len(run))
	}
	p := run[0].p
	ud, _ := base64.StdEncoding.DecodeString(p["UserData"].(string))
	net := p["InternetAccessible"].(map[string]any)
	tags := p["TagSpecification"].([]any)[0].(map[string]any)
	first := tags["Tags"].([]any)[0].(map[string]any)
	if p["InstanceChargeType"] != "POSTPAID_BY_HOUR" || p["InstanceType"] != "S5.LARGE8" || p["ImageId"] != "img-ub24new" ||
		p["Placement"].(map[string]any)["Zone"] != "ap-singapore-1" || p["ClientToken"] != clientToken("ap-singapore", "prov-1") ||
		net["InternetChargeType"] != "TRAFFIC_POSTPAID_BY_HOUR" || net["PublicIpAssigned"] != true || tags["ResourceType"] != "instance" ||
		first["Key"] != provisionKey || first["Value"] != "prov-1" || string(ud) != "#cloud-config\nx: 1" {
		t.Fatalf("params %v", p)
	}
	if _, has := p["EIP"]; has || len(p["SecurityGroupIds"].([]any)) != 1 {
		t.Fatalf("params %v", p)
	}
	pol := f.actions("CreateSecurityGroupPolicies")
	if len(pol) != 2 || len(pol[0].p["SecurityGroupPolicySet"].(map[string]any)["Ingress"].([]any)) != 3 || pol[0].service != "vpc" {
		t.Fatalf("policies %v", pol)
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
	req := &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "prov-x"}
	a, err := c.CreateServer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.CreateServer(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	run := f.actions("RunInstances")
	if a.GetServerId() != b.GetServerId() || len(f.insts) != 1 || len(run) != 2 || run[0].p["ClientToken"] != run[1].p["ClientToken"] {
		t.Fatalf("ids %s %s insts %d runs %d", a.GetServerId(), b.GetServerId(), len(f.insts), len(run))
	}
}

func TestDeleteReleasesAtOnceAndGoneIsSuccess(t *testing.T) {
	f, c := setup(t)
	made, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "p-del"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: made.GetServerId()}); err != nil {
			t.Fatalf("delete %d: %v", i, err)
		}
	}
	del := f.actions("TerminateInstances")
	if len(del) != 2 || del[0].p["ReleaseAddress"] != false || del[0].p["ReleasePrepaidDataDisks"] != false {
		t.Fatalf("delete calls %v", del)
	}
	g, err := c.GetServer(context.Background(), &pluginpb.GetCloudServerRequest{Credential: good(), ServerId: made.GetServerId()})
	if err != nil || g.GetState() != pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE {
		t.Fatalf("get after delete: %v %v", g, err)
	}
	if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: "not-an-id"}); err != nil || len(f.actions("TerminateInstances")) != 2 {
		t.Fatalf("a malformed id must succeed without a call: %v", err)
	}
	f.denyPx = "TerminateInstances"
	if _, err := c.DeleteServer(context.Background(), &pluginpb.DeleteCloudServerRequest{Credential: good(), ServerId: made.GetServerId()}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a permission failure must surface: %v", err)
	}
}

func TestTerminatingInstancesCountAsGone(t *testing.T) {
	f, c := setup(t)
	made, _ := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "p-term"})
	for _, in := range f.insts {
		in.state = "TERMINATING"
	}
	g, err := c.GetServer(context.Background(), &pluginpb.GetCloudServerRequest{Credential: good(), ServerId: made.GetServerId()})
	if err != nil || g.GetState() != pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE {
		t.Fatalf("get: %v %v", g, err)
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
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "p-echo"})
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
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "p-thr"})
	if status.Code(err) != codes.ResourceExhausted || len(f.actions("RunInstances")) != 1 {
		t.Fatalf("create must not retry: %v calls %d", err, len(f.actions("RunInstances")))
	}
}

func listSizes(c pluginpb.CloudProviderServiceClient) ([]*pluginpb.CloudSize, error) {
	z, err := c.ListSizes(context.Background(), &pluginpb.ListCloudSizesRequest{Credential: good(), Region: "ap-singapore"})
	return z.GetSizes(), err
}

func TestSizesAreHourlyPricedAndUnpricedAreSkipped(t *testing.T) {
	f, c := setup(t)
	sizes, err := listSizes(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(sizes) != 2 || sizes[0].GetId() != "SA2.SMALL1" || sizes[1].GetId() != "S5.LARGE8" {
		t.Fatalf("sizes %v", sizes)
	}
	if sizes[0].GetMonthlyPrice() != 7.811 || sizes[0].GetCurrency() != "USD" || sizes[1].GetMemoryMb() != 8192 || sizes[0].GetDiskGb() != sysDiskGB {
		t.Fatalf("size %v", sizes[0])
	}
	// The GPU and the 64 vCPU types are never priced.
	if p := f.actions("InquiryPriceRunInstances"); len(p) != 4 || p[0].p["InstanceChargeType"] != "POSTPAID_BY_HOUR" || p[0].p["ImageId"] == "" {
		t.Fatalf("price calls %d", len(p))
	}
	f.denyPx = "InquiryPriceRunInstances"
	if _, err := listSizes(c); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("a permission failure must abort, got %v", err)
	}
	f.denyPx = ""
	f.override["InquiryPriceRunInstances"] = `{"Response":{"Price":{"InstancePrice":{"UnitPrice":1.5,"ChargeUnit":"MONTH"}}}}`
	if sizes, err := listSizes(c); err != nil || len(sizes) != 0 {
		t.Fatalf("a non hourly price must be skipped: %v %v", sizes, err)
	}
}

func TestImagesAreCuratedNewestFirst(t *testing.T) {
	_, c := setup(t)
	r, err := c.ListImages(context.Background(), &pluginpb.ListCloudImagesRequest{Credential: good(), Region: "ap-singapore"})
	if err != nil || len(r.GetImages()) != 2 || r.GetImages()[0].GetId() != "img-ub24new" || r.GetImages()[1].GetName() != "Debian 12" {
		t.Fatalf("images %v %v", r.GetImages(), err)
	}
}

func TestRegionsAreIntersectedWithOffered(t *testing.T) {
	_, c := setup(t)
	r, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: good()})
	if err != nil || len(r.GetRegions()) != 2 || r.GetRegions()[0].GetId() != "ap-singapore" || r.GetRegions()[1].GetId() != "ap-tokyo" {
		t.Fatalf("regions %v %v", r.GetRegions(), err)
	}
	if _, err := c.ListImages(context.Background(), &pluginpb.ListCloudImagesRequest{Credential: good(), Region: "ap-guangzhou"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("a region outside the list must be refused: %v", err)
	}
}

func TestMalformedResponses(t *testing.T) {
	f, c := setup(t)
	f.override["DescribeInstanceTypeConfigs"] = "{not json"
	if _, err := listSizes(c); status.Code(err) != codes.Internal {
		t.Fatalf("malformed sizes: %v", err)
	}
	f.override["RunInstances"] = `{"Response":{"InstanceIdSet":[]}}`
	delete(f.override, "DescribeInstanceTypeConfigs")
	_, err := c.CreateServer(context.Background(), &pluginpb.CreateCloudServerRequest{Credential: good(), Region: "ap-singapore", Size: "S5.LARGE8", ProvisionId: "p-bad"})
	if status.Code(err) != codes.Internal {
		t.Fatalf("empty create answer: %v", err)
	}
	if _, err := c.ListRegions(context.Background(), &pluginpb.ListCloudRegionsRequest{Credential: []byte("{")}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("bad credential json: %v", err)
	}
}

func TestEnsureFirewallConvergesAndSkipsSSHByDefault(t *testing.T) {
	f, c := setup(t)
	req := &pluginpb.EnsureCloudFirewallRequest{Credential: good(), Region: "ap-singapore", Name: "fw"}
	a, err := c.EnsureFirewall(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if f.rules[a.GetFirewallId()+"/Ingress/22"] || !f.rules[a.GetFirewallId()+"/Ingress/443"] {
		t.Fatalf("rules %v", f.rules)
	}
	req.AllowSshInbound = true
	b, err := c.EnsureFirewall(context.Background(), req)
	if err != nil || a.GetFirewallId() != b.GetFirewallId() || len(f.actions("CreateSecurityGroup")) != 1 || !f.rules[a.GetFirewallId()+"/Ingress/22"] {
		t.Fatalf("ensure: %v %v %v", a, b, err)
	}
}

func TestManifestMatchesCode(t *testing.T) {
	raw, err := os.ReadFile("plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := string(raw)
	for _, want := range []string{"kind: cloud_provider", "version: " + pluginVersion, "https://console.tencentcloud.com/", "https://www.tencentcloud.com/document/product/213", "QcloudCVMFullAccess"} {
		if !strings.Contains(m, want) {
			t.Errorf("manifest lacks %q", want)
		}
	}
	for _, r := range regions {
		for _, svc := range []string{svcCVM, svcVPC, svcCBS} {
			if !strings.Contains(m, "  - "+hostFor(svc, r.id)+"\n") {
				t.Errorf("manifest lacks the %s host for %s", svc, r.id)
			}
		}
		if strings.Contains(r.id, "guangzhou") || strings.Contains(r.id, "shanghai") || strings.Contains(r.id, "beijing") {
			t.Errorf("mainland region %s must not be offered", r.id)
		}
	}
	if !strings.Contains(m, "  - "+hostFor(svcTAT, "")+"\n") || !strings.Contains(m, "  - "+hostFor(svcBilling, "")+"\n") || strings.Count(m, "tencentcloudapi.com\n") != len(regions)+4 || strings.Contains(m, "*") {
		t.Error("egress must list exactly the offered regions, no wildcard")
	}
	d, _ := (&service{}).DescribeProvider(context.Background(), nil)
	if d.GetId() != pluginName || d.GetContractVersion() != contractVersion {
		t.Errorf("describe %+v", d)
	}
}
