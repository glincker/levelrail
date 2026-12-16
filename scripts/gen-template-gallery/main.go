// Command gen-template-gallery exports internal/catalog.Templates() plus registry-only templates as the
// versioned catalog index (docs/catalog-index.md) that the docs gallery,
// the marketing site and a future catalog API all read.
//
// Usage (from the repo root): go run ./scripts/gen-template-gallery
// Pass -check to exit non-zero instead of writing when the file is stale.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
)

// Service is one compose service as shown on a gallery page.
type Service struct {
	Name    string   `json:"name"`
	Image   string   `json:"image"`
	Ports   []int    `json:"ports"`
	Volumes []string `json:"volumes"`
}

// EnvVar is one environment variable name and how it gets its value.
// Values are never exported.
type EnvVar struct {
	Service string `json:"service"`
	Key     string `json:"name"`
	Kind    string `json:"kind"`
}

// InstallField is one install form field. It never carries a value.
type InstallField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Required    bool   `json:"required"`
	DefaultKind string `json:"default_kind"`
}

// Install says which CLI verb sets the template up and which form it asks.
type Install struct {
	Kind   string         `json:"kind"`
	Fields []InstallField `json:"fields"`
}

// SchemaVersion is the version of the catalog index contract. Bump it only
// for a breaking change; additive fields keep the version.
const SchemaVersion = 1

// Shared with the product API so the site and the dashboard never disagree.
type (
	Image        = catalog.ImageFact
	License      = catalog.License
	Trust        = catalog.Trust
	Verification = catalog.Verification
)

// Listing says who stands behind an entry.
type Listing struct {
	By        string `json:"by"`
	VendorOrg string `json:"vendor_org,omitempty"`
	Proof     string `json:"proof,omitempty"`
}

// Entry is one template in the catalog index.
type Entry struct {
	ID               string               `json:"id"`
	Aliases          []string             `json:"aliases"`
	Name             string               `json:"name"`
	Slogan           string               `json:"slogan"`
	Description      string               `json:"description,omitempty"`
	FirstRun         []string             `json:"first_run"`
	Category         string               `json:"category"`
	Tags             []string             `json:"tags"`
	Status           string               `json:"status"`
	StatusReason     string               `json:"status_reason,omitempty"`
	ReplacedBy       string               `json:"replaced_by,omitempty"`
	SourceRepo       string               `json:"source_repo,omitempty"`
	DocumentationURL string               `json:"documentation_url,omitempty"`
	License          *License             `json:"license,omitempty"`
	HostedUse        string               `json:"hosted_use"`
	Listing          Listing              `json:"listing"`
	Trust            Trust                `json:"trust"`
	Arch             map[string]string    `json:"arch"`
	Verification     *Verification        `json:"verification,omitempty"`
	Admission        *catalog.Admission   `json:"admission,omitempty"`
	Images           []Image              `json:"images"`
	MemoryMiB        int64                `json:"memory_mib,omitempty"`
	RequiresGPU      bool                 `json:"requires_gpu,omitempty"`
	NeedsConfig      bool                 `json:"needs_config"`
	Install          *Install             `json:"install,omitempty"`
	Services         []Service            `json:"services"`
	Env              []EnvVar             `json:"env"`
	Requirements     catalog.Requirements `json:"requirements"`
}

// Index is the whole file: the stable contract the site and a future API share.
type Index struct {
	SchemaVersion int                      `json:"schema_version"`
	Templates     []Entry                  `json:"templates"`
	Tombstones    []catalog.TombstoneEntry `json:"tombstones"`
}

const (
	installKind   = "install"
	deployKind    = "deploy"
	defaultNone   = "none"
	defaultPreset = "preset"
	defaultGen    = "generated"
)

const (
	kindGenerated = "generated"
	kindRequired  = "required"
	kindPreset    = "preset"
)

var dashReplacer = strings.NewReplacer(" \u2014 ", ", ", "\u2014", ", ", " \u2013 ", ", ", "\u2013", "-")

// sanitize removes em and en dashes from catalog prose.
func sanitize(s string) string {
	return dashReplacer.Replace(s)
}

func detectGen(_, _ string, _ int) (string, error) { return "x", nil }
func detectPersist(_, _, _ string) error           { return nil }

// buildEntry converts one catalog template, classifying env vars by name only.
func buildEntry(t catalog.Template) (Entry, error) {
	return buildEntryMeta(t, nil)
}

