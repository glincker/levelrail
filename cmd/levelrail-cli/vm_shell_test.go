package main

import (
	"io"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestVMShellRunsACommand(t *testing.T) {
	e, f := runningVM(t)
	if code, _, errs := runVMCmd(e, nil, "shell", "--", "uname", "-a"); code != exitOK {
		t.Fatalf("%d %q", code, errs)
	}
	if !f.did("interactive shell " + vmInstance + " -- uname -a") {
		t.Fatalf("%v", f.calls)
	}
	if code, _, _ := runVMCmd(e, nil, "shell", "uname"); code != exitUsage {
		t.Fatal("a command without -- must be refused")
	}
}

func TestVMLoginBecomesDefaultOnlyWhenAlone(t *testing.T) {
	for name, other := range map[string]bool{"alone": false, "with another profile": true} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			save := func(profile string) {
				if err := writeCredentialsFile("cli", profile, credentials{APIURL: "http://127.0.0.1:1", Token: "t"}); err != nil {
					t.Fatal(err)
				}
			}
			save(apiclient.LocalProfile)
			if other {
				save("prod")
			}
			defaultIfOnlyProfile("cli", io.Discard)
			if got := readCurrentContext("cli") == apiclient.LocalProfile; got == other {
				t.Fatalf("default set: %t", got)
			}
		})
	}
}
