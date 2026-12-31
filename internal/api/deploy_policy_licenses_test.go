package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

type sbomStub struct {
	SupplyChainService
	data []byte
	err  error
}

func (s sbomStub) OpenSBOM(context.Context, string, string) ([]byte, supplychain.Record, error) {
	return s.data, supplychain.Record{}, s.err
}

// sbomByAttempt holds a package list for some deploys only.
type sbomByAttempt struct {
	SupplyChainService
	lists map[string][]byte
}

func (s sbomByAttempt) OpenSBOM(_ context.Context, _, attemptID string) ([]byte, supplychain.Record, error) {
	if data, ok := s.lists[attemptID]; ok {
		return data, supplychain.Record{}, nil
	}
	return nil, supplychain.Record{}, supplychain.ErrNoSBOM
}

type attemptList struct {
	DeployAttemptStore
	list []store.DeployAttempt
}

func (a attemptList) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return a.list, nil
}

func TestLicenseStateMatchesImageContent(t *testing.T) {
	rt, _, _ := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	oldDigest, newDigest := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	rt.supplyChain = sbomByAttempt{lists: map[string][]byte{
		"old": []byte(`{"spdxVersion":"SPDX-2.3","packages":[{"name":"zlib","licenseConcluded":"Zlib"}]}`)}}
	oldRun := store.DeployAttempt{ID: "old", Image: "nginx:2", ImageDigest: oldDigest}
	newRun := store.DeployAttempt{ID: "new", Image: "nginx:2", ImageDigest: newDigest}
	set := policy.Set{policy.RuleRefusedLicenses: {Mode: policy.ModeEnforce, Values: []string{"GPL-3.0"}}}
	for name, tc := range map[string]struct {
		image    string
		attempts []store.DeployAttempt
		missing  bool
	}{
		"tag not moved":                {"nginx:2", []store.DeployAttempt{oldRun}, false},
		"tag moved to unlisted image":  {"nginx:2", []store.DeployAttempt{newRun, oldRun}, true},
		"pinned to the listed digest":  {"nginx:2@" + oldDigest, []store.DeployAttempt{newRun, oldRun}, false},
		"pinned to an unlisted digest": {"nginx:2@" + newDigest, []store.DeployAttempt{newRun, oldRun}, true},
		"never deployed":               {"nginx:3", []store.DeployAttempt{oldRun}, true},
	} {
		rt.deployAttempts = attemptList{list: tc.attempts}
		st := rt.licenseState(t.Context(), set, store.DesiredService{Name: "web", Image: tc.image})
		if st == nil || st.Missing != tc.missing || (len(st.Packages) == 0) != tc.missing {
			t.Errorf("%s: state = %+v, want missing %v", name, st, tc.missing)
		}
	}
	if st := rt.licenseState(t.Context(), policy.Set{}, store.DesiredService{Name: "web", Image: "nginx:2"}); st != nil {
		t.Errorf("rule off: state = %+v, want nil", st)
	}
	// A rebuilt local tag names the content it holds now, not what the tag held before.
	rt.deployAttempts = attemptList{list: []store.DeployAttempt{{ID: "old", Image: "web:dev", ImageDigest: oldDigest}}}
	for id, missing := range map[string]bool{oldDigest: false, newDigest: true} {
		st := rt.licenseState(t.Context(), set, store.DesiredService{Name: "web", Image: "web:dev", ImageID: id, ImageIDRef: "web:dev"})
		if st == nil || st.Missing != missing {
			t.Errorf("local image %s: state = %+v, want missing %v", id, st, missing)
		}
	}
}

const (
	cleanSBOM   = `{"spdxVersion":"SPDX-2.3","packages":[{"name":"zlib","licenseConcluded":"Zlib"}]}`
	refusedSBOM = `{"spdxVersion":"SPDX-2.3","packages":[{"name":"readline","licenseConcluded":"GPL-3.0-only"}]}`
)

