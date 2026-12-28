package dbaccess

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type gatedRedisExec struct {
	mu       sync.Mutex
	commands []string
	entered  chan struct{}
	gate     chan struct{}
	once     sync.Once
}

func (x *gatedRedisExec) ExecWithInput(_ context.Context, _ string, _ []string, stdin io.Reader) (io.ReadCloser, error) {
	b, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	cmd := string(b)
	if strings.HasPrefix(cmd, "ACL SETUSER app reset on") {
		x.once.Do(func() {
			close(x.entered)
			<-x.gate
		})
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.commands = append(x.commands, cmd)
	out := ""
	if cmd == "ACL LIST\n" {
		out = "user app on ~* +@read\n"
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

type memRedisLedger struct {
	mu  sync.Mutex
	acl RedisACL
}

func (l *memRedisLedger) PutRedisACL(_ context.Context, a RedisACL) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.acl = a
	return nil
}

func (l *memRedisLedger) ListRedisACLs(context.Context, string) ([]RedisACL, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return []RedisACL{l.acl}, nil
}

func (l *memRedisLedger) DeleteRedisACL(context.Context, string, string) error { return nil }

func TestRedisRotateCannotReenableConcurrentlyDisabledLogin(t *testing.T) {
	ctx := context.Background()
	x := &gatedRedisExec{entered: make(chan struct{}), gate: make(chan struct{})}
	ledger := &memRedisLedger{acl: RedisACL{Database: "lockdb", Role: "app", Preset: PresetReadOnly, Enabled: true}}
	r := Redis{Exec: x, ContainerID: "c1", Database: "lockdb", Ledger: ledger}

	rotated, disabled := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := r.Rotate(ctx, "app")
		rotated <- err
	}()
	<-x.entered
	go func() { disabled <- r.SetLogin(ctx, "app", false) }()
	// The disable must wait for the rotate; give it the chance to overtake.
	select {
	case err := <-disabled:
		disabled <- err
	case <-time.After(100 * time.Millisecond):
	}
	close(x.gate)
	if err := <-rotated; err != nil {
		t.Fatal(err)
	}
	if err := <-disabled; err != nil {
		t.Fatal(err)
	}

	if ledger.acl.Enabled {
		t.Error("ledger has the login enabled after it was disabled")
	}
	last := ""
	for _, c := range x.commands {
		if strings.HasPrefix(c, "ACL SETUSER ") {
			last = c
		}
	}
	if !strings.HasPrefix(last, "ACL SETUSER app reset off") {
		t.Errorf("last SETUSER = %q, want off", last)
	}
}
