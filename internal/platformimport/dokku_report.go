package platformimport

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var (
	dokkuHeaderRe  = regexp.MustCompile(`^=====>\s+(\S+)\s+(\S+)\s+information\s*$`)
	dokkuAppsHdrRe = regexp.MustCompile(`^=====>\s+My Apps\s*$`)
	dokkuCmdRe     = regexp.MustCompile(`^\$?\s*(?:dokku\s+)?([a-z][a-z-]*:[a-z][a-z-]*)(?:\s+(\S+))?\s*$`)
	dokkuEnvRe     = regexp.MustCompile(`^(?:export\s+)?[A-Za-z_][A-Za-z0-9_]*=`)
	dokkuRowRe     = regexp.MustCompile(`^\s{2,}([^:]+?):\s*(.*)$`)
	dokkuPortRe    = regexp.MustCompile(`^\s*(https?)\s+(\d+)\s+(\d+)\s*$`)
	dokkuScaleRe   = regexp.MustCompile(`^\s*([a-z][a-z0-9_-]*)\s*[=:]\s*(\d+)\s*$`)
)

// IsDokkuReportDump tells a `dokku *:report` paste from a plain config:export dump.
func IsDokkuReportDump(data string) bool {
	// ref: 1d2909be23a4
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if dokkuHeaderRe.MatchString(line) || dokkuAppsHdrRe.MatchString(line) {
			return true
		}
		if m := dokkuCmdRe.FindStringSubmatch(line); m != nil && strings.HasPrefix(line, "$") {
			return true
		}
	}
	return false
}

// DokkuReportSource maps one or more Dokku apps from pasted report output.
// It parses text only and never contacts a Dokku host.
type DokkuReportSource struct {
	// AppName owns env lines that appear before any app section.
	AppName string
	Data    string
}

type dokkuApp struct {
	app           App
	globalDomains []string
	branch        string
	envSeen       bool
}

// Discover builds one App per app named in the dump.
func (s DokkuReportSource) Discover(_ context.Context) (*Discovery, error) {
	apps := map[string]*dokkuApp{}
	var order []string
	get := func(name string) *dokkuApp {
		if a, ok := apps[name]; ok {
			return a
		}
		a := &dokkuApp{app: App{SourceID: name, Name: name, Kind: SourceUnknown, Replicas: 1}}
		apps[name] = a
		order = append(order, name)
		return a
	}
	d := &Discovery{Platform: Dokku}
	dbs := map[string]*Database{}

	var cur *dokkuApp
	section, linkEngine, linkDB := "", "", ""
	if s.AppName != "" {
		cur = get(strings.TrimSpace(s.AppName))
		section = "config"
	}
	for _, raw := range strings.Split(s.Data, "\n") {
		raw = strings.TrimRight(raw, "\r")
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if dokkuAppsHdrRe.MatchString(line) {
			section, cur = "apps", nil
			continue
		}
		if m := dokkuHeaderRe.FindStringSubmatch(line); m != nil {
			cur, section, linkEngine = get(m[1]), strings.ToLower(m[2]), ""
			continue
		}
		if strings.HasPrefix(line, "=====>") || strings.HasPrefix(line, "----->") {
			continue
		}
		if m := dokkuCmdRe.FindStringSubmatch(line); m != nil && (strings.HasPrefix(line, "$") || strings.HasPrefix(line, "dokku ")) {
			section, linkEngine, linkDB = dokkuCommandSection(m[1]), "", ""
			switch {
			case m[1] == "apps:list":
				cur = nil
			case section == "links":
				linkEngine, linkDB = strings.SplitN(m[1], ":", 2)[0], m[2]
				cur = nil
				if linkDB != "" && dbs[linkDB] == nil {
					dbs[linkDB] = &Database{SourceID: linkDB, Name: linkDB, Engine: linkEngine}
				}
			case m[2] != "":
				cur = get(m[2])
				if section == "other" {
					cur.app.Notes = append(cur.app.Notes, Note{Area: "dokku", Reason: "dokku " + m[1] + " output is not imported", Manual: "recreate this setting by hand after the import"})
				}
			}
			continue
		}
		switch section {
		case "apps":
			get(line)
		case "links":
			if linkDB != "" {
				get(line).app.Notes = append(get(line).app.Notes, Note{Area: "database", Reason: "linked to " + linkEngine + " service " + linkDB, Manual: "point the connection variable at the new database after copying the data"})
			}
		case "config":
			if cur != nil && dokkuEnvRe.MatchString(line) {
				for _, e := range parseEnvBlob(line) {
					if strings.HasPrefix(e.Key, "DOKKU_") || e.Key == "GIT_REV" {
						continue
					}
					cur.app.Env = append(cur.app.Env, e)
				}
			}
		default:
			if cur == nil {
				continue
			}
			dokkuApplyRow(cur, section, raw)
		}
	}

	for _, name := range order {
		a := apps[name]
		dokkuFinish(a)
		d.Apps = append(d.Apps, a.app)
	}
	keys := make([]string, 0, len(dbs))
	for k := range dbs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		d.Databases = append(d.Databases, *dbs[k])
	}
	if len(d.Apps) == 0 {
		return nil, fmt.Errorf("no dokku app found in the report output")
	}
	return d, nil
}

