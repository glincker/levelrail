package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestWarnLeftoverAdminPasswordOnlyWhenAccountPredatesBoot(t *testing.T) {
	t.Setenv("APP_ADMIN_PASSWORD", "x")
	for users, want := range map[int]bool{0: false, 1: true} {
		var out bytes.Buffer
		warnLeftoverAdminPassword(slog.New(slog.NewTextHandler(&out, nil)), users)
		if got := strings.Contains(out.String(), "APP_ADMIN_PASSWORD"); got != want {
			t.Errorf("users=%d: warned=%v, want %v", users, got, want)
		}
	}
}
