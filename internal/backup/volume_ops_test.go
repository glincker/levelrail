package backup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestVolumeOpsLocal(t *testing.T) {
	ctx := context.Background()
	rt := &fakeNodeRuntime{volumes: []string{"v1"}}
	ops := NewLocalVolumeOps(rt)

	rc, err := ops.Archive(ctx, "node-2", "v1")
	if err != nil {
		t.Fatalf("Archive: %v", err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "node-bytes" {
		t.Errorf("archive = %q", b)
	}

	if err := ops.Restore(ctx, "", "v1", strings.NewReader(string(make([]byte, 2*tarBlockBytes)))); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	size, err := ops.Usage(ctx, "", "v1")
	if err != nil || size != 0 {
		t.Errorf("Usage = %d, %v", size, err)
	}
	if _, err := ops.Usage(ctx, "", "gone"); err == nil {
		t.Error("Usage of a missing volume succeeded")
	}
	if _, err := (&LocalVolumeOps{}).Usage(ctx, "", "v1"); !errors.Is(err, ErrVolumeUsageUnavailable) {
		t.Errorf("no lister: err = %v", err)
	}
	if _, err := (&LocalVolumeOps{}).Archive(ctx, "", "v1"); err == nil {
		t.Error("Archive without archiver succeeded")
	}
}
