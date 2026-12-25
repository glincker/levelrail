package fixit

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// LogLimitFixID is the fix that caps container logs and recreates the apps that lack a cap.
const LogLimitFixID = "docker.logs.limit"

// LogLimitParamPrefix starts the parameter name; the rest identifies the previewed plan.
const LogLimitParamPrefix = "rotation."

const logLimitCheckID = "container_log_rotation"

// ErrLogLimitPlan means the request does not name the plan that would run now.
var ErrLogLimitPlan = errors.New("the plan changed since it was shown, or none was named: preview the fix again")

// LogLimitApp is an app with a current container that keeps an unbounded log.
type LogLimitApp struct {
	Name       string
	Containers []string
	// Blocked says why the app is not restarted, empty when it is.
	Blocked string
}

// LogLimitContainer is an unbounded container the fix leaves alone.
type LogLimitContainer struct{ Name, Reason string }

// LogLimitPlan is what the server sees right now. SizeMB and Files are the saved settings.
type LogLimitPlan struct {
	SizeMB, Files int
	Apps          []LogLimitApp
	Left          []LogLimitContainer
	// PendingDefaults is true when a managed container is unbounded, so unset limits matter.
	PendingDefaults bool
	NotChecked      string
}

// LogLimitDeps reads the plan, saves the two settings and restarts one app until it is healthy.
type LogLimitDeps struct {
	Plan      func(ctx context.Context) (LogLimitPlan, error)
	SetLimits func(ctx context.Context, sizeMB, files int, actor string) error
	Restart   func(ctx context.Context, app, actor string) error
	// Deadline bounds a whole run of n apps; nil or zero leaves it unbounded.
	Deadline func(ctx context.Context, n int) time.Duration
}

func (p LogLimitPlan) restartable() []LogLimitApp {
	// ref: f892910887c9
	var out []LogLimitApp
	for _, a := range p.Apps {
		if a.Blocked == "" {
			out = append(out, a)
		}
	}
	return out
}

func (p LogLimitPlan) unset() bool { return p.SizeMB <= 0 || p.Files <= 0 }

// Failing is true while there is something this fix can change.
func (p LogLimitPlan) Failing() bool {
	return len(p.restartable()) > 0 || (p.unset() && p.PendingDefaults)
}

func (p LogLimitPlan) signature() string {
	return fmt.Sprintf("%d:%d|%v|%v", p.SizeMB, p.Files, p.Apps, p.Left)
}

// ParamName binds an apply to this plan, old setting values included.
func (p LogLimitPlan) ParamName() string {
	return LogLimitParamPrefix + Fingerprint(logLimitCheckID, Applicability{Signature: p.signature()})
}

func (p LogLimitPlan) paramDefault() string {
	side := func(v int) string {
		if v <= 0 {
			return ""
		}
		return strconv.Itoa(v)
	}
	if p.SizeMB <= 0 && p.Files <= 0 {
		return ""
	}
	return side(p.SizeMB) + ":" + side(p.Files)
}

// Limits reads "SIZE_MB:FILES" for this plan. A saved value is kept, so its side may be
// left empty; a different number there is refused.
func (p LogLimitPlan) Limits(params map[string]string) (sizeMB, files int, err error) {
	raw, ok := params[p.ParamName()]
	if !ok {
		return 0, 0, ErrLogLimitPlan
	}
	left, right, _ := strings.Cut(strings.TrimSpace(raw), ":")
	side := func(text string, saved int, what string) (int, error) {
		if text == "" && saved > 0 {
			return saved, nil
		}
		n, err := strconv.Atoi(text)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("give the limits as SIZE_MB:FILES, for example the %s as a number above 0", what)
		}
		if saved > 0 && n != saved {
			return 0, fmt.Errorf("the %s is already set to %d; change it in Settings, not here", what, saved)
		}
		return n, nil
	}
	if sizeMB, err = side(left, p.SizeMB, "log file size"); err != nil {
		return 0, 0, err
	}
	if files, err = side(right, p.Files, "log file count"); err != nil {
		return 0, 0, err
	}
	return sizeMB, files, nil
}

