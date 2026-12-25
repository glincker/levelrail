package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fixit"
)

func (rt *Router) doctorCheckHardeningNow(context.Context) doctorCheckResource {
	info := docker.DetectRuntimeSocket(os.LookupEnv)
	if reporter, ok := rt.dockerPinger.(runtimeReporter); ok {
		info = reporter.Runtime()
	}
	cfg, err := docker.HardeningFromEnv(info)
	return doctorCheckContainerHardening(cfg, err)
}

func doctorFinding(c doctorCheckResource, command, reason string) fixit.Finding {
	f := fixit.Finding{Detail: c.Message}
	if c.Status == doctorStatusWarn || c.Status == doctorStatusFail {
		f.Failing, f.Command, f.Reason = true, command, reason
	}
	return f
}

// housekeepingFixes registers fixes for doctor checks that have a safe in-process
// action (auto) or one clear step elsewhere (guided).
func (rt *Router) housekeepingFixes() []fixit.Fix {
	fixes := []fixit.Fix{
		fixit.OrphansFix(fixit.OrphansDeps{
			Check: func(ctx context.Context) (fixit.CheckState, error) {
				c := rt.doctorCheckOrphans(ctx)
				if c.Status == doctorStatusUnknown {
					return fixit.CheckState{}, fmt.Errorf("orphan inventory unavailable: %s", c.Message)
				}
				return fixit.CheckState{Failing: c.Status == doctorStatusWarn, Detail: c.Message}, nil
			},
			Reclaimable: rt.fixitReclaimable,
			Prune:       rt.fixitPruneOrphans,
		}),
		fixit.GuidedCheckFix(fixit.GuidedDeps{
			ID: "secrets.stale.rotate", CheckID: "stale_secrets", Subject: "security",
			Title: "Rotate stale secrets",
			Why:   "Long-lived secret values widen the damage of a leak. Rotating needs the owning service to accept the new value, so it is done per secret.",
			Risk:  fixit.RiskSafe,
			Check: func(ctx context.Context) (fixit.Finding, error) {
				return doctorFinding(rt.doctorCheckStaleSecrets(ctx), "",
					"Open each app's Environment tab, update the secrets that have not changed in a long time, then re-check."), nil
			},
		}),
		fixit.GuidedCheckFix(fixit.GuidedDeps{
			ID: "hardening.container.enforce", CheckID: "container_hardening", Subject: "runtime",
			Title: "Enforce container hardening",
			Why:   "Dropping capabilities and blocking privilege escalation limits what a compromised container can do.",
			Risk:  fixit.RiskRestarts,
			Check: func(ctx context.Context) (fixit.Finding, error) {
				return doctorFinding(rt.doctorCheckHardeningNow(ctx), "",
					"The policy comes from APP_CONTAINER_HARDENING in the control plane service environment, so it cannot be changed from here. Unset it or set it to enforce, restart the service, then re-check."), nil
			},
		}),
		fixit.GuidedCheckFix(fixit.GuidedDeps{
			ID: "inodes.free", CheckID: "inodes", Subject: "disk",
			Title: "Free inodes on the data volume",
			Why:   "Running out of inodes stops writes even when free space remains.",
			Risk:  fixit.RiskSafe,
			Check: func(ctx context.Context) (fixit.Finding, error) {
				return doctorFinding(rt.doctorCheckInodes(ctx),
					"du --inodes -x "+rt.dataDir+" | sort -n | tail",
					"Find the directory holding the most small files, clear it, then re-check."), nil
			},
		}),
		fixit.GuidedCheckFix(fixit.GuidedDeps{
			ID: "disk.io.latency", CheckID: "disk_io_latency", Subject: "disk",
			Title: "Investigate slow disk writes",
			Why:   "Slow fsyncs slow every deploy and database on this host, and freeing space does not help.",
			Risk:  fixit.RiskSafe,
			Check: func(context.Context) (fixit.Finding, error) {
				return doctorFinding(rt.doctorCheckDiskIOLatency(), "iostat -x 2 3",
					"Check for a saturated disk, a network volume under load or a nearly full fragmented disk, then re-check."), nil
			},
		}),
	}
	fixes = append(fixes, rt.controlPlaneDRFix(), rt.tlsMinVersionFix(), rt.defaultAlertsFix())
	fixes = append(fixes, rt.drillTargetFixes()...)
	if rt.authLib.tokens != nil {
		eng := rt.authLib.tokens
		fixes = append(fixes, fixit.LegacyTokensFix(fixit.LegacyTokensDeps{
			Pending: func(ctx context.Context) (int, error) {
				sum, err := eng.LegacyImportStatus(ctx)
				return sum.Pending, err
			},
			Migrate: func(ctx context.Context) error {
				_, err := eng.ImportLegacyTokens(ctx)
				return err
			},
		}))
	}
	return fixes
}

