package hostactions

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/store"
)

type memStore struct{ undos []store.AccountUndo }

func (m *memStore) SeeAccountSubjects(_ context.Context, _ string, _ []string, _ string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (m *memStore) SaveAccountUndo(_ context.Context, u store.AccountUndo) error {
	m.undos = append(m.undos, u)
	return nil
}
func (m *memStore) ListAccountUndos(context.Context) ([]store.AccountUndo, error) {
	return m.undos, nil
}
func (m *memStore) DeleteAccountUndo(context.Context, string) (bool, error) {
	m.undos = nil
	return true, nil
}

func testKey(t *testing.T) (string, string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))), ssh.FingerprintSHA256(k)
}

func TestRemoveKeyRevertsAfterWindowAndKeepsLastKey(t *testing.T) {
	root := t.TempDir()
	one, fpOne := testKey(t)
	two, fpTwo := testKey(t)
	file := filepath.Join(root, "home/ada/.ssh/authorized_keys")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{file: one + "\n" + two + "\n", filepath.Join(root, "etc/passwd"): "ada:x:1000:1000::/home/ada:/bin/sh\n"} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := &Accounts{Store: &memStore{}, Root: root, Window: func(context.Context) time.Duration { return -time.Second }}
	ctx := context.Background()
	if _, err := a.RemoveKey(ctx, "n", "ada", fpOne); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RemoveKey(ctx, "n", "ada", fpTwo); !errors.Is(err, ErrLastKey) {
		t.Fatalf("removing the last key = %v", err)
	}
	if err := a.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(file) //nolint:gosec // file in the test temp dir
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), one) || !strings.Contains(string(got), two) {
		t.Fatalf("after revert: %q", got)
	}
}

func TestLockUndoKeepsTheEarlierExpiry(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{ //nolint:gosec // made-up accounts, no passwords
		"etc/passwd": "ada:x:1000:1000::/home/ada:/bin/sh\nbob:x:1001:1001::/home/bob:/bin/sh\n",
		"etc/shadow": "ada:*:19000:0:99999:7::19500:\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var ran []string
	a := &Accounts{Store: &memStore{}, Root: root, Window: func(context.Context) time.Duration { return -time.Second },
		Run: func(_ context.Context, name string, args ...string) error {
			ran = append(ran, name+" "+strings.Join(args, " "))
			return nil
		}}
	ctx := context.Background()
	if _, err := a.Lock(ctx, "n", "bob"); !errors.Is(err, ErrExpiryUnknown) || len(ran) != 0 {
		t.Fatalf("lock with an unknown expiry = %v, ran %v", err, ran)
	}
	for range 2 {
		if _, err := a.Lock(ctx, "n", "ada"); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"usermod --expiredate 1 ada", "usermod --expiredate 19500 ada"}
	if strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Fatalf("ran %q, want %q", ran, want)
	}
}