// The registry answers newDigest for every tag. "tagged" is the last deploy of nginx:2, "content" the
// deploy of the same new content under another tag.
func newMovedTagRouter(t *testing.T, tagged, content string) (*Router, *store.DB, *http.Cookie, string) {
	t.Helper()
	oldDigest, newDigest := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: newDigest})
	seedTarget(t, db, store.DeployAttempt{ID: "tagged", Image: "nginx:2", ImageDigest: oldDigest})
	seedTarget(t, db, store.DeployAttempt{ID: "content", Image: "nginx:9", ImageDigest: newDigest})
	rt.supplyChain = sbomByAttempt{lists: map[string][]byte{"tagged": []byte(tagged), "content": []byte(content)}}
	if err := db.SetDeployPolicy(t.Context(), policy.ScopeOrg, policy.OrgScopeID, enforceRule(policy.RuleRefusedLicenses, "GPL-3.0"), "test"); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie, newDigest
}

func TestImageDeployJudgesLicensesOfResolvedContent(t *testing.T) {
	for name, tc := range map[string]struct {
		content  string
		image    string
		rollback bool
		refused  bool
	}{
		"tag moved to refused content": {refusedSBOM, "nginx:2", false, true},
		"refused content, new tag":     {refusedSBOM, "nginx:3", false, true},
		"clean content":                {cleanSBOM, "nginx:2", false, false},
		"rollback to a known release":  {refusedSBOM, "nginx:2", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, _, digest := newMovedTagRouter(t, cleanSBOM, tc.content)
			existing, err := db.GetDesiredService(t.Context(), "web")
			if err != nil {
				t.Fatal(err)
			}
			trigger := rt.imageTrigger(t.Context(), *existing, false, "")
			trigger.Rollback = tc.rollback
			_, err = trigger.Deploy(t.Context(), *existing, tc.image)
			if _, refused := resolvedPolicyRefusal(err); refused != tc.refused || (err != nil) != tc.refused {
				t.Fatalf("Deploy() error = %v, want refused %v", err, tc.refused)
			}
			saved, err := db.GetDesiredService(t.Context(), "web")
			if err != nil {
				t.Fatal(err)
			}
			want := tc.image + "@" + digest
			if tc.refused {
				want = "nginx:1"
			}
			if saved.Image != want {
				t.Errorf("image = %q, want %q", saved.Image, want)
			}
		})
	}
}

func TestAPIDeployRefusedAfterTagMoved(t *testing.T) {
	rt, db, cookie, _ := newMovedTagRouter(t, cleanSBOM, refusedSBOM)
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`))
	if rec.Code < http.StatusBadRequest {
		t.Errorf("deploy = %d %s, want a refusal", rec.Code, rec.Body)
	}
	if saved, err := db.GetDesiredService(t.Context(), "web"); err != nil || saved.Image != "nginx:1" {
		t.Errorf("saved = %+v, %v, want nginx:1 kept", saved, err)
	}
}

func TestDeployPolicyRefusedLicenses(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{digest: "sha256:abc"})
	deploy := func() (int, policyViolationBody) {
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"nginx:2"}`))
		var body policyViolationBody
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	// An earlier deploy of the image is what carries its package list.
	if code, body := deploy(); code >= http.StatusBadRequest {
		t.Fatalf("first deploy = %d %+v", code, body)
	}
	if put := serve(rt, authedRequest(t, cookie, http.MethodPut, "/api/v1/deploy-policies/org/org",
		`{"rules":{"refused_licenses":{"mode":"enforce","values":["GPL-3.0"]}}}`)); put.Code != http.StatusOK {
		t.Fatalf("put = %d %s", put.Code, put.Body)
	}
	sbom := []byte(`{"spdxVersion":"SPDX-2.3","packages":[{"name":"readline","versionInfo":"8.2","licenseConcluded":"GPL-3.0-only"}]}`)
	for name, tc := range map[string]struct {
		stub sbomStub
		want string
	}{
		"refused":    {sbomStub{data: sbom}, policy.CodeLicenseRefused},
		"unreadable": {sbomStub{err: errors.New("disk")}, policy.CodeLicenseListUnreadable},
	} {
		rt.supplyChain = tc.stub
		code, body := deploy()
		if code != http.StatusUnprocessableEntity || len(body.Violations) != 1 || body.Violations[0].Code != tc.want {
			t.Errorf("%s: deploy = %d %+v", name, code, body)
		}
	}
	rt.supplyChain = sbomStub{err: supplychain.ErrNoSBOM}
	if code, body := deploy(); code >= http.StatusBadRequest {
		t.Errorf("no package list: deploy = %d %+v", code, body)
	}
}
