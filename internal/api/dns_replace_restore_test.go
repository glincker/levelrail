package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/store"
	"github.com/libdns/libdns"
)

// replaceRefusingDNS lets deletes work and fails appends with queued errors.
type replaceRefusingDNS struct {
	fakeDNSManager
	errs   []error
	cancel context.CancelFunc
}

func (m *replaceRefusingDNS) AppendRecords(ctx context.Context, z string, recs []libdns.Record) ([]libdns.Record, error) {
	if len(m.errs) > 0 {
		err := m.errs[0]
		m.errs = m.errs[1:]
		if m.cancel != nil {
			m.cancel()
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return m.fakeDNSManager.AppendRecords(ctx, z, recs)
}

func TestDNSReplaceRestore(t *testing.T) {
	refused := errors.New("provider rejected")
	tests := []struct {
		name         string
		errs         []error
		spendContext bool
		restored     bool
		undoKinds    []string
		message      string
	}{
		{name: "refused create", errs: []error{refused}, restored: true, message: "were restored"},
		{name: "request context spent", errs: []error{refused}, spendContext: true, restored: true, message: "were restored"},
		{name: "new record may be live", errs: []error{errDNSNotConfirmed}, undoKinds: []string{undoKindDNSRestore, undoKindDNSRecord}, message: "could not confirm"},
		{name: "restore fails", errs: []error{refused, refused}, undoKinds: []string{undoKindDNSRestore}, message: "could not be put back"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			old := libdns.RR{Name: "@", Type: "A", Data: "198.51.100.9", TTL: time.Minute}
			mgr := &replaceRefusingDNS{fakeDNSManager: fakeDNSManager{recs: []libdns.Record{old}}, errs: tt.errs}
			rt, _ := wwwApplyRouter(t, mgr)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.spendContext {
				mgr.cancel = cancel
			}
			target := &dnsTarget{Manager: mgr, Provider: "cloudflare", Zone: "far.example.com."}
			desired := dnsrecords.Desired{Name: "@", Type: "A", Value: "203.0.113.7", TTL: time.Minute}

			res, undo := rt.writeDomainDNS(ctx, nil, "web", "far.example.com", target, desired,
				dnsrecords.Plan{Outcome: dnsrecords.OutcomeUpdated, Replace: []libdns.RR{old}}, domainDNSResult{})

			if res.DNS != dnsResultError || !strings.Contains(res.Message, tt.message) {
				t.Fatalf("result = %q %q, want error containing %q", res.DNS, res.Message, tt.message)
			}
			if got := wwwHasA(mgr.recs, "@", old.Data); got != tt.restored {
				t.Fatalf("old record present = %v, want %v: %+v", got, tt.restored, mgr.recs)
			}
			if len(undo) != len(tt.undoKinds) {
				t.Fatalf("undo = %+v, want kinds %v", undo, tt.undoKinds)
			}
			for i, kind := range tt.undoKinds {
				if undo[i].Kind != kind {
					t.Fatalf("undo[%d] = %q, want %q", i, undo[i].Kind, kind)
				}
			}
			entries, err := rt.auditLog.(*store.DB).ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{Action: store.AuditActionDNSRecordCreated})
			want := 0
			if tt.restored {
				want = 1
			}
			if err != nil || len(entries) != want {
				t.Fatalf("restore audit entries = %d err = %v, want %d", len(entries), err, want)
			}
		})
	}
}
