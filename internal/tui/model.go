package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	defaultRefresh   = 2 * time.Second
	defaultSlowEvery = 5
	defaultLogBuffer = 2000
	actionTimeout    = 60 * time.Second
)

// Options configures a Model. Zero values pick sane defaults.
type Options struct {
	Prog      string
	Profile   string
	Host      string
	ReadOnly  bool
	Color     bool
	Refresh   time.Duration
	SlowEvery int
	LogBuffer int
	Now       func() time.Time

	// ReduceMotion turns the loading spinner into plain text.
	ReduceMotion bool
	// Protected marks the active context so the header shows a "!".
	Protected bool
	// Contexts lists the saved contexts the switcher offers; Switch builds
	// the API for one, so this package never touches the credential store.
	Contexts []ContextInfo
	Switch   func(name string) (API, ContextInfo, error)

	// Per panel retry backoff: base doubles per failure up to max, and jitter
	// (0 to 1) shortens a delay by up to that fraction. Rand is injectable.
	BackoffBase   time.Duration
	BackoffMax    time.Duration
	BackoffJitter float64
	Rand          func() float64
}

func (o Options) withDefaults() Options {
	if o.Refresh <= 0 {
		o.Refresh = defaultRefresh
	}
	if o.SlowEvery <= 0 {
		o.SlowEvery = defaultSlowEvery
	}
	if o.LogBuffer <= 0 {
		o.LogBuffer = defaultLogBuffer
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.BackoffBase <= 0 {
		o.BackoffBase = defaultBackoffBase
	}
	if o.BackoffMax < o.BackoffBase {
		o.BackoffMax = max(defaultBackoffMax, o.BackoffBase)
	}
	if o.BackoffJitter < 0 || o.BackoffJitter > 1 {
		o.BackoffJitter = defaultBackoffJitter
	}
	if o.Rand == nil {
		o.Rand = rand.Float64 //nolint:gosec,forbidigo // jitter only spreads retries, not security sensitive
	}
	return o
}

type viewID int

const (
	viewApps viewID = iota
	viewDatabases
	viewDeploys
	viewNodes
	viewDomains
	viewAlerts
	viewBackups
	viewCount
)

var viewNames = [viewCount]string{"Apps", "Databases", "Deploys", "Nodes", "Domains", "Alerts", "Backups"}

type screen int

const (
	screenList screen = iota
	screenDetail
	screenLogs
	screenDeploy
	screenDrain
)

type inputMode int

const (
	modeNormal inputMode = iota
	modeFilter
	modeCommand
	modeConfirm
	modeHelp
	modeSwitch
	modeApprovals
	modeReason
)

type actionKind int

const (
	actRestart actionKind = iota
	actStart
	actStop
	actDeploy
	actRollback
	actScale
	actEnv
	actDBRestart
	actDBStart
	actDBStop
	actDBBackup
	actApprove
	actReject
	actCancelDeploy
	actCordon
	actUncordon
	actDrain
	actRunJob
)

var actionVerbs = map[actionKind]string{
	actRestart: "restart", actStart: "start", actStop: "stop",
	actDeploy: "deploy", actRollback: "rollback",
	actScale: "scale", actEnv: "env",
	actDBRestart: "restart", actDBStart: "start", actDBStop: "stop", actDBBackup: "back up",
	actApprove: "approve", actReject: "reject",
	actCancelDeploy: "cancel deploy of", actCordon: "cordon", actUncordon: "uncordon", actDrain: "drain",
	actRunJob: "run task on",
}

type pendingAction struct {
	kind     actionKind
	app      string
	image    string
	deployID string
	nodeID   string
	jobID    string
	jobName  string
	replicas int
	envKey   string
	envValue string
	reason   string
	summary  string
}

type (
	fastMsg struct {
		data Fast
		gen  int
	}
	slowMsg struct {
		data Slow
		gen  int
	}
	tickMsg   time.Time
	actionMsg struct {
		label string
		err   error
		// database marks an action whose result shows in the slow sections.
		database bool
		// follow names the app whose logs open once the action is accepted.
		follow string
		gen    int
	}
)

// Model is the Bubble Tea model for the whole UI.
type Model struct {
	api    API
	opts   Options
	st     styles
	ctx    context.Context
	root   context.Context
	cancel context.CancelFunc
	// gen counts context switches so replies from the old server are dropped.
	gen       int
	panels    map[string]panel
	ctxCursor int

	approvals []ApprovalRow
	apCursor  int
	apSeq     int
	apLoading bool
	apErr     string

	w, h int

	view   viewID
	screen screen
	mode   inputMode
	cursor int
	offset int
	filter string
	input  string

	detailKind LogKind
	detailName string

	apps      []AppRow
	deploys   []DeployRow
	attention []AttentionRow
	databases []DBRow
	nodes     []NodeRow
	domains   []DomainRow
	backups   []BackupRow
	mesh      MeshInfo
	server    ServerInfo
	errs      map[string]string

	fastInFlight, slowInFlight bool
	ticks                      int

	notice    string
	noticeErr bool
	pending   *pendingAction

	logs  logsState
	diag  diagState
	drain drainState
}

// New builds a Model; ctx bounds every background call it makes.
func New(ctx context.Context, api API, opts Options) Model {
	opts = opts.withDefaults()
	child, cancel := context.WithCancel(ctx)
	return Model{
		api: api, opts: opts, st: newStyles(opts.Color), ctx: child, root: ctx, cancel: cancel,
		w: 100, h: 30, errs: map[string]string{}, panels: map[string]panel{},
		logs: logsState{follow: true},
	}
}

// Init starts the first fetches and the refresh ticker.
func (m Model) Init() tea.Cmd {
	m.fastInFlight, m.slowInFlight = true, true
	return tea.Batch(m.fetchFast(), m.fetchSlow(), m.tick())
}

func (m Model) tick() tea.Cmd {
	return tea.Tick(m.opts.Refresh, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m Model) fetchFast() tea.Cmd {
	api, ctx, gen := m.api, m.ctx, m.gen
	return func() tea.Msg { return fastMsg{data: api.Fast(ctx), gen: gen} }
}

func (m Model) fetchSlow() tea.Cmd {
	api, ctx, gen := m.api, m.ctx, m.gen
	return func() tea.Msg { return slowMsg{data: api.Slow(ctx), gen: gen} }
}

// Update routes messages to the handlers below.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.fixScroll()
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	case tickMsg:
		return m.handleTick()
	case fastMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		return m.applyFast(msg.data), nil
	case slowMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		return m.applySlow(msg.data), nil
	case approvalsMsg:
		return m.applyApprovals(msg), nil
	case actionMsg:
		return m.handleAction(msg)
	case drainPlanMsg:
		return m.handleDrainPlan(msg), nil
	case drainMsg:
		return m.handleDrain(msg)
	case drainPollMsg:
		return m.handleDrainPoll(msg)
	case diagMsg:
		return m.handleDiagnosis(msg), nil
	case logLineMsg:
		return m.handleLogLine(msg)
	case logEndMsg:
		return m.handleLogEnd(msg), nil
	}
	return m, nil
}

