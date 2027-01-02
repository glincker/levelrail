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
	// ref: 66102a71e172
	home, _ = os.UserHomeDir()
	if h, ok := lookupEnv("HOME"); ok && h != "" {
		home = h
	}
	cwd, _ = os.Getwd()
	return home, cwd
}

func agentsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s agents guide [--json]
  %[1]s agents skills list
  %[1]s agents skills install [client] [--global] [--dir PATH] [--skill NAME] [--force] [--dry-run] [--json]
  %[1]s agents doctor [client] [--api-url URL] [--token TOKEN] [--profile NAME] [--json]
  %[1]s agents session <id> [--limit N] [--json]
%[3]s
Installs the agent skills built into this CLI; no npm or network needed.
Clients: %[2]s (default claude-code). --global installs under the home directory.
A file that exists with different content is never overwritten without --force.
`, prog, mcpClientNames(), agentsIdentityUsage(prog))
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
func planSkillFiles(root, dir string, names []string, force bool) ([]skillFile, error) {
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
			if err := checkContained(root, f.Path); err != nil {
				return err
			}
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

// checkContained refuses a target whose parent directories are symlinked to somewhere outside root.
func checkContained(root, target string) error {
	realRoot, err := resolveExisting(root)
	if err != nil {
		return err
	}
	parent, err := resolveExisting(filepath.Dir(target))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(realRoot, parent)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s leads outside %s through a symlink, refusing to write", target, root)
	}
	return nil
}

// resolveExisting resolves symlinks in the part of p that exists and keeps the rest as written.
func resolveExisting(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rest := ""
	for {
		_, err := os.Lstat(p) //nolint:gosec // G703: the caller picks the directory and symlink escapes are refused
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(p) == p {
			return "", err
		}
		rest, p = filepath.Join(filepath.Base(p), rest), filepath.Dir(p)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("cannot resolve symlink %s, refusing to write: %w", p, err)
	}
	return filepath.Join(resolved, rest), nil
}

func writeSkillFiles(root string, files []skillFile) error {
	for _, f := range files {
		if f.Action == "unchanged" {
			continue
		}
		if err := checkContained(root, f.Path); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(f.Path), 0o750); err != nil {
			return err
		}
		if err := writeFileAtomic(f.Path, f.data); err != nil {
			return err
		}
	}
	return nil
}

// writeFileAtomic renames a temp file over path, so an existing link there is replaced, never followed.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".skill-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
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
	case "guide":
		return runAgentsGuide(prog, args[1:], stdout, stderr)
	case "skills":
		return runAgentsSkills(prog, args[1:], stdout, stderr, lookupEnv)
	case "doctor":
		return runAgentsDoctor(prog, args[1:], stdout, stderr, lookupEnv)
	case "session":
		return runAgentsSession(prog, args[1:], stdout, stderr, lookupEnv)
	case "login":
		return runAgentsLogin(prog, args[1:], stdout, stderr, lookupEnv)
	case "budget":
		return runAgentsBudget(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "timeline":
		return runAgentsTimeline(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "list", "show", "create", "token", "suspend", "resume", "revoke", "production":
		return runAgentsIdentity(prog, sub, args[1:], stdout, stderr, lookupEnv, os.Stdin)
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
	rest, client := args, "claude-code"
	if len(rest) > 0 {
		rest = rest[1:]
	}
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
			return printJSONOrFail(stdout, stderr, names)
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
	// root is the boundary no symlink may leave: the project or home, or the --dir the user named.
	dir := *dirFlag
	root := dir
	if dir == "" {
		home, cwd := userDirs(lookupEnv)
		base := cwd
		if *global {
			base = home
		}
		root, dir = base, filepath.Join(base, rel)
	}
	files, err := planSkillFiles(root, dir, names, *force)
	if err != nil {
		return fail(exitValidation, err.Error())
	}
	res := skillInstallResult{Dir: dir, DryRun: *dryRun, Files: files}
	conflict := slices.ContainsFunc(files, func(f skillFile) bool { return f.Action == "conflict" })
	if !conflict && !*dryRun {
		if err := writeSkillFiles(root, files); err != nil {
			return fail(exitValidation, err.Error())
		}
		res.Written = true
	}
	code := exitOK
	if conflict {
		code = exitValidation
	}
	if *jsonOut {
		if c := printJSONOrFail(stdout, stderr, res); c != exitOK {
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
