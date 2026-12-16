package alerting

import (
	"context"
	"testing"
)

func (s renewalStore) DeleteCertStorageValue(_ context.Context, key string) error {
	delete(s, key)
	return nil
}

func TestCertRenewedCapDefersAndPrunes(t *testing.T) {
	ctx := context.Background()
	a := "certificates/acme/a.example.com/a.example.com.crt"
	b := "certificates/acme/b.example.com/b.example.com.crt"
	st := renewalStore{a: renewalPEM(t, 1), b: renewalPEM(t, 2)}
	w := &CertRenewalWatcher{Store: st, MaxEvents: func(context.Context) int { return 1 }}
	scan := func() int {
		t.Helper()
		out, err := w.Scan(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(out)
	}
	scan()
	st[a], st[b] = renewalPEM(t, 3), renewalPEM(t, 4)
	if first, second, third := scan(), scan(), scan(); first != 1 || second != 1 || third != 0 {
		t.Fatalf("capped scans emitted %d, %d, %d, want 1, 1, 0", first, second, third)
	}
	delete(st, b)
	scan()
	if _, ok := st[certRenewedStateKey("b.example.com")]; ok {
		t.Fatal("state of a removed host was kept")
	}
	if _, ok := st[certRenewedStateKey("a.example.com")]; !ok {
		t.Fatal("state of a present host was pruned")
	}
}
