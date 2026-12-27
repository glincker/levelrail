package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostpatch"
	"github.com/glincker/levelrail/internal/store"
)

type batchPatchNode struct {
	docker.Runtime
	status  string
	onApply func()
}

func (f *batchPatchNode) HostPatchSupported() bool { return true }

func (f *batchPatchNode) HostPatch(_ context.Context, req hostpatch.Request) (hostpatch.Response, error) {
	if req.Verb == hostpatch.VerbPreview {
		return hostpatch.Response{Plan: &hostpatch.Plan{Manager: hostpatch.ManagerAPT, Fingerprint: strings.Repeat("a", 64),
			Packages: []hostpatch.Package{{Name: "openssl", NewVersion: "2"}}}}, nil
	}
	if req.Verb == hostpatch.VerbApply && f.onApply != nil {
		f.onApply()
	}
	return hostpatch.Response{Run: &hostpatch.Run{Status: f.status}}, nil
}

func TestPatchBatchStopsAtFirstFailureWithMainServerLast(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.nodePatch = newNodePatcher(&fakePatchRunner{sim: aptSimFixture})
	rt.nodePatch.pollEvery = time.Millisecond
	nodes := map[string]*batchPatchNode{"n1": {status: hostpatch.RunSucceeded}, "n2": {status: "failed"}}
	rt.execRuntime = func(id string) (docker.Runtime, error) { return nodes[id], nil }
	for id := range nodes {
		if err := db.SaveNode(context.Background(), store.Node{ID: id, Name: id, Status: store.NodeStatusOnline}); err != nil {
			t.Fatalf("seed node: %v", err)
		}
		if rec := patchDo(t, rt, cookie, http.MethodPut, "/api/v1/nodes/"+id+"/os-updates", `{"enabled":true}`); rec.Code != http.StatusOK {
			t.Fatalf("enable %s: %s", id, rec.Body.String())
		}
	}
	var picked []string
	for _, id := range []string{"local", "n1", "n2"} {
		rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/"+id+"/patch/preview", `{}`)
		var p nodePatchPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("preview %s: %d %s", id, rec.Code, rec.Body.String())
		}
		picked = append(picked, `{"node_id":"`+id+`","preview_id":"`+p.PreviewID+`"}`)
	}
	rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/patch-batch", `{"confirm":true,"servers":[`+strings.Join(picked, ",")+`]}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}

	var got patchBatchResponse
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		rec = patchDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/patch-batch", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Batch == nil {
			t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
		}
		if got.Batch.Status != patchRunRunning {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("batch did not finish: %s", rec.Body.String())
		}
	}
	want := [][2]string{{"n1", patchRunSucceeded}, {"n2", patchRunFailed}, {"local", patchBatchSkipped}}
	if got.Batch.Status != patchRunFailed || len(got.Batch.Servers) != len(want) {
		t.Fatalf("batch = %+v", got.Batch)
	}
	for i, w := range want {
		if s := got.Batch.Servers[i]; s.NodeID != w[0] || s.Status != w[1] {
			t.Errorf("server %d = %s %s, want %s %s", i, s.NodeID, s.Status, w[0], w[1])
		}
	}
}

// patchBatchFixture previews n1 and n2 as cookie and returns the start request body.
func patchBatchFixture(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie, nodes map[string]*batchPatchNode) string {
	t.Helper()
	rt.nodePatch = newNodePatcher(&fakePatchRunner{sim: aptSimFixture})
	rt.nodePatch.pollEvery = time.Millisecond
	rt.execRuntime = func(id string) (docker.Runtime, error) { return nodes[id], nil }
	var picked []string
	for _, id := range []string{"n1", "n2"} {
		if err := db.SaveNode(context.Background(), store.Node{ID: id, Name: id, Status: store.NodeStatusOnline}); err != nil {
			t.Fatalf("seed node: %v", err)
		}
		if rec := patchDo(t, rt, cookie, http.MethodPut, "/api/v1/nodes/"+id+"/os-updates", `{"enabled":true}`); rec.Code != http.StatusOK {
			t.Fatalf("enable %s: %s", id, rec.Body.String())
		}
		rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/"+id+"/patch/preview", `{}`)
		var p nodePatchPreviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("preview %s: %d %s", id, rec.Code, rec.Body.String())
		}
		picked = append(picked, `{"node_id":"`+id+`","preview_id":"`+p.PreviewID+`"}`)
	}
	return `{"confirm":true,"servers":[` + strings.Join(picked, ",") + `]}`
}

