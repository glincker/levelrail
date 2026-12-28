package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

// DefaultRailwayURL is the public Railway API host.
const DefaultRailwayURL = "https://backboard.railway.com"

const railwayPath = "/graphql/v2"

// RailwaySource reads Railway projects through the GraphQL API. Only queries are sent, never mutations.
type RailwaySource struct {
	r *requester
}

// NewRailway builds a Railway source. The token is kept in memory only.
func NewRailway(baseURL, token string, o ClientOptions) (*RailwaySource, error) {
	// ref: daa4e800a798
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultRailwayURL
	}
	r, err := newRequester(baseURL, o, token)
	if err != nil {
		return nil, err
	}
	r.headers["Authorization"] = "Bearer " + token
	return &RailwaySource{r: r}, nil
}

const railwayProjectsQuery = `query { projects { edges { node { id name
environments { edges { node { id name } } }
services { edges { node { id name serviceInstances { edges { node { environmentId startCommand healthcheckPath numReplicas
source { image repo } domains { customDomains { domain targetPort } serviceDomains { targetPort } } } } } } } }
volumes { edges { node { name volumeInstances { edges { node { serviceId environmentId mountPath } } } } } } } } } }`

const railwayVariablesQuery = `query($projectId: String!, $environmentId: String!, $serviceId: String) {
variables(projectId: $projectId, environmentId: $environmentId, serviceId: $serviceId) }`

func (s *RailwaySource) query(ctx context.Context, q string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		return fmt.Errorf("encode query: %w", err)
	}
	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := s.r.do(ctx, http.MethodPost, railwayPath, nil, bytes.NewReader(body), &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		return errors.New(s.r.scrub("railway: " + resp.Errors[0].Message))
	}
	return json.Unmarshal(resp.Data, out)
}

type railwayEdges[T any] struct {
	Edges []struct {
		Node T `json:"node"`
	} `json:"edges"`
}

type railwayDomain struct {
	Domain     string `json:"domain"`
	TargetPort int    `json:"targetPort"`
}

type railwayInstance struct {
	EnvironmentID   string `json:"environmentId"`
	StartCommand    string `json:"startCommand"`
	HealthcheckPath string `json:"healthcheckPath"`
	NumReplicas     int    `json:"numReplicas"`
	Source          *struct {
		Image string `json:"image"`
		Repo  string `json:"repo"`
	} `json:"source"`
	Domains struct {
		Custom  []railwayDomain `json:"customDomains"`
		Service []railwayDomain `json:"serviceDomains"`
	} `json:"domains"`
}

type railwayService struct {
	ID        string                        `json:"id"`
	Name      string                        `json:"name"`
	Instances railwayEdges[railwayInstance] `json:"serviceInstances"`
}

type railwayEnvironment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type railwayProject struct {
	ID           string                           `json:"id"`
	Name         string                           `json:"name"`
	Environments railwayEdges[railwayEnvironment] `json:"environments"`
	Services     railwayEdges[railwayService]     `json:"services"`
	Volumes      railwayEdges[struct {
		Name      string `json:"name"`
		Instances railwayEdges[struct {
			ServiceID     string `json:"serviceId"`
			EnvironmentID string `json:"environmentId"`
			MountPath     string `json:"mountPath"`
		}] `json:"volumeInstances"`
	}] `json:"volumes"`
}

// Discover reads each project's production environment.
func (s *RailwaySource) Discover(ctx context.Context) (*Discovery, error) {
	var data struct {
		Projects railwayEdges[railwayProject] `json:"projects"`
	}
	if err := s.query(ctx, railwayProjectsQuery, nil, &data); err != nil {
		return nil, fmt.Errorf("list railway projects: %w", err)
	}
	d := &Discovery{Platform: Railway, Warnings: []string{"only the production environment (or the first one) of each Railway project is read", "database and volume data is not copied"}}
	read := 0
	for _, pe := range data.Projects.Edges {
		p := pe.Node
		env := railwayMainEnvironment(p)
		if env == "" {
			continue
		}
		d.Projects = append(d.Projects, p.Name)
		for _, se := range p.Services.Edges {
			if read >= MaxPages {
				d.Warnings = append(d.Warnings, fmt.Sprintf("only the first %d services were read", MaxPages))
				return d, nil
			}
			read++
			s.collect(ctx, d, p, env, se.Node)
		}
	}
	for i := range d.Apps {
		databaseEnvNotes(&d.Apps[i], d.Databases)
	}
	return d, nil
}

