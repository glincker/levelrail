package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeBrokerSrc []store.AppBroker

func (f fakeBrokerSrc) ListAppBrokers(context.Context, string) ([]store.AppBroker, error) {
	return f, nil
}

func TestBrokerEnvGivesPlaceholderOnly(t *testing.T) {
	c := &Controller{serviceName: "web"}
	WithCredentialBroker(fakeBrokerSrc{{Name: "openai", SecretName: "REAL_SECRET_NAME", BaseURLEnv: "OPENAI_BASE_URL", KeyEnv: "OPENAI_API_KEY"}}, func(context.Context) (string, int) { return "img", 18400 })(c)
	env, err := c.brokerEnv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if env["OPENAI_API_KEY"] != brokerDummyKey || env["OPENAI_BASE_URL"] != "http://127.0.0.1:18400/openai" {
		t.Errorf("env = %v", env)
	}
}

func TestDropBrokeredSecretsRemovesOverlap(t *testing.T) {
	c := &Controller{serviceName: "web"}
	WithCredentialBroker(fakeBrokerSrc{{Name: "a", SecretName: "TOKEN", KeyEnv: "OTHER"}}, func(context.Context) (string, int) { return "", 1 })(c)
	env := map[string]string{"TOKEN": "real", "KEEP": "x"}
	_ = c.dropBrokeredSecrets(context.Background(), env, &store.DesiredService{SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}})
	if _, ok := env["TOKEN"]; ok || env["KEEP"] != "x" {
		t.Errorf("env = %v", env)
	}
}

// execRuntime records the stdin of the broker credential exec. It has no archive copy, so a copy
// based delivery would fail here the way it does on a read-only rootfs.
type execRuntime struct {
	*fakeRuntime
	cmds   [][]string
	stdins []string
	err    error
}

func (e *execRuntime) ExecWithInput(_ context.Context, _ string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	if e.err != nil {
		return nil, e.err
	}
	b, _ := io.ReadAll(stdin)
	e.cmds = append(e.cmds, cmd)
	e.stdins = append(e.stdins, string(b))
	return io.NopCloser(strings.NewReader("")), nil
}

func newBrokerCtrl(t *testing.T, secret string) (*Controller, *execRuntime, *fakeRuntime) {
	t.Helper()
	fr := newFakeRuntime(0)
	fr.containers["web"] = &docker.ContainerState{ID: "app1", Name: "web", Running: true}
	fr.exitStates = map[string]*docker.ExitState{"web": {StartedAt: time.Unix(1000, 0)}}
	er := &execRuntime{fakeRuntime: fr}
	src := fakeBrokerSrc{{Name: "openai", Upstream: "https://api.openai.com/v1", Header: "Authorization", ValuePrefix: "Bearer ", SecretName: "OPENAI_KEY"}}
	c := New("web", &fakeStore{}, er, WithSecretResolver(newFakeSecretResolver(map[string]string{"web/OPENAI_KEY": secret})),
		WithCredentialBroker(src, func(context.Context) (string, int) { return "img", 18400 }))
	return c, er, fr
}

func TestBrokerSecretIsDeliveredOnStdinNeverInTheSpec(t *testing.T) {
	const probe = "sk-live-do-not-leak"
	c, er, fr := newBrokerCtrl(t, probe)
	routes, _ := c.brokerSrc.ListAppBrokers(context.Background(), "web")
	if reason, err := c.ensureBroker(context.Background(), "web", docker.ContainerState{}, routes); err != nil {
		t.Fatalf("ensure: %s %v", reason, err)
	}
	spec := []byte(fmt.Sprintf("%+v", fr.lastCreateSpec))
	if bytes.Contains(spec, []byte(probe)) {
		t.Fatal("secret value is in the container spec")
	}
	if fr.lastCreateSpec.Resources == nil || fr.lastCreateSpec.Resources.MemoryBytes <= 0 || fr.lastCreateSpec.Resources.NanoCPUs <= 0 {
		t.Errorf("proxy has no limits: %+v", fr.lastCreateSpec.Resources)
	}
	if len(er.stdins) != 1 || !strings.Contains(er.stdins[0], probe) {
		t.Fatalf("stdin deliveries = %v", er.stdins)
	}
	if got := strings.Join(er.cmds[0], " "); strings.Contains(got, probe) || !strings.Contains(got, "ingest "+brokerSecretDir) {
		t.Errorf("exec command = %q", got)
	}
	// Unchanged secrets are not pushed again.
	if _, err := c.ensureBroker(context.Background(), "web", *fr.containers["web-broker"], routes); err != nil {
		t.Fatal(err)
	}
	if len(er.stdins) != 1 {
		t.Errorf("secret pushed again without a change: %d", len(er.stdins))
	}
}

