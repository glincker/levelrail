package tui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const deployListLimit = 100

// LiveAPI implements API over the HTTP client, one batched list call per section.
type LiveAPI struct {
	Client  *apiclient.Client
	Timeout time.Duration
}

func (l LiveAPI) ctx(parent context.Context) (context.Context, context.CancelFunc) {
	if l.Timeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, l.Timeout)
}

// sections runs one goroutine per section and collects failures by name.
type sections struct {
	wg   sync.WaitGroup
	mu   sync.Mutex
	errs map[string]string
}

func newSections() *sections { return &sections{errs: map[string]string{}} }

func (s *sections) run(name string, fn func() error) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		if err := fn(); err != nil {
			s.mu.Lock()
			s.errs[name] = err.Error()
			s.mu.Unlock()
		}
	}()
}

func (s *sections) wait() map[string]string {
	s.wg.Wait()
	return s.errs
}

// Fast fetches apps, deployments and the attention feed concurrently.
func (l LiveAPI) Fast(parent context.Context) Fast {
	var out Fast
	ctx, cancel := l.ctx(parent)
	defer cancel()
	s := newSections()
	s.run(SecApps, func() error {
		v, err := l.Client.ListAppEntries(ctx)
		out.Apps = appRows(v)
		return err
	})
	s.run(SecDeploys, func() error {
		v, err := l.Client.ListDeployments(ctx, apiclient.DeploymentListOptions{Limit: deployListLimit})
		out.Deploys = deployRows(v.Items)
		return err
	})
	s.run(SecAttention, func() error {
		v, err := l.Client.GetAttentionFeed(ctx)
		out.Attention = attentionRows(v)
		return err
	})
	out.Errs = s.wait()
	return out
}

// Slow fetches databases, nodes, domains, backups, mesh and server version.
func (l LiveAPI) Slow(parent context.Context) Slow {
	var out Slow
	ctx, cancel := l.ctx(parent)
	defer cancel()
	s := newSections()
	s.run(SecDatabases, func() error {
		v, err := l.Client.ListDatabases(ctx)
		out.Databases = dbRows(v)
		return err
	})
	s.run(SecNodes, func() error {
		v, err := l.Client.ListNodes(ctx)
		if err != nil {
			return err
		}
		out.Nodes = nodeRows(l.Client.WithLocalNode(ctx, v))
		return nil
	})
	s.run(SecDomains, func() error {
		v, err := l.Client.ListDomains(ctx)
		out.Domains = domainRows(v)
		return err
	})
	s.run(SecBackups, func() error {
		v, err := l.Client.ListAllBackups(ctx, apiclient.ListBackupsOptions{Limit: deployListLimit})
		out.Backups = backupRows(v)
		return err
	})
	s.run(SecMesh, func() error {
		v, err := l.Client.GetMeshStatus(ctx)
		var apiErr *apiclient.APIError
		// A 501 means mesh networking is off, which is not a fault.
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotImplemented {
			return nil
		}
		if err != nil {
			return err
		}
		out.Mesh = meshInfo(v)
		return nil
	})
	s.run(SecServer, func() error {
		v, err := l.Client.GetUpdates(ctx)
		out.Server = ServerInfo{Version: v.CurrentVersion, UpdateAvailable: v.UpdateAvailable}
		return err
	})
	out.Errs = s.wait()
	return out
}

// Restart restarts app.
func (l LiveAPI) Restart(ctx context.Context, app string) error {
	_, err := l.Client.RestartApp(ctx, app)
	return wrapAction("restart", app, err)
}

// Start starts a stopped app.
func (l LiveAPI) Start(ctx context.Context, app string) error {
	_, err := l.Client.StartApp(ctx, app)
	return wrapAction("start", app, err)
}

// Stop stops app.
func (l LiveAPI) Stop(ctx context.Context, app string) error {
	_, err := l.Client.StopApp(ctx, app)
	return wrapAction("stop", app, err)
}

