// Command gen-template-updated writes internal/catalog/template_updated.json
// (the last commit date of each template directory) and template_added.json
// (the first release tag that holds it), both read from git history.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var roots = []string{"internal/catalog/manifests/", "registry/templates/"}

func main() {
	out, err := exec.CommandContext(context.Background(), "git", "log", "--name-only", "--format=@@%cs", "--", "internal/catalog/manifests", "registry/templates").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "git log:", err)
		os.Exit(1)
	}
	dates := map[string]string{}
	date := ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "@@") {
			date = strings.TrimPrefix(line, "@@")
			continue
		}
		for _, r := range roots {
			rest, ok := strings.CutPrefix(line, r)
			if !ok {
				continue
			}
			id, _, nested := strings.Cut(rest, "/")
			if _, seen := dates[id]; !seen && id != "" && nested {
				dates[id] = date
			}
		}
	}
	if err := writeJSON("internal/catalog/template_updated.json", dates); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := writeAdded(addedPath); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const addedPath = "internal/catalog/template_added.json"

var releaseTag = regexp.MustCompile(`^v(\d+\.\d+\.\d+)$`)

// writeAdded only ever adds entries, so a clone without tags cannot erase the record.
func writeAdded(path string) error {
	added := map[string]string{}
	if raw, err := os.ReadFile(path); err == nil { //nolint:gosec // fixed repo path
		if err := json.Unmarshal(raw, &added); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tags, err := git("tag", "--list", "v*", "--sort=v:refname")
	if err != nil {
		return err
	}
	for _, tag := range strings.Fields(tags) {
		m := releaseTag.FindStringSubmatch(tag)
		if m == nil {
			continue
		}
		dirs, err := git(append([]string{"ls-tree", "-d", "--name-only", tag}, roots...)...)
		if err != nil {
			return err
		}
		for _, dir := range strings.Fields(dirs) {
			id := dir[strings.LastIndex(dir, "/")+1:]
			if _, seen := added[id]; !seen {
				added[id] = m[1]
			}
		}
	}
	return writeJSON(path, added)
}

func git(args ...string) (string, error) {
	out, err := exec.CommandContext(context.Background(), "git", args...).Output() //nolint:gosec // fixed git arguments
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

func writeJSON(path string, v map[string]string) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}
