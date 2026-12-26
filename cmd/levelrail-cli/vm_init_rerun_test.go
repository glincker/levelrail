package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVMInitRerunResumesExistingVM(t *testing.T) {
	e, f := testVM(t)
	bin := filepath.Join(t.TempDir(), "levelrail-linux")
	if err := os.WriteFile(bin, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.failStart = true
	if code, _, _ := runVMCmd(e, nil, "init", "--control-plane-bin", bin); code == 0 {
		t.Fatal("first init must fail")
	}
	f.failStart, f.calls = false, nil
	code, out, errs := runVMCmd(e, nil, "init")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%s", code, out, errs)
	}
	if f.did("create") || f.did("delete") || !f.did("start") || !f.did("copy "+bin) {
		t.Fatalf("calls %v", f.calls)
	}
}
