package agentaddr

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeSettings struct {
	values   map[string]string
	readErr  error
	writeErr map[string]error
}

func newFakeSettings() *fakeSettings {
	return &fakeSettings{values: map[string]string{}, writeErr: map[string]error{}}
}

func (f *fakeSettings) GetFixitSetting(_ context.Context, key string) (string, bool, error) {
	if f.readErr != nil {
		return "", false, f.readErr
	}
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *fakeSettings) SetFixitSetting(_ context.Context, key, value, _ string, _ time.Time) error {
	if err := f.writeErr[key]; err != nil {
		return err
	}
	f.values[key] = value
	return nil
}

const def = "203.0.113.10"

func start(t *testing.T, s *fakeSettings, def string) *CertHosts {
	t.Helper()
	boot, err := Current(t.Context(), s, def)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewCertHosts(t.Context(), s, def, boot, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func change(t *testing.T, s *fakeSettings, host string) {
	t.Helper()
	if err := Change(t.Context(), s, def, host, "root", time.Now()); err != nil {
		t.Fatal(err)
	}
}

func wantHosts(t *testing.T, c *CertHosts, want ...string) {
	t.Helper()
	if got := c.List(); !slices.Equal(got, want) {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
}

func TestCertHostsKeepReplacedAddresses(t *testing.T) {
	s := newFakeSettings()
	c := start(t, s, def)
	wantHosts(t, c, def)

	change(t, s, "cp.example.com")
	wantHosts(t, c, "cp.example.com", def)
	wantHosts(t, start(t, s, def), "cp.example.com", def)

	change(t, s, "cp2.example.com")
	wantHosts(t, start(t, s, def), "cp2.example.com", def, "cp.example.com")

	// Going back to the default replaces an address too.
	change(t, s, "")
	wantHosts(t, start(t, s, def), def, "cp.example.com", "cp2.example.com")

	// A new environment value is noticed at the next start.
	wantHosts(t, start(t, s, "203.0.113.20"), "203.0.113.20", def, "cp.example.com", "cp2.example.com")
}

func TestCertHostsFailedReadKeepsLastGoodList(t *testing.T) {
	s := newFakeSettings()
	c := start(t, s, def)
	change(t, s, "cp.example.com")
	wantHosts(t, c, "cp.example.com", def)
	s.readErr = errors.New("database is busy")
	wantHosts(t, c, "cp.example.com", def)
}

func TestChangeRefusesWhenTheOldAddressCannotBeKept(t *testing.T) {
	s := newFakeSettings()
	s.writeErr[SettingHistory] = errors.New("disk full")
	if err := Change(t.Context(), s, def, "cp.example.com", "root", time.Now()); err == nil {
		t.Fatal("want an error")
	}
	if v := s.values[SettingHost]; v != "" {
		t.Fatalf("address changed to %q without keeping the old one", v)
	}

	s = newFakeSettings()
	for i := range MaxPast {
		if err := Add(t.Context(), s, fmt.Sprintf("old%d.example.com", i), "root", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := Change(t.Context(), s, def, "cp.example.com", "root", time.Now()); !errors.Is(err, ErrFull) {
		t.Fatalf("err = %v, want ErrFull", err)
	}
}

func TestForget(t *testing.T) {
	s := newFakeSettings()
	c := start(t, s, def)
	change(t, s, "cp.example.com")
	now := time.Now()
	if err := Forget(t.Context(), s, def, "CP.example.com", "root", now); !errors.Is(err, ErrCurrent) {
		t.Fatalf("current: %v", err)
	}
	if err := Forget(t.Context(), s, def, "other.example.com", "root", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if err := Forget(t.Context(), s, def, def, "root", now); err != nil {
		t.Fatal(err)
	}
	wantHosts(t, c, "cp.example.com")
	wantHosts(t, start(t, s, def), "cp.example.com")
}

func TestLoadDropsNamesThatMayNotEnterTheCertificate(t *testing.T) {
	s := newFakeSettings()
	s.values[SettingHistory] = `{"last_used":"0.0.0.0","past":[{"host":"*.example.com"},{"host":"a b"},{"host":"x:9443"},{"host":"Old.example.com"},{"host":"old.example.com"}]}`
	h, err := Load(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.Hosts(); !slices.Equal(got, []string{"old.example.com"}) {
		t.Fatalf("hosts = %v", got)
	}
	if err := Add(t.Context(), s, "*.example.com", "root", time.Now()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wildcard: %v", err)
	}
}

func TestDefaultReplacedByAnEarlierVersionIsKept(t *testing.T) {
	s := newFakeSettings()
	s.values[SettingHost] = "cp.example.com"
	c := start(t, s, def)
	wantHosts(t, c, "cp.example.com", def)
	if err := Forget(t.Context(), s, def, def, "root", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantHosts(t, start(t, s, def), "cp.example.com")

	// A stored empty list means nothing is missing, and loopback is no address servers dial.
	s = newFakeSettings()
	s.values[SettingHost], s.values[SettingHistory] = "cp.example.com", `{"past":[]}`
	wantHosts(t, start(t, s, def), "cp.example.com")
	s = newFakeSettings()
	s.values[SettingHost] = "cp.example.com"
	wantHosts(t, start(t, s, "127.0.0.1"), "cp.example.com")

	// Adding by hand before the first start must not hide the default.
	s = newFakeSettings()
	s.values[SettingHost] = "cp.example.com"
	if err := Add(t.Context(), s, "old_box.example.com", "root", time.Now()); err != nil {
		t.Fatal(err)
	}
	wantHosts(t, start(t, s, def), "cp.example.com", "old_box.example.com", def)
}

func TestUnusableAddressStaysCovered(t *testing.T) {
	const bad = "control plane"
	s := newFakeSettings()
	c, err := NewCertHosts(t.Context(), s, bad, bad, time.Now())
	if !errors.Is(err, ErrCannotKeep) {
		t.Fatalf("err = %v", err)
	}
	if err := Change(t.Context(), s, bad, "cp.example.com", "root", time.Now()); !errors.Is(err, ErrCannotKeep) {
		t.Fatalf("change: %v", err)
	}
	s.values[SettingHost] = "cp.example.com"
	wantHosts(t, c, "cp.example.com", bad)
}

func TestUnusableIPCanBeReplaced(t *testing.T) {
	for old, want := range map[string][]string{"fe80::1%eth0": {"fe80::1"}, "0.0.0.0": nil, "ff02::1": nil} {
		s := newFakeSettings()
		s.values[SettingHost] = old
		if err := Change(t.Context(), s, "", "cp.example.com", "root", time.Now()); err != nil {
			t.Fatalf("%s: %v", old, err)
		}
		h, err := Load(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		if got := h.Hosts(); s.values[SettingHost] != "cp.example.com" || strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("%s: host %q, remembered %v, want %v", old, s.values[SettingHost], got, want)
		}
	}
}

func TestClassify(t *testing.T) {
	known := []string{"cp.example.com", "203.0.113.10", "10.0.0.5"}
	lan := []string{"192.168.1.20", "192.168.1.10"}
	tests := []struct {
		name  string
		dial  Dial
		known []string
		want  Usage
	}{
		{"known name", Dial{ServerName: "CP.example.com", LocalIP: "10.0.0.5"}, known, Usage{UsesKnown, "cp.example.com"}},
		{"other name", Dial{ServerName: "gone.example.com"}, known, Usage{UsesOther, "gone.example.com"}},
		{"unprintable name", Dial{ServerName: "a\x1b[2J"}, known, Usage{Kind: UsesOther}},
		{"known public IP", Dial{LocalIP: "203.0.113.10"}, known, Usage{UsesKnown, "203.0.113.10"}},
		{"mapped IP", Dial{LocalIP: "::ffff:203.0.113.10"}, known, Usage{UsesKnown, "203.0.113.10"}},
		{"private IP may be translated", Dial{LocalIP: "10.0.0.5"}, known, Usage{Kind: UsesUnknownIP}},
		{"private only network", Dial{LocalIP: "192.168.1.10"}, lan, Usage{UsesKnown, "192.168.1.10"}},
		{"unknown IP", Dial{LocalIP: "172.17.0.2"}, known, Usage{Kind: UsesUnknownIP}},
		{"no address", Dial{}, known, Usage{Kind: UsesUnknownIP}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Classify(tt.dial, tt.known); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
