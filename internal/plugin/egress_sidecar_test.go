package plugin

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

func proxyHarness(t *testing.T) (*harness, *[]egress.Policy) {
	t.Helper()
	h := newHarness(t)
	h.m.cfg.EgressMode = EgressProxy
	h.m.cfg.EgressImage = "registry.example.com/levelrail:v1"
	var pushed []egress.Policy
	h.m.pushFn = func(_ context.Context, _ string, p egress.Policy) error {
		pushed = append(pushed, p)
		return nil
	}
	return h, &pushed
}

func hostRecord() Record {
	return Record{Name: "example", Kind: KindNotificationChannel, RequestedAbilities: []string{AbilityRead}, Image: "registry.example.com/team/example@" + testDigest, OutboundHosts: []string{"hooks.example.com"}}
}

func specNamed(h *harness, name string) (found bool, env map[string]string) {
	for _, s := range h.dk.specs {
		if s.Name == name {
			return true, s.Env
		}
	}
	return false, nil
}

func TestProxyModeStartsSidecarAndInjectsProxyEnv(t *testing.T) {
	h, pushed := proxyHarness(t)
	rec := hostRecord()
	if err := h.m.start(context.Background(), rec, h.m.inst(rec.Name)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := specNamed(h, "ns-egress-proxy"); !ok {
		t.Fatal("sidecar was not created")
	}
	_, env := specNamed(h, "ns-plugin-example")
	if !strings.HasPrefix(env["HTTPS_PROXY"], "http://example:") || !strings.HasSuffix(env["HTTPS_PROXY"], "@ns-egress-proxy:3128") {
		t.Fatalf("HTTPS_PROXY = %q", env["HTTPS_PROXY"])
	}
	if len(*pushed) == 0 {
		t.Fatal("no policy pushed")
	}
	last := (*pushed)[len(*pushed)-1]
	if len(last.Plugins) != 1 || last.Plugins[0].Name != "example" || last.Plugins[0].Hosts[0] != "hooks.example.com" {
		t.Fatalf("policy = %+v", last)
	}
	if strings.Contains(env["HTTPS_PROXY"], last.Plugins[0].SecretHash) {
		t.Fatal("policy leaks into env or the reverse")
	}
	if len(h.dk.isolated) == 0 || !h.dk.isolated[0].Internal {
		t.Fatalf("plugin network is not internal: %+v", h.dk.isolated)
	}
	if len(h.dk.connects) == 0 || !strings.HasPrefix(h.dk.connects[0], "ns-plugins:") {
		t.Fatalf("sidecar not attached to the plugin network: %v", h.dk.connects)
	}
}

func TestProxyModeFailsClosed(t *testing.T) {
	t.Run("push fails", func(t *testing.T) {
		h, _ := proxyHarness(t)
		h.m.pushFn = func(context.Context, string, egress.Policy) error { return errors.New("down") }
		h.m.cfg.StartTimeout = -1
		rec := hostRecord()
		err := h.m.start(context.Background(), rec, h.m.inst(rec.Name))
		if !errors.Is(err, ErrEgressUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if ok, _ := specNamed(h, "ns-plugin-example"); ok {
			t.Fatal("plugin container created without a working proxy")
		}
	})
	t.Run("no image", func(t *testing.T) {
		h, _ := proxyHarness(t)
		h.m.cfg.EgressImage = ""
		rec := hostRecord()
		err := h.m.start(context.Background(), rec, h.m.inst(rec.Name))
		if !errors.Is(err, ErrEgressUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if ok, _ := specNamed(h, "ns-plugin-example"); ok {
			t.Fatal("plugin container created without a proxy image")
		}
	})
}

func TestOpenModeKeepsBridgeAndTurnsICCOff(t *testing.T) {
	h := newHarness(t)
	rec := hostRecord()
	if err := h.m.start(context.Background(), rec, h.m.inst(rec.Name)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := specNamed(h, "ns-egress-proxy"); ok {
		t.Fatal("sidecar created in open mode")
	}
	_, env := specNamed(h, "ns-plugin-example")
	if _, has := env["HTTPS_PROXY"]; has {
		t.Fatal("proxy env set in open mode")
	}
	if len(h.dk.isolated) == 0 || h.dk.isolated[0].Internal || !h.dk.isolated[0].DisableICC || h.dk.isolated[0].Recreate {
		t.Fatalf("open mode network options = %+v", h.dk.isolated)
	}
}

func TestOpenModeAfterRestartReplacesGatewaylessNetwork(t *testing.T) {
	h := newHarness(t)
	h.dk.existingInternal = true
	rec := hostRecord()
	if err := h.m.start(context.Background(), rec, h.m.inst(rec.Name)); err != nil {
		t.Fatal(err)
	}
	if h.dk.existingInternal {
		t.Fatal("gateway-less network survived a switch to open mode across a restart")
	}
	if !h.dk.isolated[0].ReplaceInternal || h.dk.isolated[0].Recreate {
		t.Fatalf("open mode network options = %+v", h.dk.isolated[0])
	}
}

func TestEgressModeDefaultsToOpen(t *testing.T) {
	get := func(map[string]string) func(string) (string, bool) {
		return func(string) (string, bool) { return "", false }
	}
	if c := ConfigFromEnv("ns", "/d", get(nil)); c.EgressMode != "" {
		t.Fatalf("mode = %q", c.EgressMode)
	}
	on := func(k string) (string, bool) {
		if k == EnvEgressMode {
			return " Proxy ", true
		}
		return "", false
	}
	if c := ConfigFromEnv("ns", "/d", on); c.EgressMode != EgressProxy {
		t.Fatalf("mode = %q", c.EgressMode)
	}
}

func TestPrivateDirsAreChownedToTheContainerUser(t *testing.T) {
	h, _ := proxyHarness(t)
	h.m.cfg.UID, h.m.cfg.GID = 0, 0
	type call struct{ uid, gid int }
	var got []call
	h.m.chown = func(_ string, uid, gid int) error {
		got = append(got, call{uid, gid})
		return nil
	}
	rec := hostRecord()
	if err := h.m.start(context.Background(), rec, h.m.inst(rec.Name)); err != nil {
		t.Fatal(err)
	}
	// One chown for the sidecar dir and one for the plugin run dir.
	if len(got) != 2 {
		t.Fatalf("chown calls = %v", got)
	}
	for _, c := range got {
		if c.uid != fallbackUID || c.gid != fallbackUID {
			t.Fatalf("chown to %v, want %d", c, fallbackUID)
		}
	}
	st, err := os.Stat(h.m.egressDir())
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("egress dir = %v, %v", st, err)
	}
}

func TestEgressModeFollowsLiveSettingAndFailsClosed(t *testing.T) {
	h := newHarness(t)
	cur := ""
	h.m.SetEgressModeSource(func() string { return cur })
	for _, tc := range []struct{ set, want string }{
		{"", EgressProxy},
		{"proxy", EgressProxy},
		{"garbage", EgressProxy},
		{" OPEN ", EgressOpen},
		{"proxy", EgressProxy},
	} {
		cur = tc.set
		if got := h.m.EgressMode(); got != tc.want {
			t.Fatalf("setting %q: mode = %q, want %q", tc.set, got, tc.want)
		}
	}
}
