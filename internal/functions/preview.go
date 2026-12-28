package functions

// PreviewEnv returns a preview function's plain environment with the KV store
// address replaced by kvURL. An empty kvURL removes it, so a preview that has
// no store of its own cannot reach one at all.
func PreviewEnv(env map[string]string, kvURL string) map[string]string {
	// ref: 6c636dc46fc5
	out := make(map[string]string, len(env)+1)
	for k, v := range env {
		out[k] = v
	}
	if kvURL == "" {
		delete(out, KVURLEnv)
	} else {
		out[KVURLEnv] = kvURL
	}
	return out
}
