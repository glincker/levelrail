package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestProfileRows_ServerNameAndActiveSource(t *testing.T) {
	setTestHome(t, t.TempDir())
	const prog = "levelrail-cli-test-profile-rows"
	for name, server := range map[string]string{defaultProfile: "Alpha", "lab": "Bravo"} {
		if err := writeCredentialsFile(prog, name, credentials{APIURL: "https://" + name + ".example.com", Token: "t", InstanceID: name, ServerName: server}); err != nil {
			t.Fatal(err)
		}
	}
	profiles, err := listProfiles(prog)
	if err != nil {
		t.Fatal(err)
	}
	oldRaw := rawLookupEnv
	t.Cleanup(func() { rawLookupEnv = oldRaw })
	rawLookupEnv = func(k string) (string, bool) { return "lab", k == envProfile }

	var out bytes.Buffer
	printProfileRows(&out, buildProfileRows(prog, profiles, false, rawLookupEnv))
	for _, want := range []string{"SERVER", "Alpha", "Bravo", `Profile "lab" is active because of the ` + envProfile + ` environment variable.`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q: %q", want, out.String())
		}
	}
}
