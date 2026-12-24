//go:build windows

package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Chmod does not restrict access on Windows, so the file needs its own DACL.
func TestCredentialsFileIsOwnerOnlyOnWindows(t *testing.T) {
	setTestHome(t, t.TempDir())
	creds := credentials{APIURL: "http://127.0.0.1:1", Token: "t"}
	trust := apiclient.TrustRequest{Prog: "lrtest", Profile: "p", Info: apiclient.InstanceInfo{InstanceID: "inst-1"}}
	for _, tt := range []struct {
		name string
		save func() error
	}{
		{"login", func() error { return writeCredentialsFile("lrtest", "p", creds) }},
		{"pin", func() error { return confirmTrust("lrtest", trust, true, false, nil, io.Discard) }},
	} {
		if err := tt.save(); err != nil {
			t.Fatal(err)
		}
		dir, err := apiclient.ConfigDir("lrtest")
		if err != nil {
			t.Fatal(err)
		}
		sd, err := windows.GetNamedSecurityInfo(filepath.Join(dir, apiclient.CredentialsFileName), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if acl := sd.String(); !strings.HasPrefix(acl, "D:P") || strings.Contains(acl, ";;;BU)") || strings.Contains(acl, ";;;WD)") {
			t.Errorf("%s: credentials DACL = %s", tt.name, acl)
		}
	}
}
