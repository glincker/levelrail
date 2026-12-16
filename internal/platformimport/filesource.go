package platformimport

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
)

// ComposeSource maps a plain compose file, one app per service.
type ComposeSource struct {
	Data []byte
	// Project puts everything in this project, created on apply when missing.
	Project string
}

// Discover parses the compose file. Services with build: blocks are
// reported as unsupported since there is no source tree to build from.
func (s ComposeSource) Discover(_ context.Context) (*Discovery, error) {
	f, err := compose.Parse(s.Data)
	if err != nil {
		return nil, fmt.Errorf("parse compose file: %w", err)
	}
	d := &Discovery{Platform: Compose}
	keys := make([]string, 0, len(f.Services))
	for k := range f.Services {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	unsupported := compose.ScanUnsupported(s.Data)
	for _, u := range unsupported {
		if u.Service == "" {
			d.Warnings = append(d.Warnings, u.Feature+": "+u.Reason+". "+u.Alternative)
		}
	}
	for _, k := range keys {
		svc := f.Services[k]
		if svc.Image == "" {
			d.Unsupported = append(d.Unsupported, Unsupported{Kind: "app", SourceID: k, Name: k,
				Reason: "service has no image (build: only)", Manual: "build and push an image, or create the app from its git repository"})
			continue
		}
		if engine, ver := engineFromImage(svc.Image); engine != "" {
			d.Databases = append(d.Databases, Database{SourceID: k, Name: k, Engine: engine, Version: ver, Project: s.Project})
			continue
		}
		app := App{SourceID: k, Name: k, Kind: SourceImage, Image: svc.Image, Replicas: 1,
			Project: s.Project, Health: composeHealth(svc.Healthcheck), Notes: composeNotes(k, svc, unsupported)}
		for _, p := range svc.Ports {
			if app.Port == 0 {
				app.Port = p.ContainerPort
			}
		}
		envKeys := make([]string, 0, len(svc.Environment))
		for ek := range svc.Environment {
			envKeys = append(envKeys, ek)
		}
		sort.Strings(envKeys)
		for _, ek := range envKeys {
			e, note := composeEnv(ek, svc.Environment[ek])
			app.Env = append(app.Env, e)
			if note != nil {
				app.Notes = append(app.Notes, *note)
			}
		}
		for _, v := range svc.Volumes {
			app.Volumes = append(app.Volumes, Volume{Name: v.Name, HostPath: v.HostPath, ContainerPath: v.ContainerPath, ReadOnly: v.ReadOnly})
		}
		if dom, ok := f.Domains[k]; ok && dom != "" {
			app.Domains = append(app.Domains, hostFromURL(dom))
		}
		d.Apps = append(d.Apps, app)
	}
	for i := range d.Apps {
		databaseEnvNotes(&d.Apps[i], d.Databases)
	}
	return d, nil
}

// DokkuEnvSource maps one Dokku app from a `dokku config:export` style
// dump (KEY=VALUE lines). It never contacts a Dokku host.
type DokkuEnvSource struct {
	AppName string
	Data    string
}

// Discover returns one app with the dumped variables. Dokku's own
// generated variables (DOKKU_*, GIT_REV) are dropped.
func (s DokkuEnvSource) Discover(ctx context.Context) (*Discovery, error) {
	if IsDokkuReportDump(s.Data) {
		return DokkuReportSource(s).Discover(ctx)
	}
	if strings.TrimSpace(s.AppName) == "" {
		return nil, fmt.Errorf("dokku app name is required")
	}
	app := App{SourceID: s.AppName, Name: s.AppName, Kind: SourceUnknown, Replicas: 1}
	for _, e := range parseEnvBlob(s.Data) {
		if strings.HasPrefix(e.Key, "DOKKU_") || e.Key == "GIT_REV" {
			continue
		}
		if e.Key == "PORT" && app.Port == 0 {
			if p, err := strconv.Atoi(strings.Trim(e.Value, `'"`)); err == nil && p > 0 && p < 65536 {
				app.Port = p
			}
		}
		app.Env = append(app.Env, e)
	}
	app.Notes = append(app.Notes, Note{Reason: "a config dump carries only environment variables", Manual: "set the image or repository, port and domains after import"})
	return &Discovery{Platform: Dokku, Apps: []App{app}}, nil
}
