package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/ciimport"
	"github.com/glincker/levelrail/internal/nginxconf"
)

// runPipelinesImport converts other CI files on this machine; it never contacts a server.
func runPipelinesImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8377e0af97a8
	fs := flag.NewFlagSet(prog+" pipelines import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "directory for the pipeline files and the report (default: print to stdout)")
	strict := fs.Bool("strict", false, "exit non-zero when any construct is unsupported")
	force := fs.Bool("force", false, "replace existing files in --out")
	image := fs.String("image", ciimport.DefaultImage, "job image used where the source names a hosted runner or any agent")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s pipelines import %s <file or dir> [--out dir] [--strict]\n", prog, strings.Join(ciimport.Sources(), "|"))
		fs.PrintDefaults()
	}
	usage := fs.Usage
	if len(args) == 0 {
		usage()
		return exitUsage
	}
	switch {
	case slices.Contains(ciimport.Sources(), args[0]):
	case args[0] == "-h" || args[0] == "--help" || args[0] == "help":
		usage()
		return exitOK
	default:
		// Parse leading flags so an unknown flag reports itself, not just usage.
		if strings.HasPrefix(args[0], "-") {
			if err := fs.Parse(args); err != nil {
				return exitUsage
			}
		}
		usage()
		return exitUsage
	}
	source, rest, paths := args[0], args[1:], []string{}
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
	fail := func(err error) int {
		_, _ = fmt.Fprintf(stderr, "import %s: %v\n", source, err)
		return exitValidation
	}
	res, err := ciimport.Import(source, paths[0], ciimport.Options{Limits: ciimport.LimitsFromEnv(lookupEnv), Image: *image})
	if err != nil {
		return fail(err)
	}
	report, err := json.MarshalIndent(res.Report, "", "  ")
	if err != nil {
		return fail(err)
	}
	if *out != "" {
		files := []nginxconf.File{
			{Name: "import-report.md", Data: []byte(res.Report.Markdown())},
			{Name: "import-report.json", Data: report},
		}
		for _, f := range res.Files {
			files = append(files, nginxconf.File{Name: f.Name, Data: f.Data})
		}
		if err := writeImportFiles(*out, files, *force); err != nil {
			return fail(err)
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
		_, _ = fmt.Fprintf(stdout, "wrote %d pipeline(s) and the report to %s\n%s\n", len(res.Files), *out, res.Report.Summary())
	}
	if res.Failed > 0 {
		return fail(fmt.Errorf("%d input file(s) produced no pipeline, see the report", res.Failed))
	}
	if n := res.Report.Counts()[ciimport.StatusUnsupported]; *strict && n > 0 {
		return fail(fmt.Errorf("%d unsupported construct(s) and --strict is set", n))
	}
	return exitOK
}
