package hostactions

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/hostdiag"
)

// SSH hardening files and the transient unit that undoes an unconfirmed change.
const (
	SSHDropIn        = "/etc/ssh/sshd_config.d/00-levelrail-hardening.conf"
	SSHPendingMarker = "/etc/ssh/levelrail-hardening.pending"

	// SSHConfirmWindow is how long a new login has to be confirmed.
	SSHConfirmWindow = 5 * time.Minute

	rollbackUnit = "levelrail-ssh-rollback"
	passwdFile   = "/etc/passwd"

	// The timer does not survive a reboot, so an enabled unit undoes the change before sshd starts.
	bootUndoUnit = "levelrail-ssh-rollback-boot.service"
	bootUndoFile = "/etc/systemd/system/" + bootUndoUnit
	bootUndoBody = `[Unit]
Description=Undo an SSH change that was never confirmed
ConditionPathExists=` + SSHPendingMarker + `
Before=ssh.service sshd.service

[Service]
Type=oneshot
ExecStart=` + binShell + ` -c "rm -f ` + SSHDropIn + ` ` + SSHPendingMarker + `"

[Install]
WantedBy=multi-user.target
`

	sshWatchEvery = 30 * time.Second
)

// sshHeader starts every drop-in Levelrail writes; a file without it belongs to the operator.
const sshHeader = "# Written by Levelrail.\n"

// sshMu serializes every SSH change with the status read, which can undo one.
var sshMu sync.Mutex

// SSHPlan is the drop-in that would be written and what guards it.
type SSHPlan struct {
	Service        string   `json:"service"`
	Lines          []string `json:"lines"`
	KeyAccounts    []string `json:"key_accounts"`
	ConfirmSeconds int      `json:"confirm_seconds"`
	PlanHash       string   `json:"plan_hash"`
}

// SSHStatus says whether a change is applied and still waiting for a new login.
type SSHStatus struct {
	Applied bool `json:"applied"`
	Pending bool `json:"pending_confirm"`
}

// PlanSSH refuses unless the change is proven safe to try.
func PlanSSH(ctx context.Context, h Host, r hostdiag.HardeningReport) (SSHPlan, error) {
	// ref: 3c83e5d36ae7
	if err := available(h); err != nil {
		return SSHPlan{}, err
	}
	p := SSHPlan{Service: "ssh", ConfirmSeconds: int(SSHConfirmWindow / time.Second)}
	if r.Family == hostdiag.FamilyRHEL {
		p.Service = "sshd"
	}
	if !r.DropIn {
		return p, refuse("sshd_config does not read sshd_config.d first; make the change by hand")
	}
	for _, c := range r.Checks {
		if c.ID != hostdiag.CheckSSHPassword && c.ID != hostdiag.CheckSSHRoot {
			continue
		}
		switch {
		case c.Status == hostdiag.HardeningUnknown:
			return p, refuse("the current SSH settings could not be proven (%s)", c.Reason)
		case c.Status != hostdiag.HardeningFail:
		case c.ID == hostdiag.CheckSSHPassword:
			p.Lines = append(p.Lines, "PasswordAuthentication no", "KbdInteractiveAuthentication no")
		default:
			p.Lines = append(p.Lines, "PermitRootLogin prohibit-password")
		}
	}
	if len(p.Lines) == 0 {
		return p, refuse("password login and root password login are already off")
	}
	if there, err := exists(h, SSHDropIn); err != nil || there {
		return p, refuse("%s already exists; review it by hand", SSHDropIn)
	}
	if SSHPending(h) {
		return p, refuse("an earlier SSH change is still waiting to be confirmed or undone")
	}
	if PendingPower(h) != nil {
		return p, refuse("a restart or shutdown is scheduled; cancel it or wait for it first")
	}
	eff, err := effectiveSSH(ctx, h)
	if err != nil {
		return p, refuse("could not read the effective SSH settings: %v", err)
	}
	if eff["pubkeyauthentication"] != "yes" || !strings.Contains(eff["authorizedkeysfile"], ".ssh/authorized_keys") {
		return p, refuse("key login is off or uses a non default key file")
	}
	if m := eff["authenticationmethods"]; m != "" && m != "any" {
		return p, refuse("AuthenticationMethods is set to %q", m)
	}
	switch strings.ToLower(eff["loglevel"]) {
	case "quiet", "fatal", "error":
		return p, refuse("LogLevel is %q, so a new login could not be proven", eff["loglevel"])
	}
	if p.KeyAccounts, err = keyAccounts(h, eff); err != nil {
		return p, refuse("could not prove which accounts can log in with a key: %v", err)
	}
	if len(p.KeyAccounts) == 0 {
		return p, refuse("no account that SSH lets in has a usable key in authorized_keys; add one before turning passwords off")
	}
	p.PlanHash = sum(p.Service, strings.Join(p.Lines, "\n"), strings.Join(p.KeyAccounts, "\n"))
	return p, nil
}

