//go:build live_alibaba

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	liveMaxHourlyUSD = 0.05
	liveMaxHourlyCNY = 0.35
	liveWallClock    = 10 * time.Minute
	liveCleanupCap   = 4 * time.Minute
	livePollEvery    = 5 * time.Second
	livePollCap      = 150 * time.Second
	liveGuardEnv     = "LEVELRAIL_LIVE_ALIBABA"
	liveDefaultReg   = "us-east-1"
)

type liveEnv struct {
	t    *testing.T
	svc  *service
	cred []byte
	c    creds
	reg  string
	tag  string
	net  network
}

// scrub removes both credential values from any text before it reaches test output.
func (e *liveEnv) scrub(s string) string {
	for _, v := range []string{e.c.AccessKeySecret, e.c.AccessKeyID} {
		if v != "" {
			s = strings.ReplaceAll(s, v, "[redacted]")
		}
	}
	return s
}

func (e *liveEnv) fatal(step string, err error) {
	e.t.Helper()
	e.t.Fatalf("%s failed: %s", step, e.scrub(err.Error()))
}

func (e *liveEnv) byTag(ctx context.Context) []*pluginpb.CloudServerRef {
	e.t.Helper()
	out, err := e.svc.ListServersByTag(ctx, &pluginpb.ListCloudServersByTagRequest{Credential: e.cred, Tag: e.tag})
	if err != nil {
		e.fatal("list by tag", err)
	}
	return out.GetServers()
}

func (e *liveEnv) create(ctx context.Context, size, image string) *pluginpb.CreateCloudServerResponse {
	e.t.Helper()
	out, err := e.svc.CreateServer(ctx, &pluginpb.CreateCloudServerRequest{Credential: e.cred, Region: e.reg, Size: size, Image: image, ProvisionId: e.tag, Name: e.tag})
	if err != nil {
		e.fatal("create", err)
	}
	return out
}

func (e *liveEnv) state(ctx context.Context, id string) pluginpb.CloudServerState {
	e.t.Helper()
	out, err := e.svc.GetServer(ctx, &pluginpb.GetCloudServerRequest{Credential: e.cred, ServerId: id})
	if err != nil {
		e.fatal("get server", err)
	}
	return out.GetState()
}

func (e *liveEnv) del(ctx context.Context, id string) error {
	_, err := e.svc.DeleteServer(ctx, &pluginpb.DeleteCloudServerRequest{Credential: e.cred, ServerId: id})
	return err
}

// poll waits until done returns true, or the cap passes. It reports whether done was reached.
func (e *liveEnv) poll(ctx context.Context, capDur time.Duration, done func() bool) bool {
	deadline := time.Now().Add(capDur)
	for {
		if done() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		if err := sleepCtx(ctx, livePollEvery); err != nil {
			return false
		}
	}
}

// count returns how many items an ECS list answer holds under the given wrapper keys.
func (e *liveEnv) count(ctx context.Context, action, wrap, item string, q url.Values) int {
	e.t.Helper()
	r, err := e.svc.cl.call(ctx, e.c, e.reg, action, q, true)
	if err != nil {
		e.fatal(action, err)
	}
	if !okCode(r.code) {
		e.fatal(action, fail(e.c, r))
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &body); err != nil {
		e.t.Fatalf("%s: unexpected body", action)
	}
	var inner map[string][]json.RawMessage
	if err := json.Unmarshal(body[wrap], &inner); err != nil {
		return 0
	}
	return len(inner[item])
}

// removeNetwork deletes only the network parts this test created, with retries while the cloud releases them.
func (e *liveEnv) removeNetwork(ctx context.Context) {
	steps := []struct {
		made   bool
		action string
		key    string
		id     string
		vpc    bool
	}{
		{e.net.CreatedGroup, "DeleteSecurityGroup", "SecurityGroupId", e.net.GroupID, false},
		{e.net.CreatedVSwitch, "DeleteVSwitch", "VSwitchId", e.net.VSwitchID, true},
		{e.net.CreatedVpc, "DeleteVpc", "VpcId", e.net.VpcID, true},
	}
	for _, st := range steps {
		if !st.made || st.id == "" {
			continue
		}
		ok := e.poll(ctx, liveCleanupCap/2, func() bool {
			q := url.Values{st.key: {st.id}}
			var r reply
			var err error
			if st.vpc {
				r, err = e.svc.cl.vpcCall(ctx, e.c, e.reg, st.action, q, false)
			} else {
				r, err = e.svc.cl.call(ctx, e.c, e.reg, st.action, q, false)
			}
			return err == nil && (okCode(r.code) || notFound(errOf(r).Code))
		})
		if !ok {
			e.t.Errorf("cleanup could not delete %s %s, remove it by hand", st.action, st.id)
		}
	}
}

