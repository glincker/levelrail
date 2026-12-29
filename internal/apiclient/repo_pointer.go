package apiclient

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// RepoPointerPath is the repo-relative file that names a profile and API URL, never a secret.
const RepoPointerPath = ".levelrail/profile"

// pointerProfileName is the CLI's own rule for profile names: a pointer is repo content and its values are printed in commands.
var pointerProfileName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// RepoPointer is the parsed pointer file; Path is where it was found.
type RepoPointer struct {
	Profile string
	APIURL  string
	Path    string
	// Problem says why a value was not accepted; RejectedURL is a refused api_url.
	Problem     string
	RejectedURL string
}

// FindRepoPointer walks up from dir to the first pointer file. Only the
// profile and api_url keys are read, so a pasted secret is never picked up.
func FindRepoPointer(dir string) (RepoPointer, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return RepoPointer{}, false
	}
	for {
		path := filepath.Join(abs, filepath.FromSlash(RepoPointerPath))
		if p, ok := readRepoPointer(path); ok {
			return p, true
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return RepoPointer{}, false
		}
		abs = parent
	}
}

// FindRepoPointerFromCwd is FindRepoPointer from the process working directory.
func FindRepoPointerFromCwd() (RepoPointer, bool) {
	wd, err := os.Getwd()
	if err != nil {
		return RepoPointer{}, false
	}
	return FindRepoPointer(wd)
}

func readRepoPointer(path string) (RepoPointer, bool) {
	f, err := os.Open(path) //nolint:gosec // fixed pointer file name found by walking up from the working directory
	if err != nil {
		return RepoPointer{}, false
	}
	defer func() { _ = f.Close() }()
	p := RepoPointer{Path: path}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "profile":
			if value != "" && !pointerProfileName.MatchString(value) {
				p.Problem = "its profile name may only use letters, digits, dot, dash or underscore"
				continue
			}
			p.Profile = value
		case "api_url":
			u, err := url.Parse(value)
			switch {
			case err != nil || strings.ContainsFunc(value, breaksLine) || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https"):
			case u.Scheme == "http" && !isLoopbackHost(u.Hostname()) && !isLocalDashboardHost(u.Hostname()):
				p.RejectedURL = value
				p.Problem = fmt.Sprintf("api_url %s uses plain http to another machine; only https, or http to localhost, 127.0.0.1 or ::1, is accepted", value)
			default:
				p.APIURL = value
			}
		}
	}
	if p.Profile == "" && p.APIURL == "" && p.Problem == "" {
		return RepoPointer{}, false
	}
	return p, true
}

func isLoopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// RepoPointerContent renders the pointer file body.
func RepoPointerContent(profile, apiURL string) string {
	var sb strings.Builder
	sb.WriteString("# Which saved login to use here. No secrets belong in this file.\n")
	if profile != "" {
		sb.WriteString("profile=" + profile + "\n")
	}
	if apiURL != "" {
		sb.WriteString("api_url=" + apiURL + "\n")
	}
	return sb.String()
}