func effectiveSSH(ctx context.Context, h Host) (map[string]string, error) {
	out, err := h.Run(ctx, binSSHD, "-T")
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), " ")
		k = strings.ToLower(k)
		// AllowUsers and the like are printed once per entry.
		if have := m[k]; have != "" {
			v = have + " " + v
		}
		m[k] = v
	}
	return m, nil
}

// sshAdmits reports whether sshd lets the account in at all. An entry it cannot judge counts against the account.
func sshAdmits(eff map[string]string, user string, uid int) bool {
	if uid == 0 {
		switch eff["permitrootlogin"] {
		case "yes", "prohibit-password", "without-password":
		default:
			return false
		}
	}
	for _, pattern := range strings.Fields(eff["denyusers"]) {
		name, _, _ := strings.Cut(pattern, "@")
		if hit, err := path.Match(name, user); err != nil || hit || strings.HasPrefix(name, "!") {
			return false
		}
	}
	allow := strings.Fields(eff["allowusers"])
	for _, name := range allow {
		if name == user {
			return true
		}
	}
	return len(allow) == 0
}

// keyAccounts lists accounts sshd admits that have a login shell and at least one plain public key.
func keyAccounts(h Host, eff map[string]string) ([]string, error) {
	if eff["allowgroups"] != "" || eff["denygroups"] != "" {
		return nil, refuse("AllowGroups or DenyGroups is set")
	}
	raw, err := h.Read(passwdFile)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Split(line, ":")
		if len(f) != 7 || strings.HasSuffix(f[6], "nologin") || strings.HasSuffix(f[6], "false") || !strings.HasPrefix(f[5], "/") {
			continue
		}
		uid, err := strconv.Atoi(f[2])
		if err != nil || !sshAdmits(eff, f[0], uid) {
			continue
		}
		file := strings.TrimSuffix(f[5], "/") + "/.ssh/authorized_keys"
		keys, err := h.Read(file)
		if err != nil || !h.KeyFileTrusted(file, uid) {
			continue
		}
		for _, k := range strings.Split(string(keys), "\n") {
			fields := strings.Fields(k)
			// Lines with options may forbid a shell, so only plain keys count.
			if len(fields) >= 2 && (strings.HasPrefix(fields[0], "ssh-") || strings.HasPrefix(fields[0], "ecdsa-") || strings.HasPrefix(fields[0], "sk-")) {
				out = append(out, f[0])
				break
			}
		}
	}
	return out, nil
}

// SSHPending reports an unconfirmed SSH change. A marker that cannot be read counts as one.
func SSHPending(h Host) bool {
	if h == nil || h.Unavailable() != "" {
		return false
	}
	pending, err := exists(h, SSHPendingMarker)
	return err != nil || pending
}

