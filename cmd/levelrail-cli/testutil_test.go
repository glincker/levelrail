package main

// envMap reports every key as unset so tests never read the real process environment.
func envMap() func(string) (string, bool) {
	return func(string) (string, bool) {
		return "", false
	}
}

// offlineEnv points the CLI at a closed port, so a test never reaches whatever listens on the default API URL.
func offlineEnv() func(string) (string, bool) {
	return func(k string) (string, bool) {
		if k == "APP_API_URL" {
			return "http://127.0.0.1:1", true
		}
		return "", false
	}
}
