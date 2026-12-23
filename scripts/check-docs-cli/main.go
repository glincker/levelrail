// Command check-docs-cli runs the built CLI with --help for every command in
// the command tree and every command the docs show, and lists the ones that fail.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/clitree"
)

const binName = "levelrail-cli"

var (
	wordRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*(\|[a-z0-9-]+)*$`)
	spanRe    = regexp.MustCompile("`([^`]+)`")
	gapRe     = regexp.MustCompile(`(\S)(\s{2,})`)
	badRe     = regexp.MustCompile(`(?i)unknown (sub)?command|unknown (\S+ ){1,3}(sub)?command|unknown flag|unknown verb|unknown action|unknown \S+ action|dial tcp|connection refused`)
	helpRe    = regexp.MustCompile(`(?im)usage|^\s+-[a-z-]|^\s*levelrail-cli `)
	docRoots  = []string{"docs", "skills", "README.md"}
	skipPaths = []string{"node_modules", ".mintlify"}
)

func main() {
	bin := flag.String("bin", "", "built CLI to run")
	timeout := flag.Duration("timeout", 20*time.Second, "limit for one command")
	writeIndex := flag.Bool("write-index", false, "rewrite the command index in "+indexPage+" and exit")
	flag.Parse()
	current, err := syncIndex(*writeIndex)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if *writeIndex {
		return
	}
	if *bin == "" {
		fmt.Fprintln(os.Stderr, "usage: check-docs-cli -bin <path to "+binName+">")
		os.Exit(2)
	}
	home, err := os.MkdirTemp("", "check-docs-cli")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	cmds := map[string]string{}
	walkTree(clitree.Tree, nil, cmds)
	if err := scanDocs(cmds); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	failures := runAll(*bin, home, *timeout, cmds)
	_ = os.RemoveAll(home)
	if !current {
		failures = append(failures, indexPage+": command index is stale, run scripts/check-docs-cli.sh -write-index")
	}
	for _, f := range failures {
		fmt.Println(f)
	}
	fmt.Printf("checked %d commands, %d failed\n", len(cmds), len(failures))
	if len(failures) > 0 {
		os.Exit(1)
	}
}

func walkTree(nodes map[string]*clitree.Node, path []string, out map[string]string) {
	for name, node := range nodes {
		if strings.HasPrefix(name, "-") {
			continue
		}
		next := append(append([]string{}, path...), name)
		out[strings.Join(next, " ")] = "command tree"
		if node != nil {
			walkTree(node.Subs, next, out)
		}
	}
}

func scanDocs(out map[string]string) error {
	for _, root := range docRoots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			for _, s := range skipPaths {
				if d.IsDir() && d.Name() == s {
					return filepath.SkipDir
				}
			}
			if d.IsDir() || (!strings.HasSuffix(p, ".md") && !strings.HasSuffix(p, ".mdx")) {
				return nil
			}
			return scanFile(p, out)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Only code blocks and inline code count: prose may name the binary freely.
func scanFile(path string, out map[string]string) error {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	fenced, line := false, 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if strings.HasPrefix(strings.TrimSpace(text), "```") {
			fenced = !fenced
			continue
		}
		var snippets []string
		if fenced {
			snippets = []string{text}
		} else {
			for _, m := range spanRe.FindAllStringSubmatch(text, -1) {
				snippets = append(snippets, m[1])
			}
		}
		for _, s := range snippets {
			for _, cmd := range commandsIn(s) {
				if _, ok := out[cmd]; !ok {
					out[cmd] = fmt.Sprintf("%s:%d", path, line)
				}
			}
		}
	}
	return sc.Err()
}

// commandsIn returns the verb words after each CLI name, expanding a|b lists.
func commandsIn(s string) []string {
	var cmds []string
	// Columns and trailing comments are prose, not command words.
	s, _, _ = strings.Cut(s, " #")
	s = gapRe.ReplaceAllString(s, "$1 | ")
	fields := strings.Fields(s)
	for i, field := range fields {
		if strings.TrimLeft(field, "$(") != binName {
			continue
		}
		paths := []string{""}
		for _, w := range fields[i+1:] {
			if !wordRe.MatchString(w) {
				break
			}
			var grown []string
			for _, p := range paths {
				for _, alt := range strings.Split(w, "|") {
					grown = append(grown, strings.TrimSpace(p+" "+alt))
				}
			}
			paths = grown
		}
		for _, p := range paths {
			if p != "" {
				cmds = append(cmds, p)
			}
		}
	}
	return cmds
}

func runAll(bin, home string, timeout time.Duration, cmds map[string]string) []string {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		failures []string
	)
	slots := make(chan struct{}, max(2, runtime.NumCPU()/2))
	for cmd, source := range cmds {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			if why := check(bin, home, timeout, cmd); why != "" {
				mu.Lock()
				defer mu.Unlock()
				failures = append(failures, fmt.Sprintf("%s --help  [%s]  %s", cmd, source, why))
			}
		}()
	}
	wg.Wait()
	sort.Strings(failures)
	return failures
}

func check(bin, home string, timeout time.Duration, cmd string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c := exec.CommandContext(ctx, bin, append(strings.Fields(cmd), "--help")...) //nolint:gosec // our own build
	// No PATH and a dead API address: help must not run tools or call a server.
	c.Env = []string{"HOME=" + home, "PATH=", "APP_API_URL=http://127.0.0.1:1", "NO_COLOR=1", "CI=1"}
	// One empty directory per command shows help that writes files.
	dir, err := os.MkdirTemp(home, "cwd")
	if err != nil {
		return err.Error()
	}
	c.Dir = dir
	out, _ := c.CombinedOutput()
	text := string(out)
	wrote, _ := os.ReadDir(dir)
	switch {
	case len(wrote) > 0:
		return "help wrote " + wrote[0].Name()
	case ctx.Err() != nil:
		return "timed out"
	case badRe.MatchString(text):
		return strings.TrimSpace(strings.SplitN(text[badRe.FindStringIndex(text)[0]:], "\n", 2)[0])
	case !helpRe.MatchString(text):
		return "no help: " + strings.SplitN(strings.TrimSpace(text), "\n", 2)[0]
	}
	return ""
}
