package platformimport

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// NomadSource reads pasted Nomad job JSON (`nomad job inspect`), no HCL and no API calls.
type NomadSource struct {
	Data []byte
}

type nomadJob struct {
	ID         string           `json:"ID"`
	Name       string           `json:"Name"`
	Namespace  string           `json:"Namespace"`
	Type       string           `json:"Type"`
	TaskGroups []nomadTaskGroup `json:"TaskGroups"`
}

type nomadPort struct {
	Label string `json:"Label"`
	Value int    `json:"Value"`
	To    int    `json:"To"`
}

type nomadNetwork struct {
	DynamicPorts  []nomadPort `json:"DynamicPorts"`
	ReservedPorts []nomadPort `json:"ReservedPorts"`
}

type nomadTaskGroup struct {
	Name     string         `json:"Name"`
	Count    *int           `json:"Count"`
	Networks []nomadNetwork `json:"Networks"`
	Tasks    []nomadTask    `json:"Tasks"`
}

type nomadTask struct {
	Name   string `json:"Name"`
	Driver string `json:"Driver"`
	Config struct {
		Image   string   `json:"image"`
		Ports   []string `json:"ports"`
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Volumes []string `json:"volumes"`
	} `json:"Config"`
	Env       map[string]string `json:"Env"`
	Templates []json.RawMessage `json:"Templates"`
	Resources struct {
		CPU      int   `json:"CPU"`
		MemoryMB int64 `json:"MemoryMB"`
		Networks []nomadNetwork
	} `json:"Resources"`
}

func parseNomad(data []byte) ([]nomadJob, error) {
	// ref: ccc38382aa88
	type wrapped struct {
		Job *nomadJob `json:"Job"`
		nomadJob
	}
	var list []wrapped
	if json.Unmarshal(data, &list) != nil {
		var one wrapped
		if err := json.Unmarshal(data, &one); err != nil {
			return nil, fmt.Errorf("parse nomad job JSON (use `nomad job inspect JOB`): %w", err)
		}
		list = []wrapped{one}
	}
	var out []nomadJob
	for _, w := range list {
		job := w.nomadJob
		if w.Job != nil {
			job = *w.Job
		}
		if len(job.TaskGroups) > 0 {
			out = append(out, job)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no TaskGroups found: paste the JSON from `nomad job inspect JOB`")
	}
	return out, nil
}

// Discover maps every docker task to an app, or to a database for a known database image.
func (s NomadSource) Discover(_ context.Context) (*Discovery, error) {
	jobs, err := parseNomad(s.Data)
	if err != nil {
		return nil, err
	}
	d := &Discovery{Platform: Nomad}
	for _, j := range jobs {
		collectNomadJob(d, j)
	}
	for i := range d.Apps {
		databaseEnvNotes(&d.Apps[i], d.Databases)
	}
	return d, nil
}

func collectNomadJob(d *Discovery, j nomadJob) {
	job := firstNonEmpty(j.Name, j.ID)
	tasks := 0
	for _, g := range j.TaskGroups {
		tasks += len(g.Tasks)
	}
	for _, g := range j.TaskGroups {
		for _, t := range g.Tasks {
			name := job + "-" + t.Name
			if tasks == 1 {
				name = job
			}
			id := job + "/" + g.Name + "/" + t.Name
			if t.Driver != "docker" && t.Driver != "podman" || t.Config.Image == "" {
				d.Unsupported = append(d.Unsupported, Unsupported{Kind: "app", SourceID: id, Name: name, Project: j.Namespace,
					Reason: fmt.Sprintf("driver %q has no container image", t.Driver), Manual: "package it as an image first"})
				continue
			}
			if engine, ver := composeEngine(t.Config.Image); engine != "" {
				d.Databases = append(d.Databases, Database{SourceID: id, Name: name, Engine: engine, Version: ver})
				continue
			}
			d.Apps = append(d.Apps, nomadApp(j, g, t, id, name))
		}
	}
}

func nomadApp(j nomadJob, g nomadTaskGroup, t nomadTask, id, name string) App {
	app := App{SourceID: id, Name: name, Kind: SourceImage, Image: t.Config.Image, Replicas: 1,
		MemoryBytes: t.Resources.MemoryMB << 20, Port: nomadPortFor(g, t)}
	if g.Count != nil {
		app.Replicas = *g.Count
	}
	if j.Type != "" && j.Type != "service" {
		app.Notes = append(app.Notes, Note{Reason: fmt.Sprintf("job type %q runs differently from a long running app", j.Type), Manual: "check whether it should be a scheduled job"})
	}
	if t.Resources.CPU > 0 {
		app.Notes = append(app.Notes, Note{Reason: fmt.Sprintf("CPU is %d MHz, which has no core equivalent", t.Resources.CPU), Manual: "set a CPU limit if you need one"})
	}
	keys := make([]string, 0, len(t.Env))
	for k := range t.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := t.Env[k]
		if strings.Contains(v, "${") {
			app.Env = append(app.Env, Env{Key: k, Secret: LooksSecret(k)})
			app.Notes = append(app.Notes, Note{Area: "env", Reason: k + " uses a Nomad variable", Manual: "set " + k + " after import"})
			continue
		}
		app.Env = append(app.Env, Env{Key: k, Value: v, Secret: LooksSecret(k) || ValueLooksSecret(v)})
	}
	if len(t.Templates) > 0 {
		app.Notes = append(app.Notes, Note{Area: "env", Reason: "template blocks (often Vault or Consul values) are not read", Manual: "add those variables and files by hand"})
	}
	if cmd := strings.TrimSpace(strings.Join(append([]string{t.Config.Command}, t.Config.Args...), " ")); cmd != "" {
		app.Build.StartCommand = cmd
		app.Notes = append(app.Notes, Note{Area: "command", Reason: fmt.Sprintf("the task runs %q", cmd), Manual: "set the start command after import"})
	}
	for i, spec := range t.Config.Volumes {
		parts := strings.Split(spec, ":")
		if len(parts) < 2 {
			continue
		}
		v := Volume{Name: fmt.Sprintf("data-%d", i), ContainerPath: parts[1], ReadOnly: len(parts) > 2 && parts[2] == "ro"}
		if strings.HasPrefix(parts[0], "/") {
			v.HostPath = parts[0]
		} else {
			v.Name = SanitizeName(parts[0])
		}
		app.Volumes = append(app.Volumes, v)
	}
	return app
}

// nomadPortFor resolves the container port of the task's first mapped label.
func nomadPortFor(g nomadTaskGroup, t nomadTask) int {
	var ports []nomadPort
	for _, n := range append(append([]nomadNetwork{}, g.Networks...), t.Resources.Networks...) {
		ports = append(append(ports, n.ReservedPorts...), n.DynamicPorts...)
	}
	for _, label := range t.Config.Ports {
		for _, p := range ports {
			if p.Label != label {
				continue
			}
			if p.To > 0 {
				return p.To
			}
			return p.Value
		}
	}
	return 0
}
