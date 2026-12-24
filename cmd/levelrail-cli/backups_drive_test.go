//go:build !windows

package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBackupsDriveInit(t *testing.T) {
	saved, puts := "/mnt/old", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			var in runtimeSettingWrite
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !in.ConfirmWeakening || in.ExpectValue == nil {
				t.Errorf("write not confirmed or not bound to the old value: %+v %v", in, err)
			}
			puts++
		}
		var value any = saved
		if strings.HasSuffix(r.URL.Path, offlineDriveIDsKey) {
			value = []string{}
		}
		_ = json.NewEncoder(w).Encode(runtimeSettingResource{Value: value})
	}))
	defer srv.Close()
	dir, dataDir := t.TempDir(), t.TempDir()
	device := func(info os.FileInfo) (uint64, bool) {
		if info.Name() == "." {
			return 2, true
		}
		return 1, true
	}
	run := func(extra ...string) (int, string) {
		var out, errOut bytes.Buffer
		args := append([]string{"init", dir, "--data-dir", dataDir, "--api-url", srv.URL, "--token", "test"}, extra...)
		code := runBackupsDriveOn("levelrail-cli", args, &out, &errOut, func(string) (string, bool) { return "", false }, device)
		return code, out.String() + errOut.String()
	}

	code, text := run()
	if code == exitOK || !strings.Contains(text, "/mnt/old now and would become "+dir) || puts != 0 {
		t.Fatalf("code=%d puts=%d text=%s", code, puts, text)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("refused init wrote: %v", entries)
	}
	if code, text = run("--replace"); code != exitOK || puts != 2 {
		t.Fatalf("code=%d puts=%d text=%s", code, puts, text)
	}
}
