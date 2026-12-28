package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// EasypanelSource reads a pasted Easypanel project export (its `services` JSON)
// or a `docker inspect` snapshot of the Easypanel host. It never calls Easypanel.
type EasypanelSource struct {
	Data []byte
}

type easypanelData struct {
	ProjectName string `json:"projectName"`
	ServiceName string `json:"serviceName"`
	Source      struct {
		Type  string `json:"type"`
		Image string `json:"image"`
		Owner string `json:"owner"`
		Repo  string `json:"repo"`
		Ref   string `json:"ref"`
		Path  string `json:"path"`
	} `json:"source"`
	Image   string `json:"image"`
	Env     string `json:"env"`
	Domains []struct {
		Host string `json:"host"`
		Port int    `json:"port"`
	} `json:"domains"`
	Mounts []struct {
		Type      string `json:"type"`
		Name      string `json:"name"`
		HostPath  string `json:"hostPath"`
		MountPath string `json:"mountPath"`
	} `json:"mounts"`
	Deploy struct {
		Replicas int    `json:"replicas"`
		Command  string `json:"command"`
	} `json:"deploy"`
}

type easypanelService struct {
	Type string        `json:"type"`
	Data easypanelData `json:"data"`
}

var easypanelEngines = map[string]string{"postgres": "postgres", "mysql": "mysql", "mariadb": "mariadb", "mongo": "mongodb", "redis": "redis"}

// Discover maps app services to apps and database services to databases.
func (s EasypanelSource) Discover(ctx context.Context) (*Discovery, error) {
	// ref: 4578524e5a67
	if t := bytes.TrimSpace(s.Data); len(t) > 0 && t[0] == '[' {
		return easypanelFromDocker(ctx, t)
	}
	var doc struct {
		Name     string             `json:"name"`
		Services []easypanelService `json:"services"`
	}
	if err := json.Unmarshal(s.Data, &doc); err != nil || len(doc.Services) == 0 {
		return nil, fmt.Errorf("paste an Easypanel project export with a services list, or `docker inspect` output of the host")
	}
	d := &Discovery{Platform: Easypanel}
	for _, svc := range doc.Services {
		collectEasypanel(d, firstNonEmpty(svc.Data.ProjectName, doc.Name), svc)
	}
	for i := range d.Apps {
		databaseEnvNotes(&d.Apps[i], d.Databases)
	}
	return d, nil
}

func collectEasypanel(d *Discovery, project string, svc easypanelService) {
	v := svc.Data
	name := v.ServiceName
	id := project + "/" + name
	if engine, ok := easypanelEngines[svc.Type]; ok {
		_, ver, _ := strings.Cut(v.Image, ":")
		d.Databases = append(d.Databases, Database{SourceID: id, Name: name, Project: project, Engine: engine, Version: ver})
		return
	}
	if svc.Type != "app" {
		d.Unsupported = append(d.Unsupported, Unsupported{Kind: "service", SourceID: id, Name: name, Project: project,
			Reason: fmt.Sprintf("Easypanel %q services are not imported", svc.Type), Manual: "recreate it from a template or a compose file"})
		return
	}
	app := App{SourceID: id, Name: name, Project: project, Kind: SourceUnknown, Replicas: max(v.Deploy.Replicas, 1)}
	switch src := v.Source; {
	case src.Type == "image" && src.Image != "":
		app.Kind, app.Image = SourceImage, src.Image
	case src.Type == "github" && src.Owner != "" && src.Repo != "":
		app.Kind, app.GitURL, app.GitBranch = SourceGit, "https://github.com/"+src.Owner+"/"+src.Repo, src.Ref
		app.BuildPath = strings.Trim(src.Path, "/")
	default:
		app.Notes = append(app.Notes, Note{Reason: fmt.Sprintf("source type %q has no image or repository to read", src.Type), Manual: "set an image or connect the repository"})
	}
	for _, e := range parseEnvBlob(v.Env) {
		app.Env = append(app.Env, Env{Key: e.Key, Value: e.Value, Secret: LooksSecret(e.Key) || ValueLooksSecret(e.Value)})
	}
	for _, dm := range v.Domains {
		if h := strings.ToLower(strings.TrimSpace(dm.Host)); h != "" && !strings.Contains(h, "$(") {
			app.Domains = append(app.Domains, h)
		}
		if app.Port == 0 {
			app.Port = dm.Port
		}
	}
	for i, m := range v.Mounts {
		if m.MountPath == "" {
			continue
		}
		if m.Type != "volume" && m.Type != "bind" {
			app.Notes = append(app.Notes, Note{Area: "data", Reason: "file mount " + m.MountPath + " is not copied", Manual: "add it as a config file"})
			continue
		}
		app.Volumes = append(app.Volumes, Volume{Name: SanitizeName(firstNonEmpty(m.Name, fmt.Sprintf("data-%d", i))), HostPath: m.HostPath, ContainerPath: m.MountPath})
	}
	if v.Deploy.Command != "" {
		app.Build.StartCommand = v.Deploy.Command
		app.Notes = append(app.Notes, Note{Area: "command", Reason: fmt.Sprintf("the service runs %q", v.Deploy.Command), Manual: "set the start command after import"})
	}
	d.Apps = append(d.Apps, app)
}

// easypanelFromDocker reuses the docker snapshot reader; Easypanel names swarm services project_service.
func easypanelFromDocker(ctx context.Context, data []byte) (*Discovery, error) {
	d, err := DockerSource{Data: data}.Discover(ctx)
	if err != nil {
		return nil, err
	}
	d.Platform = Easypanel
	d.Warnings = append(d.Warnings, "Easypanel keeps domains in its proxy files, not on containers: add them here")
	for i := range d.Apps {
		// Swarm task names carry a slot and task id after the service name.
		d.Apps[i].Name, _, _ = strings.Cut(d.Apps[i].Name, ".")
		if strings.HasPrefix(d.Apps[i].Name, "easypanel") {
			d.Apps[i].Notes = append(d.Apps[i].Notes, Note{Reason: "this looks like part of Easypanel itself", Manual: "leave it unselected"})
			continue
		}
		if project, _, ok := strings.Cut(d.Apps[i].Name, "_"); ok {
			d.Apps[i].Project = project
		}
	}
	return d, nil
}
