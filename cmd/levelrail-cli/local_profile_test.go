package main

import "testing"

func TestLocalProfileLookup(t *testing.T) {
	const prog, vmURL = "levelrail-cli", "http://vm.localhost:8080"
	t.Chdir(t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	if err := writeCredentialsFile(prog, "this-mac", credentials{APIURL: vmURL, Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	picked := func(env map[string]string, args ...string) string {
		lookup := localProfileLookup(prog, args, fakeEnv(env))
		return resolveProfile("", lookup)
	}
	check := func(want string, env map[string]string, args ...string) {
		t.Helper()
		if got := picked(env, args...); got != want {
			t.Errorf("%v %v: profile %q, want %q", env, args, got, want)
		}
	}
	check("this-mac", nil, "status")
	check("this-mac", nil, "status", "--api-url", vmURL+"/")
	check("this-mac", nil, "monitors", "add", "--url", "https://site.example")
	check("default", nil, "status", "--api-url", "https://other.example")
	check("default", nil, "status", "-api-url=https://other.example")
	check("default", nil, "mcp", "install", "--url", "https://other.example")
	check("default", map[string]string{envAPIURL: "https://other.example"}, "status")
	check("default", nil, "auth", "login")
	check("ci", map[string]string{envProfile: "ci"}, "status")

	if err := writeCredentialsFile(prog, defaultProfile, credentials{APIURL: "https://mine.example"}); err != nil {
		t.Fatal(err)
	}
	check("default", nil, "status")
}