// Deploy redeploys app with image.
func (l LiveAPI) Deploy(ctx context.Context, app, image string) error {
	_, err := l.Client.DeployAppWith(ctx, app, apiclient.DeployTriggerRequest{Image: image, Confirm: true})
	return wrapAction("deploy", app, err)
}

// Rollback redeploys a past succeeded deploy of app.
func (l LiveAPI) Rollback(ctx context.Context, app, deployID string) error {
	_, err := l.Client.RollbackToDeploy(ctx, app, deployID, apiclient.RollbackToRequest{Confirm: true})
	return wrapAction("rollback", app, err)
}

// Scale sets the replica count, keeping every other field as stored.
func (l LiveAPI) Scale(ctx context.Context, app string, replicas int) error {
	a, err := l.Client.GetApp(ctx, app)
	if err != nil {
		return wrapAction("scale", app, err)
	}
	a.Replicas = replicas
	_, err = l.Client.UpdateApp(ctx, app, a)
	return wrapAction("scale", app, err)
}

// SetEnv sets one plain env key, keeping every other field as stored.
func (l LiveAPI) SetEnv(ctx context.Context, app, key, value string) error {
	a, err := l.Client.GetApp(ctx, app)
	if err != nil {
		return wrapAction("env", app, err)
	}
	env := make(map[string]string, len(a.Env)+1)
	for k, v := range a.Env {
		env[k] = v
	}
	env[key] = value
	a.Env = env
	_, err = l.Client.UpdateApp(ctx, app, a)
	return wrapAction("env", app, err)
}

// CancelDeploy cancels a queued, held or running deploy.
func (l LiveAPI) CancelDeploy(ctx context.Context, app, deployID string) error {
	_, err := l.Client.CancelDeploy(ctx, app, deployID)
	return wrapAction("cancel deploy of", app, err)
}

// CordonNode stops new apps from being placed on a node.
func (l LiveAPI) CordonNode(ctx context.Context, id string) error {
	_, err := l.Client.CordonNode(ctx, id)
	return wrapAction("cordon", id, err)
}

// UncordonNode opens a cordoned node for apps again.
func (l LiveAPI) UncordonNode(ctx context.Context, id string) error {
	_, err := l.Client.UncordonNode(ctx, id)
	return wrapAction("uncordon", id, err)
}

// DrainPlan previews where a drain would move what runs on a node; nothing changes.
func (l LiveAPI) DrainPlan(parent context.Context, id string) (DrainPlan, error) {
	ctx, cancel := l.ctx(parent)
	defer cancel()
	p, err := l.Client.GetNodeDrainPlan(ctx, id, "")
	if err != nil {
		return DrainPlan{}, wrapAction("plan drain of", id, err)
	}
	return drainPlanView(p), nil
}

// StartDrain cordons a node and starts moving what runs on it.
func (l LiveAPI) StartDrain(ctx context.Context, id string) (DrainState, error) {
	d, err := l.Client.StartNodeDrain(ctx, id, "")
	if err != nil {
		return DrainState{}, wrapAction("drain", id, err)
	}
	return drainView(d), nil
}

// DrainStatus reads the progress of a running drain.
func (l LiveAPI) DrainStatus(parent context.Context, drainID string) (DrainState, error) {
	ctx, cancel := l.ctx(parent)
	defer cancel()
	d, err := l.Client.GetNodeDrain(ctx, drainID)
	if err != nil {
		return DrainState{}, wrapAction("read drain", drainID, err)
	}
	return drainView(d), nil
}

// RestartDatabase restarts a database.
func (l LiveAPI) RestartDatabase(ctx context.Context, name string) error {
	_, err := l.Client.RestartDatabase(ctx, name)
	return wrapAction("restart", name, err)
}

// StartDatabase starts a suspended database.
func (l LiveAPI) StartDatabase(ctx context.Context, name string) error {
	_, err := l.Client.StartDatabase(ctx, name)
	return wrapAction("start", name, err)
}