// ApplySSH refuses a plan other than planHash, then arms both undo paths first, then writes, validates and reloads. Open sessions survive a reload.
func ApplySSH(ctx context.Context, h Host, r hostdiag.HardeningReport, planHash string) (SSHPlan, error) {
	sshMu.Lock()
	defer sshMu.Unlock()
	p, err := PlanSSH(ctx, h, r)
	if err != nil {
		return p, err
	}
	if err := checkPlanHash(planHash, p.PlanHash); err != nil {
		return p, err
	}
	if err := h.Write(bootUndoFile, []byte(bootUndoBody), 0o644); err != nil {
		return p, err
	}
	if _, err := h.Run(ctx, binSystemctl, "enable", bootUndoUnit); err != nil {
		dropBootUndo(ctx, h)
		return p, refuse("could not arm the undo for a restart, nothing was changed: %v", err)
	}
	undo := "rm -f " + SSHDropIn + " " + SSHPendingMarker + " && " + binSystemctl + " try-reload-or-restart " + p.Service
	if _, err := h.Run(ctx, binSystemdRun, "--collect", "--unit="+rollbackUnit,
		"--on-active="+strconv.Itoa(p.ConfirmSeconds), binShell, "-c", undo); err != nil {
		dropBootUndo(ctx, h)
		return p, refuse("could not arm the automatic undo, nothing was changed: %v", err)
	}
	// Without a time in the marker the change cannot be confirmed yet.
	err = h.Write(SSHPendingMarker, []byte(p.Service+"\n"), 0o600)
	if err == nil {
		err = writeAndVerifySSH(ctx, h, p)
	}
	if err == nil && !rollbackArmed(ctx, h) {
		err = refuse("the automatic undo is not running")
	}
	if err == nil {
		// The next full second, so a login from before the reload never counts.
		since := strconv.FormatInt(time.Now().Unix()+1, 10)
		err = h.Write(SSHPendingMarker, []byte(p.Service+"\n"+since+"\n"), 0o600)
	}
	if err != nil {
		if uerr := rollbackSSH(ctx, h); uerr != nil {
			return p, refuse("%v; undo also failed and will be tried again: %v", err, uerr)
		}
		return p, refuse("%v; the change was undone", err)
	}
	return p, nil
}

// dropBootUndo is best effort: a leftover unit does nothing without the marker.
func dropBootUndo(ctx context.Context, h Host) {
	_, _ = h.Run(ctx, binSystemctl, "disable", bootUndoUnit)
	_ = h.Remove(bootUndoFile)
}

func writeAndVerifySSH(ctx context.Context, h Host, p SSHPlan) error {
	body := sshHeader + strings.Join(p.Lines, "\n") + "\n"
	if err := h.Write(SSHDropIn, []byte(body), 0o644); err != nil {
		return err
	}
	if _, err := h.Run(ctx, binSSHD, "-t"); err != nil {
		return err
	}
	if _, err := h.Run(ctx, binSystemctl, "reload", p.Service); err != nil {
		return err
	}
	eff, err := effectiveSSH(ctx, h)
	if err != nil {
		return err
	}
	for _, line := range p.Lines {
		k, v, _ := strings.Cut(line, " ")
		got := eff[strings.ToLower(k)]
		// sshd -T prints prohibit-password under its old name.
		if got != v && !(v == "prohibit-password" && got == "without-password") {
			return refuse("%s is still %q after the reload", k, got)
		}
	}
	return nil
}

func rollbackArmed(ctx context.Context, h Host) bool {
	out, err := h.Run(ctx, binSystemctl, "is-active", rollbackUnit+".timer")
	return err == nil && strings.TrimSpace(out) == "active"
}

// provenLogin returns an account that logged in with a key after the change went live, or a refusal.
func provenLogin(ctx context.Context, h Host) (string, error) {
	raw, err := h.Read(SSHPendingMarker)
	if err != nil {
		return "", err
	}
	_, since, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	if _, err := strconv.ParseInt(since, 10, 64); err != nil {
		return "", refuse("the time of the change is unknown, so a new login cannot be proven")
	}
	eff, err := effectiveSSH(ctx, h)
	if err != nil {
		return "", refuse("could not read the effective SSH settings: %v", err)
	}
	accounts, err := keyAccounts(h, eff)
	if err != nil {
		return "", refuse("could not prove which accounts can log in with a key: %v", err)
	}
	// _UID is set by journald itself, so another user cannot fake an sshd line.
	out, err := h.Run(ctx, binJournalctl, "--quiet", "--no-pager", "--output=cat", "--since=@"+since,
		"_UID=0", "SYSLOG_IDENTIFIER=sshd", "SYSLOG_IDENTIFIER=sshd-session")
	if err != nil {
		return "", refuse("could not read the login records: %v", err)
	}
	for _, line := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(line, "Accepted publickey for ")
		if !ok {
			continue
		}
		for _, user := range accounts {
			if strings.HasPrefix(rest, user+" from ") {
				return user, nil
			}
		}
	}
	return "", refuse("no new login with an SSH key was seen since the change; log in from a new terminal with a key, then confirm")
}

