package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestForkSendsTagAndLifetimeAndNeedsConfirm(t *testing.T) {
	var body map[string]any
	f := &fakeBox{machines: []map[string]any{{"id": "theirs", "state": "running"}}}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v1/machines/theirs/fork" {
			return false
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.machines = append(f.machines, map[string]any{"id": "copy", "state": "running", "metadata": body["metadata"]})
		_, _ = w.Write([]byte(`{"id":"op1","machineId":"copy","state":"succeeded"}`))
		return true
	}
	svc, acct, _ := newTestService(t, f)
	ctx := context.Background()
	if _, err := svc.Fork(ctx, acct, "theirs", "", 0, 900, 3, ""); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("unconfirmed fork = %v", err)
	}
	b, err := svc.Fork(ctx, acct, "theirs", "try", 0, 900, 3, "theirs")
	if err != nil || b.ID != "copy" || !b.Managed {
		t.Fatalf("fork = %+v %v", b, err)
	}
	meta, _ := body["metadata"].(map[string]any)
	if body["deleteAfterSeconds"] != float64(900) || meta[ManagedKey] != ManagedValue {
		t.Fatalf("fork body = %v", body)
	}
	if _, err := svc.Fork(ctx, acct, "theirs", "", 0, 900, 1, "theirs"); !errors.Is(err, ErrLimit) {
		t.Fatalf("fork past the limit = %v", err)
	}
}

func TestSnapshotsSaveDeleteAndRefusals(t *testing.T) {
	var confirmed string
	full := false
	f := &fakeBox{machines: []map[string]any{{"id": "a", "state": "running", "metadata": map[string]any{ManagedKey: ManagedValue}}}}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/v1/machines/a/snapshots" && full:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"quota_exceeded","message":"snapshot limit ` + testKey + `"}}`))
		case r.URL.Path == "/v1/machines/a/snapshots":
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"id":"sn_1","name":"base","status":"pending"}`))
		case r.URL.Path == "/v1/snapshots/sn_1":
			confirmed = r.Header.Get("X-Confirm-Delete")
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/v1/machines/a/fork":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"fork_unavailable","message":"suspended"}}`))
		default:
			return false
		}
		return true
	}
	svc, acct, _ := newTestService(t, f)
	ctx := context.Background()
	if s, err := svc.SaveSnapshot(ctx, acct, "a", "base", ""); err != nil || s.ID != "sn_1" || s.Status != "pending" {
		t.Fatalf("save = %+v %v", s, err)
	}
	if err := svc.DeleteSnapshot(ctx, acct, "sn_1", ""); !errors.Is(err, ErrConfirmSnapshot) || confirmed != "" {
		t.Fatalf("unconfirmed delete = %v", err)
	}
	if err := svc.DeleteSnapshot(ctx, acct, "sn_1", "sn_1"); err != nil || confirmed != "sn_1" {
		t.Fatalf("delete = %v, header %q", err, confirmed)
	}
	full = true
	if _, err := svc.SaveSnapshot(ctx, acct, "a", "more", ""); !errors.Is(err, ErrQuota) || strings.Contains(err.Error(), testKey) {
		t.Fatalf("quota = %v", err)
	}
	if _, err := svc.Fork(ctx, acct, "a", "", 0, 900, 3, ""); !errors.Is(err, ErrForkUnavailable) {
		t.Fatalf("fork refusal = %v", err)
	}
}

func TestBoxFromSnapshotNeedsConfirmUnlessSourceIsOurs(t *testing.T) {
	f := &fakeBox{machines: []map[string]any{
		{"id": "ours", "state": "running", "metadata": map[string]any{ManagedKey: ManagedValue}},
		{"id": "theirs", "state": "running"},
	}}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v1/snapshots" {
			return false
		}
		_, _ = w.Write([]byte(`{"snapshots":[{"id":"sn_ours","sourceMachineId":"ours"},{"id":"sn_theirs","sourceMachineId":"theirs"},` +
			`{"id":"sn_gone","sourceMachineId":"gone"},{"id":"sn_blank"}]}`))
		return true
	}
	svc, acct, _ := newTestService(t, f)
	create := func(snapshot, confirm string) error {
		_, err := svc.CreateBoxFromSnapshot(context.Background(), acct, "", snapshot, 0, 900, 10, confirm)
		return err
	}
	for _, id := range []string{"sn_theirs", "sn_gone", "sn_blank", "sn_unlisted"} {
		if err := create(id, "ours"); !errors.Is(err, ErrSnapshotNotOurs) {
			t.Errorf("%s without confirm = %v", id, err)
		}
	}
	if len(f.creates) != 0 {
		t.Fatalf("refused snapshots reached the provider: %v", f.creates)
	}
	if err := create("sn_ours", ""); err != nil {
		t.Fatalf("own snapshot = %v", err)
	}
	if err := create("sn_theirs", "sn_theirs"); err != nil {
		t.Fatalf("confirmed snapshot = %v", err)
	}
}
