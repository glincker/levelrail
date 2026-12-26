package fixit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// OverdueBackupsFixID runs every late database and volume backup.
const OverdueBackupsFixID = "backups.overdue.run"

// ErrBackupRunning marks a late item whose backup is already under way.
var ErrBackupRunning = errors.New("already running, not started again")

// OverdueBackup is one late scheduled backup; Volume is empty for a database.
type OverdueBackup struct {
	Name   string
	Volume string
	Detail string
}

// Label names the item the way results and previews show it.
func (b OverdueBackup) Label() string {
	// ref: b3f881bd874f
	if b.Volume != "" {
		return "volume " + b.Name + "/" + b.Volume
	}
	return "database " + b.Name
}

// OverdueBackupsDeps are the facts and the action the late-backups fix uses.
type OverdueBackupsDeps struct {
	List func(ctx context.Context) ([]OverdueBackup, error)
	// Visible returns which items the caller may see; a nil filter names none of them.
	Visible func(ctx context.Context) func(OverdueBackup) bool
	// Run takes one backup and returns when it has finished.
	Run func(ctx context.Context, b OverdueBackup) error
	// Report receives the per item results of an apply.
	Report func(ctx context.Context, summary string)
	// Blocked returns why backups cannot run on this server, or "".
	Blocked func() string
}

// OverdueBackupsFix backs up every late database and volume, one at a time.
func OverdueBackupsFix(d OverdueBackupsDeps) Fix {
	return Fix{
		ID: OverdueBackupsFixID, CheckID: "backup_freshness", Subject: "backup", Kind: KindAuto,
		Title: "Run every late backup now",
		Why:   "Recent data would be lost in a failure.",
		Risk:  RiskSafe, Reversible: true, NoStanding: true, Needs: "root",
		Detect: func(ctx context.Context) (Applicability, error) { return detectOverdueBackups(ctx, d) },
		Run:    func(ctx context.Context, _ Input) error { return runOverdueBackups(ctx, d) },
	}
}

func detectOverdueBackups(ctx context.Context, d OverdueBackupsDeps) (Applicability, error) {
	all, err := d.List(ctx)
	if err != nil {
		return Applicability{}, err
	}
	var see func(OverdueBackup) bool
	if d.Visible != nil {
		see = d.Visible(ctx)
	}
	a := Applicability{Detail: "no scheduled backup is late", Changes: []Change{}}
	labels := make([]string, 0, len(all))
	count := 0
	for _, b := range all {
		labels = append(labels, b.Label())
		if see == nil {
			count++
		} else if see(b) {
			count++
			a.Changes = append(a.Changes, Change{Label: "Back up " + b.Label(), Detail: b.Detail})
		}
	}
	if count == 0 {
		return a, nil
	}
	sort.Strings(labels)
	// Detail is kept in attempt memory, so it carries a count and no names.
	a.Failing, a.Targets = true, count
	a.Detail = fmt.Sprintf("%d scheduled backup(s) are late", count)
	a.Signature = strings.Join(labels, ",")
	if d.Blocked != nil {
		if why := d.Blocked(); why != "" {
			a.Kind, a.Reason = KindManual, why
		}
	}
	return a, nil
}

func runOverdueBackups(ctx context.Context, d OverdueBackupsDeps) error {
	if d.Run == nil {
		return ErrCannotFixHere
	}
	all, err := d.List(ctx)
	if err != nil {
		return err
	}
	results := make([]string, 0, len(all))
	failed, running := 0, 0
	for _, b := range all {
		switch err := d.Run(ctx, b); {
		case errors.Is(err, ErrBackupRunning):
			running++
			results = append(results, b.Label()+": "+err.Error())
		case err != nil:
			failed++
			results = append(results, b.Label()+": failed: "+err.Error())
		default:
			results = append(results, b.Label()+": backed up")
		}
	}
	summary := strings.Join(results, "; ")
	if d.Report != nil {
		d.Report(ctx, summary)
	}
	switch {
	case failed > 0:
		return errors.New(summary)
	case running > 0:
		return fmt.Errorf("%w: %s", ErrNotReady, summary)
	}
	return nil
}