// StopDatabase suspends a database.
func (l LiveAPI) StopDatabase(ctx context.Context, name string) error {
	_, err := l.Client.StopDatabase(ctx, name)
	return wrapAction("stop", name, err)
}

// BackupDatabase backs up to the scheduled target, or to the only target there is.
func (l LiveAPI) BackupDatabase(ctx context.Context, name string) error {
	db, err := l.Client.GetDatabase(ctx, name)
	if err != nil {
		return wrapAction("back up", name, err)
	}
	target := db.BackupTargetID
	if target == "" {
		targets, err := l.Client.ListBackupTargets(ctx)
		if err != nil {
			return wrapAction("back up", name, err)
		}
		if len(targets) != 1 {
			return fmt.Errorf("back up %s: no scheduled target; run backups trigger %s --target ID", name, name)
		}
		target = targets[0].ID
	}
	_, err = l.Client.TriggerBackup(ctx, name, target)
	return wrapAction("back up", name, err)
}

// RunJob starts one run of an app's scheduled job now.
func (l LiveAPI) RunJob(ctx context.Context, app, id string) error {
	_, err := l.Client.RunJob(ctx, app, id)
	return wrapAction("run task on", app, err)
}

// Approvals lists the deploy approvals still waiting.
func (l LiveAPI) Approvals(ctx context.Context) ([]ApprovalRow, error) {
	list, err := l.Client.ListDeployApprovals(ctx, "pending", "")
	if err != nil {
		return nil, fmt.Errorf("list approvals: %w", err)
	}
	out := make([]ApprovalRow, 0, len(list))
	for _, a := range list {
		by := a.RequestedByName
		if by == "" {
			by = a.RequestedBy
		}
		out = append(out, ApprovalRow{ID: a.ID, App: a.ServiceName, Action: a.Action, Image: a.Image, RequestedBy: by, ExpiresAt: a.ExpiresAt, AlsoRemoves: a.AlsoRemoves})
	}
	return out, nil
}

// Approve approves a held deploy. No step-up proof is collected here.
func (l LiveAPI) Approve(ctx context.Context, id string) error {
	_, err := l.Client.ApproveDeployApproval(ctx, id)
	return l.decisionError("approve", err)
}

// Reject rejects a held deploy with a reason.
func (l LiveAPI) Reject(ctx context.Context, id, reason string) error {
	_, err := l.Client.RejectDeployApproval(ctx, id, reason)
	return l.decisionError("reject", err)
}

// decisionError sends a step-up refusal to the dashboard instead of working around it.
func (l LiveAPI) decisionError(verb string, err error) error {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && strings.HasPrefix(apiErr.Code, "step_up") {
		return fmt.Errorf("%s needs a step-up confirmation, decide it at %s/approvals", verb, l.Client.BaseURL())
	}
	return wrapAction(verb, "approval", err)
}

// Diagnose explains one past deploy attempt of app.
func (l LiveAPI) Diagnose(parent context.Context, app, deployID string) (Diagnosis, error) {
	ctx, cancel := l.ctx(parent)
	defer cancel()
	d, err := l.Client.DiagnoseApp(ctx, app, deployID)
	if err != nil {
		return Diagnosis{}, wrapAction("diagnose", app, err)
	}
	return diagnosisView(d), nil
}

// Logs tails an app or database log stream until ctx ends.
func (l LiveAPI) Logs(ctx context.Context, kind LogKind, name string, onLine func(LogLine) error) error {
	fn := func(e apiclient.LogStreamEntry) error {
		return onLine(LogLine{Text: e.Line, Stream: e.Stream})
	}
	if kind == LogDatabase {
		return l.Client.StreamDatabaseLogs(ctx, name, fn)
	}
	return l.Client.StreamLogs(ctx, name, fn)
}

func wrapAction(verb, app string, err error) error {
	if err != nil {
		return fmt.Errorf("%s %s: %w", verb, app, err)
	}
	return nil
}
