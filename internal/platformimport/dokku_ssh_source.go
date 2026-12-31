package platformimport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
)

// dokkuNameRe is the shape Dokku itself enforces for app and service names;
// anything else never reaches a command line.
var dokkuNameRe = lazyre.New(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// dokkuLinkEngines are the datastore plugins whose links are read.
var dokkuLinkEngines = []string{"postgres", "mysql", "mariadb", "mongo", "redis"}

// DokkuRunner runs one read-only dokku subcommand on the source host. Args
// are passed as a list and never joined into a shell string.
type DokkuRunner interface {
	RunDokku(ctx context.Context, args []string) ([]byte, error)
}

// DokkuSSHSource reads app config from a Dokku host through read-only
// subcommands and maps it with the report parser. Nothing is written on the host.
type DokkuSSHSource struct {
	Runner DokkuRunner
	// Apps limits the import to named apps; empty reads apps:list.
	Apps []string
}

// Discover runs the report commands per app and parses the combined output.
func (s DokkuSSHSource) Discover(ctx context.Context) (*Discovery, error) {
	// ref: 80bf9f9b1804
	if s.Runner == nil {
		return nil, errors.New("no dokku connection")
	}
	if c, ok := s.Runner.(io.Closer); ok {
		defer func() { _ = c.Close() }()
	}
	var dump strings.Builder
	gaps := map[string][]string{}
	run := func(app string, args ...string) (string, bool) {
		out, err := s.Runner.RunDokku(ctx, args)
		if err != nil {
			gaps[app] = append(gaps[app], args[0])
			return "", false
		}
		return string(out), true
	}
	emit := func(app string, args ...string) {
		out, ok := run(app, args...)
		if !ok {
			return
		}
		dump.WriteString("$ dokku " + strings.Join(args, " ") + "\n" + out + "\n")
	}

	apps := s.Apps
	if len(apps) == 0 {
		out, err := s.Runner.RunDokku(ctx, []string{"apps:list"})
		if err != nil {
			return nil, fmt.Errorf("list dokku apps: %w", err)
		}
		apps = dokkuListNames(string(out))
	}
	if len(apps) == 0 {
		return nil, errors.New("no dokku app found on the host")
	}
	for _, app := range apps {
		if !dokkuNameRe.MatchString(app) {
			return nil, fmt.Errorf("invalid dokku app name %q", app)
		}
	}
	for _, app := range apps {
		for _, cmd := range []string{"config:export", "domains:report", "ports:report", "storage:report", "ps:scale", "builder:report", "git:report", "letsencrypt:report"} {
			emit(app, cmd, app)
		}
	}
	for _, engine := range dokkuLinkEngines {
		out, ok := run("", engine+":list")
		if !ok {
			continue
		}
		for _, svc := range dokkuListNames(out) {
			if dokkuNameRe.MatchString(svc) {
				emit("", engine+":links", svc)
			}
		}
	}

	d, err := DokkuReportSource{Data: dump.String()}.Discover(ctx)
	if err != nil {
		return nil, err
	}
	for i := range d.Apps {
		for _, cmd := range gaps[d.Apps[i].Name] {
			d.Apps[i].Notes = append(d.Apps[i].Notes, Note{Area: "dokku",
				Reason: "dokku " + cmd + " could not be read on the source host",
				Manual: "check that setting on the old host and recreate it by hand"})
		}
	}
	if len(d.Databases) > 0 {
		// The data itself never moves with the config import.
		for i := range d.Apps {
			for _, n := range d.Apps[i].Notes {
				if n.Area == "database" {
					d.Apps[i].Notes = append(d.Apps[i].Notes, Note{Area: "database",
						Reason: "linked database data stays on the Dokku host",
						Manual: "dump it there and restore it into the new managed database before cutover"})
					break
				}
			}
		}
	}
	return d, nil
}

// dokkuListNames returns the names under a `*:list` or `apps:list` header,
// skipping banner and warning lines.
func dokkuListNames(out string) []string {
	var names []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "=====>") || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "-----") {
			continue
		}
		if f := strings.Fields(line); len(f) > 0 {
			names = append(names, f[0])
		}
	}
	return names
}
