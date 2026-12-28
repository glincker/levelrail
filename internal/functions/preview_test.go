package functions

import "testing"

func TestPreviewEnv(t *testing.T) {
	env := map[string]string{KVURLEnv: "http://a", "X": "1"}
	if got := PreviewEnv(env, ""); got[KVURLEnv] != "" || got["X"] != "1" {
		t.Fatalf("env %v", got)
	}
	if got := PreviewEnv(env, "http://b"); got[KVURLEnv] != "http://b" || env[KVURLEnv] != "http://a" {
		t.Fatalf("env %v", got)
	}
}
