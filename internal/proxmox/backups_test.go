package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBackupsStateFromFilesAndTasks(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data string
		switch {
		case strings.HasSuffix(r.URL.Path, "/tasks"):
			data = `[{"id":"101","status":"command failed","starttime":999500}]`
		case strings.HasSuffix(r.URL.Path, "/content"):
			data = `[{"vmid":100,"ctime":999000},{"vmid":101,"ctime":999000},{"vmid":102,"ctime":1000}]`
		case strings.HasSuffix(r.URL.Path, "/storage"):
			data = `[{"storage":"nas"}]`
		default:
			data = `[{"type":"node","node":"pve"},{"type":"qemu","vmid":100,"node":"pve"},{"type":"qemu","vmid":101,"node":"pve"},{"type":"lxc","vmid":102,"node":"pve"},{"type":"lxc","vmid":103,"node":"pve"}]`
		}
		_, _ = fmt.Fprintf(w, `{"data":%s}`, data)
	}))
	defer srv.Close()
	c := New(Config{URL: srv.URL}, 5*time.Second)
	c.http = srv.Client()
	got, err := c.Backups(context.Background(), time.Hour, 10, now)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{BackupOK, BackupFailed, BackupStale, BackupMissing}
	for i, g := range got.Guests {
		if g.State != want[i] {
			t.Fatalf("guest %d state = %s, want %s", g.VMID, g.State, want[i])
		}
	}
	if len(got.Guests) != len(want) || len(got.Failed) != 1 {
		t.Fatalf("backups = %+v", got)
	}
}
