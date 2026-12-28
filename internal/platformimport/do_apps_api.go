package platformimport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultDOAppsURL is the public DigitalOcean API.
const DefaultDOAppsURL = "https://api.digitalocean.com"

const doAppsPageSize = 100

// DOAppsSource lists the App Platform apps of one DigitalOcean account, GET only.
type DOAppsSource struct {
	r *requester
}

// NewDOApps builds a DigitalOcean App Platform source. The token is kept in memory only.
// An empty baseURL means the public API.
func NewDOApps(baseURL, token string, o ClientOptions) (*DOAppsSource, error) {
	// ref: 9ea33c887918
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultDOAppsURL
	}
	r, err := newRequester(baseURL, o, token)
	if err != nil {
		return nil, err
	}
	r.headers["Authorization"] = "Bearer " + token
	return &DOAppsSource{r: r}, nil
}

type doAppsPage struct {
	Apps []struct {
		ID string `json:"id"`
		// Spec is the app spec as JSON, which the yaml decoder also reads.
		Spec json.RawMessage `json:"spec"`
	} `json:"apps"`
	Links struct {
		Pages struct {
			Next string `json:"next"`
		} `json:"pages"`
	} `json:"links"`
}

type doRepoRef struct {
	Repo         string `yaml:"repo"`
	RepoCloneURL string `yaml:"repo_clone_url"`
	Branch       string `yaml:"branch"`
}

type doCode struct {
	Name           string     `yaml:"name"`
	GitHub         *doRepoRef `yaml:"github"`
	GitLab         *doRepoRef `yaml:"gitlab"`
	Bitbucket      *doRepoRef `yaml:"bitbucket"`
	Git            *doRepoRef `yaml:"git"`
	SourceDir      string     `yaml:"source_dir"`
	DockerfilePath string     `yaml:"dockerfile_path"`
	BuildCommand   string     `yaml:"build_command"`
}

// doCodeSpec reads the build source fields the file importer ignores.
type doCodeSpec struct {
	Services []doCode `yaml:"services"`
	Workers  []doCode `yaml:"workers"`
}

var doEngines = map[string]string{"PG": "postgres", "REDIS": "redis", "MYSQL": "mysql", "VALKEY": "redis", "MONGODB": "mongodb"}

// Discover lists apps and maps each service and worker component to an app.
func (s *DOAppsSource) Discover(ctx context.Context) (*Discovery, error) {
	d := &Discovery{Platform: DigitalOcean}
	for page := 1; page <= MaxPages; page++ {
		var resp doAppsPage
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(doAppsPageSize)}}
		if err := s.r.get(ctx, "/v2/apps", q, &resp); err != nil {
			return nil, fmt.Errorf("list digitalocean apps: %w", err)
		}
		for _, a := range resp.Apps {
			collectDOApp(d, a.ID, a.Spec)
		}
		if len(resp.Apps) == 0 || resp.Links.Pages.Next == "" {
			return d, nil
		}
	}
	d.Warnings = append(d.Warnings, fmt.Sprintf("stopped after %d pages of apps, the rest were not read", MaxPages))
	return d, nil
}

