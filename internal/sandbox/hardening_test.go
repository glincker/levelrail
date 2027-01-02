package sandbox

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

const testWait = 5 * time.Second

func isListCall(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Path == "/v1/machines"
}

func TestCreateLockIsPerAccountAndCancellable(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	first := make(chan struct{}, 1)
	first <- struct{}{}
	f := &fakeBox{}
	f.hook = func(_ http.ResponseWriter, r *http.Request) bool {
		if isListCall(r) {
			select {
			case <-first:
				close(entered)
				<-release
			default:
			}
		}
		return false
	}
	svc, one, _ := newTestService(t, f)
	two, err := svc.AddAccount(context.Background(), "two", ProviderInstaBox, testKey)
	if err != nil {
		t.Fatal(err)
	}
	create := func(ctx context.Context, account string) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := svc.CreateBox(ctx, account, "", "", 0, 3600, 3)
			done <- err
		}()
		return done
	}
	wait := func(what string, done <-chan error) error {
		select {
		case err := <-done:
			return err
		case <-time.After(testWait):
			t.Errorf("%s is stuck behind another create", what)
			return nil
		}
	}
	held := create(context.Background(), one)
	<-entered
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := wait("a cancelled create", create(ctx, one)); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled create = %v", err)
	}
	if err := wait("another account", create(context.Background(), two.ID)); err != nil {
		t.Errorf("other account = %v", err)
	}
	close(release)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
}

func TestListHasAnOverallDeadline(t *testing.T) {
	old := listBudget
	listBudget = 50 * time.Millisecond
	t.Cleanup(func() { listBudget = old })
	release := make(chan struct{})
	f := &fakeBox{}
	f.hook = func(_ http.ResponseWriter, r *http.Request) bool {
		if isListCall(r) {
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}
		return false
	}
	svc, acct, _ := newTestService(t, f)
	done := make(chan error, 1)
	go func() {
		_, err := svc.Boxes(context.Background(), acct)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrUnreachable) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(testWait):
		close(release)
		t.Fatal("listing ignored the overall deadline")
	}
}

func TestCreateRetriesALostAnswerWithTheSameIdempotencyKey(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var keys []string
	f := &fakeBox{}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/machines" {
			return false
		}
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) == 1 {
			cancel()
			w.WriteHeader(http.StatusBadGateway)
			return true
		}
		return false
	}
	svc, acct, _ := newTestService(t, f)
	b, err := svc.CreateBox(ctx, acct, "", "", 0, 3600, 3)
	if err != nil || b.ID == "" {
		t.Fatalf("create = %+v %v", b, err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("idempotency keys = %q", keys)
	}
}

func TestCreateRejectsAnswersThatDoNotSayWhatHappened(t *testing.T) {
	for name, answer := range map[string]string{
		"no machine id": `{"id":"op1","machineId":"","state":"succeeded"}`,
		"unknown state": `{"id":"op1","machineId":"m1","state":"paused"}`,
		"no state":      `{"id":"op1","machineId":"m1"}`,
	} {
		f := &fakeBox{}
		f.hook = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method != http.MethodPost {
				return false
			}
			_, _ = w.Write([]byte(answer))
			return true
		}
		svc, acct, _ := newTestService(t, f)
		if b, err := svc.CreateBox(context.Background(), acct, "", "", 0, 3600, 3); !errors.Is(err, ErrUnreachable) {
			t.Errorf("%s: box %+v err %v", name, b, err)
		}
	}
}

type cancelledSecrets struct {
	memSecrets
	cancel context.CancelFunc
}

func (c cancelledSecrets) SetValue(context.Context, string, string, string) error {
	c.cancel()
	return context.Canceled
}

type ctxStore struct{ *memStore }

func (s ctxStore) DeleteSandboxAccount(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.memStore.DeleteSandboxAccount(ctx, id)
}

