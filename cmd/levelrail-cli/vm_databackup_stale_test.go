package main

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/databackup"
)

// listRunner answers the guest's docker listing with one volume that appeared after the person was asked.
type listRunner struct {
	vmRunner
	calls []string
}

func (r *listRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	line := strings.Join(args, " ")
	r.calls = append(r.calls, line)
	switch {
	case strings.Contains(line, "volume ls"):
		return []byte("late\n"), nil
	case strings.Contains(line, "volume inspect"):
		return []byte(`[{"Name":"late","Driver":"local","Mountpoint":"/v/late"}]`), nil
	case strings.Contains(line, " du "):
		return []byte("1\t/v/late\n"), nil
	}
	return nil, nil
}

func TestCopyDataUsesTheListReadAfterStopping(t *testing.T) {
	dir := t.TempDir()
	r := &listRunner{}
	e := &vmEnv{runner: r, dataDir: dir, exportPath: dir + "/out.tar"}
	var inv databackup.Inventory
	var archive bytes.Buffer
	tw := tar.NewWriter(&archive)
	plan := databackup.Plan{Run: e.guestRunner}
	if err := e.copyData(context.Background(), plan, &inv, tw, dir, func(context.Context) error { return nil }, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(inv.Volumes) != 1 || inv.Volumes[0].Name != "late" {
		t.Fatalf("stale list: %+v", inv)
	}
	stop, list := -1, -1
	for i, c := range r.calls {
		if stop < 0 && strings.Contains(c, "systemctl stop") {
			stop = i
		}
		if list < 0 && strings.Contains(c, "volume ls") {
			list = i
		}
	}
	if stop < 0 || list < stop {
		t.Fatalf("list read before the server stopped: %v", r.calls)
	}
}
