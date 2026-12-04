package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
)

const ruleSharedVolume = "shared-volume"

// sharedVolumeWarnings flags named volumes listed by several services without
// the marker. Advisory only: some stacks rely on one volume per service.
func sharedVolumeWarnings(id string, body []byte) []Problem {
	f, err := compose.Parse(body)
	if err != nil {
		return nil // validateCompose already reports it
	}
	users := map[string]map[string]bool{}
	for svc, s := range f.Services {
		for _, v := range s.Volumes {
			if v.HostPath != "" || v.Name == "" || f.SharedVolumes[v.Name] {
				continue
			}
			if users[v.Name] == nil {
				users[v.Name] = map[string]bool{}
			}
			users[v.Name][svc] = true
		}
	}
	var ps []Problem
	for vol, set := range users {
		if len(set) < 2 {
			continue
		}
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		sort.Strings(names)
		ps = append(ps, Problem{Template: id, Rule: ruleSharedVolume, Message: fmt.Sprintf(
			"volume %q is listed by %s without x-levelrail-shared: true, so each service gets its own copy", vol, strings.Join(names, ", "))})
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Message < ps[j].Message })
	return ps
}

// printWarnings writes advisory findings for ids; they never change the exit code.
func printWarnings(w io.Writer, root string, ids []string) {
	for _, id := range ids {
		body, err := os.ReadFile(filepath.Join(root, id, catalog.RegistryComposeFile)) //nolint:gosec // registry folder chosen by the caller
		if err != nil {
			continue
		}
		for _, p := range sharedVolumeWarnings(id, body) {
			_, _ = fmt.Fprintf(w, "warning: %s/%s: %s\n", filepath.ToSlash(root), p.Template, p.Message)
		}
	}
}
