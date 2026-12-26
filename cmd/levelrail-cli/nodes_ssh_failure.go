package main

import "regexp"

// sshProvisionFixes mirrors the dashboard wording (web addNode/sshFailure.ts and nodes sshFailure).
// Order matters: a host key mismatch arrives wrapped in "authenticate to".
var sshProvisionFixes = []struct {
	pattern *regexp.Regexp
	fix     string
}{
	{regexp.MustCompile(`(?i)passwordless sudo|sudo password|not in the sudoers`), "Connect as root, or give this user passwordless sudo."},
	{regexp.MustCompile(`(?i): dial |connection refused|refused the connection|did not answer|not reachable|could not be resolved|no route to host|timeout|timed out|could not read an ssh host key`), "Check the address, the SSH port and any firewall in between."},
	{regexp.MustCompile(`(?i)host key`), "Run the check again and confirm the fingerprint the server shows now."},
	{regexp.MustCompile(`(?i)authenticate|no supported methods|permission denied \(publickey`), "Check the user name and that the key or password is accepted by the server."},
	{regexp.MustCompile(`(?i)docker`), "Install Docker on the server, or allow it to reach get.docker.com."},
	{regexp.MustCompile(`(?i)unsupported OS`), "This server is not running Linux. Only Linux servers can join."},
	{regexp.MustCompile(`(?i)unsupported CPU architecture`), "This server's CPU is not supported. Use an amd64 or arm64 server."},
	{regexp.MustCompile(`(?i)no systemd`), "This Linux distribution has no systemd. Use a systemd based distribution such as Ubuntu or Debian."},
}

// sshProvisionFix is the one thing to do about a failed run.
func sshProvisionFix(reason string) string {
	// ref: 32eb09edb0d7
	if reason == "" {
		return ""
	}
	for _, f := range sshProvisionFixes {
		if f.pattern.MatchString(reason) {
			return f.fix
		}
	}
	return "Fix the error above, then try again."
}
