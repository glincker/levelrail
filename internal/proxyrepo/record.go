// Package proxyrepo checks proxy configuration kept in a Git repository. It
// reads and reports only: it never writes to the repository or to a live proxy.
package proxyrepo

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/pathfilter"
)

// Engine is the proxy a repository configures.
type Engine = store.ProxyRepoEngine

// Verdict is the outcome of one check.
type Verdict = store.ProxyVerdict

// Repo is one connected config repository.
type Repo = store.ProxyRepo

// Finding is one problem in one file.
type Finding = store.ProxyFinding

// Release is the record of one checked commit.
type Release = store.ProxyRelease

// Values of Engine, Verdict, Mode and release State.
const (
	EngineNginx          = store.ProxyEngineNginx
	EngineHAProxy        = store.ProxyEngineHAProxy
	EngineTraefik        = store.ProxyEngineTraefik
	ModeCheck            = store.ProxyRepoModeCheck
	VerdictPassed        = store.ProxyVerdictPassed
	VerdictFailed        = store.ProxyVerdictFailed
	VerdictCouldNotCheck = store.ProxyVerdictCouldNotCheck
	StateFetched         = store.ProxyReleaseFetched
	StateChecked         = store.ProxyReleaseChecked
	StateRejected        = store.ProxyReleaseRejected
)

// ErrInvalid marks a repository setting the caller has to change.
var ErrInvalid = errors.New("invalid proxy repository")

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	idPattern     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	branchPattern = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,199}$`)
)

func invalid(reason string) error {
	// ref: a26c6507227a
	return fmt.Errorf("%w: %s", ErrInvalid, reason)
}

// Validate normalizes r and refuses anything unsafe to fetch.
func Validate(r *Repo) error {
	r.Name = strings.TrimSpace(r.Name)
	r.RepoURL = strings.TrimSpace(r.RepoURL)
	r.Target = strings.TrimSpace(r.Target)
	if !namePattern.MatchString(r.Name) {
		return invalid("name must be lower case letters, digits and dashes")
	}
	if idPattern.MatchString(r.Name) {
		return invalid("name must not look like a repository id (32 hexadecimal characters)")
	}
	u, err := url.Parse(r.RepoURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
		return invalid("repository address must be https without a user name or query")
	}
	if r.Branch == "" {
		r.Branch = "main"
	}
	if !branchPattern.MatchString(r.Branch) || strings.Contains(r.Branch, "..") {
		return invalid("branch name is not allowed")
	}
	p, err := pathfilter.CleanRepoPath(r.Path)
	if err != nil {
		return invalid("path is not allowed")
	}
	r.Path = p
	switch r.Engine {
	case EngineNginx, EngineHAProxy, EngineTraefik:
	default:
		return invalid("engine must be nginx, haproxy or traefik")
	}
	if r.Mode == "" {
		r.Mode = ModeCheck
	}
	if r.Mode != ModeCheck {
		return invalid("only check mode is available")
	}
	if len(r.Target) > 200 {
		return invalid("target is too long")
	}
	return nil
}