// buildEntryMeta is buildEntry with optional marketplace metadata from a
// registry template.yaml, used when the id has no Go literal or meta row.
func buildEntryMeta(t catalog.Template, rm *catalog.TemplateMeta) (Entry, error) {
	e := Entry{
		ID:               t.ID,
		Aliases:          []string{},
		FirstRun:         []string{},
		Name:             sanitize(t.Name),
		Slogan:           sanitize(t.Slogan),
		Description:      sanitize(t.Description),
		Category:         t.Category,
		Tags:             append([]string{}, t.Tags()...),
		Status:           catalog.StatusActive,
		DocumentationURL: t.DocumentationURL,
		HostedUse:        "unknown",
		Trust:            Trust{Level: catalog.TrustListed},
		Images:           []Image{},
		MemoryMiB:        t.RecommendedMemoryBytes / (1 << 20),
		RequiresGPU:      t.RequiresGPU,
		Services:         []Service{},
		Env:              []EnvVar{},
		Requirements:     catalog.ComputeRequirements(t.Compose),
	}
	e.Install = installFor(t.Manifest)
	mp := catalog.MarketplaceFor(t)
	if rm != nil {
		mp = catalog.MarketplaceWithMeta(t, *rm)
	}
	e.SourceRepo, e.License, e.HostedUse, e.Aliases = mp.SourceRepo, mp.License, mp.HostedUse, mp.Aliases
	e.Status, e.StatusReason, e.ReplacedBy = mp.Status, sanitize(mp.StatusReason), mp.ReplacedBy
	if t.Manifest == nil && e.Description == "" {
		if meta, ok := catalog.MetaFor(t.ID); ok {
			e.Description = sanitize(meta.Description)
		}
	}
	if t.Manifest != nil {
		for _, s := range t.Manifest.FirstRun {
			e.FirstRun = append(e.FirstRun, sanitize(s))
		}
	}
	e.Listing = Listing{By: mp.Listing.By, VendorOrg: mp.Listing.VendorOrg, Proof: mp.Listing.Proof}
	e.Admission, e.Verification, e.Images, e.Arch, e.Trust = mp.Admission, mp.Verification, mp.Images, mp.Arch, mp.Trust
	f, err := compose.Parse([]byte(t.Compose))
	if err != nil {
		return e, fmt.Errorf("parse %s: %w", t.ID, err)
	}
	for name, svc := range f.Services {
		s := Service{Name: name, Image: svc.Image, Ports: []int{}, Volumes: []string{}}
		for _, p := range svc.Ports {
			s.Ports = append(s.Ports, p.ContainerPort)
		}
		for _, v := range svc.Volumes {
			src := v.Name
			if src == "" {
				src = "host path"
			}
			s.Volumes = append(s.Volumes, src+" -> "+v.ContainerPath)
		}
		e.Services = append(e.Services, s)
	}
	sort.Slice(e.Services, func(i, j int) bool { return e.Services[i].Name < e.Services[j].Name })

	f2, err := compose.Parse([]byte(t.Compose))
	if err != nil {
		return e, fmt.Errorf("parse %s: %w", t.ID, err)
	}
	secretEnv, unresolved, err := compose.ResolveMagicVars(f2, detectGen, detectPersist)
	if err != nil {
		return e, fmt.Errorf("resolve %s: %w", t.ID, err)
	}
	kinds := map[string]string{}
	for svc, keys := range secretEnv {
		for _, k := range keys {
			kinds[svc+"\x00"+k] = kindGenerated
		}
	}
	for _, u := range unresolved {
		kinds[u.Service+"\x00"+u.EnvKey] = kindRequired
		e.NeedsConfig = true
	}
	for name, svc := range f.Services {
		for key := range svc.Environment {
			kind := kinds[name+"\x00"+key]
			if kind == "" {
				kind = kindPreset
			}
			e.Env = append(e.Env, EnvVar{Service: name, Key: key, Kind: kind})
		}
	}
	sort.Slice(e.Env, func(i, j int) bool {
		if e.Env[i].Service != e.Env[j].Service {
			return e.Env[i].Service < e.Env[j].Service
		}
		return e.Env[i].Key < e.Env[j].Key
	})
	return e, nil
}

// installFor mirrors the CLI: a manifest with an env form is set up with
// "templates install", everything else with "templates deploy".
func installFor(m *catalog.Manifest) *Install {
	in := &Install{Kind: deployKind, Fields: []InstallField{}}
	if m == nil || len(m.Env) == 0 {
		return in
	}
	in.Kind = installKind
	for _, p := range m.Env {
		f := InstallField{Key: p.Key, Label: sanitize(p.Label), DefaultKind: defaultNone}
		if f.Label == "" {
			f.Label = p.Key
		}
		switch {
		case p.Generate != "":
			f.DefaultKind = defaultGen
		case p.Default != "":
			f.DefaultKind = defaultPreset
		}
		f.Required = p.Required && f.DefaultKind == defaultNone
		in.Fields = append(in.Fields, f)
	}
	return in
}

// registryOnly returns the registry entries whose id is not in the compiled
// catalog; the catalog wins on overlap so existing entries never change.
func registryOnly(templates []catalog.Template, reg []catalog.RegistryEntry) []catalog.RegistryEntry {
	have := make(map[string]bool, len(templates))
	for _, t := range templates {
		have[t.ID] = true
	}
	var out []catalog.RegistryEntry
	for _, r := range reg {
		if !have[r.Template.ID] {
			out = append(out, r)
		}
	}
	return out
}

func generate(templates []catalog.Template, reg []catalog.RegistryEntry) ([]byte, error) {
	out := make([]Entry, 0, len(templates)+len(reg))
	for _, t := range templates {
		e, err := buildEntry(t)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	for _, r := range registryOnly(templates, reg) {
		rm := catalog.TemplateMeta{
			SourceRepo: r.Meta.SourceRepo, License: r.Meta.License, LicenseClass: r.Meta.LicenseClass,
			LicenseURL: r.Meta.LicenseURL, Status: r.Meta.Status, Description: r.Meta.Description,
		}
		e, err := buildEntryMeta(r.Template, &rm)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", " ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(Index{SchemaVersion: SchemaVersion, Templates: out, Tombstones: catalog.Tombstones()}); err != nil {
		return nil, fmt.Errorf("encode gallery data: %w", err)
	}
	return buf.Bytes(), nil
}

func main() {
	path := flag.String("out", "scripts/gen-template-gallery/catalog-index.json", "JSON file to write")
	registry := flag.String("registry", "registry/templates", "registry templates directory; ids missing from the catalog are added")
	check := flag.Bool("check", false, "fail instead of writing when the file is stale")
	flag.Parse()

	reg, err := catalog.LoadRegistryEntries(*registry)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	data, err := generate(catalog.Templates(), reg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *check {
		cur, _ := os.ReadFile(*path)
		if !bytes.Equal(cur, data) {
			fmt.Fprintf(os.Stderr, "%s is stale: run go run ./scripts/gen-template-gallery\n", *path)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(*path, data, 0o644); err != nil { //nolint:gosec // docs data, world-readable by design
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
