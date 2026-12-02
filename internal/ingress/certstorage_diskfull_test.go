package ingress

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/failure"
)

// A renew write hitting ENOSPC must leave the served certificate readable and unchanged,
// surface a typed disk_full error, and let the next renew succeed once space returns.
func TestChaosPack_CertStoreDiskFullOnRenew_ExistingCertKeptAndNextRenewSucceeds(t *testing.T) {
	const key = "certificates/acme/example.com/example.com.crt"
	fc := newFakeCertStore()
	s := NewSQLiteStorage(fc, testLogger(t))
	ctx := context.Background()

	if err := s.Store(ctx, key, []byte("old-valid-cert")); err != nil {
		t.Fatal(err)
	}

	fc.saveErr = &os.PathError{Op: "write", Path: "cert_storage", Err: syscall.ENOSPC}
	err := s.Store(ctx, key, []byte("new-cert"))
	if err == nil {
		t.Fatal("renew write on a full disk returned nil")
	}
	if !diskguard.IsNoSpace(err) {
		t.Fatalf("error lost its ENOSPC cause: %v", err)
	}
	if got, ok := failure.Classify(failure.Input{Status: "failed", Error: err.Error()}, failure.Options{}); !ok || got.Code != failure.CodeDiskFull {
		t.Fatalf("classified %q ok=%v, want %q", got.Code, ok, failure.CodeDiskFull)
	}

	got, err := s.Load(ctx, key)
	if err != nil || string(got) != "old-valid-cert" {
		t.Fatalf("served cert after failed renew = %q, %v; want the old one intact", got, err)
	}
	if len(got) == 0 {
		t.Fatal("zero length certificate replaced the old one")
	}

	fc.saveErr = nil
	if err := s.Store(ctx, key, []byte("new-cert")); err != nil {
		t.Fatalf("renew after space returned: %v", err)
	}
	if got, err := s.Load(ctx, key); err != nil || string(got) != "new-cert" {
		t.Fatalf("cert after recovery = %q, %v", got, err)
	}
}

// A failed write is remembered per domain for the doctor and alerts, and a later write clears it.
func TestCertWriteHealth_RemembersDiskFullUntilRecovery(t *testing.T) {
	const key = "certificates/acme/example.com/example.com.crt"
	h := NewCertWriteHealth()
	h.Record(key, &os.PathError{Op: "write", Path: "cert_storage", Err: syscall.ENOSPC}, time.Now())
	got := h.Failures()
	if len(got) != 1 || got[0].Domain != "example.com" || got[0].Class != failure.CodeDiskFull {
		t.Fatalf("failures = %+v", got)
	}
	h.Record(key, nil, time.Now())
	if len(h.Failures()) != 0 {
		t.Fatalf("failure kept after a successful write: %+v", h.Failures())
	}
}
