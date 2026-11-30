package k8srelay

import (
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLimitsFromEnv(t *testing.T) {
	l, err := LimitsFromEnv(envMap(nil))
	if err != nil || l != DefaultLimits() {
		t.Fatalf("defaults: %v", err)
	}
	l, err = LimitsFromEnv(envMap(map[string]string{
		"APP_K8S_RELAY_MAX_INFLIGHT": "3", "APP_K8S_RELAY_RPS": "2.5", "APP_K8S_RELAY_REQUEST_TIMEOUT": "7s",
		"APP_K8S_RELAY_MAX_REQUEST_BYTES": "100", "APP_K8S_RELAY_MAX_CONTAINERS": "2",
	}))
	if err != nil || l.MaxInflight != 3 || l.RPS != 2.5 || l.RequestTimeout != 7*time.Second || l.MaxRequestBytes != 100 || l.Pod.MaxContainers != 2 {
		t.Fatalf("overrides: %+v %v", l, err)
	}
	for _, bad := range []map[string]string{
		{"APP_K8S_RELAY_MAX_INFLIGHT": "x"}, {"APP_K8S_RELAY_MAX_INFLIGHT": "0"},
		{"APP_K8S_RELAY_RPS": "-1"}, {"APP_K8S_RELAY_RPS": "NaN"}, {"APP_K8S_RELAY_RPS": "Inf"}, {"APP_K8S_RELAY_RPS": "+Inf"}, {"APP_K8S_RELAY_REQUEST_TIMEOUT": "soon"}, {"APP_K8S_RELAY_MAX_URL_BYTES": "-5"},
	} {
		if _, err := LimitsFromEnv(envMap(bad)); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	c, err := ConfigFromEnv(envMap(map[string]string{
		"APP_K8S_RELAY_NAMESPACES": "apps, web ,", "APP_K8S_RELAY_WRITES": "true",
	}))
	if err != nil || len(c.Namespaces) != 2 || !c.Writes || c.ClusterRead {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []map[string]string{
		{"APP_K8S_RELAY_NAMESPACES": "Bad"}, {"APP_K8S_RELAY_WRITES": "maybe"},
	} {
		if _, err := ConfigFromEnv(envMap(bad)); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
