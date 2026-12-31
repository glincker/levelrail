package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/macosrt"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// installManifest is what install-cli.sh writes next to the binary it installed.
func installManifest() string { return "." + brand.DefaultClientCommand() + "-installed-files" }

// dockerContextDir is where the docker CLI keeps a context. It is only looked at: docker is never run here.
func dockerContextDir(home, name string, lookupEnv func(string) (string, bool)) string {
	base, _ := lookupEnv("DOCKER_CONFIG")
	if base == "" {
		base = filepath.Join(home, ".docker")
	}
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(base, "contexts", "meta", hex.EncodeToString(sum[:]))
}

// removalGroup is one set of parts that is asked about and removed together.
type removalGroup struct {
	Name string
	// Data marks what cannot be recreated; it needs its own, stronger yes.
	Data  bool
	Paths []string
	// Note says why the group is left to another command; such a group is never removed here.
	Note   string
	remove func(ctx context.Context) error
}

type uninstallHost struct {
	groups []removalGroup
	input  io.Reader // nil means nobody to ask
}

// dirSize adds up regular files without following links.
func dirSize(path string) int64 {
	// ref: d21fffb71ab1
	var n int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, ierr := d.Info(); ierr == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// removeOwned deletes the fixed paths of a group. A link is removed itself, never its target.
func removeOwned(paths []string) error {
	for _, p := range paths {
		if err := os.RemoveAll(p); err != nil {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	return nil
}

func present(paths ...string) []string {
	var out []string
	for _, p := range paths {
		if _, err := os.Lstat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func (h uninstallHost) plan(w io.Writer) {
	if len(h.groups) == 0 {
		_, _ = fmt.Fprintln(w, "Nothing found to remove.")
		return
	}
	for _, g := range h.groups {
		label := g.Name
		if g.Data {
			label += " (holds data)"
		}
		_, _ = fmt.Fprintln(w, label)
		for _, p := range g.Paths {
			_, _ = fmt.Fprintf(w, "  %s  %d MiB\n", p, mib(dirSize(p)))
		}
		if g.Note != "" {
			_, _ = fmt.Fprintf(w, "  %s\n", g.Note)
		}
	}
}

func (h uninstallHost) run(ctx context.Context, w io.Writer) error {
	if h.input == nil {
		return errors.New("nothing removed: this needs a terminal to ask; `uninstall --plan` lists what is here")
	}
	in := bufio.NewReader(h.input)
	var failed []string
	for _, g := range h.groups {
		if g.remove == nil {
			_, _ = fmt.Fprintf(w, "%s: %s\n", g.Name, g.Note)
			continue
		}
		word := "yes"
		if g.Data {
			word = "delete"
		}
		_, _ = fmt.Fprintf(w, "Remove %s? Type %s to remove, anything else keeps it: ", g.Name, word)
		line, _ := typedLine(in)
		if strings.TrimSpace(line) != word {
			_, _ = fmt.Fprintln(w, "Kept.")
			continue
		}
		if err := g.remove(ctx); err != nil {
			_, _ = fmt.Fprintf(w, "Could not remove %s: %v\n", g.Name, err)
			failed = append(failed, g.Name)
			continue
		}
		_, _ = fmt.Fprintln(w, "Removed.")
	}
	if len(failed) > 0 {
		return fmt.Errorf("not removed: %s", strings.Join(failed, ", "))
	}
	return nil
}

func hostUninstall(prog string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) (uninstallHost, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return uninstallHost{}, fmt.Errorf("home directory: %w", err)
	}
	h := uninstallHost{input: terminalInput(stdout)}
	add := func(g removalGroup) { h.groups = append(h.groups, g) }

	if settings, err := vmruntime.DefaultPath(); err == nil {
		if paths := present(filepath.Dir(settings)); len(paths) > 0 {
			add(removalGroup{Name: "the private VM and everything in it", Data: true, Paths: paths, remove: func(context.Context) error {
				if code := runVM(prog, []string{"uninstall", "--yes"}, stdout, stderr, lookupEnv); code != exitOK {
					return fmt.Errorf("`%s vm uninstall` failed", prog)
				}
				return nil
			}})
		}
	}

	// Only the default folder is deleted; one named by env may be anything.
	fixed := func(k string) (string, bool) {
		if k == envDevDataDir {
			return "", false
		}
		return lookupEnv(k)
	}
	if dir, err := defaultDevDataDir(brand.DefaultClientCommand(), fixed); err == nil && len(present(dir)) > 0 {
		add(removalGroup{Name: "local developer instance data", Data: true, Paths: []string{dir}, remove: func(context.Context) error {
			if p, found, err := localmode.LoadPorts(dir); err == nil && found && !localmode.LoopbackFree(p.Dashboard) {
				return fmt.Errorf("it looks like it is running; stop it first, then run this again")
			}
			return removeOwned([]string{dir})
		}})
	}

	mgr := macosrt.Manager{Dir: filepath.Join(home, "Library", "LaunchAgents"), UID: os.Getuid(), Runner: launchctlRunner{}}
	for _, role := range []macosrt.Role{macosrt.RoleControlPlane, macosrt.RoleAgent} {
		if paths := present(filepath.Join(mgr.Dir, macosrt.Label(role)+".plist")); len(paths) > 0 {
			add(removalGroup{Name: "the login job " + macosrt.Label(role), Paths: paths, remove: func(ctx context.Context) error {
				_, err := mgr.Uninstall(ctx, role)
				return err //nolint:wrapcheck // already names the job
			}})
		}
	}

	if dir := dockerContextDir(home, vmDockerContext, lookupEnv); len(present(dir)) > 0 {
		add(removalGroup{Name: "the docker context " + vmDockerContext, Paths: []string{dir},
			Note: "if it is still there after removing the VM, remove it with: docker context rm " + vmDockerContext})
	}

	if dir, err := configDir(brand.DefaultClientCommand()); err == nil && len(present(dir)) > 0 {
		add(removalGroup{Name: "saved sign-ins and settings of this command", Data: true, Paths: []string{dir},
			remove: func(context.Context) error { return removeOwned([]string{dir}) }})
	}

	path, _ := lookupEnv("PATH")
	for _, c := range cliCopies(path) {
		note := "remove it with: " + removeCommand(c)
		if c.Method == cliupdate.MethodBinary && len(present(filepath.Join(filepath.Dir(c.Resolved), installManifest()))) > 0 {
			note = "installed by the install script, remove it with completions and man pages: sh install-cli.sh --uninstall"
		}
		add(removalGroup{Name: "the command line tool", Paths: []string{c.Path}, Note: note})
	}
	return h, nil
}

const uninstallUsage = `Usage:
  %[1]s uninstall --plan   list the parts on this Mac, with sizes, and change nothing
  %[1]s uninstall          ask about each part and remove the ones you confirm

Parts that hold data need the word "delete". The command line tool itself is not deleted here:
the command that removes it is printed. Nothing on a remote server is touched.
`

// runUninstall is the top level "uninstall".
func runUninstall(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" uninstall", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, uninstallUsage, prog) }
	plan := fs.Bool("plan", false, "list what would be removed and change nothing")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 0 {
		return usageError(stderr, prog, fmt.Sprintf("uninstall takes no arguments, got %q", fs.Arg(0)))
	}
	if runtime.GOOS != "darwin" {
		_, _ = fmt.Fprintf(stderr, "%s uninstall: macOS only\n", prog)
		return exitUsage
	}
	h, err := hostUninstall(prog, stdout, stderr, lookupEnv)
	if err == nil {
		if *plan {
			h.plan(stdout)
			return exitOK
		}
		err = h.run(context.Background(), stdout)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s uninstall: %v\n", prog, err)
		return vmExitFail
	}
	return exitOK
}
