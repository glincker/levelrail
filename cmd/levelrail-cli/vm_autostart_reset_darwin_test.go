package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestVMResetTurnsTheLoginItemOff(t *testing.T) {
	e, _ := runningVM(t)
	plist := e.autostartPlist()
	if err := os.MkdirAll(filepath.Dir(plist), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := e.reset(context.Background(), false, false, &out); err != nil {
		t.Fatal(err)
	}
	if e.autostartOn() {
		t.Fatal("the login item is still there")
	}
}
