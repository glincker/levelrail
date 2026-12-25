package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/caddyconf"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/nginxconf"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

type appOverrides map[string]string

func (a appOverrides) String() string { return "" }

func (a appOverrides) Set(v string) error {
	// ref: e53079451cef
	key, app, ok := strings.Cut(v, "=")
	if !ok || key == "" || app == "" {
		return errors.New("use NAME=APP")
	}
	a[key] = app
	return nil
}

// runProxyImport converts nginx or Caddy files on this machine; it never contacts a server.
func runProxyImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" proxy import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apps := appOverrides{}
	out := fs.String("out", "", "directory for the documents and the report (default: print to stdout)")
	prefix := fs.String("prefix", nginxconf.DefaultPrefix, "directory nginx loaded its files from, for absolute include paths")
	strict := fs.Bool("strict", false, "exit non-zero when any directive is unsupported")
	force := fs.Bool("force", false, "replace existing files in --out")
	container := fs.String("container", "", "nginx container to validate and reload; with --cert-dir and --dynamic-dir also writes a ProxyIntegration document")
	certDir := fs.String("cert-dir", "", "certificate directory inside the nginx container")
	dynamicDir := fs.String("dynamic-dir", "", "host directory the managed nginx files are written to")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	fs.Var(apps, "app", "app for a host name, upstream or address, as NAME=APP (repeatable)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s proxy import nginx|caddy <file or dir> [--out dir] [--app NAME=APP] [--strict]\n", prog)
		fs.PrintDefaults()
	}
	usage := fs.Usage
	if len(args) == 0 {
		usage()
		return exitUsage
	}
	format := args[0]
	convert := nginxconf.Import
	switch args[0] {
	case "nginx":
	case "caddy":
		convert = caddyconf.Import
	default:
		usage()
		return exitUsage
	}
	rest, paths := args[1:], []string{}
	for {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return exitOK
			}
			return exitUsage
		}
		if fs.NArg() == 0 {
			break
		}
		paths, rest = append(paths, fs.Arg(0)), fs.Args()[1:]
	}
	if len(paths) != 1 {
		usage()
		return exitUsage
	}
	res, err := convert(paths[0], nginxconf.Options{
		Limits: nginxconf.LimitsFromEnv(lookupEnv), Prefix: *prefix, Apps: apps,
		Valid: validConfigDocument, MaxHeaderRules: trafficpolicy.LimitsFromEnv(os.Getenv).MaxHeaderRules,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "import %s: %v\n", format, err)
		return exitValidation
	}
	if format == "nginx" && *container != "" && *certDir != "" && *dynamicDir != "" {
		doc, err := iac.RenderProxyDocument(map[string]string{"integration": "nginx_file", "container": *container, "cert_dir": *certDir, "dynamic_dir": *dynamicDir})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "import %s: %v\n", format, err)
			return exitValidation
		}
		res.Files = append(res.Files, nginxconf.File{Name: "proxy-integration.yaml", Data: []byte(doc)})
	}
	report, err := json.MarshalIndent(res.Report, "", "  ")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "import %s: %v\n", format, err)
		return exitValidation
	}
	if *out != "" {
		files := append(res.Files,
			nginxconf.File{Name: "import-report.md", Data: []byte(res.Report.Markdown())},
			nginxconf.File{Name: "import-report.json", Data: report})
		if err := writeImportFiles(*out, files, *force); err != nil {
			_, _ = fmt.Fprintf(stderr, "import %s: %v\n", format, err)
			return exitValidation
		}
	}
	switch {
	case *asJSON:
		_, _ = fmt.Fprintf(stdout, "%s\n", report)
	case *out == "":
		for i, f := range res.Files {
			if i > 0 {
				_, _ = fmt.Fprintln(stdout, "---")
			}
			_, _ = stdout.Write(f.Data)
		}
		_, _ = fmt.Fprint(stderr, res.Report.Markdown())
	default:
		_, _ = fmt.Fprintf(stdout, "wrote %d document(s) and the report to %s\n%s\n", len(res.Files), *out, res.Report.Summary())
		for _, w := range res.Report.Warnings {
			_, _ = fmt.Fprintf(stdout, "warning: %s\n", w)
		}
	}
	if n := res.Report.Counts()[nginxconf.StatusUnsupported]; *strict && n > 0 {
		_, _ = fmt.Fprintf(stderr, "import %s: %d unsupported directive(s) and --strict is set\n", format, n)
		return exitValidation
	}
	return exitOK
}

// writeImportFiles checks every target before writing, and never writes through a link.
func writeImportFiles(dir string, files []nginxconf.File, force bool) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if !force {
		for _, f := range files {
			if _, err := os.Lstat(filepath.Join(dir, f.Name)); err == nil {
				return fmt.Errorf("%s already exists; use --force to replace it", filepath.Join(dir, f.Name))
			}
		}
	}
	for _, f := range files {
		p := filepath.Join(dir, f.Name)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		h, err := os.OpenFile(filepath.Clean(p), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, werr := h.Write(f.Data)
		if err := errors.Join(werr, h.Close()); err != nil {
			return err
		}
	}
	return nil
}

// validConfigDocument runs one generated document through the real file validator, secret guard included.
func validConfigDocument(name string, data []byte) bool {
	docs, issues := iac.ParseDocuments([]iac.Source{{Name: name, Data: data}})
	if len(issues) > 0 {
		return false
	}
	_, issues = iac.Build(docs, iac.Options{})
	return len(issues) == 0
}
