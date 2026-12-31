package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

func TestVMOpen(t *testing.T) {
	e, f := testVM(t)
	var opened []string
	old := openBrowserFunc
	t.Cleanup(func() { openBrowserFunc = old })
	openBrowserFunc = func(_ context.Context, u string) error {
		opened = append(opened, u)
		return nil
	}
	if err := vmruntime.Save(e.settingsPath, vmruntime.Settings{DashboardPort: 8080}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	f.status = "Stopped"
	if err := e.open(context.Background(), false, &out); err == nil || !strings.Contains(err.Error(), "vm start") || len(opened) != 0 {
		t.Fatalf("stopped: %v %v", err, opened)
	}
	f.status = "Running"
	if err := e.open(context.Background(), false, &out); err != nil || len(opened) != 1 || strings.Contains(opened[0], "#") {
		t.Fatalf("running: %v %v", err, opened)
	}
}
