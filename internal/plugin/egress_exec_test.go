package plugin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

// execDocker records exec calls the way the real client would receive them.
type execDocker struct {
	*fakeDocker
	cmds   [][]string
	stdins []string
	reply  string
}

func (d *execDocker) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(stdin)
	d.cmds = append(d.cmds, cmd)
	d.stdins = append(d.stdins, string(b))
	return io.NopCloser(strings.NewReader(d.reply)), nil
}

func execHarness(t *testing.T) (*harness, *execDocker) {
	t.Helper()
	h := newHarness(t)
	h.m.cfg.EgressMode = EgressProxy
	h.m.cfg.EgressImage = "registry.example.com/levelrail:v1"
	h.m.cfg.EgressControl = EgressControlExec
	ed := &execDocker{fakeDocker: h.dk}
	h.m.docker = ed
	h.m.pushFn, h.m.denialsFn = h.m.execPush, h.m.execDenials
	return h, ed
}

func TestEgressControlDefaultsToSocketAndNeedsExactValue(t *testing.T) {
	get := func(v string) func(string) (string, bool) {
		return func(k string) (string, bool) { return v, k == EnvEgressControl }
	}
	for _, v := range []string{"", "tcp", "0.0.0.0:3128", "socket"} {
		if c := ConfigFromEnv("ns", t.TempDir(), get(v)); c.EgressControl != "" {
			t.Fatalf("%q must keep the socket default, got %q", v, c.EgressControl)
		}
	}
	if c := ConfigFromEnv("ns", t.TempDir(), get("exec")); c.EgressControl != EgressControlExec {
		t.Fatal("exec was not honoured")
	}
	h, _ := proxyHarness(t)
	_, _ = h.m.sidecarSpec(), 0
	if h.m.execControl() || h.m.sidecarSpec().Env[egress.EnvPolicySocket] != "/run/egress/policy.sock" {
		t.Fatal("default sidecar must keep the bind mounted socket")
	}
}

func TestExecControlPushesPolicyWithoutSecretsAndNoListener(t *testing.T) {
	h, ed := execHarness(t)
	rec := hostRecord()
	if err := h.m.start(context.Background(), rec, h.m.inst(rec.Name)); err != nil {
		t.Fatal(err)
	}
	if len(ed.cmds) == 0 {
		t.Fatal("policy was not pushed through exec")
	}
	if got := strings.Join(ed.cmds[0], " "); got != "/app/levelrail plugin-egress push" {
		t.Fatalf("cmd = %q", got)
	}
	var side map[string]string
	for _, s := range h.dk.specs {
		if s.Name == "ns-egress-proxy" {
			side = s.Env
			if len(s.Ports) != 0 {
				t.Fatalf("sidecar must publish no ports: %+v", s.Ports)
			}
		}
	}
	if side[egress.EnvPolicySocket] != "/tmp/policy.sock" {
		t.Fatalf("socket env = %q", side[egress.EnvPolicySocket])
	}
	_, env := specNamed(h, "ns-plugin-example")
	secret := strings.TrimPrefix(env["HTTPS_PROXY"], "http://example:")
	secret = secret[:strings.Index(secret, "@")]
	if secret == "" || strings.Contains(ed.stdins[0], secret) {
		t.Fatal("the proxy secret must never travel in the policy")
	}
	if !strings.Contains(ed.stdins[0], "hooks.example.com") {
		t.Fatalf("policy body = %s", ed.stdins[0])
	}
}

func TestExecControlFailsClosedWithoutExecCapability(t *testing.T) {
	h, _ := execHarness(t)
	h.m.docker = h.dk
	h.m.cfg.StartTimeout = -1
	rec := hostRecord()
	err := h.m.start(context.Background(), rec, h.m.inst(rec.Name))
	if !errors.Is(err, ErrEgressUnavailable) {
		t.Fatalf("want ErrEgressUnavailable, got %v", err)
	}
}

func TestExecControlReadsDenials(t *testing.T) {
	h, ed := execHarness(t)
	rec := hostRecord()
	if err := h.m.start(context.Background(), rec, h.m.inst(rec.Name)); err != nil {
		t.Fatal(err)
	}
	ed.reply = `[{"plugin":"example","reason":"host_not_allowed","count":2}]`
	rows, err := h.m.execDenials(context.Background(), "", h.m.cfg.DenialsTimeout+1)
	if err != nil || len(rows) != 1 || rows[0].Plugin != "example" {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	if !bytes.Equal([]byte(strings.Join(ed.cmds[len(ed.cmds)-1], " ")), []byte("/app/levelrail plugin-egress denials")) {
		t.Fatal("wrong denials command")
	}
}
