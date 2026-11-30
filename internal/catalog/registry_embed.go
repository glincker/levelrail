package catalog

import (
	"io/fs"
	"sync"

	"github.com/glincker/levelrail/registry"
)

// registryOnlyTemplates are registry ids no Go source, contrib file or manifest
// defines. The compiled catalog wins on overlap, so existing entries never change.
var registryOnlyTemplates, registryOnlyMeta = mustLoadRegistryOnly()

// heldBack lists registry-only ids that fail a catalog guard today. They stay
// unserved until their registry compose is fixed, then the entry is deleted here.
var heldBack = map[string]string{}

// registryPreload decodes the embedded registry in the background so it
// overlaps the manifest decode; mustLoadRegistryOnly waits for it.
var registryPreload = startRegistryPreload()

func startRegistryPreload() func() []RegistryEntry {
	type result struct {
		entries []RegistryEntry
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		sub, err := fs.Sub(registry.Templates, "templates")
		if err != nil {
			ch <- result{err: err}
			return
		}
		entries, err := LoadRegistryEntriesFS(sub)
		ch <- result{entries: entries, err: err}
	}()
	var once sync.Once
	var res result
	return func() []RegistryEntry {
		once.Do(func() { res = <-ch })
		if res.err != nil {
			panic(res.err)
		}
		return res.entries
	}
}

func mustLoadRegistryOnly() ([]Template, map[string]TemplateMeta) {
	entries := registryPreload()
	have := map[string]bool{}
	for _, t := range compiledTemplates {
		have[t.ID] = true
	}
	var out []Template
	meta := map[string]TemplateMeta{}
	for _, e := range entries {
		if _, held := heldBack[e.Template.ID]; held || have[e.Template.ID] {
			continue
		}
		out = append(out, e.Template)
		meta[e.Template.ID] = TemplateMeta{
			SourceRepo: e.Meta.SourceRepo, License: e.Meta.License, LicenseClass: e.Meta.LicenseClass,
			LicenseURL: e.Meta.LicenseURL, Status: e.Meta.Status, Description: e.Meta.Description,
		}
	}
	return out, meta
}