func TestBrokerDeliveryFailureNamesNoValue(t *testing.T) {
	const probe = "sk-live-do-not-leak"
	c, er, _ := newBrokerCtrl(t, probe)
	er.err = errors.New("exec refused " + probe)
	routes, _ := c.brokerSrc.ListAppBrokers(context.Background(), "web")
	_, err := c.ensureBroker(context.Background(), "web", docker.ContainerState{}, routes)
	if err == nil || strings.Contains(err.Error(), probe) || !strings.Contains(err.Error(), "exec refused") {
		t.Fatalf("err = %v", err)
	}
}

func TestBrokerRecreatedWhenAppRestartsWithSameID(t *testing.T) {
	c, _, fr := newBrokerCtrl(t, "v")
	routes, _ := c.brokerSrc.ListAppBrokers(context.Background(), "web")
	if _, err := c.ensureBroker(context.Background(), "web", docker.ContainerState{}, routes); err != nil {
		t.Fatal(err)
	}
	before := fr.createCalls
	fr.exitStates["web"].StartedAt = time.Unix(2000, 0)
	if _, err := c.ensureBroker(context.Background(), "web", *fr.containers["web-broker"], routes); err != nil {
		t.Fatal(err)
	}
	if fr.createCalls != before+1 {
		t.Errorf("creates = %d, want a recreate after the app restarted", fr.createCalls-before)
	}
}

type failingBrokerSrc struct{}

func (failingBrokerSrc) ListAppBrokers(context.Context, string) ([]store.AppBroker, error) {
	return nil, errors.New("db down")
}

func TestDropBrokeredSecretsReturnsListError(t *testing.T) {
	c := &Controller{serviceName: "web"}
	WithCredentialBroker(failingBrokerSrc{}, func(context.Context) (string, int) { return "", 1 })(c)
	env := map[string]string{"TOKEN": "real"}
	err := c.dropBrokeredSecrets(context.Background(), env, &store.DesiredService{SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}})
	if err == nil {
		t.Fatal("list error was swallowed")
	}
}

type mutableBrokerSrc struct{ rows []store.AppBroker }

func (m *mutableBrokerSrc) ListAppBrokers(context.Context, string) ([]store.AppBroker, error) {
	return m.rows, nil
}

func TestRemovingARouteRestoresTheAppSecretEnv(t *testing.T) {
	src := &mutableBrokerSrc{rows: []store.AppBroker{{Name: "a", SecretName: "TOKEN", KeyEnv: "OTHER"}}}
	c := &Controller{serviceName: "web"}
	WithCredentialBroker(src, func(context.Context) (string, int) { return "", 1 })(c)
	desired := &store.DesiredService{SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}}
	env := map[string]string{"TOKEN": "real"}
	if err := c.dropBrokeredSecrets(context.Background(), env, desired); err != nil || env["TOKEN"] != "" {
		t.Fatalf("with route: env=%v err=%v", env, err)
	}
	src.rows = nil
	env = map[string]string{"TOKEN": "real"}
	if err := c.dropBrokeredSecrets(context.Background(), env, desired); err != nil || env["TOKEN"] != "real" {
		t.Errorf("after removal: env=%v err=%v", env, err)
	}
}

func TestWithBrokerHostsReportsOnlyAddedHosts(t *testing.T) {
	c := &Controller{serviceName: "web"}
	WithCredentialBroker(fakeBrokerSrc{
		{Name: "a", Upstream: "https://api.openai.com/v1"},
		{Name: "b", Upstream: "https://already.example.com"},
	}, func(context.Context) (string, int) { return "", 1 })(c)
	pol := &store.ServiceEgressPolicy{Allow: []store.ServiceEgressAllow{{Host: "already.example.com", Port: 443}}}
	got, added := c.withBrokerHosts(context.Background(), pol)
	if len(added) != 1 || added[0] != "api.openai.com:443" {
		t.Errorf("added = %v", added)
	}
	if len(pol.Allow) != 1 || len(got.Allow) != 3 {
		t.Errorf("stored policy changed or result wrong: %d, %d", len(pol.Allow), len(got.Allow))
	}
}

func TestBrokerMemoryLimitFollowsSetting(t *testing.T) {
	c := &Controller{}
	if got := c.brokerMemory(context.Background()); got != defaultBrokerMemMB {
		t.Fatalf("default = %d", got)
	}
	c.brokerMemMiB = func(context.Context) int { return 512 }
	if got := c.brokerMemory(context.Background()); got != 512 {
		t.Fatalf("setting = %d", got)
	}
	spec, err := brokerSidecarSpec("t", "id", "s", "img", 18400, 512, nil, "cfg")
	if err != nil || spec.Resources.MemoryBytes != 512<<20 {
		t.Fatalf("spec memory = %v err %v", spec.Resources, err)
	}
	if brokerConfigHash("i", 1, 64, "a", nil) == brokerConfigHash("i", 1, 512, "a", nil) {
		t.Fatal("memory change must recreate the broker")
	}
}
