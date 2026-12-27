package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/store"
)

type fakeHostPatchNode struct {
	docker.Runtime
	supported bool
	calls     []hostpatch.Request
}

func (f *fakeHostPatchNode) HostPatchSupported() bool { return f.supported }

func (f *fakeHostPatchNode) HostPatch(_ context.Context, req hostpatch.Request) (hostpatch.Response, error) {
	f.calls = append(f.calls, req)
	return hostpatch.Response{Plan: &hostpatch.Plan{Manager: hostpatch.ManagerAPT, Fingerprint: strings.Repeat("a", 64)}}, nil
}

func TestPatchRemoteNodeIsOffUntilEnabled(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveNode(context.Background(), store.Node{ID: "n1", Name: "worker", Status: store.NodeStatusOnline}); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	fake := &fakeHostPatchNode{supported: true}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	base := "/api/v1/nodes/n1"

	rec := patchDo(t, rt, cookie, http.MethodPost, base+"/patch/preview", `{}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), hostpatch.CodeDisabled) || len(fake.calls) != 0 {
		t.Fatalf("disabled preview: status = %d, calls = %d, body = %s", rec.Code, len(fake.calls), rec.Body.String())
	}
	if rec = patchDo(t, rt, cookie, http.MethodPut, base+"/os-updates", `{"enabled":true}`); rec.Code != http.StatusOK {
		t.Fatalf("enable: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec = patchDo(t, rt, cookie, http.MethodPost, base+"/patch/preview", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("enabled preview: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	fake.supported = false
	rec = patchDo(t, rt, cookie, http.MethodPost, base+"/patch/preview", `{}`)
	if rec.Code != http.StatusNotImplemented || !strings.Contains(rec.Body.String(), "patch_unsupported") {
		t.Fatalf("old agent: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec = patchDo(t, rt, cookie, http.MethodGet, base+"/patch/runs", ""); rec.Code != http.StatusOK {
		t.Fatalf("old agent run list: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec = patchDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/missing/patch/runs", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown node run list: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestCheckRemotePlanCapsNodeInput(t *testing.T) {
	good := hostpatch.Plan{Manager: hostpatch.ManagerAPT, Fingerprint: strings.Repeat("a", 64),
		Packages: []hostpatch.Package{{Name: "openssl", NewVersion: "2"}}}
	if err := checkRemotePlan(&good); err != nil {
		t.Fatalf("good plan: %v", err)
	}
	for name, mutate := range map[string]func(*hostpatch.Plan){
		"manager":     func(p *hostpatch.Plan) { p.Manager = strings.Repeat("x", 1000) },
		"fingerprint": func(p *hostpatch.Plan) { p.Fingerprint = "a" },
		"count":       func(p *hostpatch.Plan) { p.Held = make([]hostpatch.Package, maxRemotePatchPackages) },
		"long field": func(p *hostpatch.Plan) {
			p.Packages = []hostpatch.Package{{Name: "a", Source: strings.Repeat("s", maxRemotePatchField+1)}}
		},
	} {
		plan := good
		mutate(&plan)
		if checkRemotePlan(&plan) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	run := nodePatchRun{}
	applyRemotePatchResult(&run, &hostpatch.Run{OutputTail: strings.Repeat("o", 2*maxRemotePatchOutput), Error: strings.Repeat("e", 2*maxRemotePatchMessage)}, 100)
	if len(run.OutputTail) > maxRemotePatchOutput || len(run.Error) > maxRemotePatchMessage {
		t.Errorf("uncapped: output %d, error %d", len(run.OutputTail), len(run.Error))
	}
}

type finishedPatchNode struct{ docker.Runtime }

func (finishedPatchNode) HostPatchSupported() bool { return true }

func (finishedPatchNode) HostPatch(_ context.Context, req hostpatch.Request) (hostpatch.Response, error) {
	return hostpatch.Response{Run: &hostpatch.Run{ID: req.RunID, Status: hostpatch.RunSucceeded}}, nil
}

func TestPatchRemoteRunIsFinishedAfterRestart(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.execRuntime = func(string) (docker.Runtime, error) { return finishedPatchNode{}, nil }
	rt.nodePatch = newNodePatcher(&fakePatchRunner{})
	rt.nodePatch.pollEvery, rt.nodePatch.done = time.Millisecond, make(chan string, 1)
	saved := `{"n1":{"run":{"id":"0123456789abcdef","node_id":"n1","status":"running"},"actor_kind":"user","actor_id":"u1","actor_name":"dana"}}`
	if err := db.SetFixitSetting(context.Background(), patchPendingKey, saved, "dana", time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rt.StartNodePatchAdoption(context.Background())
	select {
	case <-rt.nodePatch.done:
	case <-time.After(10 * time.Second):
		t.Fatal("saved run was not resumed")
	}
	rt.nodePatch.mu.Lock()
	runs := rt.nodePatch.runs["n1"]
	rt.nodePatch.mu.Unlock()
	if len(runs) != 1 || runs[0].Status != patchRunSucceeded {
		t.Fatalf("runs = %+v", runs)
	}
	if raw, _, err := db.GetFixitSetting(context.Background(), patchPendingKey); err != nil || raw != "{}" {
		t.Fatalf("saved runs = %q, %v", raw, err)
	}
}

type failingApplyNode struct {
	docker.Runtime
	err error
}

func (failingApplyNode) HostPatchSupported() bool { return true }

func (f failingApplyNode) HostPatch(_ context.Context, req hostpatch.Request) (hostpatch.Response, error) {
	switch req.Verb {
	case hostpatch.VerbPreview:
		return hostpatch.Response{Plan: &hostpatch.Plan{Manager: hostpatch.ManagerAPT, Fingerprint: strings.Repeat("a", 64)}}, nil
	case hostpatch.VerbApply:
		return hostpatch.Response{}, f.err
	}
	return hostpatch.Response{Run: &hostpatch.Run{ID: req.RunID, Status: hostpatch.RunSucceeded}}, nil
}

func TestPatchRemoteApplyFailsAtOnceUnlessTheReplyWasLost(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"refused before the send", errors.New("agent is offline"), http.StatusBadGateway},
		{"reply lost", agent.ReplyLost(errors.New("stream reset")), http.StatusAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			if err := db.SaveNode(context.Background(), store.Node{ID: "n1", Name: "worker", Status: store.NodeStatusOnline}); err != nil {
				t.Fatalf("seed node: %v", err)
			}
			rt.nodePatch = newNodePatcher(&fakePatchRunner{})
			rt.nodePatch.pollEvery, rt.nodePatch.done = time.Millisecond, make(chan string, 1)
			rt.execRuntime = func(string) (docker.Runtime, error) { return failingApplyNode{err: tc.err}, nil }
			patchDo(t, rt, cookie, http.MethodPut, "/api/v1/nodes/n1/os-updates", `{"enabled":true}`)
			var p nodePatchPreviewResponse
			rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/n1/patch/preview", `{}`)
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatalf("preview: %s", rec.Body.String())
			}
			rec = patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/n1/patch/apply", patchApplyBody(p.PreviewID, false, false))
			if rec.Code != tc.want {
				t.Fatalf("apply = %d %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
			if tc.want == http.StatusAccepted {
				<-rt.nodePatch.done
			} else if !strings.Contains(rec.Body.String(), tc.err.Error()) {
				t.Fatalf("error not passed on: %s", rec.Body.String())
			}
		})
	}
}
