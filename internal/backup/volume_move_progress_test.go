package backup

import (
	"context"
	"testing"
)

func TestMoveVolumeProgressCountsBytes(t *testing.T) {
	var copied int
	ctx := WithByteCounter(context.Background(), func(n int) { copied += n })
	restorer := &moveTestRestorer{}
	if err := MoveVolume(ctx, &moveTestArchiver{content: "0123456789"}, restorer, "app-web-data"); err != nil {
		t.Fatalf("MoveVolume() error = %v", err)
	}
	if copied != 10 || restorer.gotBody != "0123456789" {
		t.Errorf("copied = %d, body = %q, want 10 bytes passed through", copied, restorer.gotBody)
	}
}
