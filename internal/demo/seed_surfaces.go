package demo

import (
	"fmt"
	"math"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const (
	processApp = "checkout-worker"
	volumeApp  = "n8n"
	volumeName = "n8n-data"
	liveApp    = "marketing-site"
)

// surfaces fills the process, volume and live deploy views.
// Calm scenario only, so the public incident storyline stays as it was.
func (s *seeder) surfaces() error {
	// ref: 4a2828cfabf7
	if !s.opts.calm() {
		return nil
	}
	for _, step := range []func() error{s.processes, s.volume, s.liveDeploys} {
		if err := step(); err != nil {
			return fmt.Errorf("demo: seed surfaces: %w", err)
		}
	}
	return nil
}

func (s *seeder) processes() error {
	svc, err := s.db.GetDesiredService(s.ctx, processApp)
	if err != nil {
		return err
	}
	two, one := 2, 1
	return s.db.SaveServiceProcesses(s.ctx, processApp, svc.ReleaseKey(), map[string]spec.Process{
		"worker":            {Command: []string{"node", "worker.js", "--queue", "orders"}, Replicas: &two},
		"scheduler":         {Command: []string{"node", "scheduler.js"}, Replicas: &one},
		spec.ProcessRelease: {Command: []string{"npm", "run", "db:migrate"}, Timeout: "10m"},
	})
}

func (s *seeder) volume() error {
	svc, err := s.db.GetDesiredService(s.ctx, volumeApp)
	if err != nil {
		return err
	}
	svc.Volumes = []store.ServiceVolume{{Name: store.ServiceVolumeName(volumeApp, volumeName), ContainerPath: "/home/node/.n8n"}}
	return s.db.SaveDesiredService(s.ctx, *svc)
}

func (s *seeder) liveDeploys() error {
	spec := appSpecs[0]
	for _, a := range appSpecs {
		if a.name == liveApp {
			spec = a
		}
	}
	queued := s.opts.Anchor.Add(-40 * time.Second)
	for i, row := range []struct {
		status, sha, title string
		at                 time.Time
		queuedAt           *time.Time
	}{
		{store.DeployAttemptStatusRunning, "9c2f1ab", "feat: add pricing page toggle", s.opts.Anchor.Add(-90 * time.Second), nil},
		{store.DeployAttemptStatusQueued, "d41b7e0", "fix: correct footer links", queued, &queued},
	} {
		da := store.DeployAttempt{
			ID: fmt.Sprintf("dep_%s_live_%d", liveApp, i+1), ServiceName: liveApp,
			Image: spec.image + ":" + row.sha, CommitSHA: row.sha,
			Source: store.DeployAttemptSourceWebhook, Status: row.status, StartedAt: row.at, QueuedAt: row.queuedAt,
			Sequence: int64(100 + i), Branch: "main", CommitMessage: row.title, Author: userSpecs[1].name,
			Snapshot: store.DeployAttemptSnapshot{Port: spec.port, Replicas: spec.replicas, Strategy: spec.strategy},
		}
		if err := s.db.SaveDeployAttempt(s.ctx, da); err != nil {
			return err
		}
	}
	return nil
}

// volumeGrowth writes two weeks of used and total bytes for the demo volume.
func (t *telemetrySeeder) volumeGrowth() error {
	if !t.story.calm {
		return nil
	}
	id := alerting.VolumeResourceID(volumeApp + "/" + volumeName)
	const gib = float64(1 << 30)
	var out []telemetry.Sample
	for _, at := range t.grid() {
		days := float64(historyDays) - t.anchor.Sub(at).Hours()/24
		// Monotonic on purpose: per-sample jitter reads as noise on the chart.
		used := (1.2 + 0.19*days + 0.08*math.Sin(days)) * gib
		out = append(out,
			telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeUsedBytes, Timestamp: at, Value: used},
			telemetry.Sample{ResourceID: id, Metric: alerting.MetricVolumeTotalBytes, Timestamp: at, Value: 10 * gib})
	}
	return t.tdb.WriteSamples(t.ctx, out)
}
