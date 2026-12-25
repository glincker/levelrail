package runtimesettings

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type brokenStore struct{ *fakeStore }

func (brokenStore) ListRuntimeSettings(context.Context) ([]store.RuntimeSettingRow, error) {
	return nil, errors.New("database is locked")
}

func TestSavedReportsUnknownValues(t *testing.T) {
	ctx := t.Context()
	broken := New(brokenStore{newFakeStore()}, envOf(map[string]string{"APP_INGRESS_TRUSTED_PROXIES": "10.0.0.0/8"}))
	if _, ok, err := broken.SavedList(ctx, KeyIngressTrustedProxies); err == nil || ok {
		t.Errorf("load error: ok %v err %v, want an error", ok, err)
	}
	fs := newFakeStore()
	fs.rows[KeyIngressTrustedProxies] = store.RuntimeSettingRow{Key: KeyIngressTrustedProxies, Value: `["0.0.0.0/0"]`}
	if _, ok, err := New(fs, envOf(nil)).Saved(ctx, KeyIngressTrustedProxies); err == nil || ok {
		t.Errorf("invalid row: ok %v err %v, want an error", ok, err)
	}
	if _, ok, err := New(newFakeStore(), envOf(nil)).Saved(ctx, KeyIngressTrustedProxies); err != nil || ok {
		t.Errorf("nothing saved: ok %v err %v", ok, err)
	}
}

func TestWeakensOnResetWithoutEnvSeed(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		want       bool
	}{
		{KeyAdvisoryFeed, `"https://feed.example.com/a.json"`, true},
		{KeyFirewallSSHPorts, `["2222"]`, true},
		{KeyFirewallSSHPorts, `["22"]`, false},
		{KeySecretReveal, `"disabled"`, true},
		{KeySecretReveal, `"allow"`, false},
	} {
		svc := New(newFakeStore(), envOf(nil))
		if _, err := svc.Set(t.Context(), tc.key, raw(tc.value), "test"); err != nil {
			t.Fatal(err)
		}
		if got := svc.WeakensOnReset(t.Context(), tc.key); got != tc.want {
			t.Errorf("reset of %s=%s weakens = %v, want %v", tc.key, tc.value, got, tc.want)
		}
	}
}