func (p LogLimitPlan) applicability() Applicability {
	a := Applicability{Failing: p.Failing(), Signature: p.signature(), Changes: []Change{}, Targets: len(p.restartable())}
	a.Detail = fmt.Sprintf("%d apps to restart, %d containers left alone", len(p.restartable()), len(p.Left))
	if p.NotChecked != "" {
		a.Detail += "; " + p.NotChecked
	}
	if !a.Failing {
		return a
	}
	if p.unset() {
		a.Changes = append(a.Changes, Change{
			Label:  "Set containers.log_max_size_mb and containers.log_max_files",
			Detail: fmt.Sprintf("now %d and %d (0 is no limit); you give the new values as SIZE_MB:FILES", p.SizeMB, p.Files),
		})
		a.Reason = "Give the limits as SIZE_MB:FILES. A value already set is kept."
	} else {
		a.Changes = append(a.Changes, Change{Label: "Keep the log limits", Detail: fmt.Sprintf("%d MB per file, %d files", p.SizeMB, p.Files)})
	}
	if len(p.restartable()) > 0 {
		a.Changes = append(a.Changes, Change{Label: "Files inside a restarted container that are not on a volume are lost", Detail: "a restart creates a new container"})
	}
	for _, app := range p.Apps {
		if app.Blocked != "" {
			a.Changes = append(a.Changes, Change{Label: "Not restarted: app " + app.Name, Detail: app.Blocked})
			continue
		}
		a.Changes = append(a.Changes, Change{Label: "Restart app " + app.Name,
			Detail: strings.Join(app.Containers, ", ") + " has no log limit; one app at a time, stops at the first unhealthy one"})
	}
	for _, c := range p.Left {
		a.Changes = append(a.Changes, Change{Label: "Left alone: " + c.Name, Detail: c.Reason})
	}
	a.Param = &Param{Name: p.ParamName(), Default: p.paramDefault(), Free: true, Options: []Option{}}
	return a
}

// LogRotationFix sets the missing log limits and restarts the affected apps one at a time.
func LogRotationFix(d LogLimitDeps) Fix {
	return Fix{
		ID: LogLimitFixID, CheckID: logLimitCheckID, Subject: "docker", Kind: KindAuto,
		Title: "Limit container log size",
		Why:   "A container log with no size limit can fill the disk and stop every app on the server.",
		Risk:  RiskRestarts, Reversible: false, NoStanding: true, Needs: "root",
		Detect: func(ctx context.Context) (Applicability, error) {
			p, err := d.Plan(ctx)
			if errors.Is(err, ErrCannotFixHere) {
				return Applicability{Changes: []Change{}}, nil
			}
			if err != nil {
				return Applicability{}, err
			}
			return p.applicability(), nil
		},
		Run: func(ctx context.Context, in Input) error {
			p, err := d.Plan(ctx)
			if err != nil {
				return err
			}
			size, files, err := p.Limits(in.Params)
			if err != nil {
				return err
			}
			if p.unset() {
				if err := d.SetLimits(ctx, size, files, in.Actor); err != nil {
					return fmt.Errorf("save the log limits: %w", err)
				}
			}
			apps := p.restartable()
			if d.Deadline != nil {
				if limit := d.Deadline(ctx, len(apps)); limit > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, limit)
					defer cancel()
				}
			}
			for i, app := range apps {
				if err := d.Restart(ctx, app.Name, in.Actor); err != nil {
					return fmt.Errorf("stopped at %s: %w (restarted: %s; not restarted: %s)",
						app.Name, err, appNames(apps[:i]), appNames(apps[i+1:]))
				}
			}
			return nil
		},
	}
}

func appNames(apps []LogLimitApp) string {
	if len(apps) == 0 {
		return "none"
	}
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}
