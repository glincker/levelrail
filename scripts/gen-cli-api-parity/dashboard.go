package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	webDir = "web/src"
	// maxExpand bounds how deep one path helper may refer to another.
	maxExpand = 5
)

// noScreen lists inbound and machine endpoints that never need a dashboard screen.
var noScreen = []struct{ pattern, reason string }{
	{`^/(healthz|readyz|metrics)$`, "health probes and metrics scrapers"},
	{`^/(\.well-known|oauth|gate|internal|public|mcp|s)(/|$)`, "protocol endpoints for other clients"},
	{`/webhooks?(/|$)`, "inbound webhooks from providers"},
	{`/callback(/|$)`, "OAuth redirect targets"},
	{`/saml/(acs|metadata)$`, "SAML identity provider endpoints"},
	{`/(heartbeat|hooks?)/`, "machine callers hold the URL"},
	{`^/ofrep/v1/`, "OpenFeature machine protocol for SDKs"},
	{`/scim/`, "SCIM provisioning by the identity provider"},
	{`/sentry/`, "Sentry SDK intake"},
	{`/registry/token$`, "container registry clients"},
	{`/(mqtt|interactions?)(/|$)`, "broker and chat callbacks"},
	{`\.git/|/git-(upload|receive)-pack$|/info/refs$`, "git smart HTTP"},
}

var (
	tsConstRe  = regexp.MustCompile("(?:const|let) (\\w+) *=\\s*(?:\\([^()]*(?:\\([^()]*\\))?[^()]*\\)(?::[^=\n]+)?\\s*=>\\s*)?(`[^`]*`|'[^'\n]*'|\"[^\"\n]*\")")
	tsFuncRe   = regexp.MustCompile("function (\\w+)\\([^{]*\\{[^}`']*?return\\s+(`[^`]*`|'[^'\n]*')")
	tsStringRe = regexp.MustCompile("`[^`]*`|'[^'\n]*'|\"[^\"\n]*\"")
	tsRefRe    = regexp.MustCompile(`\$\{\s*(\w+)(?:\((?:[^()]|\([^()]*\))*\))?\s*\}`)
	tsExprRe   = regexp.MustCompile(`\$\{[^{}]*\}`)
	tsNoteRe   = regexp.MustCompile(`(?m)^\s*(?://|\*|/\*|\{/\*).*$`)
)

var noScreenRes = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(noScreen))
	for i, a := range noScreen {
		out[i] = regexp.MustCompile(a.pattern)
	}
	return out
}()

func allowedWithoutScreen(path string) bool {
	for _, re := range noScreenRes {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

// unreachable returns routes no dashboard source names and no allowlist entry excuses.
func unreachable(root string) ([]route, error) {
	routes, err := loadRoutes(filepath.Join(root, routesSrc))
	if err != nil {
		return nil, err
	}
	lits, err := webPathLiterals(filepath.Join(root, webDir))
	if err != nil {
		return nil, err
	}
	var gaps []route
	for _, r := range routes {
		if !allowedWithoutScreen(r.Path) && !covered(r.Path, lits) && !covered(canonicalPath(r.Path), lits) {
			gaps = append(gaps, r)
		}
	}
	return gaps, nil
}

func renderDashboard(gaps []route) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "\n## Dashboard gaps\n\n%d API routes have no dashboard source that names their path. ", len(gaps))
	b.WriteString("Inbound and machine endpoints (webhooks, callbacks, SCIM and the like) are not counted. ")
	b.WriteString("Paths built through helpers the generator cannot follow are over-reported. A ratchet test fails when the count grows.\n\n")
	writeTable(&b, gaps)
	return b.Bytes()
}

// webPathLiterals collects the API paths the dashboard builds, expanding
// path constants and one-line helpers; anything else becomes a "{}" wildcard.
func webPathLiterals(dir string) ([]string, error) {
	var sources []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "test" {
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if (!strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".tsx")) || strings.Contains(name, ".test.") {
			return nil
		}
		raw, err := os.ReadFile(p) //nolint:gosec // repo source file
		if err != nil {
			return err
		}
		sources = append(sources, tsNoteRe.ReplaceAllString(string(raw), ""))
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Exported helpers are shared; a file's own definition wins over them.
	shared := map[string]string{}
	for _, s := range sources {
		for name, v := range tsDefs(s) {
			if _, ok := shared[name]; !ok {
				shared[name] = v
			}
		}
	}
	paths := map[string]bool{}
	for _, s := range sources {
		local := tsDefs(s)
		for _, lit := range tsStringRe.FindAllString(s, -1) {
			if p := tsPath(lit[1:len(lit)-1], local, shared); p != "" {
				paths[p] = true
			}
		}
	}
	out := make([]string, 0, len(paths))
	for p := range paths {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

func tsDefs(src string) map[string]string {
	defs := map[string]string{}
	for _, re := range []*regexp.Regexp{tsConstRe, tsFuncRe} {
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			v := m[2][1 : len(m[2])-1]
			if _, ok := defs[m[1]]; !ok && (strings.HasPrefix(v, "/api/") || strings.HasPrefix(v, "${")) {
				defs[m[1]] = v
			}
		}
	}
	return defs
}

func tsPath(s string, local, shared map[string]string) string {
	for range maxExpand {
		next := tsRefRe.ReplaceAllStringFunc(s, func(ref string) string {
			name := tsRefRe.FindStringSubmatch(ref)[1]
			if v, ok := local[name]; ok {
				return v
			}
			if v, ok := shared[name]; ok {
				return v
			}
			return ref
		})
		if next == s {
			break
		}
		s = next
	}
	for tsExprRe.MatchString(s) {
		s = tsExprRe.ReplaceAllString(s, "\x01")
	}
	s = strings.ReplaceAll(s, "\x01", wildcard)
	if !strings.HasPrefix(s, "/api/") {
		return ""
	}
	s, _, _ = strings.Cut(s, "?")
	// A wildcard glued to a segment is a query or suffix, not a path part.
	segs := strings.Split(s, "/")
	for i, seg := range segs {
		if cut := strings.IndexAny(seg, "{$"); cut >= 0 && seg != wildcard {
			segs[i] = seg[:cut]
		}
	}
	return strings.Join(segs, "/")
}