func (m Model) handleTick() (tea.Model, tea.Cmd) {
	cmds := []tea.Cmd{m.tick()}
	m.ticks++
	if !m.fastInFlight && m.groupDue(fastSections) {
		m.fastInFlight = true
		cmds = append(cmds, m.fetchFast())
	}
	if m.ticks%m.opts.SlowEvery == 0 && !m.slowInFlight && m.groupDue(slowSections) {
		m.slowInFlight = true
		cmds = append(cmds, m.fetchSlow())
	}
	return m, tea.Batch(cmds...)
}

func (m Model) applyFast(d Fast) Model {
	id := m.selectedIdentity()
	m.fastInFlight = false
	m.errs, m.panels = copyErrs(m.errs), copyPanels(m.panels)
	m.section(d.Errs, SecApps, func() { m.apps = d.Apps })
	m.section(d.Errs, SecDeploys, func() { m.deploys = d.Deploys })
	m.section(d.Errs, SecAttention, func() { m.attention = d.Attention })
	m.fixScroll()
	return m.reselect(id)
}

func (m Model) applySlow(d Slow) Model {
	id := m.selectedIdentity()
	m.slowInFlight = false
	m.errs, m.panels = copyErrs(m.errs), copyPanels(m.panels)
	m.section(d.Errs, SecDatabases, func() { m.databases = d.Databases })
	m.section(d.Errs, SecNodes, func() { m.nodes = d.Nodes })
	m.section(d.Errs, SecDomains, func() { m.domains = d.Domains })
	m.section(d.Errs, SecBackups, func() { m.backups = d.Backups })
	m.section(d.Errs, SecMesh, func() { m.mesh = d.Mesh })
	m.section(d.Errs, SecServer, func() { m.server = d.Server })
	return m.reselect(id)
}