func randHex(t *testing.T) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("random: %v", err)
	}
	return hex.EncodeToString(b)
}

func TestLiveAlibaba(t *testing.T) {
	if os.Getenv(liveGuardEnv) != "1" {
		t.Skip(liveGuardEnv + " is not 1")
	}
	id, secret := os.Getenv("ALIBABA_ACCESS_KEY_ID"), os.Getenv("ALIBABA_ACCESS_KEY_SECRET")
	if id == "" || secret == "" {
		t.Skip("live credential env vars are not set")
	}
	reg := os.Getenv("ALIBABA_DEFAULT_REGION")
	if reg == "" {
		reg = liveDefaultReg
	}
	raw, err := json.Marshal(map[string]string{"access_key_id": id, "access_key_secret": secret, "region_default": reg})
	if err != nil {
		t.Fatal("could not build the credential")
	}
	c, err := parseCreds(raw)
	if err != nil {
		t.Fatal("credential env values are malformed")
	}
	e := &liveEnv{t: t, svc: &service{cl: newClient(defaultBase)}, cred: raw, c: c, reg: reg, tag: "levelrail-live-" + randHex(t)}

	ctx, cancel := context.WithTimeout(context.Background(), liveWallClock)
	defer cancel()

	// Registered before any create so a failed step or a panic still removes the servers with the tag,
	// then only the network parts this test made.
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), liveCleanupCap)
		defer ccancel()
		out, err := e.svc.ListServersByTag(cctx, &pluginpb.ListCloudServersByTagRequest{Credential: e.cred, Tag: e.tag})
		if err != nil {
			t.Errorf("cleanup list failed, check the account for tag %s: %s", e.tag, e.scrub(err.Error()))
			return
		}
		for _, s := range out.GetServers() {
			if err := e.del(cctx, s.GetServerId()); err != nil {
				t.Errorf("cleanup delete failed for %s: %s", s.GetServerId(), e.scrub(err.Error()))
			}
		}
		for _, s := range out.GetServers() {
			sid := s.GetServerId()
			if !e.poll(cctx, livePollCap, func() bool { return e.state(cctx, sid) == pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE }) {
				t.Errorf("cleanup: %s is still present", sid)
			}
		}
		e.removeNetwork(cctx)
		t.Logf("cleanup removed %d server(s) for the tag", len(out.GetServers()))
	})

	// 1) validate: log only the identity type and a masked account suffix.
	v, err := e.svc.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: raw})
	if err != nil {
		e.fatal("validate", err)
	}
	if !v.GetOk() {
		t.Fatal("validate rejected the credential")
	}
	if !strings.Contains(v.GetDetail(), "RAMUser") && !strings.Contains(v.GetDetail(), "AssumedRoleUser") {
		t.Fatal("the key is not a RAM user")
	}
	t.Log("validate ok: " + e.scrub(v.GetDetail()))

	// 2) regions, then the cheapest priced x86 size under the ceiling.
	rg, err := e.svc.ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: raw})
	if err != nil {
		e.fatal("list regions", err)
	}
	listed := false
	for _, r := range rg.GetRegions() {
		listed = listed || r.GetId() == e.reg
	}
	if !listed {
		t.Fatalf("region %s is not listed", e.reg)
	}
	sz, err := e.svc.ListSizes(ctx, &pluginpb.ListCloudSizesRequest{Credential: raw, Region: e.reg})
	if err != nil {
		e.fatal("list sizes", err)
	}
	if len(sz.GetSizes()) == 0 {
		t.Fatal("no priced x86 sizes listed")
	}
	cheap := sz.GetSizes()[0] // sorted by price
	hourly := cheap.GetMonthlyPrice() / hoursPerMonth
	ceiling := liveMaxHourlyUSD
	if cheap.GetCurrency() == "CNY" {
		ceiling = liveMaxHourlyCNY
	} else if cheap.GetCurrency() != "USD" {
		t.Fatalf("currency %s is not USD or CNY", cheap.GetCurrency())
	}
	if hourly >= ceiling {
		t.Fatalf("cheapest size %s is %.5f %s per hour, over the %.2f ceiling", cheap.GetId(), hourly, cheap.GetCurrency(), ceiling)
	}
	t.Logf("region %s cheapest size %s at %.5f %s per hour", e.reg, cheap.GetId(), hourly, cheap.GetCurrency())

	img := ""
	li, err := e.svc.ListImages(ctx, &pluginpb.ListCloudImagesRequest{Credential: raw, Region: e.reg})
	if err != nil {
		e.fatal("list images", err)
	}
	for _, i := range li.GetImages() {
		if strings.Contains(i.GetName(), "Ubuntu") && strings.Contains(i.GetName(), "LTS") {
			img = i.GetId()
			break
		}
	}
	if img == "" {
		t.Fatal("no Ubuntu LTS image listed")
	}
	if n := len(e.byTag(ctx)); n != 0 {
		t.Fatalf("tag %s already has %d server(s)", e.tag, n)
	}

	// 3) ensure the network and say whether it was made or reused.
	pl, ok, err := e.svc.place(ctx, c, e.reg, cheap.GetId())
	if err != nil || !ok {
		t.Fatal("no zone and system disk category for the cheapest size")
	}
	e.net, err = e.svc.ensureNetwork(ctx, c, e.reg, pl.zone, false, nil)
	if err != nil {
		e.fatal("ensure network", err)
	}
	t.Logf("zone %s disk %s network: vpc created=%t vswitch created=%t group created=%t", pl.zone, pl.category, e.net.CreatedVpc, e.net.CreatedVSwitch, e.net.CreatedGroup)

	// 4) create once, then wait for Running.
	made := e.create(ctx, cheap.GetId(), img)
	if n := len(e.byTag(ctx)); n != 1 {
		t.Fatalf("expected one server for the tag after create, saw %d", n)
	}
	sid := made.GetServerId()
	_, rawID, _ := splitID(sid)
	last := pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING
	running := e.poll(ctx, livePollCap, func() bool {
		last = e.state(ctx, sid)
		t.Logf("state %s", last)
		return last == pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING
	})
	if !running {
		t.Logf("not running within %s, last state %s, continuing since it exists", livePollCap, last)
	}
	t.Logf("disks on the server: %d", e.count(ctx, "DescribeDisks", "Disks", "Disk", url.Values{"InstanceId": {rawID}}))

	// 5) the same tag again must not make a second server.
	e.create(ctx, cheap.GetId(), img)
	if n := len(e.byTag(ctx)); n != 1 {
		t.Fatalf("idempotency broken: %d server(s) for the tag", n)
	}

	// 6) delete, wait until gone, delete again.
	if err := e.del(ctx, sid); err != nil {
		e.fatal("delete", err)
	}
	if !e.poll(ctx, livePollCap, func() bool { return e.state(ctx, sid) == pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE }) {
		t.Fatalf("server still present after %s", livePollCap)
	}
	if err := e.del(ctx, sid); err != nil {
		e.fatal("second delete", err)
	}

	// 7) nothing is left that bills: no server, no disk or address of the test server, and the network parts this test made go.
	if n := len(e.byTag(ctx)); n != 0 {
		t.Fatalf("%d server(s) still carry the tag", n)
	}
	disks := e.count(ctx, "DescribeDisks", "Disks", "Disk", url.Values{"InstanceId": {rawID}})
	eips := e.count(ctx, "DescribeEipAddresses", "EipAddresses", "EipAddress", url.Values{"AssociatedInstanceId": {rawID}})
	t.Logf("after delete: %d disk(s) and %d EIP(s) attached to the test server", disks, eips)
	if disks != 0 || eips != 0 {
		t.Fatal("a disk or an EIP of the test server survived the delete")
	}
	e.removeNetwork(ctx)
	if e.net.CreatedVpc {
		if v, err := e.svc.findVpc(ctx, c, e.reg); err != nil || v.ID == e.net.VpcID {
			t.Fatalf("the VPC this test made is still there (%v)", err)
		}
	}
	t.Log("network parts made by this test are gone")
	e.net = network{}
}
