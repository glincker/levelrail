// Package drrunbook renders a disaster recovery runbook for one install from its own data. It
// carries names, ages and commands only: no keys, tokens or bucket credentials.
package drrunbook

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Node is one machine in the fleet.
type Node struct {
	Name   string
	Status string
}

// App is one app with the volumes and domains that matter on a rebuild.
type App struct {
	Name    string
	Domains []string
	Volumes []string
}

// Database is one managed database.
type Database struct {
	Name   string
	Engine string
}

// Target is one backup destination, by name and provider only.
type Target struct {
	ID       string
	Name     string
	Provider string
}

// Resource is the backup state of one database or volume.
type Resource struct {
	Kind            string
	App             string
	Name            string
	State           string
	TargetID        string
	LastBackupAt    string
	LastVerifiedAt  string
	RPOSeconds      *int64
	RTOSeconds      *int64
	EstimateSeconds int64
}

// ControlPlane is the off-box backup state of the control plane itself.
type ControlPlane struct {
	Configured     bool
	InstallID      string
	TargetName     string
	LastBackupAt   string
	EscrowAckedAt  string
	LastDrillAt    string
	LastDrillOK    bool
	LastDrillMilli int64
}

// Input is everything the runbook is built from.
type Input struct {
	GeneratedAt  time.Time
	Version      string
	ControlPlane ControlPlane
	Nodes        []Node
	Apps         []App
	Databases    []Database
	Targets      []Target
	Resources    []Resource
}

// Render writes the runbook as markdown.
func Render(in Input) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Disaster recovery runbook\n\nGenerated %s", in.GeneratedAt.UTC().Format(time.RFC3339))
	if in.Version != "" {
		fmt.Fprintf(&b, " by Levelrail %s", in.Version)
	}
	b.WriteString(". It lists what this install holds and the commands that rebuild it. It contains no keys or passwords: keep the backup identity key and the escrow file somewhere other than this server.\n\n")

	renderControlPlane(&b, in.ControlPlane)
	renderInventory(&b, in)
	renderResources(&b, in)
	renderSteps(&b, in)
	return b.String()
}

func renderControlPlane(b *strings.Builder, cp ControlPlane) {
	b.WriteString("## 1. Control plane\n\n")
	if !cp.Configured {
		b.WriteString("Off-box control plane backup is not set up. Without it the control plane database, master key and agent CA die with this machine. Configure it under Settings, Disaster recovery, then rerun this runbook.\n\n")
		return
	}
	fmt.Fprintf(b, "- Backup set ID: `%s`\n- Destination: %s\n- Newest backup: %s\n- Escrow of master key and agent CA acknowledged: %s\n- Last restore drill: %s\n\n",
		dash(cp.InstallID), dash(cp.TargetName), dash(cp.LastBackupAt), dash(cp.EscrowAckedAt), drill(cp))
}

func drill(cp ControlPlane) string {
	switch {
	case cp.LastDrillAt == "":
		return "never run"
	case !cp.LastDrillOK:
		return cp.LastDrillAt + " (failed)"
	}
	return fmt.Sprintf("%s (passed, took %s)", cp.LastDrillAt, (time.Duration(cp.LastDrillMilli) * time.Millisecond).Round(time.Second))
}

func renderInventory(b *strings.Builder, in Input) {
	b.WriteString("## 2. What this install runs\n\n")
	nodes := append([]Node(nil), in.Nodes...)
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	fmt.Fprintf(b, "Nodes (%d):", len(nodes))
	if len(nodes) == 0 {
		b.WriteString(" none\n")
	}
	b.WriteString("\n")
	for _, n := range nodes {
		fmt.Fprintf(b, "- %s (%s)\n", n.Name, dash(n.Status))
	}
	apps := append([]App(nil), in.Apps...)
	sort.Slice(apps, func(i, j int) bool { return apps[i].Name < apps[j].Name })
	fmt.Fprintf(b, "\nApps (%d). Domains are the DNS records to repoint to the new server:\n\n", len(apps))
	if len(apps) > 0 {
		b.WriteString("| App | Domains | Volumes |\n| --- | --- | --- |\n")
	}
	for _, a := range apps {
		fmt.Fprintf(b, "| %s | %s | %s |\n", a.Name, list(a.Domains), list(a.Volumes))
	}
	dbs := append([]Database(nil), in.Databases...)
	sort.Slice(dbs, func(i, j int) bool { return dbs[i].Name < dbs[j].Name })
	fmt.Fprintf(b, "\nDatabases (%d):", len(dbs))
	b.WriteString("\n")
	for _, d := range dbs {
		fmt.Fprintf(b, "- %s (%s)\n", d.Name, dash(d.Engine))
	}
	if len(in.Targets) > 0 {
		b.WriteString("\nBackup destinations:\n\n")
		for _, t := range in.Targets {
			fmt.Fprintf(b, "- %s (%s, id `%s`)\n", t.Name, dash(t.Provider), t.ID)
		}
	}
	b.WriteString("\n")
}