// section records a failed section's error and keeps its previous data,
// or clears the error and applies fresh data. A failure that lands before
// the panel's backoff deadline is not counted, so the schedule stays honest.
func (m *Model) section(errs map[string]string, sec string, apply func()) {
	now := m.opts.Now()
	if msg, bad := errs[sec]; bad {
		m.errs[sec] = msg
		p := m.panels[sec]
		if p.failures > 0 && now.Before(p.nextRetry) {
			return
		}
		if p.failures == 0 {
			p.failSince = now
		}
		p.failures++
		p.reason, p.auth = shortReason(msg), authFailure(msg)
		p.nextRetry = now.Add(m.backoff(p.failures))
		m.panels[sec] = p
		return
	}
	delete(m.errs, sec)
	apply()
	m.panels[sec] = panel{loaded: true, lastOK: now}
}

func copyErrs(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (m Model) handleAction(msg actionMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.notice, m.noticeErr = clean(msg.err.Error()), true
		return m, nil
	}
	m.notice, m.noticeErr = msg.label+" requested", false
	if msg.database {
		m.slowInFlight = true
		return m, m.fetchSlow()
	}
	m.fastInFlight = true
	// Do not yank the user away from a prompt or another server.
	if msg.follow == "" || msg.gen != m.gen || m.mode != modeNormal {
		return m, m.fetchFast()
	}
	notice := m.notice
	m.detailKind, m.detailName = LogApp, msg.follow
	next, wait := m.openLogs(msg.follow)
	nm := next.(Model)
	nm.notice = notice
	return nm, tea.Batch(nm.fetchFast(), wait)
}

func (m Model) runAction(p pendingAction) tea.Cmd {
	api, ctx, gen := m.api, m.ctx, m.gen
	follow := ""
	switch p.kind {
	case actDeploy, actRestart, actRollback:
		follow = p.app
	}
	return func() tea.Msg {
		c, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		var err error
		switch p.kind {
		case actRestart:
			err = api.Restart(c, p.app)
		case actStart:
			err = api.Start(c, p.app)
		case actStop:
			err = api.Stop(c, p.app)
		case actDeploy:
			err = api.Deploy(c, p.app, p.image)
		case actRollback:
			err = api.Rollback(c, p.app, p.deployID)
		case actScale:
			err = api.Scale(c, p.app, p.replicas)
		case actEnv:
			err = api.SetEnv(c, p.app, p.envKey, p.envValue)
		case actDBRestart:
			err = api.RestartDatabase(c, p.app)
		case actDBStart:
			err = api.StartDatabase(c, p.app)
		case actDBStop:
			err = api.StopDatabase(c, p.app)
		case actDBBackup:
			err = api.BackupDatabase(c, p.app)
		case actApprove:
			err = api.Approve(c, p.deployID)
		case actCancelDeploy:
			err = api.CancelDeploy(c, p.app, p.deployID)
		case actCordon:
			err = api.CordonNode(c, p.nodeID)
		case actUncordon:
			err = api.UncordonNode(c, p.nodeID)
		case actReject:
			err = api.Reject(c, p.deployID, p.reason)
		case actRunJob:
			err = api.RunJob(c, p.app, p.jobID)
		}
		label := fmt.Sprintf("%s %s", actionVerbs[p.kind], p.app)
		if p.kind == actRunJob {
			label = fmt.Sprintf("run of task %s on %s", clean(p.jobName), p.app)
		}
		return actionMsg{label: label, err: err, follow: follow, gen: gen, database: isDatabaseAction(p.kind) || isNodeAction(p.kind)}
	}
}
