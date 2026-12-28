package compose

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// SourcedFile is a mounted secret or config whose value is not in the document.
type SourcedFile struct {
	Service string
	Path    string
	// Kind is "secrets" or "configs", Source the top-level entry name.
	Kind   string
	Source string
	// Var is the variable that supplies the value.
	Var string
	// Multiline marks a file: or external: source, which is usually a whole file.
	Multiline bool
}

var nonVarChar = regexp.MustCompile(`[^A-Z0-9_]+`)

func (c rawConfig) external() bool {
	// ref: d9170d15d703
	switch v := c.External.(type) {
	case bool:
		return v
	case map[string]any:
		return true
	}
	return false
}

func (c rawConfig) usable() bool {
	return c.Content != "" || c.Environment != "" || c.File != "" || c.external()
}

// externalName is the platform-side name of an external entry.
func (c rawConfig) externalName(source string) string {
	if m, ok := c.External.(map[string]any); ok {
		if n, _ := m["name"].(string); n != "" {
			return n
		}
	}
	return cmp.Or(c.Name, source)
}

func sourceVar(kind, source string, c rawConfig) string {
	if c.Environment != "" {
		return c.Environment
	}
	prefix := "CONFIG_"
	if kind == "secrets" {
		prefix = "SECRET_"
	}
	if c.external() {
		source = c.externalName(source)
	}
	return prefix + nonVarChar.ReplaceAllString(strings.ToUpper(source), "_")
}

// addSourced mounts a placeholder that stays redacted until FillSourced, so an
// unfilled file is refused by the secret store instead of reaching a container.
func (f *File) addSourced(svc *Service, name, kind, source string, c rawConfig, file spec.File) {
	file.Content, file.Secret, file.NoExpand = RedactedSecretMarker, true, true
	svc.Files = append(svc.Files, file)
	f.Sourced = append(f.Sourced, SourcedFile{
		Service: name, Path: file.Path, Kind: kind, Source: source,
		Var: sourceVar(kind, source, c), Multiline: c.Environment == "",
	})
}

// FillSourced writes each sourced file's value from vars. kept reports that a
// value is already stored for that mount, which then stays redacted. The rest
// are returned as missing, by name only.
func (f *File) FillSourced(vars map[string]string, kept func(service, path string) bool) []MissingVar {
	seen := map[string]MissingVar{}
	for _, s := range f.Sourced {
		svc, ok := f.Services[s.Service]
		if !ok {
			continue
		}
		val := vars[s.Var]
		if val == "" {
			if kept == nil || !kept(s.Service, s.Path) {
				seen[s.Var] = MissingVar{Name: s.Var, Message: s.prompt(), Multiline: s.Multiline}
			}
			continue
		}
		for i := range svc.Files {
			if svc.Files[i].Path == s.Path {
				svc.Files[i].Content = val
			}
		}
	}
	out := make([]MissingVar, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b MissingVar) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (s SourcedFile) prompt() string {
	return fmt.Sprintf("content of %s %q, mounted at %s in %s", strings.TrimSuffix(s.Kind, "s"), s.Source, s.Path, s.Service)
}
