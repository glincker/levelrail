package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"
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
