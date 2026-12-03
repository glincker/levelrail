package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/skills"
)

// skillDirFor maps a client to its skill folder, relative to the project or home directory.
var skillDirFor = map[string]string{
	"claude-code": filepath.Join(".claude", "skills"),
	"codex":       filepath.Join(".agents", "skills"),
	"cursor":      filepath.Join(".cursor", "skills"),
	"vscode":      filepath.Join(".github", "skills"),
	"windsurf":    filepath.Join(".windsurf", "skills"),
}

func userDirs(lookupEnv func(string) (string, bool)) (home, cwd string) {
	home, _ = os.UserHomeDir()
	if h, ok := lookupEnv("HOME"); ok && h != "" {
		home = h
	}
	cwd, _ = os.Getwd()
	return home, cwd
}

func agentsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s agents skills list
  %[1]s agents skills install [client] [--global] [--dir PATH] [--skill NAME] [--force] [--dry-run] [--json]

Installs the agent skills built into this CLI; no npm or network needed.
Clients: %[2]s (default claude-code). --global installs under the home directory.
A file that exists with different content is never overwritten without --force.
`, prog, mcpClientNames())
}

type skillFile struct {
	Path   string `json:"path"`
	Action string `json:"action"` // create, unchanged, overwrite or conflict
	data   []byte
}

type skillInstallResult struct {
	Dir     string      `json:"dir"`
	Written bool        `json:"written"`
	DryRun  bool        `json:"dry_run"`
	Files   []skillFile `json:"files"`
}

func skillNames() ([]string, error) {
	entries, err := fs.ReadDir(skills.FS, ".")
	if err != nil {
		return nil, fmt.Errorf("read embedded skills: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// planSkillFiles compares the embedded files with dir and writes nothing.
func planSkillFiles(dir string, names []string, force bool) ([]skillFile, error) {
	var files []skillFile
	for _, name := range names {
		err := fs.WalkDir(skills.FS, name, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := skills.FS.ReadFile(path.Clean(p))
			if err != nil {
				return err
			}
			f := skillFile{Path: filepath.Join(dir, filepath.FromSlash(p)), Action: "create", data: data}
			info, err := os.Lstat(f.Path)
			switch {
			case errors.Is(err, os.ErrNotExist):
			case err != nil:
				return err
			case !info.Mode().IsRegular():
				return fmt.Errorf("%s is not a regular file, refusing to write through it", f.Path)
			default:
				old, err := os.ReadFile(f.Path)
				if err != nil {
					return err
				}
				switch {
				case bytes.Equal(old, data):
					f.Action = "unchanged"
				case force:
					f.Action = "overwrite"
				default:
					f.Action = "conflict"
				}
			}
			files = append(files, f)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("plan skill %s: %w", name, err)
		}
	}
	return files, nil
}

func writeSkillFiles(files []skillFile) error {
	for _, f := range files {
		if f.Action == "unchanged" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(f.Path, f.data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func runAgents(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		_, _ = fmt.Fprint(stdout, agentsUsage(prog))
		return exitOK
	}
	var sub string
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "skills":
		return runAgentsSkills(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprint(stderr, agentsUsage(prog))
		return exitUsage
	}
}

func runAgentsSkills(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var sub string
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "install", "list":
	default:
		_, _ = fmt.Fprint(stderr, agentsUsage(prog))
		return exitUsage
	}
	flags := flag.NewFlagSet(prog+" agents skills", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = fmt.Fprint(stderr, agentsUsage(prog)) }
	global := flags.Bool("global", false, "install under the home directory")
	dirFlag := flags.String("dir", "", "install into this directory instead")
	only := flags.String("skill", "", "install one skill")
	force := flags.Bool("force", false, "overwrite files that differ")
	dryRun := flags.Bool("dry-run", false, "show what would change")
	jsonOut := flags.Bool("json", false, "print the result as JSON")
	rest, client := args[1:], "claude-code"
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		client, rest = rest[0], rest[1:]
	}
	if err := flags.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	fail := func(code int, msg string) int {
		_, _ = fmt.Fprintln(stderr, msg)
		return code
	}
	names, err := skillNames()
	if err != nil {
		return fail(exitValidation, err.Error())
	}
	if sub == "list" {
		if *jsonOut {
			return mcpWriteJSON(stdout, stderr, names)
		}
		_, _ = fmt.Fprintln(stdout, strings.Join(names, "\n"))
		return exitOK
	}
	rel, ok := skillDirFor[client]
	if !ok || flags.NArg() > 0 {
		return fail(exitUsage, fmt.Sprintf("unknown client %q, choose one of: %s", client, mcpClientNames()))
	}
	if *only != "" {
		if !slices.Contains(names, *only) {
			return fail(exitUsage, fmt.Sprintf("unknown skill %q, choose one of: %s", *only, strings.Join(names, ", ")))
		}
		names = []string{*only}
	}
	dir := *dirFlag
	if dir == "" {
		home, cwd := userDirs(lookupEnv)
		base := cwd
		if *global {
			base = home
		}
		dir = filepath.Join(base, rel)
	}
	files, err := planSkillFiles(dir, names, *force)
	if err != nil {
		return fail(exitValidation, err.Error())
	}
	res := skillInstallResult{Dir: dir, DryRun: *dryRun, Files: files}
	conflict := slices.ContainsFunc(files, func(f skillFile) bool { return f.Action == "conflict" })
	if !conflict && !*dryRun {
		if err := writeSkillFiles(files); err != nil {
			return fail(exitValidation, err.Error())
		}
		res.Written = true
	}
	code := exitOK
	if conflict {
		code = exitValidation
	}
	if *jsonOut {
		if c := mcpWriteJSON(stdout, stderr, res); c != exitOK {
			return c
		}
		return code
	}
	for _, f := range files {
		_, _ = fmt.Fprintf(stdout, "%-9s %s\n", f.Action, f.Path)
	}
	if conflict {
		return fail(code, "nothing written: some files differ. Pass --force to overwrite them.")
	}
	if res.Written {
		_, _ = fmt.Fprintf(stdout, "Installed %d skills into %s\n", len(names), dir)
	}
	return code
}
