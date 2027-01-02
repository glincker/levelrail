//go:build instaboxlive

package sandbox

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveInstaBox spends real money: run it by hand with -tags instaboxlive and
// INSTABOX_LIVE_KEY_FILE set. It touches only the one box it creates.
func TestLiveInstaBox(t *testing.T) {
	path := os.Getenv("INSTABOX_LIVE_KEY_FILE")
	if path == "" {
		t.Skip("INSTABOX_LIVE_KEY_FILE is not set")
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator supplied path for a manual live test
	if err != nil {
		t.Fatal("cannot read the key file")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	svc := NewService(newMemStore(), memSecrets{}, "")
	a, err := svc.AddAccount(ctx, "live", ProviderInstaBox, strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	box, err := svc.CreateBox(ctx, a.ID, "levelrail-live-test", "", 600, 600, 1)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	deleted := false
	t.Cleanup(func() {
		if !deleted {
			if err := svc.DeleteBox(context.Background(), a.ID, box.ID, ""); err != nil {
				t.Errorf("box %s was left behind, it expires on its own: %v", box.ID, err)
			}
		}
	})
	t.Logf("created state=%s managed=%t delete_at_set=%t", box.State, box.Managed, !box.DeleteAt.IsZero())

	res, err := svc.Exec(ctx, a.ID, box.ID, "echo levelrail-ok", 30, 1, "")
	if err != nil || res.ExitCode != 0 || !strings.Contains(res.Stdout, "levelrail-ok") {
		t.Errorf("exec: %v exit=%d", err, res.ExitCode)
	}
	port, err := svc.Expose(ctx, a.ID, box.ID, 8080, "", "")
	if err != nil || port.Access != "private" || port.URL == "" {
		t.Errorf("expose: %v access=%q url_set=%t", err, port.Access, port.URL != "")
	}
	if err := svc.DeleteBox(ctx, a.ID, box.ID, ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	deleted = true
	for {
		boxes, err := svc.Boxes(ctx, a.ID)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		alive := false
		for _, b := range boxes {
			alive = alive || (b.ID == box.ID && b.Alive())
		}
		if !alive {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("box %s still listed", box.ID)
		case <-time.After(3 * time.Second):
		}
	}
}