func dokkuCommandSection(cmd string) string {
	switch cmd {
	case "config:export", "config:show", "config":
		return "config"
	case "apps:list":
		return "apps"
	case "domains:report":
		return "domains"
	case "ports:report", "proxy:ports":
		return "ports"
	case "storage:report":
		return "storage"
	case "ps:report", "ps:scale":
		return "ps"
	case "git:report":
		return "git"
	case "builder:report":
		return "builder"
	}
	if strings.HasSuffix(cmd, ":links") {
		return "links"
	}
	return "other"
}

func dokkuApplyRow(a *dokkuApp, section, raw string) {
	line := strings.TrimSpace(raw)
	key, val := "", ""
	if m := dokkuRowRe.FindStringSubmatch(raw); m != nil {
		key, val = strings.ToLower(strings.TrimSpace(m[1])), strings.TrimSpace(m[2])
	}
	switch section {
	case "domains":
		switch key {
		case "domains app vhosts":
			a.app.Domains = append(a.app.Domains, strings.Fields(val)...)
		case "domains global vhosts":
			a.globalDomains = strings.Fields(val)
		}
	case "ports":
		if key == "ports map" || (key == "ports map detected" && a.app.Port == 0) {
			if p := dokkuContainerPort(val); p > 0 {
				a.app.Port = p
			}
		} else if m := dokkuPortRe.FindStringSubmatch(line); m != nil && a.app.Port == 0 {
			a.app.Port, _ = strconv.Atoi(m[3])
		}
	case "storage":
		if strings.HasSuffix(key, "mounts") {
			dokkuAddMounts(a, val)
		}
	case "ps":
		if m := dokkuScaleRe.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[2])
			if m[1] == "web" {
				if n > 0 {
					a.app.Replicas = n
				}
			} else if n > 0 && !slices.ContainsFunc(a.app.Processes, func(p Process) bool { return p.Name == m[1] }) {
				// The report carries counts only, the command stays in the repository's Procfile.
				a.app.Processes = append(a.app.Processes, Process{Name: m[1], Replicas: n})
			}
		}
	case "builder":
		if (key == "builder computed selected" || key == "builder selected") && val != "" {
			a.app.BuildPack = val
		}
	case "git":
		switch key {
		case "git deploy branch":
			if val != "" {
				a.branch = val
			}
		case "git source image":
			if val != "" {
				a.app.Image, a.app.Kind = val, SourceImage
			}
		}
	default:
		if key != "" && val != "" {
			dokkuNoteOnce(a, section)
		}
	}
}

func dokkuNoteOnce(a *dokkuApp, section string) {
	reason := "dokku " + section + " settings are not imported"
	for _, n := range a.app.Notes {
		if n.Reason == reason {
			return
		}
	}
	a.app.Notes = append(a.app.Notes, Note{Area: "dokku", Reason: reason, Manual: "recreate " + section + " settings by hand (certificates are issued again once DNS points here)"})
}

func dokkuContainerPort(val string) int {
	best := 0
	for _, f := range strings.Fields(val) {
		parts := strings.Split(f, ":")
		if len(parts) != 3 {
			continue
		}
		p, err := strconv.Atoi(parts[2])
		if err != nil || p <= 0 {
			continue
		}
		if parts[0] == "http" {
			return p
		}
		if best == 0 {
			best = p
		}
	}
	return best
}

func dokkuAddMounts(a *dokkuApp, val string) {
	fields := strings.Fields(val)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "-v" && i+1 < len(fields) {
			i++
			f = fields[i]
		}
		parts := strings.Split(strings.TrimPrefix(f, "-v"), ":")
		if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
			continue
		}
		dup := false
		for _, v := range a.app.Volumes {
			if v.ContainerPath == parts[1] {
				dup = true
			}
		}
		if dup {
			continue
		}
		a.app.Volumes = append(a.app.Volumes, Volume{Name: path.Base(parts[0]), HostPath: parts[0], ContainerPath: parts[1], ReadOnly: len(parts) > 2 && parts[2] == "ro"})
	}
}

func dokkuFinish(a *dokkuApp) {
	app := &a.app
	var doms []string
	for _, dom := range app.Domains {
		def := false
		for _, g := range a.globalDomains {
			if dom == app.Name+"."+g {
				def = true
			}
		}
		if !def {
			doms = append(doms, dom)
		}
	}
	app.Domains = doms
	if a.branch != "" && app.Kind != SourceImage {
		app.GitBranch, app.Kind = a.branch, SourceGit
	}
	switch app.BuildPack {
	case "dockerfile":
		app.BuildMethod = "dockerfile"
	case "herokuish", "pack":
		app.BuildMethod = "railpack"
	}
	if len(app.Volumes) > 0 {
		app.Notes = append(app.Notes, Note{Area: "volume", Reason: "storage mounts are host paths on the Dokku host", Manual: "copy the data of each mount to the new volume before the switch"})
	}
	if app.Kind == SourceUnknown || (app.Image == "" && app.GitURL == "") {
		app.Notes = append(app.Notes, Note{Reason: "the report carries no repository URL or image", Manual: "set the image or repository after import"})
	}
	if app.Port == 0 {
		app.Notes = append(app.Notes, Note{Reason: "no container port was reported", Manual: "set the port after import"})
	}
}
