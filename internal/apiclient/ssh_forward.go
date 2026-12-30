package apiclient

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// SSHProfilePrefix starts the name of a profile made by "connect --ssh".
const SSHProfilePrefix = "ssh-"

// SSHTunnelOn is the value of Credentials.SSHTunnel for a "connect --ssh" sign-in.
const SSHTunnelOn = "on"

func isLoopbackURL(raw string) bool {
	// ref: 95dd634d69d5
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == pinnedDialIP || h == "localhost" || h == "::1"
}

func registerSSHToken(c Credentials) {
	u, err := url.Parse(c.APIURL)
	if c.Token == "" || err != nil {
		return
	}
	localTokens.Store(c.Token, localBinding{origin: originOf(u), ssh: true})
}

// heldBySSH reads `lsof -F pcn`: exactly one process listens on 127.0.0.1:port, it is ssh, and
// it is wantPID unless that is 0.
func heldBySSH(out, port string, wantPID int) bool {
	var pid string
	cmds := map[string]string{}
	var holders []string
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
			if line[1:] == pinnedDialIP+":"+port && !slices.Contains(holders, pid) {
				holders = append(holders, pid)
			}
		}
	}
	return len(holders) == 1 && cmds[holders[0]] == forwardHolder && (wantPID == 0 || holders[0] == strconv.Itoa(wantPID))
}

func verifySSHForward(ctx context.Context, port string, wantPID int) error {
	cctx, cancel := context.WithTimeout(ctx, forwardCheckWait)
	defer cancel()
	tool := lsofPath
	if _, err := os.Stat(tool); err != nil {
		if tool, err = exec.LookPath("lsof"); err != nil {
			return errors.New("lsof is needed to confirm that your ssh holds the tunnel port, so the sign-in was not sent")
		}
	}
	out, err := exec.CommandContext(cctx, tool, "-nP", "-a", "-u", strconv.Itoa(os.Getuid()), "-iTCP:"+port, "-sTCP:LISTEN", "-F", "pcn").Output() //nolint:gosec // lsof, port parsed from a dial address
	if err != nil {
		return fmt.Errorf("could not confirm your ssh holds %s:%s, is `connect --ssh` running? %w", pinnedDialIP, port, err)
	}
	if !heldBySSH(string(out), port, wantPID) {
		return fmt.Errorf("your ssh does not hold %s:%s, so the sign-in was not sent", pinnedDialIP, port)
	}
	return nil
}

var sshCheck = struct {
	mu sync.RWMutex
	fn func(context.Context, string, int) error
}{fn: verifySSHForward}

// CheckSSHForward fails unless this user's ssh holds the port, and when it cannot tell.
func CheckSSHForward(ctx context.Context, port string, wantPID int) error {
	sshCheck.mu.RLock()
	fn := sshCheck.fn
	sshCheck.mu.RUnlock()
	return fn(ctx, port, wantPID)
}

// SetSSHForwardCheck replaces the ownership check and returns a restore func (tests).
func SetSSHForwardCheck(fn func(ctx context.Context, port string, wantPID int) error) (restore func()) {
	sshCheck.mu.Lock()
	defer sshCheck.mu.Unlock()
	old := sshCheck.fn
	sshCheck.fn = fn
	return func() { SetSSHForwardCheck(old) }
}
