package main

import (
	"fmt"
	"io"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// profileOnPort reports whether apiURL is this computer on port.
func profileOnPort(apiURL string, port int) bool {
	// ref: 1a298435e729
	u, err := url.Parse(apiURL)
	if err != nil || u.Port() != strconv.Itoa(port) {
		return false
	}
	switch u.Hostname() {
	case vmruntime.DashboardHost, "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// warnStaleProfile says that the saved profile still points at the old port. The token is not moved:
// another program may answer there now, and only `vm login` issues one for the new address.
func warnStaleProfile(prog string, oldPort, newPort int, stdout io.Writer, lookupEnv vmruntime.Lookup) {
	if oldPort == newPort {
		return
	}
	creds, err := apiclient.ReadCredentialsFile(prog, apiclient.LocalProfile)
	if err != nil || !profileOnPort(creds.APIURL, oldPort) {
		return
	}
	_, _ = fmt.Fprintf(stdout, "The profile %q and old bookmarks still point to %s. Run `%s` to use %s.\n",
		apiclient.LocalProfile, creds.APIURL, vmCommand(vmProg(), "login", lookupEnv), vmruntime.DashboardURL(newPort))
}
