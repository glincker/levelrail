package unused

import (
	"reflect"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

func TestIdleApps(t *testing.T) {
	apps := []App{
		{Name: "old", Stopped: true, LastActive: now.Add(-40 * day)},
		{Name: "older", Stopped: true, LastActive: now.Add(-90 * day)},
		{Name: "recent", Stopped: true, LastActive: now.Add(-5 * day)},
		{Name: "running", Stopped: false, LastActive: now.Add(-400 * day)},
		{Name: "unknown", Stopped: true},
	}
	for _, tc := range []struct {
		name string
		days int
		want []string
	}{
		{"default window", 30, []string{"older", "old"}},
		{"wide window", 60, []string{"older"}},
		{"off", 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, a := range IdleApps(apps, tc.days, now) {
				got = append(got, a.Name)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestFindSecrets(t *testing.T) {
	apps := []App{{Name: "web", SecretConns: []string{"vault-a"}}}
	got := FindSecrets([]string{"vault-a", "vault-b"}, []OwnedSecret{{"web", "K"}, {"gone", "TOKEN"}}, apps)
	want := []Secret{
		{Kind: KindConnection, Name: "vault-b", Reason: ReasonNoReference},
		{Kind: KindOrphanedSecret, Name: "TOKEN", Owner: "gone", Reason: ReasonAppDeleted},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if n := len(FindSecrets(nil, nil, nil)); n != 0 {
		t.Fatalf("empty input gave %d", n)
	}
}

func TestDeadRoutes(t *testing.T) {
	apps := []App{
		{Name: "off", Stopped: true, Domains: []string{"off.example.com"}},
		{Name: "on", Domains: []string{"on.example.com"}},
	}
	got := DeadRoutes(apps, []string{"ON.example.com", "gone.example.com"})
	want := []Route{
		{Domain: "gone.example.com", Reason: ReasonAppDeleted},
		{Domain: "off.example.com", App: "off", Reason: ReasonAppStopped},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestConnFromEnv(t *testing.T) {
	for in, want := range map[string]string{"secret://vault/path#k": "vault", "plain": "", "secret://solo": "solo"} {
		if got := ConnFromEnv(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
