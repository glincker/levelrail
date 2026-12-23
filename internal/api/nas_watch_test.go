package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/nas/synology"
	"github.com/glincker/levelrail/internal/store"
)

// fakeNASAgent answers as one disk and one volume, or not at all.
type fakeNASAgent struct {
	down       bool
	diskStatus int64
}

func (f *fakeNASAgent) dial(context.Context, synology.Config) (synology.Session, error) {
	if f.down {
		return nil, errors.New("timeout")
	}
	return f, nil
}

func (f *fakeNASAgent) Get([]string) (map[string]any, error) {
	return map[string]any{"1.3.6.1.4.1.6574.1.1.0": int64(1)}, nil
}

func (f *fakeNASAgent) Walk(root string) (map[string]any, error) {
	if strings.HasSuffix(root, ".2.1.1") {
		return map[string]any{root + ".2.0": "Disk 1", root + ".5.0": f.diskStatus, root + ".6.0": int64(35)}, nil
	}
	return map[string]any{root + ".2.0": "Volume 1", root + ".3.0": int64(1), root + ".4.0": uint64(50), root + ".5.0": uint64(100)}, nil
}

func (*fakeNASAgent) Close() error { return nil }

func TestNASHealthWatcherAlertsOncePerStateChange(t *testing.T) {
	ctx := context.Background()
	rt, database := newTestRouter(t)
	rt.networkShareSecrets = memNASSecrets{}
	agent := &fakeNASAgent{diskStatus: 1}
	rt.nasDial = agent.dial
	if err := database.SaveNASSNMPHost(ctx, store.NASSNMPHost{Host: "nas.lan", Username: "ro", AuthProtocol: "sha", PrivProtocol: "aes"}); err != nil {
		t.Fatal(err)
	}
	var sent []string
	var fail error
	poll := func(n int) {
		for range n {
			rt.pollNASHealth(ctx, func(_ context.Context, text string) error {
				if fail == nil {
					sent = append(sent, text)
				}
				return fail
			})
		}
	}
	expect := func(want int, last string) {
		t.Helper()
		if len(sent) != want || (want > 0 && !strings.Contains(sent[want-1], last)) {
			t.Fatalf("sent = %q, want %d ending %q", sent, want, last)
		}
	}

	poll(3)
	expect(0, "")
	agent.diskStatus = 5
	poll(1)
	expect(0, "")
	fail = errors.New("channel down")
	poll(1)
	fail = nil
	poll(3)
	expect(1, "critical")
	agent.down = true
	poll(4)
	expect(2, "unknown")
	agent.down, agent.diskStatus = false, 1
	poll(4)
	expect(3, "healthy again")

	samples, err := database.ListNASHealthSamples(ctx, "nas.lan", 100)
	if err != nil || len(samples) != 16 {
		t.Fatalf("samples = %d, %v", len(samples), err)
	}
	if err := database.DeleteNASSNMPHost(ctx, "nas.lan"); err != nil {
		t.Fatal(err)
	}
	if left, err := database.ListNASHealthSamples(ctx, "nas.lan", 100); err != nil || len(left) != 0 {
		t.Fatalf("history left = %d, %v", len(left), err)
	}
}
