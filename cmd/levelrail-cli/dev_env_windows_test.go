//go:build windows

package main

import (
	"slices"
	"strings"
	"testing"
)

// Windows env names ignore case, so a differently cased APP_DEV_MODE would still reach the server.
func TestDevChildEnvDropsNamesInAnyCase(t *testing.T) {
	base := []string{"App_Dev_Mode=1", "app_admin_password=x", "App_Data_Dir=elsewhere", "Path=C:\\Windows"}
	got := devChildEnv(base, devEnvConfig{DataDir: "d"})
	for _, kv := range base[:3] {
		if slices.Contains(got, kv) {
			t.Errorf("%s was passed through", strings.SplitN(kv, "=", 2)[0])
		}
	}
	if !slices.Contains(got, base[3]) {
		t.Error("unrelated variable dropped")
	}
	t.Setenv("App_Data_Dir", "elsewhere")
	for _, kv := range controlPlaneEnv("d") {
		if strings.HasSuffix(kv, "=elsewhere") {
			t.Errorf("%s was passed through", kv)
		}
	}
}
