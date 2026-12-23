//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	ingressdriver "github.com/glincker/levelrail/internal/ingress"
)

func TestIngressAdminNeverFallsBackToTCP(t *testing.T) {
	short, err := os.MkdirTemp("/tmp", "lr-admin-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	cases := []struct {
		name, env, dataDir, wantPrefix string
		dialable, linkBlocked          bool
	}{
		{"default is the managed socket", "", short, "unix/" + short, true, false},
		{"unusable socket turns admin off", "", filepath.Join(short, strings.Repeat("x", 120)), ingressdriver.AdminOff, false, false},
		{"off", "off", short, "off", false, false},
		{"configured port blocks linking", "127.0.0.1:2020", short, "127.0.0.1:2020", true, true},
		{"free port blocks linking", "127.0.0.1:0", short, "127.0.0.1:0", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_INGRESS_ADMIN_ADDR", tc.env)
			t.Setenv("APP_DATA_DIR", tc.dataDir)
			if got := ingressAdminListen(); !strings.HasPrefix(got, tc.wantPrefix) {
				t.Errorf("listen = %q, want prefix %q", got, tc.wantPrefix)
			}
			if got := ingressAdminDialAddr() != ""; got != tc.dialable {
				t.Errorf("dialable = %v, want %v", got, tc.dialable)
			}
			if got := linkAdminConflict() != ""; got != tc.linkBlocked {
				t.Errorf("link blocked = %v, want %v", got, tc.linkBlocked)
			}
		})
	}
}
