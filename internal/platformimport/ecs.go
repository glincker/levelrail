package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ECSSource reads pasted AWS ECS task definitions: one, a list, or
// describe-task-definition output. It never contacts AWS.
type ECSSource struct {
	Data []byte
}

type ecsTaskDefinition struct {
	Family     string         `json:"family"`
	CPU        string         `json:"cpu"`
	Memory     string         `json:"memory"`
	Containers []ecsContainer `json:"containerDefinitions"`
	Volumes    []struct {
		Name string `json:"name"`
		Host *struct {
			SourcePath string `json:"sourcePath"`
		} `json:"host"`
		EFS *struct {
			FileSystemID string `json:"fileSystemId"`
		} `json:"efsVolumeConfiguration"`
	} `json:"volumes"`
}

type ecsContainer struct {
	Name              string   `json:"name"`
	Image             string   `json:"image"`
	CPU               int      `json:"cpu"`
	Memory            int64    `json:"memory"`
	MemoryReservation int64    `json:"memoryReservation"`
	Command           []string `json:"command"`
	EntryPoint        []string `json:"entryPoint"`
	PortMappings      []struct {
		ContainerPort int `json:"containerPort"`
	} `json:"portMappings"`
	Environment []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"environment"`
	Secrets []struct {
		Name string `json:"name"`
	} `json:"secrets"`
	EnvironmentFiles []json.RawMessage `json:"environmentFiles"`
	HealthCheck      *struct {
		Command  []string `json:"command"`
		Interval int      `json:"interval"`
		Timeout  int      `json:"timeout"`
		Retries  int      `json:"retries"`
	} `json:"healthCheck"`
	MountPoints []struct {
		SourceVolume  string `json:"sourceVolume"`
		ContainerPath string `json:"containerPath"`
		ReadOnly      bool   `json:"readOnly"`
	} `json:"mountPoints"`
}

func parseECS(data []byte) ([]ecsTaskDefinition, error) {
	// ref: 92f99af4d9aa
	type wrapped struct {
		TaskDefinition *ecsTaskDefinition `json:"taskDefinition"`
		ecsTaskDefinition
	}
	var list []wrapped
	if t := bytes.TrimSpace(data); len(t) > 0 && t[0] == '[' {
		if err := json.Unmarshal(t, &list); err != nil {
			return nil, fmt.Errorf("parse ECS task definitions: %w", err)
		}
	} else {
		var one wrapped
		if err := json.Unmarshal(t, &one); err != nil {
			return nil, fmt.Errorf("parse ECS task definition: %w", err)
		}
		list = []wrapped{one}
	}
	var out []ecsTaskDefinition
	for _, w := range list {
		td := w.ecsTaskDefinition
		if w.TaskDefinition != nil {
			td = *w.TaskDefinition
		}
		if len(td.Containers) > 0 {
			out = append(out, td)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no containerDefinitions found: paste the output of `aws ecs describe-task-definition`")
	}
	return out, nil
}

// Discover maps every container to an app, or to a database for a known database image.
func (s ECSSource) Discover(_ context.Context) (*Discovery, error) {
	defs, err := parseECS(s.Data)
	if err != nil {
		return nil, err
	}
	d := &Discovery{Platform: ECS, Warnings: []string{"ECS services are not part of a task definition: set replicas, domains and load balancing here"}}
	for _, td := range defs {
		collectECSTask(d, td)
	}
	for i := range d.Apps {
		databaseEnvNotes(&d.Apps[i], d.Databases)
	}
	return d, nil
}

func collectECSTask(d *Discovery, td ecsTaskDefinition) {
	for _, c := range td.Containers {
		name := td.Family + "-" + c.Name
		if len(td.Containers) == 1 || td.Family == "" {
			name = firstNonEmpty(td.Family, c.Name)
		}
		id := name
		if c.Image == "" {
			d.Unsupported = append(d.Unsupported, Unsupported{Kind: "app", SourceID: id, Name: name, Project: td.Family,
				Reason: "container has no image", Manual: "set an image and create the app by hand"})
			continue
		}
		if engine, ver := composeEngine(c.Image); engine != "" {
			d.Databases = append(d.Databases, Database{SourceID: id, Name: name, Engine: engine, Version: ver, Project: td.Family})
			continue
		}
		app := App{SourceID: id, Name: name, Project: td.Family, Kind: SourceImage, Image: c.Image, Replicas: 1}
		if len(c.PortMappings) > 0 {
			app.Port = c.PortMappings[0].ContainerPort
		}
		for _, e := range c.Environment {
			app.Env = append(app.Env, Env{Key: e.Name, Value: e.Value, Secret: LooksSecret(e.Name) || ValueLooksSecret(e.Value)})
		}
		for _, sec := range c.Secrets {
			app.Env = append(app.Env, Env{Key: sec.Name, Secret: true})
			app.Notes = append(app.Notes, Note{Area: "env", Reason: sec.Name + " comes from AWS Secrets Manager or Parameter Store, its value is not in the definition", Manual: "set " + sec.Name + " after import"})
		}
		if len(c.EnvironmentFiles) > 0 {
			app.Notes = append(app.Notes, Note{Area: "env", Reason: "environmentFiles are stored in S3 and not read", Manual: "add those variables by hand"})
		}
		if len(c.Command)+len(c.EntryPoint) > 0 {
			app.Build.StartCommand = strings.Join(append(append([]string{}, c.EntryPoint...), c.Command...), " ")
			app.Notes = append(app.Notes, Note{Area: "command", Reason: fmt.Sprintf("the task runs %q", app.Build.StartCommand), Manual: "set the start command after import"})
		}
		app.Health = ecsHealth(c)
		ecsVolumes(&app, td, c)
		app.MemoryBytes, app.NanoCPUs = ecsSize(td, c)
		if len(td.Containers) > 1 {
			app.Notes = append(app.Notes, Note{Area: "network", Reason: "containers of one task share localhost, apps here do not", Manual: "point connections at the other app's name"})
		}
		d.Apps = append(d.Apps, app)
	}
}

func ecsHealth(c ecsContainer) *HealthCheck {
	h := c.HealthCheck
	if h == nil || len(h.Command) < 2 {
		return nil
	}
	var exec []string
	switch h.Command[0] {
	case "CMD":
		exec = h.Command[1:]
	case "CMD-SHELL":
		exec = []string{"/bin/sh", "-c", h.Command[1]}
	default:
		return nil
	}
	return &HealthCheck{Exec: exec, IntervalSeconds: h.Interval, TimeoutSeconds: h.Timeout, Retries: h.Retries}
}

func ecsVolumes(app *App, td ecsTaskDefinition, c ecsContainer) {
	for _, m := range c.MountPoints {
		v := Volume{Name: SanitizeName(m.SourceVolume), ContainerPath: m.ContainerPath, ReadOnly: m.ReadOnly}
		for _, tv := range td.Volumes {
			if tv.Name != m.SourceVolume {
				continue
			}
			if tv.Host != nil {
				v.HostPath = tv.Host.SourcePath
			}
			if tv.EFS != nil {
				app.Notes = append(app.Notes, Note{Area: "data", Reason: "volume " + tv.Name + " is on EFS, it starts empty here", Manual: "copy the data from the EFS file system"})
			}
		}
		app.Volumes = append(app.Volumes, v)
	}
}

// ecsSize prefers the container's limits, then the task's when it is the only container.
func ecsSize(td ecsTaskDefinition, c ecsContainer) (memory, nanoCPUs int64) {
	mib := c.Memory
	if mib == 0 {
		mib = c.MemoryReservation
	}
	units := int64(c.CPU)
	if len(td.Containers) == 1 {
		if mib == 0 {
			mib = ecsQuantity(td.Memory, "gb")
		}
		if units == 0 {
			units = ecsQuantity(td.CPU, "vcpu")
		}
	}
	return mib << 20, units * 1_000_000_000 / 1024
}

// ecsQuantity reads "512" or "2 GB" / "1 vCPU" into MiB or CPU units.
func ecsQuantity(s, unit string) int64 {
	s = strings.ToLower(strings.TrimSpace(s))
	factor := 1.0
	if rest, ok := strings.CutSuffix(s, unit); ok {
		s, factor = strings.TrimSpace(rest), 1024
	}
	var f float64
	if _, err := fmt.Sscanf(s, "%g", &f); err != nil || f <= 0 {
		return 0
	}
	return int64(f * factor)
}
