package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/incident"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// startMonitors watches the monitors.enabled runtime setting (seeded by APP_MONITORS_ENABLED) and
// starts or stops the engine to match, so toggling it needs no restart.
func (s *bootState) startMonitors() {
	cfg, err := monitor.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		s.logger.Error("monitors configuration invalid", slog.String("error", err.Error()))
		os.Exit(1)
	}
	go s.superviseMonitors(cfg)
}

func (s *bootState) superviseMonitors(cfg monitor.Config) {
	var stop context.CancelFunc
	var done chan struct{}
	tick := time.NewTicker(cfg.FlushInterval)
	defer tick.Stop()
	for {
		on := s.apiRouter.RuntimeSettings().Bool(s.ctx, runtimesettings.KeyMonitorsEnabled)
		switch {
		case on && stop == nil:
			seedMonitorAlerts(s.ctx, s.logger, s.alertingDB)
			ctx, cancel := context.WithCancel(s.ctx)
			stop, done = cancel, make(chan struct{})
			go func() { defer close(done); s.runMonitors(ctx, cfg) }()
			s.logger.Info("monitors started")
		case !on && stop != nil:
			stop()
			<-done
			s.apiRouter.SetMonitors(nil)
			stop = nil
			s.logger.Info("monitors stopped")
		}
		select {
		case <-s.ctx.Done():
			if stop != nil {
				stop()
				<-done
			}
			return
		case <-tick.C:
		}
	}
}

// runMonitors blocks until ctx ends, running the engine and the incident helpers around it.
func (s *bootState) runMonitors(ctx context.Context, cfg monitor.Config) {
	cfg.UserAgent = s.b.BinaryName + "-monitor"
	downs := alerting.NewMonitorDownTracker()
	unknowns := alerting.NewMonitorDownTracker()
	hold := &monitorMaintenance{Hosts: s.db, Logger: s.logger}
	if s.alertingDB != nil {
		hold.Alerts = s.alertingDB
	}
	opener := s.newIncidentOpener(hold)
	linker := s.newMonitorLinker(hold)
	localNode := meshLocalNodeID(s.meshCfg)
	if localNode == "" {
		localNode = readLocalNodeID(s.agentDataDir)
	}
	forget := func(id string) { downs.Forget(id); unknowns.Forget(id) }
	notifyUnknown := func(m monitor.Monitor, rounds int, unknown bool) {
		unknowns.Record(m.ID, m.Name, fmt.Sprintf("no verdict for %d rounds", rounds), unknown, time.Now())
		s.logger.Warn("monitor unknown state changed", slog.String("monitor", m.ID), slog.Bool("unknown", unknown))
	}
	opts := monitor.Options{Config: cfg, Store: s.db, Heartbeats: s.db, Logger: s.logger, OnDelete: forget, NotifyUnknown: notifyUnknown, LocalNodeID: localNode, Notify: func(t monitor.Transition) {
		downs.Record(t.Monitor.ID, t.Monitor.Name, t.Reason, t.State == monitor.StateDown, time.Now())
		if opener != nil {
			opener.Notify(t)
		}
		if linker != nil {
			linker.Notify(t)
		}
		s.logger.Warn("monitor state changed", slog.String("monitor", t.Monitor.ID), slog.String("state", t.State), slog.String("reason", t.Reason))
	}}
	opts.Skip = monitorAppState{Apps: s.db, Logger: s.logger}.Skip
	if s.agentRegistry != nil {
		opts.Remote = agent.MonitorProber{Registry: s.agentRegistry, MaxRedirects: cfg.MaxRedirects}
	}
	if s.secretsManager != nil {
		opts.Secrets = s.secretsManager
	}
	svc := monitor.New(opts)
	hold.Monitor = svc.Get
	// Before the alert engine sees the tracker, or an open monitor_down alert resolves and refires.
	svc.Restore(ctx)
	if s.alertingEngine != nil {
		s.alertingEngine.SetMonitorDowns(heldMonitorDowns{ctx: ctx, src: downs, hold: hold})
		s.alertingEngine.SetMonitorUnknowns(unknowns)
	}
	svc.SetRawRetentionSource(retentionSetting(s.apiRouter, runtimesettings.KeyMonitorRawRetained, 0))
	svc.SetUnknownRoundsSource(func() int {
		return s.apiRouter.RuntimeSettings().Int(context.Background(), runtimesettings.KeyMonitorUnknownRounds)
	})
	s.apiRouter.SetMonitors(svc)
	var wg sync.WaitGroup
	run := func(f func(context.Context)) {
		wg.Add(1)
		go func() { defer wg.Done(); f(ctx) }()
	}
	run(svc.Run)
	if linker != nil {
		linker.SetPublisher(s.apiRouter.EmitStatusIncident)
		linker.SetMonitors(svc)
		run(linker.Run)
	}
	if opener != nil {
		opener.SetMonitors(svc)
		run(opener.Run)
	}
	wg.Wait()
}

// newIncidentOpener returns nil unless APP_MONITORS_ENABLED and APP_INCIDENTS_ENABLED are both true.
func (s *bootState) newIncidentOpener(hold *monitorMaintenance) *incident.Opener {
	cfg, err := incident.ConfigFromEnv(os.LookupEnv)
	if err != nil {
		s.logger.Error("incidents configuration invalid", slog.String("error", err.Error()))
		os.Exit(1)
	}
	if !cfg.Enabled || s.alertingDB == nil {
		return nil
	}
	guard := incidentAlertGuard{Src: s.alertingDB, Logger: s.logger, Hold: hold}
	incidents := s.incidentStore()
	s.apiRouter.SetIncidents(incidents, cfg.UpdateBodyMax)
	return incident.New(cfg, incidents, guard, s.logger)
}

// newMonitorLinker builds the opt-in status page link; it runs under APP_MONITORS_ENABLED alone and
// does nothing for a monitor until its status_link setting is on.
func (s *bootState) newMonitorLinker(hold *monitorMaintenance) *incident.Linker {
	cfg, err := incident.LinkConfigFromEnv(os.LookupEnv)
	if err != nil {
		s.logger.Error("monitor link configuration invalid", slog.String("error", err.Error()))
		os.Exit(1)
	}
	var guard incident.Guard
	if s.alertingDB != nil {
		guard = incidentAlertGuard{Src: s.alertingDB, Logger: s.logger, Hold: hold}
	}
	audit := func(ctx context.Context, action, monitorID, incidentID string) {
		detail, _ := json.Marshal(map[string]string{"monitor_id": monitorID, "incident_id": incidentID})
		e := store.AuditEntry{ID: incident.NewAuditID(), ActorType: "system", ActorName: "monitor-link", Method: "SYSTEM",
			Path: "/api/v1/monitors/" + monitorID, StatusCode: 200, CreatedAt: store.FormatAuditTime(time.Now()),
			ClientKind: "system", Action: action, Detail: string(detail)}
		if err := s.db.SaveAuditEntry(ctx, e); err != nil {
			s.logger.Error("monitor link audit failed", slog.String("error", err.Error()))
		}
	}
	return incident.NewLinker(cfg, s.incidentStore(), guard, nil, audit, s.logger)
}