func collectDOApp(d *Discovery, id string, raw []byte) {
	var sp doSpec
	var code doCodeSpec
	if err := yaml.Unmarshal(raw, &sp); err != nil {
		d.Warnings = append(d.Warnings, "app "+id+": its spec could not be read")
		return
	}
	_ = yaml.Unmarshal(raw, &code)
	project := sp.Name
	d.Projects = append(d.Projects, project)
	for _, db := range sp.Databases {
		engine, ok := doEngines[strings.ToUpper(db.Engine)]
		if !ok {
			d.Unsupported = append(d.Unsupported, Unsupported{Kind: "database", SourceID: id + "/" + db.Name, Name: db.Name, Project: project,
				Reason: fmt.Sprintf("engine %q is not imported", db.Engine), Manual: "create a matching database by hand"})
			continue
		}
		d.Databases = append(d.Databases, Database{SourceID: id + "/" + db.Name, Name: db.Name, Project: project, Engine: engine, Version: db.Version})
	}
	sources := map[string]doCode{}
	for _, c := range append(append([]doCode{}, code.Services...), code.Workers...) {
		sources[c.Name] = c
	}
	single := len(sp.Services)+len(sp.Workers) == 1
	add := func(svc doService, web bool) {
		name := sp.Name + "-" + svc.Name
		if single {
			name = sp.Name
		}
		app := App{SourceID: id + "/" + svc.Name, Name: name, Project: project, Kind: SourceUnknown, Replicas: max(svc.InstanceCount, 1)}
		if web {
			app.Port = svc.HTTPPort
			for _, dm := range sp.Domains {
				if h := strings.ToLower(strings.TrimSpace(dm.Domain)); h != "" {
					app.Domains = append(app.Domains, h)
				}
			}
			if p := svc.HealthCheck.HTTPPath; p != "" {
				app.Health = &HealthCheck{Path: p}
			}
		}
		doAppCode(&app, svc, sources[svc.Name])
		doAppEnv(&app, svc.Envs)
		if svc.InstanceSlug != "" {
			app.Notes = append(app.Notes, Note{Reason: fmt.Sprintf("instance size %q is not imported", svc.InstanceSlug), Manual: "set CPU and memory for the app"})
		}
		d.Apps = append(d.Apps, app)
	}
	for _, svc := range sp.Services {
		add(svc, true)
	}
	for _, w := range sp.Workers {
		add(w, false)
	}
	for _, j := range sp.Jobs {
		d.Unsupported = append(d.Unsupported, Unsupported{Kind: "job", SourceID: id + "/" + j.Name, Name: j.Name, Project: project,
			Reason: "App Platform job components are not created", Manual: "add it as a pre-deploy, post-deploy or scheduled job on the app"})
	}
	for _, st := range sp.Static {
		d.Unsupported = append(d.Unsupported, Unsupported{Kind: "static site", SourceID: id + "/" + st.Name, Name: st.Name, Project: project,
			Reason: "static sites are not created by this import", Manual: "serve it as a Pages site or a static app"})
	}
}

func doAppCode(app *App, svc doService, c doCode) {
	if svc.Image.Repository != "" {
		ref := svc.Image.Repository
		if svc.Image.Registry != "" {
			ref = svc.Image.Registry + "/" + ref
		}
		app.Kind, app.Image = SourceImage, ref+":"+firstNonEmpty(svc.Image.Tag, "latest")
		app.Notes = append(app.Notes, Note{Area: "image", Reason: "the image registry may need credentials", Manual: "add the registry credential before deploying"})
	}
	for _, g := range []struct {
		ref  *doRepoRef
		host string
	}{{c.GitHub, "github.com"}, {c.GitLab, "gitlab.com"}, {c.Bitbucket, "bitbucket.org"}, {c.Git, ""}} {
		if g.ref == nil {
			continue
		}
		u := g.ref.RepoCloneURL
		if g.host != "" && g.ref.Repo != "" {
			u = "https://" + g.host + "/" + g.ref.Repo
		}
		if u != "" {
			app.Kind, app.GitURL, app.GitBranch = SourceGit, u, g.ref.Branch
		}
	}
	app.BuildPath = strings.Trim(c.SourceDir, "/")
	app.Build.DockerfilePath = c.DockerfilePath
	app.Build.BuildCommand = c.BuildCommand
	app.Build.StartCommand = svc.RunCommand
}

// doAppEnv keeps plain values and only the names of SECRET or database-bound ones.
func doAppEnv(app *App, envs []doEnv) {
	for _, e := range envs {
		if e.Key == "" {
			continue
		}
		val := ""
		if e.Value != nil {
			val = strings.TrimSpace(fmt.Sprint(e.Value))
		}
		switch {
		case strings.EqualFold(e.Type, "SECRET") || e.Value == nil:
			app.Env = append(app.Env, Env{Key: e.Key, Secret: true})
			app.Notes = append(app.Notes, Note{Area: "env", Reason: e.Key + " is a SECRET, its value is not readable", Manual: "set " + e.Key + " after import"})
		case strings.Contains(val, "${"):
			app.Env = append(app.Env, Env{Key: e.Key, Secret: LooksSecret(e.Key)})
			app.Notes = append(app.Notes, Note{Area: "env", Reason: fmt.Sprintf("%s references %s", e.Key, val), Manual: "connect the database or set " + e.Key + " after import"})
		default:
			app.Env = append(app.Env, Env{Key: e.Key, Value: val, Secret: LooksSecret(e.Key)})
		}
	}
}
