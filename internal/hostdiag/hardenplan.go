package hostdiag

import "strings"

// PlanStep is one manual step. Commands are for the operator to copy; nothing here runs them.
type PlanStep struct {
	ID       string   `json:"id"`
	Check    string   `json:"check"`
	Title    string   `json:"title"`
	Commands []string `json:"commands"`
}

// HardeningPlan is a preview of the fixes for a report. It is never applied.
type HardeningPlan struct {
	LockoutRisk bool       `json:"lockout_risk"`
	Warning     string     `json:"warning,omitempty"`
	Steps       []PlanStep `json:"steps"`
}

const (
	lockoutWarning = "Changing SSH settings can lock you out. Keep your current session open, prove key login works first, " +
		"and have provider console access before you reload the SSH service."
	hardeningDropIn = "/etc/ssh/sshd_config.d/00-levelrail-hardening.conf"
)

// PlanHardening builds ordered steps for failing checks, and an inspection step for unproven ones.
func PlanHardening(r HardeningReport) HardeningPlan {
	// ref: 0c580e922d28
	p := HardeningPlan{Steps: []PlanStep{}}
	status := map[string]string{}
	for _, c := range r.Checks {
		status[c.ID] = c.Status
	}
	add := func(id, check, title string, commands ...string) {
		p.Steps = append(p.Steps, PlanStep{ID: id, Check: check, Title: title, Commands: commands})
	}
	if status[CheckSSHPassword] == HardeningUnknown || status[CheckSSHRoot] == HardeningUnknown {
		add("ssh_inspect", "ssh", "Read the effective SSH settings yourself",
			"sudo sshd -T | grep -Ei 'passwordauthentication|kbdinteractiveauthentication|permitrootlogin|usepam|authenticationmethods'")
	}
	var lines []string
	if status[CheckSSHPassword] == HardeningFail {
		lines = append(lines, "PasswordAuthentication no", "KbdInteractiveAuthentication no")
	}
	if status[CheckSSHRoot] == HardeningFail {
		lines = append(lines, "PermitRootLogin prohibit-password")
	}
	if len(lines) > 0 {
		p.LockoutRisk, p.Warning = true, lockoutWarning
		service := "ssh"
		if r.Family == FamilyRHEL {
			service = "sshd"
		}
		reload := "sudo sshd -t && sudo systemctl reload " + service
		add("ssh_verify_key", "ssh", "From a second terminal, prove that key login works",
			"ssh -o PreferredAuthentications=publickey -o PasswordAuthentication=no <user>@<server> true")
		add("ssh_backup", "ssh", "Back up the SSH configuration",
			"sudo cp -a /etc/ssh /root/ssh-backup-$(date +%Y%m%d%H%M%S)")
		if r.DropIn {
			add("ssh_write", "ssh", "Write the hardening settings to a drop-in that is read first",
				`printf '%s\n' '`+strings.Join(lines, "' '")+`' | sudo tee `+hardeningDropIn)
		} else {
			add("ssh_edit", "ssh", "Add these lines at the top of /etc/ssh/sshd_config, above any Include or Match",
				append([]string{"sudoedit /etc/ssh/sshd_config"}, lines...)...)
		}
		add("ssh_reload", "ssh", "Validate the configuration, then reload without closing your session", reload)
		add("ssh_confirm", "ssh", "Open a new session before closing this one, and check the effective values",
			"ssh <user>@<server> true", "sudo sshd -T | grep -Ei 'passwordauthentication|permitrootlogin'")
		undo := "sudoedit /etc/ssh/sshd_config"
		if r.DropIn {
			undo = "sudo rm " + hardeningDropIn
		}
		add("ssh_rollback", "ssh", "If the new session fails, undo the change from the session you kept open", undo, reload)
	}
	planUpdates(r.Family, status[CheckSecurityUpdates], add)
	return p
}

func planUpdates(family, status string, add func(id, check, title string, commands ...string)) {
	const check = "updates"
	switch {
	case status == HardeningPass:
	case family == FamilyDebian && status == HardeningFail:
		add("updates_install", check, "Install unattended upgrades",
			"sudo apt-get update && sudo apt-get install -y unattended-upgrades")
		add("updates_enable", check, "Turn on the daily run",
			`printf '%s\n' 'APT::Periodic::Update-Package-Lists "1";' 'APT::Periodic::Unattended-Upgrade "1";' | sudo tee /etc/apt/apt.conf.d/20auto-upgrades`,
			"sudo systemctl unmask apt-daily.timer apt-daily-upgrade.timer",
			"sudo systemctl enable --now apt-daily.timer apt-daily-upgrade.timer")
		add("updates_verify", check, "Check what the next run would do", "sudo unattended-upgrade --dry-run --debug")
	case family == FamilyRHEL && status == HardeningFail:
		add("updates_install", check, "Install automatic updates", "sudo dnf install -y dnf-automatic")
		add("updates_enable", check, "Turn on the timer that installs updates",
			"sudo systemctl unmask dnf-automatic-install.timer", "sudo systemctl enable --now dnf-automatic-install.timer")
		add("updates_verify", check, "Check the timer is scheduled", "systemctl list-timers dnf-automatic-install.timer")
	default:
		add("updates_inspect", check, "Check automatic security updates yourself",
			"systemctl list-timers 'apt-daily*' 'dnf*automatic*'", "apt-config dump | grep -i periodic")
	}
}