// ConfirmSSH keeps the change. It needs an armed undo timer and a new key login that sshd accepted.
func ConfirmSSH(ctx context.Context, h Host) error {
	if err := available(h); err != nil {
		return err
	}
	sshMu.Lock()
	defer sshMu.Unlock()
	applied, err := exists(h, SSHDropIn)
	if err != nil {
		return err
	}
	pending, err := exists(h, SSHPendingMarker)
	if err != nil {
		return err
	}
	if !applied || !pending || !rollbackArmed(ctx, h) {
		return refuse("there is no change waiting for confirmation; it may already have been undone")
	}
	if _, err := provenLogin(ctx, h); err != nil {
		return err
	}
	if _, err := h.Run(ctx, binSystemctl, "stop", rollbackUnit+".timer"); err != nil {
		return err
	}
	// The timer can fire while the login is being checked.
	if applied, err := exists(h, SSHDropIn); err != nil || !applied {
		return refuse("the change was undone before it could be kept")
	}
	if err := h.Remove(SSHPendingMarker); err != nil {
		return err
	}
	dropBootUndo(ctx, h)
	return nil
}

// RollbackSSH removes the drop-in and reloads. A change that was already kept is only undone
// when the caller proved who they are.
func RollbackSSH(ctx context.Context, h Host, proven bool) error {
	if err := available(h); err != nil {
		return err
	}
	sshMu.Lock()
	defer sshMu.Unlock()
	if !SSHPending(h) {
		if !proven {
			return refuse("the SSH change was already kept; confirm it is you to undo it")
		}
		raw, err := h.Read(SSHDropIn)
		if errors.Is(err, fs.ErrNotExist) {
			return refuse("there is no SSH change to undo")
		}
		if err != nil {
			return err
		}
		if !strings.HasPrefix(string(raw), sshHeader) {
			return refuse("%s was not written by Levelrail; review it by hand", SSHDropIn)
		}
	}
	return rollbackSSH(ctx, h)
}

// rollbackSSH needs sshMu held.
func rollbackSSH(ctx context.Context, h Host) error {
	service := "ssh"
	if raw, err := h.Read(SSHPendingMarker); err == nil {
		if strings.HasPrefix(string(raw), "sshd") {
			service = "sshd"
		}
	} else if _, err := h.Run(ctx, binSystemctl, "is-active", "sshd"); err == nil {
		service = "sshd"
	}
	if err := h.Remove(SSHDropIn); err != nil {
		return err
	}
	// A stopped service (socket activation) reads the restored settings when it next starts.
	if _, err := h.Run(ctx, binSystemctl, "try-reload-or-restart", service); err != nil {
		return err
	}
	// The timer may already be gone, so stopping it is best effort.
	_, _ = h.Run(ctx, binSystemctl, "stop", rollbackUnit+".timer")
	if err := h.Remove(SSHPendingMarker); err != nil {
		return err
	}
	dropBootUndo(ctx, h)
	return nil
}

// StatusSSH reports the state and undoes a change whose timer was lost, for example to a reboot.
func StatusSSH(ctx context.Context, h Host) (SSHStatus, error) {
	if available(h) != nil {
		return SSHStatus{}, nil
	}
	// A reader that disconnects must not look like a lost timer or stop an undo half way.
	ctx = context.WithoutCancel(ctx)
	sshMu.Lock()
	defer sshMu.Unlock()
	pending, err := exists(h, SSHPendingMarker)
	if err != nil {
		return SSHStatus{}, err
	}
	if pending && !rollbackArmed(ctx, h) {
		if err := rollbackSSH(ctx, h); err != nil {
			return SSHStatus{Applied: true, Pending: true}, err
		}
		pending = false
	}
	applied, err := exists(h, SSHDropIn)
	return SSHStatus{Applied: applied, Pending: pending}, err
}

// WatchSSH undoes a change that lost its timer, at once and then until ctx ends, with nobody on the page.
func WatchSSH(ctx context.Context, h Host, onError func(error)) {
	if available(h) != nil {
		return
	}
	tick := time.NewTicker(sshWatchEvery)
	defer tick.Stop()
	for {
		if _, err := StatusSSH(ctx, h); err != nil {
			onError(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
