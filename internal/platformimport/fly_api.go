package platformimport

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
)

// DefaultFlyURL is the public Fly Machines API.
const DefaultFlyURL = "https://api.machines.dev/v1"

const flyDefaultOrg = "personal"

// FlySource reads one Fly organization through the Machines API, GET only.
type FlySource struct {
	r   *requester
	org string
}

// NewFly builds a Fly source. The token is kept in memory only, o.Team is the org slug.
func NewFly(baseURL, token string, o ClientOptions) (*FlySource, error) {
	// ref: 2ee84d6ecbd5
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultFlyURL
	}
	r, err := newRequester(baseURL, o, token)
	if err != nil {
		return nil, err
	}
	auth := "Bearer " + token
	if strings.HasPrefix(token, "FlyV1 ") {
		auth = token
	}
	r.headers["Authorization"] = auth
	return &FlySource{r: r, org: firstNonEmpty(strings.TrimSpace(o.Team), flyDefaultOrg)}, nil
}

type flyMachine struct {
	Config struct {
		Image string            `json:"image"`
		Env   map[string]string `json:"env"`
		Guest struct {
			CPUs     int   `json:"cpus"`
			MemoryMB int64 `json:"memory_mb"`
		} `json:"guest"`
		Services []struct {
			InternalPort int `json:"internal_port"`
		} `json:"services"`
		Mounts []struct {
			Name   string `json:"name"`
			Volume string `json:"volume"`
			Path   string `json:"path"`
			SizeGB int64  `json:"size_gb"`
		} `json:"mounts"`
		Metadata map[string]string `json:"metadata"`
		Init     struct {
			Cmd []string `json:"cmd"`
		} `json:"init"`
	} `json:"config"`
}

// Discover lists the organization's apps and reads machines, secret names and certificates.
func (s *FlySource) Discover(ctx context.Context) (*Discovery, error) {
	var list struct {
		Apps []struct {
			Name string `json:"name"`
		} `json:"apps"`
	}
	if err := s.r.get(ctx, "/apps", url.Values{"org_slug": {s.org}}, &list); err != nil {
		return nil, fmt.Errorf("list fly apps: %w", err)
	}
	d := &Discovery{Platform: Fly, Warnings: []string{"Fly images live in the Fly registry: push them elsewhere or deploy from the repository", "Volume data is not copied"}}
	if len(list.Apps) > MaxPages {
		d.Warnings = append(d.Warnings, fmt.Sprintf("only the first %d apps were read", MaxPages))
		list.Apps = list.Apps[:MaxPages]
	}
	for _, a := range list.Apps {
		s.collect(ctx, d, a.Name)
	}
	return d, nil
}

func (s *FlySource) collect(ctx context.Context, d *Discovery, name string) {
	base := "/apps/" + url.PathEscape(name)
	soft := func(what string, err error) {
		d.Warnings = append(d.Warnings, fmt.Sprintf("could not read %s of %s: %s", what, name, err.Error()))
	}
	var machines []flyMachine
	if err := s.r.get(ctx, base+"/machines", nil, &machines); err != nil {
		soft("machines", err)
		return
	}
	if len(machines) == 0 {
		d.Unsupported = append(d.Unsupported, Unsupported{Kind: "app", SourceID: name, Name: name,
			Reason: "the app has no machines", Manual: "deploy from its repository"})
		return
	}
	groups := map[string][]flyMachine{}
	for _, m := range machines {
		g := firstNonEmpty(m.Config.Metadata["fly_process_group"], "app")
		groups[g] = append(groups[g], m)
	}
	names := make([]string, 0, len(groups))
	for g := range groups {
		names = append(names, g)
	}
	sort.Strings(names)
	primary := names[0]
	if _, ok := groups["app"]; ok {
		primary = "app"
	}
	m := groups[primary][0].Config
	app := App{SourceID: name, Name: name, Kind: SourceImage, Image: m.Image, Replicas: len(groups[primary]),
		MemoryBytes: m.Guest.MemoryMB << 20, NanoCPUs: int64(m.Guest.CPUs) * 1_000_000_000}
	if len(m.Services) > 0 {
		app.Port = m.Services[0].InternalPort
	}
	for _, g := range names {
		if g == primary {
			continue
		}
		app.Processes = append(app.Processes, Process{Name: g, Command: strings.Join(groups[g][0].Config.Init.Cmd, " "), Replicas: len(groups[g])})
	}
	keys := make([]string, 0, len(m.Env))
	for k := range m.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		// FLY_ variables are injected by the platform and mean nothing elsewhere.
		if strings.HasPrefix(k, "FLY_") {
			continue
		}
		app.Env = append(app.Env, Env{Key: k, Value: m.Env[k], Secret: LooksSecret(k) || ValueLooksSecret(m.Env[k])})
	}
	for _, v := range m.Mounts {
		app.Volumes = append(app.Volumes, Volume{Name: SanitizeName(firstNonEmpty(v.Name, v.Volume)), ContainerPath: v.Path, SizeBytes: v.SizeGB << 30})
	}
	var secrets struct {
		Secrets []struct {
			Name string `json:"name"`
		} `json:"secrets"`
	}
	if err := s.r.get(ctx, base+"/secrets", nil, &secrets); err != nil {
		soft("secret names", err)
	}
	for _, sec := range secrets.Secrets {
		app.Env = append(app.Env, Env{Key: sec.Name, Secret: true})
		app.Notes = append(app.Notes, Note{Area: "env", Reason: sec.Name + " is a Fly secret, its value is never returned", Manual: "paste the value of " + sec.Name + " into the app's environment"})
	}
	var certs struct {
		Certificates []struct {
			Hostname string `json:"hostname"`
		} `json:"certificates"`
	}
	if err := s.r.get(ctx, base+"/certificates", nil, &certs); err != nil {
		soft("domains", err)
	}
	for _, c := range certs.Certificates {
		if h := strings.ToLower(c.Hostname); h != "" && !strings.HasSuffix(h, ".fly.dev") {
			app.Domains = append(app.Domains, h)
		}
	}
	d.Apps = append(d.Apps, app)
}
