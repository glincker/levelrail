package platformimport

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

type dokploySchedule struct {
	Name     string `json:"name"`
	Cron     string `json:"cronExpression"`
	Command  string `json:"command"`
	Enabled  bool   `json:"enabled"`
	Timezone string `json:"timezone"`
}

type dokployServer struct {
	ServerID string `json:"serverId"`
	Name     string `json:"name"`
}

// scheduleReader keeps the first read failure, so many failed reads make one warning.
type scheduleReader struct {
	s      *DokploySource
	failed int
	first  string
}

func (r *scheduleReader) fail(err error) {
	// ref: 7fcb6390b8f2
	if r.failed == 0 {
		r.first = err.Error()
	}
	r.failed++
}

func (r *scheduleReader) list(ctx context.Context, id, scheduleType string) []dokploySchedule {
	var out []dokploySchedule
	if err := r.s.r.get(ctx, "/api/schedule.list", url.Values{"id": {id}, "scheduleType": {scheduleType}}, &out); err != nil {
		r.fail(err)
		return nil
	}
	if len(out) > MaxPages {
		out = out[:MaxPages]
	}
	return out
}

// collectSchedules turns enabled application schedules into jobs and reports the rest.
// A read failure only warns, so it never fails the discovery.
func (s *DokploySource) collectSchedules(ctx context.Context, d *Discovery) {
	r := &scheduleReader{s: s}
	for i := range d.Apps {
		addDokployCrons(&d.Apps[i], r.list(ctx, d.Apps[i].SourceID, "application"))
	}
	for i := range d.ComposeApps {
		c := &d.ComposeApps[i]
		for _, t := range r.list(ctx, c.SourceID, "compose") {
			c.Notes = append(c.Notes, Note{Area: "task", Reason: "scheduled job " + t.Name + " on the compose stack " + c.Name + " is not imported",
				Manual: "create a scheduled job for the service that should run it, on schedule " + NormalizeSchedule(t.Cron)})
		}
	}
	// The dokploy-server list is scoped to the organization; the id is required but ignored.
	host := r.list(ctx, "dokploy", "dokploy-server")
	reportServerSchedules(d, "the Dokploy host", host)
	var servers []dokployServer
	if err := s.r.get(ctx, "/api/server.all", nil, &servers); err != nil {
		r.fail(err)
	}
	if len(servers) > MaxPages {
		servers = servers[:MaxPages]
	}
	for _, srv := range servers {
		reportServerSchedules(d, "server "+srv.Name, r.list(ctx, srv.ServerID, "server"))
	}
	if r.failed > 0 {
		d.Warnings = append(d.Warnings, "could not read scheduled jobs ("+strconv.Itoa(r.failed)+" failed reads): "+r.first)
	}
}

func addDokployCrons(app *App, list []dokploySchedule) {
	used := map[string]int{}
	for _, t := range list {
		if strings.TrimSpace(t.Command) == "" {
			app.Notes = append(app.Notes, Note{Area: "task", Reason: "scheduled job " + t.Name + " has no command, so it was not imported", Manual: "create it with the jobs create command"})
			continue
		}
		// Job names are unique per app, and two source names can sanitize to one.
		name := SanitizeJobName(t.Name)
		used[name]++
		if n := used[name]; n > 1 {
			suffix := "-" + strconv.Itoa(n)
			name = name[:min(len(name), 63-len(suffix))] + suffix
		}
		if !t.Enabled {
			app.Notes = append(app.Notes, taskNote(*app, coolifyTask{Name: name, Command: t.Command, Frequency: t.Cron}))
			continue
		}
		if t.Timezone != "" && !strings.EqualFold(t.Timezone, "UTC") {
			app.Notes = append(app.Notes, Note{Area: "task", Reason: "scheduled job " + name + " uses the timezone " + t.Timezone + ", which is not carried over",
				Manual: "check the job schedule after import"})
		}
		app.Crons = append(app.Crons, Cron{Name: name, Schedule: t.Cron, Command: t.Command})
	}
}

// Server commands are left out: they run on the host and may carry secrets.
func reportServerSchedules(d *Discovery, where string, list []dokploySchedule) {
	for _, t := range list {
		d.Unsupported = append(d.Unsupported, Unsupported{Kind: "job", SourceID: where + "/" + t.Name, Name: t.Name,
			Reason: "scheduled job on " + where + " runs outside an app (schedule " + NormalizeSchedule(t.Cron) + ")",
			Manual: "set it up in the server's own cron, or move it into an app as a scheduled job"})
	}
}