func waitPatchBatch(t *testing.T, rt *Router) patchBatch {
	t.Helper()
	s := patchBatchStateFor(rt.patcher())
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		got := s.current.clone()
		s.mu.Unlock()
		if got.Status != patchRunRunning {
			return got
		}
	}
	t.Fatal("batch did not finish")
	return patchBatch{}
}

func TestPatchBatchRefusesDeniedServer(t *testing.T) {
	rt, db := newTestRouter(t)
	user := storeUserWithAbilitiesForTest(t, db, "operator@example.com", []string{AbilityRoot})
	cookie := sessionCookieForTest(t, rt, user.ID)
	body := patchBatchFixture(t, rt, db, cookie, map[string]*batchPatchNode{"n1": {}, "n2": {}})
	attachTestPolicy(t, db, "deny-n2", "Deny", "*", "node:n2", store.PrincipalTypeUser, user.ID)
	rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/patch-batch", body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("start = %d %s, want 403", rec.Code, rec.Body.String())
	}
}

func TestPatchBatchStopAndRevokedActorEndTheRun(t *testing.T) {
	for _, tc := range []struct {
		name, path, batch, second string
	}{
		{"signed out actor", "/api/v1/auth/logout", patchRunFailed, patchRunFailed},
		{"stop", "/api/v1/nodes/patch-batch/stop", patchBatchStopped, patchBatchSkipped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			cookie := loginTestSession(t, rt, db)
			n1 := &batchPatchNode{status: hostpatch.RunSucceeded}
			body := patchBatchFixture(t, rt, db, cookie, map[string]*batchPatchNode{"n1": n1, "n2": {status: hostpatch.RunSucceeded}})
			req := authedRequest(t, cookie, http.MethodPost, tc.path, "")
			n1.onApply = func() { rt.Handler().ServeHTTP(httptest.NewRecorder(), req) }
			if rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/patch-batch", body); rec.Code != http.StatusAccepted {
				t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
			}
			got := waitPatchBatch(t, rt)
			if got.Status != tc.batch || got.Servers[0].Status != patchRunSucceeded || got.Servers[1].Status != tc.second {
				t.Fatalf("batch = %+v", got)
			}
		})
	}
}

func TestPatchBatchStartAcceptsAnAgedPreview(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ok := hostpatch.RunSucceeded
	body := patchBatchFixture(t, rt, db, cookie, map[string]*batchPatchNode{"n1": {status: ok}, "n2": {status: ok}})
	rt.nodePatch.mu.Lock()
	for id, rec := range rt.nodePatch.previews {
		rec.expires = time.Now().Add(-time.Hour)
		rt.nodePatch.previews[id] = rec
	}
	rt.nodePatch.mu.Unlock()
	if rec := patchDo(t, rt, cookie, http.MethodPost, "/api/v1/nodes/patch-batch", body); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	if got := waitPatchBatch(t, rt); got.Status != patchRunSucceeded {
		t.Fatalf("batch = %+v", got)
	}
}

func TestPatchBatchAfterRestartSettlesEveryServer(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	err := rt.savePatchBatch(context.Background(), patchBatch{ID: "b1", Status: patchRunRunning, Servers: []patchBatchServer{
		{NodeID: "a", Status: patchRunSucceeded}, {NodeID: "b", Status: patchRunRunning}, {NodeID: "c", Status: patchBatchPending},
	}})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	rec := patchDo(t, rt, cookie, http.MethodGet, "/api/v1/nodes/patch-batch", "")
	var got patchBatchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Batch == nil {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	for i, want := range []string{patchRunSucceeded, patchBatchInterrupted, patchBatchSkipped} {
		if got.Batch.Servers[i].Status != want {
			t.Errorf("server %d = %s, want %s", i, got.Batch.Servers[i].Status, want)
		}
	}
}
