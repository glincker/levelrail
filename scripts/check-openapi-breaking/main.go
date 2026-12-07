// Command check-openapi-breaking compares two OpenAPI documents and reports
// changes that break existing clients: a removed operation, a removed
// parameter, a parameter that became required, or a method that moved.
// Usage: check-openapi-breaking OLD NEW [ALLOWLIST]. Exit 1 on unlisted breaks.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type param struct {
	Ref      string `json:"$ref"`
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
}

type operation struct {
	ID         string  `json:"operationId"`
	Parameters []param `json:"parameters"`
}

type doc struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Parameters map[string]param `json:"parameters"`
	} `json:"components"`
}

var methods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true}

func load(path string) (*doc, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // developer tool reading a path given on the command line
	if err != nil {
		return nil, err
	}
	var d doc
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &d, nil
}

// ops maps "METHOD path" to its operation with component refs resolved.
func (d *doc) ops() map[string]operation {
	out := map[string]operation{}
	for p, item := range d.Paths {
		for m, raw := range item {
			if !methods[m] {
				continue
			}
			var o operation
			if json.Unmarshal(raw, &o) != nil {
				continue
			}
			for i, pr := range o.Parameters {
				if strings.HasPrefix(pr.Ref, "#/components/parameters/") {
					if c, ok := d.Components.Parameters[strings.TrimPrefix(pr.Ref, "#/components/parameters/")]; ok {
						o.Parameters[i] = c
					}
				}
			}
			out[strings.ToUpper(m)+" "+p] = o
		}
	}
	return out
}

func key(p param) string { return p.In + ":" + p.Name }

func compare(oldD, newD *doc) []string {
	oldOps, newOps := oldD.ops(), newD.ops()
	byID := map[string]string{}
	for k, o := range newOps {
		if o.ID != "" {
			byID[o.ID] = k
		}
	}
	var out []string
	for k, o := range oldOps {
		n, ok := newOps[k]
		if !ok {
			if moved, found := byID[o.ID]; found && o.ID != "" {
				out = append(out, fmt.Sprintf("%s changed to %s (method or path)", k, moved))
			} else {
				out = append(out, k+" removed")
			}
			continue
		}
		cur := map[string]param{}
		for _, p := range n.Parameters {
			cur[key(p)] = p
		}
		for _, p := range o.Parameters {
			c, ok := cur[key(p)]
			switch {
			case !ok:
				out = append(out, fmt.Sprintf("%s parameter %s removed", k, key(p)))
			case c.Required && !p.Required:
				out = append(out, fmt.Sprintf("%s parameter %s became required", k, key(p)))
			}
		}
	}
	sort.Strings(out)
	return out
}

func allowed(path string) (map[string]bool, error) {
	out := map[string]bool{}
	if path == "" {
		return out, nil
	}
	f, err := os.Open(path) //nolint:gosec // developer tool reading a path given on the command line
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		entry, reason, _ := strings.Cut(line, " | ")
		if strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("allow entry %q has no reason (format: <finding> | <reason>)", entry)
		}
		out[strings.TrimSpace(entry)] = true
	}
	return out, sc.Err()
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: check-openapi-breaking OLD NEW [ALLOWLIST]")
		os.Exit(2)
	}
	oldD, err := load(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-openapi-breaking:", err)
		os.Exit(2)
	}
	newD, err := load(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-openapi-breaking:", err)
		os.Exit(2)
	}
	allow := ""
	if len(os.Args) > 3 {
		allow = os.Args[3]
	}
	ok, err := allowed(allow)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-openapi-breaking:", err)
		os.Exit(2)
	}
	bad := 0
	for _, f := range compare(oldD, newD) {
		if ok[f] {
			continue
		}
		fmt.Println("BREAKING:", f)
		bad++
	}
	if bad > 0 {
		fmt.Fprintf(os.Stderr, "check-openapi-breaking: %d breaking change(s); list intentional ones in the allow file with a reason\n", bad)
		os.Exit(1)
	}
}
