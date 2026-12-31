package apiclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
)

const (
	lsofPath         = "/usr/sbin/lsof"
	forwardHolder    = "ssh"
	forwardCheckWait = 5 * time.Second
)

// HeldByForward reads `lsof -F pcn`: one process may listen on each loopback address of port,
// it must be ssh, and the same process must hold both, as Lima's one ssh master does.
func HeldByForward(out, port string) bool {
	// ref: 409b52c1632d
	v4, v6 := pinnedDialIP+":"+port, "[::1]:"+port
	var pid string
	names := map[string][]string{}
	cmds := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid = line[1:]
		case 'c':
			cmds[pid] = line[1:]
		case 'n':
			names[pid] = append(names[pid], line[1:])
		}
	}
	var holders4, holders6 []string
	for id, n := range names {
		if slices.Contains(n, v4) {
			holders4 = append(holders4, id)
		}
		if slices.Contains(n, v6) {
			holders6 = append(holders6, id)
		}
	}
	return len(holders4) == 1 && len(holders6) == 1 && holders4[0] == holders6[0] && cmds[holders4[0]] == forwardHolder
}

// verifyLocalForward fails unless the VM forward holds 127.0.0.1:port, and when it cannot tell.
func verifyLocalForward(ctx context.Context, port string) error {
	cctx, cancel := context.WithTimeout(ctx, forwardCheckWait)
	defer cancel()
	// lsof lists only this user's sockets without root, so another user's listener fails the check.
	out, err := exec.CommandContext(cctx, lsofPath, "-nP", "-a", "-iTCP:"+port, "-sTCP:LISTEN", "-F", "pcn").Output() //nolint:gosec // fixed binary, port parsed from a dial address
	if err != nil {
		return fmt.Errorf("could not confirm the VM holds %s:%s, is the VM running? %w", pinnedDialIP, port, err)
	}
	if !HeldByForward(string(out), port) {
		return fmt.Errorf("the VM forward does not hold %s:%s, so another program may be listening there", pinnedDialIP, port)
	}
	return nil
}

var forwardCheck = struct {
	mu sync.RWMutex
	fn func(context.Context, string) error
}{fn: verifyLocalForward}

// SetLocalForwardCheck replaces the port ownership check and returns a restore func (tests).
func SetLocalForwardCheck(fn func(ctx context.Context, port string) error) (restore func()) {
	forwardCheck.mu.Lock()
	defer forwardCheck.mu.Unlock()
	old := forwardCheck.fn
	forwardCheck.fn = fn
	return func() { SetLocalForwardCheck(old) }
}

func checkLocalForward(ctx context.Context, port string) error {
	forwardCheck.mu.RLock()
	fn := forwardCheck.fn
	forwardCheck.mu.RUnlock()
	return fn(ctx, port)
}

var localTokens sync.Map

// localBinding is zero for the VM, whose token goes to the local dashboard name only.
type localBinding struct {
	origin, devDataDir string
	// ssh binds the token to origin while this user's ssh holds its port.
	ssh bool
}

func originOf(u *url.URL) string { return strings.ToLower(u.Scheme + "://" + u.Host) }

func registerLocalToken(c Credentials) {
	switch {
	case c.Token == "":
	case c.LocalDevDataDir != "":
		origin := ""
		if u, err := url.Parse(c.APIURL); err == nil {
			origin = originOf(u)
		}
		localTokens.Store(c.Token, localBinding{origin: origin, devDataDir: c.LocalDevDataDir})
	case isLocalDashboardURL(c.APIURL):
		localTokens.Store(c.Token, localBinding{})
	}
}

func tokenBinding(req *http.Request) (localBinding, bool) {
	token, ok := strings.CutPrefix(req.Header.Get(headerAuthorization), bearerPrefix)
	if !ok {
		return localBinding{}, false
	}
	v, ok := localTokens.Load(token)
	if !ok {
		return localBinding{}, false
	}
	b, ok := v.(localBinding)
	return b, ok
}

var (
	errLocalTokenElsewhere = errors.New("refusing to send the local VM login to any address but its own " + localDashboardHost + " URL")
	errDevTokenElsewhere   = errors.New("refusing to send the local dev login to any address but its own")
	errSSHTokenElsewhere   = errors.New("refusing to send an ssh tunnel login to any address but its own")
)

// misdirectedLocalToken refuses a local login token on its way anywhere but its own origin.
func misdirectedLocalToken(req *http.Request) error {
	switch b, ok := tokenBinding(req); {
	case !ok:
	case b.ssh:
		if originOf(req.URL) != b.origin {
			return errSSHTokenElsewhere
		}
	case b.devDataDir == "":
		if !isPinnedHost(req.URL.Hostname()) {
			return errLocalTokenElsewhere
		}
	case originOf(req.URL) != b.origin:
		return errDevTokenElsewhere
	}
	return nil
}

// devGuards maps an origin to the dev data dir whose control plane must hold it.
var devGuards sync.Map

// GuardDevOrigin requires every request to origin to pass the dev listener check until restore is called.
func GuardDevOrigin(origin, dataDir string) (restore func()) {
	key := strings.ToLower(origin)
	devGuards.Store(key, dataDir)
	return func() { devGuards.Delete(key) }
}

// devDataDirFor names the instance that must hold req's port, when it has to be checked.
func devDataDirFor(req *http.Request) (string, bool) {
	if b, ok := tokenBinding(req); ok && b.devDataDir != "" {
		return b.devDataDir, true
	}
	v, ok := devGuards.Load(originOf(req.URL))
	if !ok {
		return "", false
	}
	dir, ok := v.(string)
	return dir, ok
}

func newDevTransport(dataDir string) *http.Transport {
	return newCheckedTransport(http.DefaultTransport, func(ctx context.Context, port string) error {
		n, err := strconv.Atoi(port)
		if err != nil {
			return fmt.Errorf("local instance port %q: %w", port, err)
		}
		return localmode.VerifyDevListener(ctx, dataDir, n)
	})
}
