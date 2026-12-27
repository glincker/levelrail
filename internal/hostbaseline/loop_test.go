package hostbaseline

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeSnapshots chan store.NodeSnapshot

func (f fakeSnapshots) SaveNodeSnapshot(ctx context.Context, _ string, s store.NodeSnapshot, _ time.Time) error {
	select {
	case f <- s:
	case <-ctx.Done():
	}
	return nil
}

type fixedInterval time.Duration

func (d fixedInterval) Duration(context.Context, string) time.Duration { return time.Duration(d) }

func TestLoopSavesRepeatedlyAndMarksContainedUnknown(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, sshdConfigPath, "PermitRootLogin no\n")
	saved := make(fakeSnapshots)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	done := make(chan struct{})
	loop := Loop{Store: saved, Settings: fixedInterval(time.Millisecond), Logger: slog.Default(), NodeID: "n1", Root: root}
	go func() { defer close(done); loop.Run(ctx) }()

	next := func() store.NodeSnapshot {
		select {
		case s := <-saved:
			return s
		case <-ctx.Done():
			t.Fatal("no snapshot saved")
			return nil
		}
	}
	if first := next(); !first[SectionSSHD].Known {
		t.Errorf("sshd = %+v, want known", first[SectionSSHD])
	}
	writeFixture(t, root, ".dockerenv", "")
	next() // may have been collected before the marker existed
	for name, s := range next() {
		if s.Known {
			t.Errorf("contained install: section %s is known", name)
		}
	}
	cancel()
	<-done
}
