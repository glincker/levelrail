package application

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/credbroker"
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

func TestBrokerSidecarSpecCarriesNoSecretValue(t *testing.T) {
	routes := []credbroker.Route{{Name: "openai", Upstream: "https://api.openai.com/v1", Header: "Authorization", ValuePrefix: "Bearer "}}
	spec, err := brokerSidecarSpec("web", "abc123", "img", 18400, routes, "cfg")
	if err != nil {
		t.Fatal(err)
	}
	if spec.NetworkMode != "container:abc123" || !spec.Hardened || spec.Name != "web-broker" {
		t.Errorf("spec = %+v", spec)
	}
	for k, v := range spec.Env {
		if strings.Contains(strings.ToLower(k+v), "sk-") {
			t.Errorf("env %s looks like a key", k)
		}
	}
}

func TestDropBrokeredSecretsRemovesOverlap(t *testing.T) {
	c := &Controller{serviceName: "web"}
	WithCredentialBroker(fakeBrokerSrc{{Name: "a", SecretName: "TOKEN", KeyEnv: "OTHER"}}, func(context.Context) (string, int) { return "", 1 })(c)
	env := map[string]string{"TOKEN": "real", "KEEP": "x"}
	c.dropBrokeredSecrets(context.Background(), env, &store.DesiredService{SecretEnv: []store.SecretEnvRef{{Name: "TOKEN"}}})
	if _, ok := env["TOKEN"]; ok || env["KEEP"] != "x" {
		t.Errorf("env = %v", env)
	}
}
