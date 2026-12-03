package api

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
)

func TestDoctorCheckCertStore(t *testing.T) {
	old := certWriteFailures
	t.Cleanup(func() { certWriteFailures = old })

	rt, _ := newDoctorTestRouter(t)
	certWriteFailures = func() []ingress.CertWriteFailure { return nil }
	if c := rt.doctorCheckCertStore(t.Context()); c.Status != doctorStatusOK {
		t.Fatalf("no failures: status = %q, %s", c.Status, c.Message)
	}

	h := ingress.NewCertWriteHealth()
	h.Record("certificates/acme/example.com/example.com.crt", &os.PathError{Op: "write", Path: "cert_storage", Err: syscall.ENOSPC}, time.Now())
	certWriteFailures = h.Failures
	c := rt.doctorCheckCertStore(t.Context())
	if c.Status != doctorStatusWarn || !strings.Contains(c.Message, "example.com (disk full)") || c.Fix == "" {
		t.Fatalf("disk full failure: %+v", c)
	}

	h.Record("certificates/acme/example.com/example.com.crt", nil, time.Now())
	if c := rt.doctorCheckCertStore(t.Context()); c.Status != doctorStatusOK {
		t.Fatalf("after recovery: status = %q, %s", c.Status, c.Message)
	}
}
