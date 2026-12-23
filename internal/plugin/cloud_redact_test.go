package plugin

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
	"github.com/glincker/levelrail/internal/provision"
)

func splitVariants() []string {
	c := testCredential
	return []string{
		c[:6] + "\n" + c[6:],
		c[:6] + "\u200b" + c[6:],
		c[:6] + "\u00ad" + c[6:],
		c[:4] + "\x00" + c[4:10] + "\u2028" + c[10:],
	}
}

func TestCloudRedactsSplitSecretInEveryPluginString(t *testing.T) {
	for _, v := range splitVariants() {
		r := newCloudRig(t)
		ctx := context.Background()
		r.fc.failText = "denied " + v
		if _, err := r.prov.ListRegions(ctx); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("error text leaked for %q: %v", v, err)
		}
		r.fc.failText = ""
		r.fc.detail = "ok " + v
		_, detail, err := r.prov.ValidateCredential(ctx)
		if err != nil || strings.Contains(detail, "SECRET") || !strings.Contains(detail, "[redacted]") {
			t.Fatalf("detail leaked for %q: %q %v", v, detail, err)
		}
		r.fc.regions = []*pluginpb.CloudRegion{{Id: "fr-par", Name: v}}
		regs, err := r.prov.ListRegions(ctx)
		if err != nil || strings.Contains(regs[0].Name, "SECRET") {
			t.Fatalf("region name leaked for %q: %+v %v", v, regs, err)
		}
		r.fc.byTag = []*pluginpb.CloudServerRef{{ServerId: "a1", Name: v, State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING}}
		refs, err := r.prov.ListServersByTag(ctx, "prov-1")
		if err != nil || strings.Contains(refs[0].Name, "SECRET") {
			t.Fatalf("server name leaked for %q: %+v %v", v, refs, err)
		}
	}
}

func TestCloudRedactsEncodedForms(t *testing.T) {
	c := testCredential
	forms := []string{
		base64.StdEncoding.EncodeToString([]byte(c)), base64.URLEncoding.EncodeToString([]byte(c)),
		base64.RawURLEncoding.EncodeToString([]byte(c)), url.QueryEscape(c), hex.EncodeToString([]byte(c)),
		strings.ToUpper(hex.EncodeToString([]byte(c))),
	}
	r := newCloudRig(t)
	for _, f := range forms {
		r.fc.failText = "echo " + f
		_, err := r.prov.ListRegions(context.Background())
		if err == nil || strings.Contains(err.Error(), f) || !strings.Contains(err.Error(), "[redacted]") {
			t.Fatalf("form %q not redacted: %v", f, err)
		}
	}
}

func TestCloudRedactorJSONValuesAndShortSecrets(t *testing.T) {
	red := newCloudRedactor([]byte(`{"token":"abcd-1234-zz","region":"fr"}`), 200)
	if got := red.clean("a b\nc abcd-\n1234-zz fr"); strings.Contains(got, "abcd") || !strings.Contains(got, "fr") {
		t.Fatalf("got %q", got)
	}
	short := newCloudRedactor([]byte("xy"), 200)
	if got := short.clean("xy and hex 7879"); strings.Contains(got, "xy") || !strings.Contains(got, "7879") {
		t.Fatalf("short secret: exact match only, got %q", got)
	}
	if short.leaks("xy") {
		t.Fatal("ids are not rejected for secrets under the minimum")
	}
}

func TestCloudLeakedServerIDIsUnknownOutcome(t *testing.T) {
	r := newCloudRig(t)
	r.fc.create = &pluginpb.CreateCloudServerResponse{ServerId: strings.ReplaceAll(testCredential, "tok-", "tk")}
	r.fc.create.ServerId = testCredential
	_, _, err := r.prov.CreateServer(context.Background(), provision.CreateOpts{ProvisionID: "prov-1"})
	if !errors.Is(err, ErrCreateOutcomeUnknown) {
		t.Fatalf("err = %v", err)
	}
}

