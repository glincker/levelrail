package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/sshprovision"
	"github.com/glincker/levelrail/internal/store"
)

func TestSSHHostKeyMismatchParksPendingAndAcceptNeedsExactFingerprint(t *testing.T) {
	rt, db := newTestRouterWithSSHProvisioning(t, &fakeSSHProvisioner{})
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	pinned := testHostKeyFingerprint
	offered := "SHA256:" + strings.Repeat("n", 43)
	now := time.Now()
	if err := db.SaveSSHNodeProvision(ctx, store.SSHNodeProvision{ID: "sp1", Name: "n1", Role: "worker", Status: store.SSHNodeProvisionStatusReady, NodeID: "node1", HostKeyFingerprint: pinned, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("save provision: %v", err)
	}

	rt.recordSSHHostKeyMismatch(ctx, "sp1", &sshprovision.HostKeyMismatchError{Expected: pinned, Observed: []sshprovision.HostKey{{Type: "ssh-ed25519", Fingerprint: offered}}})

	var st nodeSSHHostKeyResource
	if code := tlJSON(t, rt, cookie, http.MethodGet, "/api/v1/nodes/node1/ssh-host-key", ``, &st); code != http.StatusOK {
		t.Fatalf("get = %d", code)
	}
	if !st.Mismatch || st.Pending != offered || st.Pinned != pinned {
		t.Fatalf("mismatch must park the offered key and keep the pin, got %+v", st)
	}

	acceptBody := func(fp string, withStepUp bool) string {
		m := map[string]any{"fingerprint": fp}
		if withStepUp {
			m["step_up"] = map[string]string{"method": "password", "password": testAdminPassword}
		}
		b, _ := json.Marshal(m)
		return string(b)
	}
	wrong := "SHA256:" + strings.Repeat("w", 43)
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/nodes/node1/ssh-host-key/accept", acceptBody(wrong, true), nil); code != http.StatusConflict {
		t.Fatalf("accept with wrong fingerprint = %d, want 409", code)
	}
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/nodes/node1/ssh-host-key/accept", acceptBody(offered, false), nil); code != http.StatusForbidden {
		t.Fatalf("accept without step-up = %d, want 403", code)
	}
	got, _ := db.GetSSHHostKeyStateByNode(ctx, "node1")
	if got.Pinned != pinned || got.PendingFingerprint != offered {
		t.Fatalf("a refused accept must change nothing, got %+v", got)
	}

	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/nodes/node1/ssh-host-key/accept", acceptBody(offered, true), nil); code != http.StatusOK {
		t.Fatalf("accept with right fingerprint = %d", code)
	}
	got, _ = db.GetSSHHostKeyStateByNode(ctx, "node1")
	if got.Pinned != offered || got.PendingFingerprint != "" {
		t.Fatalf("accept must replace the pin and clear pending, got %+v", got)
	}
	entries, err := db.ListAuditEntries(ctx, 20, nil, store.AuditEntryFilter{Action: store.AuditActionSSHHostKeyAccepted})
	if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Detail, pinned) || !strings.Contains(entries[0].Detail, offered) {
		t.Fatalf("audit must hold both fingerprints, got %v err %v", entries, err)
	}
}
