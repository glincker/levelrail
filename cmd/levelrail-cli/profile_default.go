package main

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// promptDefaultOK reports whether a person can answer on this terminal.
var promptDefaultOK = func(stderr io.Writer) bool { return stdinIsTerminal() && writerIsTTY(stderr) }

// offerProfileDefault runs after a login saved under a profile that commands do not use by
// default, while the default one belongs to another server: it says which profile to use.
func offerProfileDefault(prog, profile string, info *instanceInfo, stderr io.Writer) {
	// ref: 066305070d4d
	current := readCurrentContext(prog)
	if current == "" {
		current = defaultProfile
	}
	if info == nil || profile == current {
		return
	}
	saved, err := readCredentialsFile(prog, current)
	if err != nil || saved.InstanceID == "" || saved.InstanceID == info.InstanceID {
		return
	}
	_, _ = fmt.Fprintf(stderr, "Profile %q still points at %q, so commands go there unless you add --profile %s.\n", current, saved.ServerName, profile)
	if promptDefaultOK(stderr) {
		_, _ = fmt.Fprintf(stderr, "Make %q the default profile? [y/N] ", profile)
		line, _ := bufio.NewReader(stdinSource).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a == "y" || a == "yes" {
			if err := writeCurrentContext(prog, profile); err != nil {
				_, _ = fmt.Fprintf(stderr, "could not save the default: %v\n", err)
				return
			}
			_, _ = fmt.Fprintf(stderr, "%q is now the default profile.\n", profile)
			return
		}
	}
	_, _ = fmt.Fprintf(stderr, "To make it the default: %s profile use %s\n", prog, profile)
}

// makeProfileDefault points later commands at the profile a person just signed in to.
func makeProfileDefault(prog, profile string, stderr io.Writer) {
	current := readCurrentContext(prog)
	if current == profile || (current == "" && profile == defaultProfile) {
		return
	}
	if err := writeCurrentContext(prog, profile); err != nil {
		_, _ = fmt.Fprintf(stderr, "could not save the default: %v\n", err)
		return
	}
	_, _ = fmt.Fprintf(stderr, "%q is now the default profile.\n", profile)
}

// profileIsNamed reports whether --profile, the environment or the repo pointer names the profile.
// The saved default also arrives through lookupEnv, and is not a choice made for this command.
func profileIsNamed(prog, profileFlag string, lookupEnv func(string) (string, bool)) bool {
	name, source := apiclient.ResolveProfileSource(profileFlag, lookupEnv)
	if source != apiclient.SourceEnv {
		return source != apiclient.SourceDefault
	}
	if name != readCurrentContext(prog) {
		return true
	}
	v, ok := envAliasLookup(rawLookupEnv)(envProfile)
	return ok && v != ""
}

// hostProfileName returns the profile a sign-in to the server info at apiURL should use: the current
// one, or a free one named after the host when the current one holds a login for another server.
func hostProfileName(prog, apiURL string, info instanceInfo, lookupEnv func(string) (string, bool)) string {
	current := resolveProfile("", lookupEnv)
	if !holdsOtherLogin(prog, current, apiURL, info) {
		return current
	}
	host := ""
	if u, err := url.Parse(apiURL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	if validateProfileName(host) != nil {
		host = profileNameFromURL(apiURL)
	}
	name := host
	for n := 2; holdsOtherLogin(prog, name, apiURL, info); n++ {
		name = fmt.Sprintf("%s-%d", host, n)
	}
	return name
}

// holdsOtherLogin reports whether profile has a login or pin saved for a server other than info at apiURL.
func holdsOtherLogin(prog, profile, apiURL string, info instanceInfo) bool {
	saved, err := readCredentialsFile(prog, profile)
	if err != nil || (saved.Token == "" && saved.InstanceID == "") || strings.TrimRight(saved.APIURL, "/") == apiURL {
		return false
	}
	return saved.InstanceID != info.InstanceID
}