func TestCloudFlagOffStopsEnableStartAndCalls(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	rec, err := r.h.store.GetPlugin(ctx, "fakecloud")
	if err != nil {
		t.Fatal(err)
	}
	experimental.Set()
	if _, err := r.prov.ListRegions(ctx); !errors.Is(err, ErrCloudFlagOff) {
		t.Fatalf("call with flag off = %v", err)
	}
	if err := r.h.m.checkCloudStart(rec); !errors.Is(err, ErrCloudFlagOff) {
		t.Fatalf("start with flag off = %v", err)
	}
	r.h.m.Reconcile(ctx)
	if r.h.m.inst("fakecloud").connected() != nil {
		t.Fatal("running cloud plugin must stop at reconcile when the flag is off")
	}
	experimental.Set(experimental.Plugins)
	if _, err := r.h.m.Disable(ctx, "fakecloud", "admin"); err != nil {
		t.Fatal(err)
	}
	experimental.Set()
	var inv *InvalidError
	if _, err := r.h.m.Enable(ctx, "fakecloud", "admin"); !errors.As(err, &inv) {
		t.Fatalf("enable with flag off = %v", err)
	}
}

func TestCloudUpgradeCannotChangeKind(t *testing.T) {
	r := newCloudRig(t)
	man := []byte(strings.Replace(string(manifestV("2.0.0", testDigest2, "[read]", "[]", "")), "name: example", "name: fakecloud", 1))
	var inv *InvalidError
	if _, err := r.h.m.Upgrade(context.Background(), r.h.requestV2(man), "admin"); !errors.As(err, &inv) || !strings.Contains(err.Error(), "cannot be upgraded") {
		t.Fatalf("kind change = %v", err)
	}
	rec, err := r.h.store.GetPlugin(context.Background(), "fakecloud")
	if err != nil {
		t.Fatal(err)
	}
	rec.Kind = KindNotificationChannel
	if err := r.h.m.checkCloudStart(rec); err != nil {
		t.Fatalf("other kind is not gated here: %v", err)
	}
	rec.Kind = KindCloudProvider
	rec.Manifest = string(man)
	if err := r.h.m.checkCloudStart(rec); err == nil {
		t.Fatal("stored manifest of another kind must not start as a cloud provider")
	}
}

func TestCloudDeleteMustSeeServerGone(t *testing.T) {
	r := newCloudRig(t)
	ctx := context.Background()
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_RUNNING, Ipv4: "198.51.100.4"}
	if err := r.prov.DeleteServer(ctx, "srv-1"); !errors.Is(err, ErrDeleteNotConfirmed) {
		t.Fatalf("delete claiming success while running = %v", err)
	}
	r.fc.deleteErr = status.Error(codes.NotFound, "x")
	if err := r.prov.DeleteServer(ctx, "srv-1"); !errors.Is(err, ErrDeleteNotConfirmed) {
		t.Fatalf("not found while still running = %v", err)
	}
	r.fc.get = &pluginpb.GetCloudServerResponse{State: pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE}
	if err := r.prov.DeleteServer(ctx, "srv-1"); err != nil {
		t.Fatalf("confirmed gone = %v", err)
	}
}

func TestCloudCreateFailedPreconditionIsUnknown(t *testing.T) {
	r := newCloudRig(t)
	r.fc.createErr = status.Error(codes.FailedPrecondition, "half done")
	_, _, err := r.prov.CreateServer(context.Background(), provision.CreateOpts{ProvisionID: "prov-1"})
	if !errors.Is(err, ErrCreateOutcomeUnknown) {
		t.Fatalf("err = %v", err)
	}
}

func TestCloudOutcomeAuditRowHasNoSecret(t *testing.T) {
	r := newCloudRig(t)
	r.fc.createErr = status.Error(codes.Internal, "boom "+testCredential)
	_, _, _ = r.prov.CreateServer(context.Background(), provision.CreateOpts{ProvisionID: "prov-1"})
	var row *AuditEvent
	for i := range r.h.audit.events {
		if r.h.audit.events[i].Detail["phase"] == "result" {
			row = &r.h.audit.events[i]
		}
	}
	if row == nil || row.Detail["outcome"] != "error" || row.Detail["code"] != codes.Internal.String() || row.Detail["call"] != "create_server" {
		t.Fatalf("outcome row = %+v", row)
	}
	if strings.Contains(fmt.Sprintf("%+v", r.h.audit.events), "SECRET") {
		t.Fatal("secret in audit rows")
	}
}

func TestCloudCredentialErrorUnwrapHasNoSourceText(t *testing.T) {
	r := newCloudRig(t)
	r.src = func(context.Context, string) ([]byte, error) { return nil, errors.New("vault says " + testCredential) }
	_, err := r.prov.ListRegions(context.Background())
	for e := err; e != nil; e = errors.Unwrap(e) {
		if strings.Contains(e.Error(), testCredential) || strings.Contains(e.Error(), "vault") {
			t.Fatalf("source text in chain: %v", e)
		}
	}
}