func renderResources(b *strings.Builder, in Input) {
	b.WriteString("## 3. Backup state per resource\n\nRPO is the age of the newest backup. RTO is the length of the last passed restore drill. Estimate is the expected restore time from the newest backup size.\n\n")
	if len(in.Resources) == 0 {
		b.WriteString("No databases or volumes are tracked.\n\n")
		return
	}
	b.WriteString("| Resource | State | Last backup | Last verified restore | RPO | RTO | Estimate |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range in.Resources {
		name := r.Name
		if r.Kind == "volume" {
			name = r.App + "/" + r.Name
		}
		fmt.Fprintf(b, "| %s %s | %s | %s | %s | %s | %s | %s |\n", r.Kind, name, r.State, dash(r.LastBackupAt), dash(r.LastVerifiedAt), secs(r.RPOSeconds), secs(r.RTOSeconds), secs(estimate(r.EstimateSeconds)))
	}
	var gaps []string
	for _, r := range in.Resources {
		if r.State == "unprotected" || r.State == "never_ran" || r.State == "failing" {
			gaps = append(gaps, r.Name)
		}
	}
	if len(gaps) > 0 {
		fmt.Fprintf(b, "\nThese cannot be restored today: %s. Fix them before you rely on this runbook.\n", strings.Join(gaps, ", "))
	}
	b.WriteString("\n")
}

func estimate(s int64) *int64 {
	if s <= 0 {
		return nil
	}
	return &s
}

func renderSteps(b *strings.Builder, in Input) {
	cp := in.ControlPlane
	prefix := "s3://<bucket>/cp-backups/<install-id>/"
	if cp.InstallID != "" {
		prefix = "s3://<bucket>/cp-backups/" + cp.InstallID + "/"
	}
	b.WriteString("## 4. Rebuild steps\n\n")
	b.WriteString("1. Provision a machine, install the same Levelrail release or newer, install Docker, and do not start the control plane.\n")
	b.WriteString("2. Recover the master key and agent CA from the escrow file:\n\n```bash\nlevelrail-cli control-plane-backups escrow open escrow.age --identity backup-identity.txt --extract ./recovered\n```\n\n")
	b.WriteString("3. Rehearse the restore without touching anything:\n\n```bash\nlevelrail restore --dry-run --from " + prefix + " --identity backup-identity.txt\n```\n\n")
	b.WriteString("4. Restore the control plane database and start the server:\n\n```bash\nlevelrail restore --from " + prefix + " --identity backup-identity.txt\n```\n\n")
	b.WriteString("5. Review, then restore the databases and volumes from their backups:\n\n```bash\nlevelrail-cli control-plane rehydrate plan\nlevelrail-cli control-plane rehydrate run --yes\n```\n\n")
	b.WriteString("6. Repoint the domains listed in section 2 to the new server, then check each app opens.\n")
	if len(in.Nodes) > 1 {
		b.WriteString("7. Reconnect the other nodes: their agents trust the restored agent CA, so they reconnect on their own once the control plane answers at its old address.\n")
	}
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func list(items []string) string {
	if len(items) == 0 {
		return "-"
	}
	return strings.Join(items, ", ")
}

func secs(s *int64) string {
	if s == nil {
		return "-"
	}
	return (time.Duration(*s) * time.Second).String()
}