const (
	defaultAlertsFixID = "alerts.defaults.create"
	// defaultAlertsCreatedKey remembers which rule ids this fix made, so only those are ever offered for removal.
	defaultAlertsCreatedKey = "alerts_defaults_created"
)

// ruleLister reads every rule, including user-made platform-wide ones filed under an app.
type ruleLister interface {
	ListRules(ctx context.Context) ([]alerting.Rule, error)
}

// defaultAlertGroups are the event kinds the fix covers; a user rule of any kind in a group counts as coverage.
var defaultAlertGroups = [][]alerting.Kind{
	{alerting.KindNodeDiskSpace},
	{alerting.KindNodeOffline},
	{alerting.KindDeployFailed},
	{alerting.KindCertExpiry, alerting.KindCertExpiring},
}

// missingDefaultAlerts returns the shipped default specs for groups with no rule yet.
// Specs and their thresholds come from the same env-seeded config the first-boot seeder uses.
func (rt *Router) missingDefaultAlerts(ctx context.Context) ([]alerting.DefaultRuleSpec, error) {
	lister, ok := rt.alertRules.(ruleLister)
	if !ok {
		return nil, fixit.ErrCannotFixHere
	}
	have, err := lister.ListRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("fixit: list alert rules: %w", err)
	}
	specs := alerting.DefaultRuleSpecs(alerting.DefaultsConfigFromEnv(os.Getenv))
	var out []alerting.DefaultRuleSpec
	for _, group := range defaultAlertGroups {
		if alertGroupCovered(have, group) {
			continue
		}
		for _, sp := range specs {
			if sp.Rule.Kind == group[0] {
				out = append(out, sp)
				break
			}
		}
	}
	return out, nil
}

func alertGroupCovered(have []alerting.Rule, group []alerting.Kind) bool {
	for _, r := range have {
		for _, k := range group {
			if r.Kind == k {
				return true
			}
		}
	}
	return false
}

// defaultAlertsFix creates the missing default rules for disk, node offline, deploy failed and certificate expiry.
// It adds no channel and sends nothing; the rules record to the alert history and inbox like seeded ones.
func (rt *Router) defaultAlertsFix() fixit.Fix {
	return fixit.Fix{
		ID: defaultAlertsFixID, CheckID: "default_alert_rules", Subject: "alerts", Kind: fixit.KindAuto,
		Title: "Create default alert rules",
		Why:   "Without rules for disk usage, offline nodes, failed deploys and expiring certificates, those problems go unnoticed.",
		Risk:  fixit.RiskSafe, Reversible: true, Needs: AbilityRoot,
		Detect: func(ctx context.Context) (fixit.Applicability, error) {
			a := fixit.Applicability{Changes: []fixit.Change{}}
			missing, err := rt.missingDefaultAlerts(ctx)
			if errors.Is(err, fixit.ErrCannotFixHere) || (err == nil && len(missing) == 0) {
				return a, nil
			}
			if err != nil {
				// A failed rule read must not show as healthy while rules are missing.
				return a, err
			}
			a.Failing = true
			ids := make([]string, 0, len(missing))
			for _, sp := range missing {
				ids = append(ids, sp.Key)
				a.Changes = append(a.Changes, fixit.Change{Label: "Create alert rule: " + sp.Rule.Name, Detail: "undo by deleting rule " + sp.Key})
			}
			a.Detail = fmt.Sprintf("%d default alert rules are missing", len(missing))
			a.Signature = "default_alert_rules:" + fmt.Sprint(ids)
			return a, nil
		},
		Run: func(ctx context.Context, in fixit.Input) error {
			missing, err := rt.missingDefaultAlerts(ctx)
			if err != nil {
				return err
			}
			var created []string
			for _, sp := range missing {
				r := sp.Rule
				r.ID, r.ResourceID, r.Enabled = sp.Key, alerting.DefaultRuleResource, true
				if err := rt.alertRules.SaveRule(ctx, r); err != nil {
					return fmt.Errorf("fixit: create alert rule %q: %w", sp.Key, err)
				}
				created = append(created, sp.Key)
			}
			return rt.recordDefaultAlertsCreated(ctx, created, in.Actor)
		},
	}
}

func (rt *Router) recordDefaultAlertsCreated(ctx context.Context, ids []string, actor string) error {
	if rt.fixit.store == nil || len(ids) == 0 {
		return nil
	}
	prev, _, err := rt.fixit.store.GetFixitSetting(ctx, defaultAlertsCreatedKey)
	if err != nil {
		return fmt.Errorf("fixit: read created rules: %w", err)
	}
	all := append(strings.Fields(prev), ids...)
	return rt.fixit.store.SetFixitSetting(ctx, defaultAlertsCreatedKey, strings.Join(all, " "), actor, time.Now())
}
