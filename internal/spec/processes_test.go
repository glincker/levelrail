package spec

import "testing"

func TestParseProcesses(t *testing.T) {
	base := "version: 1\nservices:\n  shop:\n    image: shop:1\n    port: 3000\n"
	ok := base + "    processes:\n      web: {replicas: 2}\n      release: {command: [migrate], timeout: 5m}\n      worker: {command: [work], resources: {memory: 256Mi}}\n"
	s, err := Parse([]byte(ok))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := s.Services["shop"].WithWebProcess().Replicas; got != 2 {
		t.Fatalf("replicas = %d", got)
	}
	for name, bad := range map[string]string{
		"release without command": base + "    processes:\n      release: {}\n",
		"worker without command":  base + "    processes:\n      worker: {replicas: 1}\n",
		"egress":                  base + "    egress: {mode: allowlist, allow: [{host: a.example.com, port: 443}]}\n    processes:\n      worker: {command: [w]}\n",
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
