package platformimport

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// DefaultNetlifyURL is the public Netlify API.
const DefaultNetlifyURL = "https://api.netlify.com/api/v1"

const netlifyPageSize = 100

// NetlifySource reads a Netlify account's sites, GET only.
type NetlifySource struct {
	r *requester
}

// NewNetlify builds a Netlify source. The token is kept in memory only.
func NewNetlify(baseURL, token string, o ClientOptions) (*NetlifySource, error) {
	// ref: c4d448b0126a
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultNetlifyURL
	}
	r, err := newRequester(baseURL, o, token)
	if err != nil {
		return nil, err
	}
	r.headers["Authorization"] = "Bearer " + token
	return &NetlifySource{r: r}, nil
}

type netlifySite struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	AccountID     string   `json:"account_id"`
	CustomDomain  string   `json:"custom_domain"`
	DomainAliases []string `json:"domain_aliases"`
	Build         struct {
		RepoURL    string `json:"repo_url"`
		RepoBranch string `json:"repo_branch"`
		Cmd        string `json:"cmd"`
		Dir        string `json:"dir"`
		Base       string `json:"base"`
	} `json:"build_settings"`
}

type netlifyVar struct {
	Key      string `json:"key"`
	IsSecret bool   `json:"is_secret"`
	Values   []struct {
		Value   string `json:"value"`
		Context string `json:"context"`
	} `json:"values"`
}

// Discover lists sites and reads each one's variables and forms.
func (s *NetlifySource) Discover(ctx context.Context) (*Discovery, error) {
	d := &Discovery{Platform: Netlify, Warnings: []string{"Netlify functions, redirects in netlify.toml and identity are not read from the API"}}
	for page := 1; page <= MaxPages; page++ {
		var sites []netlifySite
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(netlifyPageSize)}}
		if err := s.r.get(ctx, "/sites", q, &sites); err != nil {
			return nil, fmt.Errorf("list netlify sites: %w", err)
		}
		for _, site := range sites {
			s.collect(ctx, d, site)
		}
		if len(sites) < netlifyPageSize {
			return d, nil
		}
	}
	d.Warnings = append(d.Warnings, fmt.Sprintf("stopped after %d pages of sites, the rest were not read", MaxPages))
	return d, nil
}

func (s *NetlifySource) collect(ctx context.Context, d *Discovery, site netlifySite) {
	app := App{SourceID: site.ID, Name: site.Name, Kind: SourceUnknown, BuildMethod: "static", Replicas: 1}
	if site.Build.RepoURL != "" {
		app.Kind, app.GitURL, app.GitBranch = SourceGit, site.Build.RepoURL, site.Build.RepoBranch
	} else {
		app.Notes = append(app.Notes, Note{Reason: "the site has no linked repository", Manual: "upload the built files as a Pages site"})
	}
	app.Build.BuildCommand = site.Build.Cmd
	for _, p := range []struct {
		label, v string
		dst      *string
	}{{"publish directory", site.Build.Dir, &app.Build.PublishDir}, {"base directory", site.Build.Base, &app.Build.BaseDirectory}} {
		clean, err := CleanSourcePath(p.label, p.v)
		if err != nil {
			app.Notes = append(app.Notes, Note{Area: "build", Reason: err.Error(), Manual: "set the " + p.label + " after import"})
			continue
		}
		*p.dst = clean
	}
	for _, h := range append([]string{site.CustomDomain}, site.DomainAliases...) {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" && !strings.HasSuffix(h, ".netlify.app") {
			app.Domains = append(app.Domains, h)
		}
	}
	s.collectEnv(ctx, d, &app, site)
	var forms []struct {
		Name string `json:"name"`
	}
	if err := s.r.get(ctx, "/sites/"+url.PathEscape(site.ID)+"/forms", nil, &forms); err != nil {
		d.Warnings = append(d.Warnings, "could not read forms of site "+site.Name+": "+err.Error())
	}
	for _, f := range forms {
		app.Notes = append(app.Notes, Note{Area: "forms", Reason: fmt.Sprintf("Netlify form %q has no equivalent here", f.Name), Manual: "handle submissions in the app or a form service"})
	}
	d.Apps = append(d.Apps, app)
}

// collectEnv prefers the production value and never reads a secret one.
func (s *NetlifySource) collectEnv(ctx context.Context, d *Discovery, app *App, site netlifySite) {
	var vars []netlifyVar
	path := "/accounts/" + url.PathEscape(site.AccountID) + "/env"
	if err := s.r.get(ctx, path, url.Values{"site_id": {site.ID}}, &vars); err != nil {
		d.Warnings = append(d.Warnings, "could not read environment variables of site "+site.Name+": "+err.Error())
		return
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].Key < vars[j].Key })
	for _, v := range vars {
		if v.IsSecret {
			app.Env = append(app.Env, Env{Key: v.Key, Secret: true})
			app.Notes = append(app.Notes, Note{Area: "env", Reason: v.Key + " is a secret value, Netlify does not return it", Manual: "set " + v.Key + " after import"})
			continue
		}
		value := ""
		for i, val := range v.Values {
			if i == 0 || val.Context == "production" || val.Context == "all" {
				value = val.Value
			}
		}
		app.Env = append(app.Env, Env{Key: v.Key, Value: value, Secret: LooksSecret(v.Key) || ValueLooksSecret(value)})
	}
}
