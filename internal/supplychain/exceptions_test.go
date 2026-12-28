package supplychain

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func exc(t *testing.T, h *harness, id string, days int) Exception {
	t.Helper()
	e, err := h.svc.CreateException(context.Background(), "web", ExceptionInput{VulnID: id, Owner: "sec team", Reason: "no fix yet", ExpiresAt: h.now.AddDate(0, 0, days)}, "tester")
	if err != nil {
		t.Fatalf("create %s: %v", id, err)
	}
	return e
}

func TestException_OnlyCriticalsExceptedPassesAndIsRecorded(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil)
	h.settings(t, true, "block_on_critical")
	exc(t, h, "cve-2024-0001", 30)
	if err := h.svc.AfterBuild(ctx, "web", "da_1", attest(t)); !isBlocked(err) {
		t.Fatalf("one critical left must block, got %v", err)
	}
	exc(t, h, "CVE-2024-0002", 30)
	if err := h.svc.AfterBuild(ctx, "web", "da_2", attest(t)); err != nil {
		t.Fatalf("all criticals excepted must pass: %v", err)
	}
	rec, _ := h.svc.Get(ctx, "web", "da_2")
	if rec.GateAction != ActionAllow || !strings.Contains(rec.GateReason, "CVE-2024-0001") || !strings.Contains(rec.GateReason, "sec team") {
		t.Errorf("record = %q %q", rec.GateAction, rec.GateReason)
	}
	if rec.Scan.Counts.Critical != 2 {
		t.Errorf("stored counts must stay exact, got %+v", rec.Scan.Counts)
	}
}

func TestException_ExpiredBlocks(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil)
	h.settings(t, true, "block_on_critical")
	exc(t, h, "CVE-2024-0001", 1)
	exc(t, h, "CVE-2024-0002", 30)
	h.now = h.now.Add(48 * time.Hour)
	err := h.svc.AfterBuild(ctx, "web", "da_1", attest(t))
	if !isBlocked(err) {
		t.Fatalf("expired exception must block, got %v", err)
	}
	rec, _ := h.svc.Get(ctx, "web", "da_1")
	if !strings.Contains(rec.GateReason, "expired exceptions ignored: CVE-2024-0001") {
		t.Errorf("reason = %q", rec.GateReason)
	}
	exp, _ := h.svc.ExpiredExceptions(ctx, []string{"web"})
	if len(exp) != 1 || exp[0].VulnID != "CVE-2024-0001" {
		t.Errorf("expired = %+v", exp)
	}
}

func TestException_ValidationAndIsolation(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, nil)
	bad := []ExceptionInput{
		{VulnID: "x", Owner: "o", Reason: "r", ExpiresAt: h.now.AddDate(0, 0, 1)},
		{VulnID: "notacve", Owner: "o", Reason: "r", ExpiresAt: h.now.AddDate(0, 0, 1)},
		{VulnID: "CVE-2024-0001", Reason: "r", ExpiresAt: h.now.AddDate(0, 0, 1)},
		{VulnID: "CVE-2024-0001", Owner: "o", ExpiresAt: h.now.AddDate(0, 0, 1)},
		{VulnID: "CVE-2024-0001", Owner: "o", Reason: "r"},
		{VulnID: "CVE-2024-0001", Owner: "o", Reason: "r", ExpiresAt: h.now.Add(-time.Hour)},
		{VulnID: "CVE-2024-0001", Owner: "o", Reason: "r", ExpiresAt: h.now.AddDate(0, 0, 91)},
	}
	for i, in := range bad {
		if _, err := h.svc.CreateException(ctx, "web", in, "t"); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: err = %v, want ErrInvalid", i, err)
		}
	}
	e := exc(t, h, "CVE-2024-0001", 10)
	if _, ok, _ := h.svc.DeleteException(ctx, "api", e.ID); ok {
		t.Fatal("another app must not delete this exception")
	}
	if list, _ := h.svc.Exceptions(ctx, "api"); len(list) != 0 {
		t.Errorf("api sees %+v", list)
	}
	if _, ok, _ := h.svc.DeleteException(ctx, "web", e.ID); !ok {
		t.Fatal("owner app must delete it")
	}
}