func railwayMainEnvironment(p railwayProject) string {
	first := ""
	for _, e := range p.Environments.Edges {
		if strings.EqualFold(e.Node.Name, "production") {
			return e.Node.ID
		}
		if first == "" {
			first = e.Node.ID
		}
	}
	return first
}

func (s *RailwaySource) collect(ctx context.Context, d *Discovery, p railwayProject, env string, svc railwayService) {
	var inst *railwayInstance
	for i := range svc.Instances.Edges {
		if svc.Instances.Edges[i].Node.EnvironmentID == env {
			inst = &svc.Instances.Edges[i].Node
		}
	}
	if inst == nil {
		return
	}
	app := App{SourceID: svc.ID, Name: svc.Name, Project: p.Name, Kind: SourceUnknown, Replicas: max(inst.NumReplicas, 1)}
	if src := inst.Source; src != nil {
		if engine, ver := composeEngine(src.Image); src.Image != "" && engine != "" {
			d.Databases = append(d.Databases, Database{SourceID: svc.ID, Name: svc.Name, Project: p.Name, Engine: engine, Version: ver})
			return
		}
		switch {
		case src.Repo != "":
			app.Kind, app.GitURL = SourceGit, "https://github.com/"+src.Repo
		case src.Image != "":
			app.Kind, app.Image = SourceImage, src.Image
		}
	}
	if inst.HealthcheckPath != "" {
		app.Health = &HealthCheck{Path: inst.HealthcheckPath}
	}
	if inst.StartCommand != "" {
		app.Build.StartCommand = inst.StartCommand
		app.Notes = append(app.Notes, Note{Area: "command", Reason: fmt.Sprintf("the service runs %q", inst.StartCommand), Manual: "set the start command after import"})
	}
	for _, dm := range inst.Domains.Custom {
		app.Domains = append(app.Domains, strings.ToLower(dm.Domain))
		app.Port = max(app.Port, dm.TargetPort)
	}
	for _, dm := range inst.Domains.Service {
		app.Port = max(app.Port, dm.TargetPort)
	}
	for _, v := range p.Volumes.Edges {
		for _, vi := range v.Node.Instances.Edges {
			if vi.Node.ServiceID == svc.ID && vi.Node.EnvironmentID == env {
				app.Volumes = append(app.Volumes, Volume{Name: SanitizeName(v.Node.Name), ContainerPath: vi.Node.MountPath})
			}
		}
	}
	s.collectVariables(ctx, d, &app, p.ID, env, svc.ID)
	d.Apps = append(d.Apps, app)
}

func (s *RailwaySource) collectVariables(ctx context.Context, d *Discovery, app *App, project, env, service string) {
	var data struct {
		Variables map[string]string `json:"variables"`
	}
	vars := map[string]any{"projectId": project, "environmentId": env, "serviceId": service}
	if err := s.query(ctx, railwayVariablesQuery, vars, &data); err != nil {
		d.Warnings = append(d.Warnings, "could not read variables of "+app.Name+": "+err.Error())
		return
	}
	keys := make([]string, 0, len(data.Variables))
	for k := range data.Variables {
		// RAILWAY_ variables describe the Railway deployment itself.
		if !strings.HasPrefix(k, "RAILWAY_") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := data.Variables[k]
		if strings.Contains(v, "railway.internal") {
			app.Notes = append(app.Notes, Note{Area: "env", Reason: k + " points at a Railway private hostname", Manual: "point " + k + " at the matching app or database here"})
		}
		app.Env = append(app.Env, Env{Key: k, Value: v, Secret: LooksSecret(k) || ValueLooksSecret(v)})
	}
}