func TestAddAccountRollsBackAfterTheRequestIsGone(t *testing.T) {
	svc, _, _ := newTestService(t, &fakeBox{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rows := newMemStore()
	svc.store, svc.secrets = ctxStore{rows}, cancelledSecrets{memSecrets{}, cancel}
	if _, err := svc.AddAccount(ctx, "gone", ProviderInstaBox, testKey); err == nil {
		t.Fatal("key was not stored, add must fail")
	}
	if len(rows.rows) != 0 {
		t.Fatalf("account without a key left behind: %+v", rows.rows)
	}
}

func TestPrivatePortAnsweredPublicIsUnpublished(t *testing.T) {
	for _, unpublish := range []int{http.StatusOK, http.StatusBadGateway} {
		var removed []string
		f := &fakeBox{machines: []map[string]any{{"id": "a", "state": "running", "metadata": map[string]any{ManagedKey: ManagedValue}}}}
		f.hook = func(w http.ResponseWriter, r *http.Request) bool {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/machines/a/ports":
				_, _ = w.Write([]byte(`{"url":"https://8080-a.example","access":"public"}`))
			case r.Method == http.MethodDelete && r.URL.Path == "/v1/machines/a/ports/8080" && r.Header.Get("Idempotency-Key") != "":
				removed = append(removed, r.URL.Path)
				w.WriteHeader(unpublish)
				_, _ = w.Write([]byte(`{}`))
			default:
				return false
			}
			return true
		}
		svc, acct, _ := newTestService(t, f)
		p, err := svc.Expose(context.Background(), acct, "a", 8080, "private", "")
		if !errors.Is(err, ErrNotPrivate) || p.Access != "public" || p.URL != "" {
			t.Fatalf("port %+v err %v", p, err)
		}
		if len(removed) == 0 {
			t.Fatal("public port was left published")
		}
		if stuck := strings.Contains(err.Error(), "still be public"); stuck != (unpublish != http.StatusOK) {
			t.Fatalf("unpublish %d: %v", unpublish, err)
		}
	}
}

func TestExposeWithALostReply(t *testing.T) {
	for _, tc := range []struct {
		name          string
		access        string
		lost          int // publish replies dropped before one arrives
		closeStatus   int
		cancel        bool
		want          error
		unconfirmed   bool
		closes, stuck bool
	}{
		{name: "retry answers public", access: "private", lost: 1, closeStatus: http.StatusOK, want: ErrNotPrivate, closes: true},
		{name: "never answers", access: "private", lost: 99, closeStatus: http.StatusOK, want: ErrUnreachable, unconfirmed: true, closes: true},
		{name: "never answers public ask", access: "public", lost: 99, closeStatus: http.StatusOK, want: ErrUnreachable, unconfirmed: true, closes: true},
		{name: "close fails too", access: "private", lost: 99, closeStatus: http.StatusBadRequest, want: ErrUnreachable, unconfirmed: true, closes: true, stuck: true},
		{name: "caller leaves", access: "private", closeStatus: http.StatusOK, cancel: true, want: ErrNotPrivate, closes: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var mu sync.Mutex
			keys, posts, closed := map[string]bool{}, 0, 0
			f := &fakeBox{machines: []map[string]any{{"id": "a", "state": "running", "metadata": map[string]any{ManagedKey: ManagedValue}}}}
			f.hook = func(w http.ResponseWriter, r *http.Request) bool {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.Method == http.MethodPost && r.URL.Path == "/v1/machines/a/ports":
					posts++
					keys[r.Header.Get("Idempotency-Key")] = true
					if posts <= tc.lost {
						panic(http.ErrAbortHandler)
					}
					if tc.cancel {
						cancel()
					}
					_, _ = w.Write([]byte(`{"url":"https://8080-a.example","access":"public"}`))
				case r.Method == http.MethodDelete && r.URL.Path == "/v1/machines/a/ports/8080":
					closed++
					w.WriteHeader(tc.closeStatus)
					_, _ = w.Write([]byte(`{}`))
				default:
					return false
				}
				return true
			}
			svc, acct, _ := newTestService(t, f)
			p, err := svc.Expose(ctx, acct, "a", 8080, tc.access, "")
			mu.Lock()
			defer mu.Unlock()
			if !errors.Is(err, tc.want) || p.URL != "" || p.Unconfirmed != tc.unconfirmed || p.Unpublished == tc.stuck {
				t.Fatalf("port %+v err %v", p, err)
			}
			if len(keys) != 1 || (closed > 0) != tc.closes {
				t.Fatalf("keys %d closes %d", len(keys), closed)
			}
			if strings.Contains(err.Error(), "may still be") != tc.stuck {
				t.Fatalf("message: %v", err)
			}
		})
	}
}

func TestAllowIsPerAccount(t *testing.T) {
	svc, _, _ := newTestService(t, &fakeBox{})
	if svc.Allow("a", 1) != nil || svc.Allow("b", 1) != nil {
		t.Fatal("one account used up another's limit")
	}
	if !errors.Is(svc.Allow("a", 1), ErrRateLimited) {
		t.Fatal("limit not applied")
	}
}

func TestExecPastTheCapIsRefused(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	f := &fakeBox{machines: []map[string]any{{"id": "a", "state": "running", "metadata": map[string]any{ManagedKey: ManagedValue}}}}
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v1/machines/a/exec" {
			return false
		}
		select {
		case entered <- struct{}{}:
			<-release
		default:
		}
		_, _ = w.Write([]byte(`{}`))
		return true
	}
	svc, acct, _ := newTestService(t, f)
	held := make(chan error, 1)
	go func() {
		_, err := svc.Exec(context.Background(), acct, "a", "ls", 0, 1, "")
		held <- err
	}()
	<-entered
	if _, err := svc.Exec(context.Background(), acct, "a", "ls", 0, 1, ""); !errors.Is(err, ErrRateLimited) {
		t.Errorf("second exec = %v", err)
	}
	close(release)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Exec(context.Background(), acct, "a", "ls", 0, 1, ""); err != nil {
		t.Errorf("exec after the first finished = %v", err)
	}
}
