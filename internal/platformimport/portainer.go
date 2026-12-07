package platformimport

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Portainer stack types as the API reports them.
const (
	portainerStackSwarm   = 1
	portainerStackCompose = 2
	portainerStackKube    = 3
)

// PortainerSource reads a Portainer instance through its X-API-Key API, GET only.
type PortainerSource struct {
	r *requester
}

// NewPortainer builds a Portainer source. The API key is kept in memory only.
func NewPortainer(baseURL, apiKey string, o ClientOptions) (*PortainerSource, error) {
	// ref: 744c393535df
	r, err := newRequester(baseURL, o, apiKey)
	if err != nil {
		return nil, err
	}
	r.headers["X-API-Key"] = apiKey
	return &PortainerSource{r: r}, nil
}

type portainerEndpoint struct {
	ID   int    `json:"Id"`
	Name string `json:"Name"`
}

type portainerStack struct {
	ID         int    `json:"Id"`
	Name       string `json:"Name"`
	Type       int    `json:"Type"`
	EndpointID int    `json:"EndpointId"`
	Env        []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"Env"`
	GitConfig *struct {
		URL string `json:"URL"`
	} `json:"GitConfig"`
}

type portainerStackFile struct {
	Content string `json:"StackFileContent"`
}

// portainerGaps is what the read never carries over, listed in every report.
const portainerGaps = "Portainer users, teams, roles, registry credentials, custom templates, edge stacks and access control are not read; recreate them here by hand"

// Discover lists stacks and reads each stack file, so every stack becomes a compose app.
func (s *PortainerSource) Discover(ctx context.Context) (*Discovery, error) {
	var stacks []portainerStack
	if err := s.r.get(ctx, "/api/stacks", nil, &stacks); err != nil {
		return nil, fmt.Errorf("list portainer stacks: %w", err)
	}
	if len(stacks) > MaxPages {
		stacks = stacks[:MaxPages]
	}
	d := &Discovery{Platform: Portainer, Warnings: []string{portainerGaps}}
	names := map[int]string{}
	var eps []portainerEndpoint
	if err := s.r.get(ctx, "/api/endpoints", nil, &eps); err != nil {
		d.Warnings = append(d.Warnings, "could not list Portainer environments, stacks are not grouped by environment: "+err.Error())
	}
	for _, e := range eps {
		names[e.ID] = e.Name
	}
	seen := map[string]bool{}
	for _, st := range stacks {
		project := names[st.EndpointID]
		if project != "" && !seen[project] {
			seen[project] = true
			d.Projects = append(d.Projects, project)
		}
		id := strconv.Itoa(st.ID)
		if st.Type == portainerStackKube {
			d.Unsupported = append(d.Unsupported, Unsupported{Kind: "compose", SourceID: id, Name: st.Name, Project: project,
				Reason: "Kubernetes stacks are not compose apps", Manual: "apply the manifest with the k8s import"})
			continue
		}
		d.ComposeApps = append(d.ComposeApps, s.readStack(ctx, project, id, st))
	}
	return d, nil
}

func (s *PortainerSource) readStack(ctx context.Context, project, id string, st portainerStack) ComposeApp {
	var f portainerStackFile
	if err := s.r.get(ctx, "/api/stacks/"+url.PathEscape(id)+"/file", nil, &f); err != nil {
		return ComposeApp{SourceID: id, Name: st.Name, Project: project, Verdict: ComposeBlocked,
			Blocked: []string{"could not read the stack file: " + err.Error()}}
	}
	env := make([]Env, 0, len(st.Env))
	for _, e := range st.Env {
		if e.Name != "" {
			env = append(env, Env{Key: e.Name, Value: e.Value, Secret: LooksSecret(e.Name) || ValueLooksSecret(e.Value)})
		}
	}
	app := NewComposeApp(id, st.Name, project, f.Content, env, nil)
	if st.Type == portainerStackSwarm || (st.Type != portainerStackCompose && strings.Contains(f.Content, "\ndeploy:")) {
		app.Notes = append(app.Notes, Note{Area: "swarm", Reason: "swarm stack: placement, replicas, update and restart policy under deploy are not carried over",
			Manual: "set replicas and placement here after import"})
	}
	if st.GitConfig != nil && st.GitConfig.URL != "" {
		app.Notes = append(app.Notes, Note{Area: "git", Reason: "the stack was deployed from git; the file content is imported, the repository link and auto-update are not",
			Manual: "connect the repository here to redeploy on push"})
	}
	return app
}
