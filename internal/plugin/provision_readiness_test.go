package plugin

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

func TestReadinessDescribeAndPrepareIsIdempotent(t *testing.T) {
	r := newFakecloudRig(t)
	checks, err := r.prov.DescribeReadiness(r.ctx, "fc-east-1")
	if err != nil || len(checks) != 3 || checks[1].State != ReadinessMissing || checks[1].Fix != FixPrepare {
		t.Fatalf("checks = %+v, %v", checks, err)
	}
	first, err := r.prov.PrepareAccount(r.ctx, "fc-east-1", []string{"network"})
	if err != nil || len(first) != 1 || first[0].State != ReadinessOK || len(first[0].CreatedIDs) != 1 {
		t.Fatalf("first prepare = %+v, %v", first, err)
	}
	second, err := r.prov.PrepareAccount(r.ctx, "fc-east-1", []string{"network"})
	if err != nil || len(second[0].CreatedIDs) != 0 || r.svc.ResourcesMade() != 1 {
		t.Fatalf("second prepare = %+v, made %d, %v", second, r.svc.ResourcesMade(), err)
	}
}

func TestReadinessPrepareNeedsTheManifestDeclaration(t *testing.T) {
	r := newFakecloudRigWith(t, false, nil)
	if _, err := r.prov.PrepareAccount(r.ctx, "fc-east-1", []string{"network"}); !errors.Is(err, ErrPrepareNotDeclared) {
		t.Fatalf("err = %v", err)
	}
	if r.svc.PrepareCalls() != 0 {
		t.Fatal("an undeclared plugin must never receive PrepareAccount")
	}
}

func TestReadinessUnknownCheckIDIsRefused(t *testing.T) {
	r := newFakecloudRig(t)
	_, err := r.prov.PrepareAccount(r.ctx, "fc-east-1", []string{"no_such_check"})
	var ce *CloudCallError
	if !errors.As(err, &ce) || ce.Code != codes.InvalidArgument || r.svc.ResourcesMade() != 0 {
		t.Fatalf("err = %v", err)
	}
	if _, err := r.prov.PrepareAccount(r.ctx, "fc-east-1", []string{"Bad Id"}); err == nil {
		t.Fatal("a malformed id must be refused before the call")
	}
}

type oldPlugin struct {
	pluginpb.UnimplementedCloudProviderServiceServer
}

func TestReadinessOldPluginIsNotAnError(t *testing.T) {
	r := newFakecloudRigWith(t, true, oldPlugin{})
	if _, err := r.prov.DescribeReadiness(r.ctx, "fc-east-1"); !errors.Is(err, ErrReadinessUnsupported) {
		t.Fatalf("describe err = %v", err)
	}
	if _, err := r.prov.PrepareAccount(r.ctx, "fc-east-1", []string{"network"}); !errors.Is(err, ErrReadinessUnsupported) {
		t.Fatalf("prepare err = %v", err)
	}
}

func TestReadinessDetailNeverCarriesTheCredential(t *testing.T) {
	r := newFakecloudRig(t)
	r.cred = fakecloud.FaultLeakDetail
	checks, err := r.prov.DescribeReadiness(r.ctx, "fc-east-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		if strings.Contains(c.Detail, fakecloud.FaultLeakDetail) {
			t.Fatalf("detail leaked: %q", c.Detail)
		}
	}
}

func TestReadinessRedactsEightEncodings(t *testing.T) {
	cred := []byte("tok-ready-SECRET-9921")
	red := newCloudRedactor(cred, 4096)
	forms := encodedForms(string(cred))
	if len(forms) < 8 {
		t.Fatalf("only %d encodings", len(forms))
	}
	for _, f := range append(forms, string(cred)) {
		if got := red.cleanN("detail "+f+" end", maxReadinessDetail); strings.Contains(got, f) {
			t.Fatalf("encoding %q survived: %q", f, got)
		}
	}
}

func TestReadinessManualURLMustBeOnADeclaredHost(t *testing.T) {
	r := newFakecloudRig(t)
	r.svc = fakecloud.New(fakecloud.Config{})
	for _, bad := range []string{"http://console.fakecloud.example/x", "https://evil.example/x", "javascript:alert(1)"} {
		if checkHTTPSLink("manual_url", bad, []string{"fakecloud.example"}) == nil {
			t.Fatalf("%q should be refused", bad)
		}
	}
	if checkHTTPSLink("manual_url", "https://console.fakecloud.example/quota", []string{"fakecloud.example"}) != nil {
		t.Fatal("a declared host should pass")
	}
}
