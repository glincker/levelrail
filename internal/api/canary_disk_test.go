package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestCriticalNodeBlocksCanaryStart(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	fillNode(t, rt, db)
	rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","weight":10}`)
	if rec.Code != http.StatusInsufficientStorage || !strings.Contains(rec.Body.String(), "out of room") {
		t.Fatalf("start on a full node = %d %s", rec.Code, rec.Body)
	}
	if _, err := db.GetDesiredService(context.Background(), "web--canary"); err == nil {
		t.Fatal("no clone may exist after a refused start")
	}
}

func TestCriticalNodeBlocksCanaryPromoteOnly(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	ctx := context.Background()
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","weight":10}`); rec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	fillNode(t, rt, db)

	rec := canaryCall(t, rt.handlePromoteCanary, http.MethodPost, ``)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "out of room") {
		t.Fatalf("promote on a full node = %d %s", rec.Code, rec.Body)
	}
	rel, ok, err := db.GetCanaryRelease(ctx, "web")
	if err != nil || !ok {
		t.Fatalf("canary must keep serving, ok=%v err=%v", ok, err)
	}
	if err := rt.CanaryActions().Promote(ctx, rel); err == nil {
		t.Error("automatic promote must be refused too")
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "nginx:1" {
		t.Errorf("app after refusal = %+v, %v", svc, err)
	}
	if rec := canaryCall(t, rt.handleSetCanaryWeight, http.MethodPut, `{"weight":20}`); rec.Code != http.StatusOK {
		t.Errorf("weight on a full node = %d, want 200", rec.Code)
	}
	if rec := canaryCall(t, rt.handleAbortCanary, http.MethodDelete, ``); rec.Code != http.StatusOK {
		t.Errorf("abort on a full node = %d, want 200", rec.Code)
	}
}
