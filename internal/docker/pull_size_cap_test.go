package docker

import (
	"errors"
	"testing"
)

func TestCapPullEventsCancelsPastLimit(t *testing.T) {
	t.Cleanup(func() { SetPullSizeCapMB(0) })
	var cause error
	cancel := func(err error) { cause = err }

	SetPullSizeCapMB(0)
	if capPullEvents(nil, cancel) != nil {
		t.Fatal("cap off must leave a nil callback nil")
	}
	SetPullSizeCapMB(1)
	var seen int
	wrapped := capPullEvents(func(PullEvent) { seen++ }, cancel)
	wrapped(PullEvent{BytesTotal: 1 << 19})
	if cause != nil {
		t.Fatalf("under the cap cancelled: %v", cause)
	}
	wrapped(PullEvent{BytesTotal: 2 << 20})
	if !errors.Is(cause, ErrPullTooLarge) || seen != 2 {
		t.Fatalf("cause %v seen %d, want ErrPullTooLarge and both events passed on", cause, seen)
	}
}
