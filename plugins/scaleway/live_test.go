//go:build live_scaleway

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const (
	liveMaxHourlyEUR = 0.05
	liveWallClock    = 10 * time.Minute
	liveCleanupCap   = 4 * time.Minute
	livePollEvery    = 5 * time.Second
	livePollCap      = 120 * time.Second
	liveGuardEnv     = "LEVELRAIL_LIVE_SCALEWAY"
)

// countingTransport counts server create calls so the test can prove exactly one was sent.
type countingTransport struct {
	next    http.RoundTripper
	creates atomic.Int32
}

func (t *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/servers") {
		t.creates.Add(1)
	}
	return t.next.RoundTrip(r)
}

type liveEnv struct {
	t     *testing.T
	svc   *service
	cred  []byte
	c     creds
	zone  string
	tag   string
	count *countingTransport
}

// scrub removes both credential values from any text before it reaches test output.
func (e *liveEnv) scrub(s string) string {
	for _, v := range []string{e.c.SecretKey, e.c.ProjectID} {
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
	out, err := e.svc.CreateServer(ctx, &pluginpb.CreateCloudServerRequest{
		Credential: e.cred, Region: e.zone, Size: size, Image: image, ProvisionId: e.tag, Name: e.tag,
	})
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
func (e *liveEnv) poll(ctx context.Context, done func() bool) bool {
	deadline := time.Now().Add(livePollCap)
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

// list reads one Instance API collection through the plugin client and returns its raw items.
func (e *liveEnv) list(ctx context.Context, path, key string) []map[string]any {
	e.t.Helper()
	r, err := e.svc.cl.call(ctx, e.c, "GET", instPath(e.zone, path), url.Values{"project": {e.c.ProjectID}, "per_page": {pageSize}}, nil, true)
	if err != nil {
		e.fatal("list "+key, err)
	}
	if !okCode(r.code) {
		e.fatal("list "+key, fail(e.c, r))
	}
	var body map[string][]map[string]any
	if err := json.Unmarshal(r.body, &body); err != nil {
		e.t.Fatalf("list %s: unexpected body", key)
	}
	return body[key]
}

func randHex(t *testing.T) string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("random: %v", err)
	}
	return hex.EncodeToString(b)
}

func TestLiveScaleway(t *testing.T) {
	if os.Getenv(liveGuardEnv) != "1" {
		t.Skip(liveGuardEnv + " is not 1")
	}
	key, project := os.Getenv("SCW_SECRET_KEY"), os.Getenv("SCW_DEFAULT_PROJECT_ID")
	if key == "" || project == "" {
		t.Skip("live credential env vars are not set")
	}
	raw, err := json.Marshal(map[string]string{"secret_key": key, "project_id": project})
	if err != nil {
		t.Fatal("could not build the credential")
	}
	c, err := parseCreds(raw)
	if err != nil {
		t.Fatal("credential env values are malformed")
	}
	cl := newClient(defaultBase)
	ct := &countingTransport{next: http.DefaultTransport}
	cl.httpc.Transport = ct
	e := &liveEnv{t: t, svc: &service{cl: cl}, cred: raw, c: c, tag: "levelrail-live-" + randHex(t), count: ct}

	ctx, cancel := context.WithTimeout(context.Background(), liveWallClock)
	defer cancel()

	// Registered before any create so a failed step or a panic still removes everything with the tag.
	t.Cleanup(func() {
		cctx, ccancel := context.WithTimeout(context.Background(), liveCleanupCap)
		defer ccancel()
		out, err := e.svc.ListServersByTag(cctx, &pluginpb.ListCloudServersByTagRequest{Credential: e.cred, Tag: e.tag})
		if err != nil {
			t.Errorf("cleanup list failed, check the project for tag %s: %s", e.tag, e.scrub(err.Error()))
			return
		}
		for _, s := range out.GetServers() {
			if err := e.del(cctx, s.GetServerId()); err != nil {
				t.Errorf("cleanup delete failed for %s: %s", s.GetServerId(), e.scrub(err.Error()))
			}
		}
		t.Logf("cleanup removed %d server(s) for the tag", len(out.GetServers()))
	})

	// 1) validate
	v, err := e.svc.ValidateCredential(ctx, &pluginpb.ValidateCredentialRequest{Credential: raw})
	if err != nil {
		e.fatal("validate", err)
	}
	if !v.GetOk() {
		t.Fatal("validate rejected the credential")
	}
	t.Log("validate ok")

	// 2) regions and cheapest x86 size under the ceiling
	rg, err := e.svc.ListRegions(ctx, &pluginpb.ListCloudRegionsRequest{Credential: raw})
	if err != nil {
		e.fatal("list regions", err)
	}
	e.zone = ""
	for _, r := range rg.GetRegions() {
		if r.GetId() == "fr-par-1" {
			e.zone = r.GetId()
		}
	}
	if e.zone == "" {
		t.Fatal("fr-par-1 is not listed")
	}
	sz, err := e.svc.ListSizes(ctx, &pluginpb.ListCloudSizesRequest{Credential: raw, Region: e.zone})
	if err != nil {
		e.fatal("list sizes", err)
	}
	if len(sz.GetSizes()) == 0 {
		t.Fatal("no x86 sizes listed")
	}
	cheap := sz.GetSizes()[0] // already sorted by price, x86 only
	hourly := cheap.GetMonthlyPrice() / hoursPerMonth
	if cheap.GetCurrency() != currency || hourly >= liveMaxHourlyEUR {
		t.Fatalf("cheapest size %s is %.5f %s per hour, over the %.2f EUR ceiling", cheap.GetId(), hourly, cheap.GetCurrency(), liveMaxHourlyEUR)
	}
	t.Logf("zone %s cheapest size %s at %.5f EUR per hour", e.zone, cheap.GetId(), hourly)

	img := ""
	li, err := e.svc.ListImages(ctx, &pluginpb.ListCloudImagesRequest{Credential: raw})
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

	// 3) tag starts empty
	if n := len(e.byTag(ctx)); n != 0 {
		t.Fatalf("tag %s already has %d server(s)", e.tag, n)
	}

	// 4) create once
	made := e.create(ctx, cheap.GetId(), img)
	if n := ct.creates.Load(); n != 1 {
		t.Fatalf("expected exactly one create call, saw %d", n)
	}
	if n := len(e.byTag(ctx)); n != 1 {
		t.Fatalf("expected one server for the tag after create, saw %d", n)
	}
	id := made.GetServerId()
	_, rawID, _ := splitID(id)
	srv, err := e.svc.fetch(ctx, c, e.zone, rawID)
	if err != nil || srv == nil {
		t.Fatal("could not read the new server")
	}
	var volIDs, ipIDs []string
	for _, vol := range srv.Volumes {
		volIDs = append(volIDs, vol.ID)
	}
	for _, ip := range srv.PublicIPs {
		ipIDs = append(ipIDs, ip.ID)
	}
	if srv.PublicIP != nil {
		ipIDs = append(ipIDs, srv.PublicIP.ID)
	}
	t.Logf("created server with %d volume(s) and %d ip(s)", len(volIDs), len(ipIDs))

	// 5) poll until running
	last := pluginpb.CloudServerState_CLOUD_SERVER_STATE_PENDING
	running := e.poll(ctx, func() bool {
		last = e.state(ctx, id)
		t.Logf("state %s", last)
		return last == pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING
	})
	if !running {
		t.Logf("not running within %s, last state %s, continuing since it exists", livePollCap, last)
	}

	// 6) same tag again must not create a second server
	e.create(ctx, cheap.GetId(), img)
	if n := len(e.byTag(ctx)); n != 1 {
		t.Fatalf("idempotency broken: %d server(s) for the tag", n)
	}
	if n := ct.creates.Load(); n != 1 {
		t.Fatalf("the repeat create sent a POST, create calls %d", n)
	}

	// 7) delete, wait until gone, delete again
	if err := e.del(ctx, id); err != nil {
		e.fatal("delete", err)
	}
	gone := e.poll(ctx, func() bool {
		return e.state(ctx, id) == pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE
	})
	if !gone {
		t.Fatalf("server still present after %s", livePollCap)
	}
	if err := e.del(ctx, id); err != nil {
		e.fatal("second delete", err)
	}

	// 8) nothing left that bills
	if n := len(e.byTag(ctx)); n != 0 {
		t.Fatalf("%d server(s) still carry the tag", n)
	}
	for _, s := range e.list(ctx, "/servers", "servers") {
		if tags, _ := s["tags"].([]any); containsTag(tags, e.tag) {
			t.Fatal("a project server still carries the test tag")
		}
	}
	vols := e.list(ctx, "/volumes", "volumes")
	for _, vol := range vols {
		if sv, ok := vol["server"].(map[string]any); ok && sv["id"] == rawID {
			t.Fatal("a volume is still attached to the deleted server")
		}
		if hasID(volIDs, vol["id"]) {
			t.Fatal("a volume of the test server survived terminate")
		}
	}
	ips := e.list(ctx, "/ips", "ips")
	for _, ip := range ips {
		if sv, ok := ip["server"].(map[string]any); ok && sv["id"] == rawID {
			t.Fatal("a reserved ip is still attached to the deleted server")
		}
		if hasID(ipIDs, ip["id"]) {
			t.Fatal("an ip of the test server survived delete")
		}
	}
	t.Logf("project in %s now has %d volume(s) and %d ip(s) in total, none from the test server", e.zone, len(vols), len(ips))
}

func containsTag(tags []any, tag string) bool {
	for _, v := range tags {
		if s, _ := v.(string); s == tag {
			return true
		}
	}
	return false
}

func hasID(ids []string, v any) bool {
	s, _ := v.(string)
	for _, id := range ids {
		if id != "" && id == s {
			return true
		}
	}
	return false
}
