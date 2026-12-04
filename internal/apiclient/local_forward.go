package apiclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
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

// localTokens holds the tokens vm login issued: they may only travel to the local name.
var localTokens sync.Map

func registerLocalToken(c Credentials) {
	if c.Token != "" && isLocalDashboardURL(c.APIURL) {
		localTokens.Store(c.Token, true)
	}
}

var errLocalTokenElsewhere = errors.New("refusing to send the local VM login to any address but its own " + localDashboardHost + " URL")

func carriesLocalToken(req *http.Request) bool {
	token, ok := strings.CutPrefix(req.Header.Get(headerAuthorization), bearerPrefix)
	if !ok {
		return false
	}
	_, local := localTokens.Load(token)
	return local
}
