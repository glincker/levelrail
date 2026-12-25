package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	envIncludeFiles     = "APP_PIPELINE_INCLUDE_MAX_FILES"
	defaultIncludeFiles = 16
)

// ReadInclude returns a file by its slash path relative to the pipeline
// file's directory. It must not serve anything outside that directory.
type ReadInclude func(name string) ([]byte, error)

func maxIncludeFiles() int {
	if n, err := strconv.Atoi(os.Getenv(envIncludeFiles)); err == nil && n > 0 {
		return n
	}
	return defaultIncludeFiles
}

// ResolveIncludes merges the jobs and templates of every file named under
// `include` into data, so the saved definition is complete on its own and no
// later step reads the repository again. Data without includes comes back unchanged.
func ResolveIncludes(data []byte, read ReadInclude) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return data, nil // Validate reports malformed yaml with its line.
	}
	root := doc.Content[0]
	list := takeKey(root, "include")
	if list == nil {
		return data, nil
	}
	m := includeMerge{root: root, read: read, limit: maxIncludeFiles(), seen: map[string]bool{}, from: map[string]string{}}
	for _, section := range includeSections {
		for i, n := 0, sectionOf(root, section); n != nil && i+1 < len(n.Content); i += 2 {
			m.from[section+"/"+n.Content[i].Value] = "this file"
		}
	}
	if err := m.addList("include", list); err != nil {
		return nil, err
	}
	doc.HeadComment = strings.TrimSpace("# Merged with " + strings.Join(m.order, ", ") + "\n" + doc.HeadComment)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, fmt.Errorf("include: write merged pipeline: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("include: write merged pipeline: %w", err)
	}
	if out.Len() > maxSyncFileSize {
		return nil, fmt.Errorf("include: the merged pipeline is larger than %d KiB", maxSyncFileSize/1024)
	}
	return out.Bytes(), nil
}

// includeSections are what an included file may define. Triggers, stages and
// env stay in the main file, so an include cannot change when it runs.
var includeSections = []string{"templates", "jobs"}

type includeMerge struct {
	root  *yaml.Node
	read  ReadInclude
	limit int
	seen  map[string]bool
	order []string
	from  map[string]string
}

func (m *includeMerge) addList(where string, list *yaml.Node) error {
	var names StringList
	if err := list.Decode(&names); err != nil {
		return fmt.Errorf("%s: include must be a file name or a list of file names", where)
	}
	for _, n := range names {
		name, err := cleanIncludePath(n)
		if err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
		// Each file merges once, which also ends a loop of files including each other.
		if m.seen[name] {
			continue
		}
		m.seen[name] = true
		if err := m.addFile(name); err != nil {
			return err
		}
	}
	return nil
}

func (m *includeMerge) addFile(name string) error {
	if len(m.order) >= m.limit {
		return fmt.Errorf("include: more than %d files (%s)", m.limit, envIncludeFiles)
	}
	m.order = append(m.order, name)
	data, err := m.read(name)
	if err != nil {
		return fmt.Errorf("include %q: %w", name, err)
	}
	if len(data) > maxSyncFileSize {
		return fmt.Errorf("include %q: file is larger than %d KiB", name, maxSyncFileSize/1024)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("include %q: invalid yaml: %s", name, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("include %q: expected templates or jobs", name)
	}
	if line := anchorLine(&doc); line > 0 {
		return fmt.Errorf("include %q: line %d: anchors and aliases are not supported in included files, use a template", name, line)
	}
	src := doc.Content[0]
	nested := takeKey(src, "include")
	for i := 0; i+1 < len(src.Content); i += 2 {
		key, val := src.Content[i], src.Content[i+1]
		if key.Value != includeSections[0] && key.Value != includeSections[1] {
			return fmt.Errorf("include %q: line %d: %q is not allowed, an included file holds only templates, jobs and include", name, key.Line, key.Value)
		}
		if val.Kind != yaml.MappingNode {
			return fmt.Errorf("include %q: line %d: %s must be a mapping", name, key.Line, key.Value)
		}
		if err := m.addSection(name, key.Value, val); err != nil {
			return err
		}
	}
	if nested != nil {
		return m.addList(fmt.Sprintf("include %q", name), nested)
	}
	return nil
}

func (m *includeMerge) addSection(file, section string, src *yaml.Node) error {
	dst := sectionOf(m.root, section)
	if dst == nil {
		dst = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		takeKey(m.root, section) // an empty `jobs:` is a null node
		m.root.Content = append(m.root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: section}, dst)
	}
	dst.Style = 0 // block style, so a flow mapping can take merged entries
	for i := 0; i+1 < len(src.Content); i += 2 {
		id := section + "/" + src.Content[i].Value
		if prev, ok := m.from[id]; ok {
			return fmt.Errorf("include %q: line %d: %s %q is already defined in %s", file, src.Content[i].Line, strings.TrimSuffix(section, "s"), src.Content[i].Value, prev)
		}
		m.from[id] = file
		dst.Content = append(dst.Content, src.Content[i], src.Content[i+1])
	}
	return nil
}

// sectionOf returns the mapping under key, or nil.
func sectionOf(root *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key && root.Content[i+1].Kind == yaml.MappingNode {
			return root.Content[i+1]
		}
	}
	return nil
}

// takeKey removes key from a mapping and returns its value, or nil.
func takeKey(root *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key {
			v := root.Content[i+1]
			root.Content = append(root.Content[:i:i], root.Content[i+2:]...)
			return v
		}
	}
	return nil
}

// anchorLine finds the first anchor or alias. Two files may reuse one anchor
// name, and merging them would silently point an alias at the wrong value.
func anchorLine(n *yaml.Node) int {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return n.Line
	}
	for _, c := range n.Content {
		if l := anchorLine(c); l > 0 {
			return l
		}
	}
	return 0
}

func cleanIncludePath(p string) (string, error) {
	c := path.Clean(p)
	ext := strings.ToLower(path.Ext(c))
	switch {
	case strings.TrimSpace(p) == "" || strings.ContainsAny(p, "\\\x00\n\r"):
		return "", fmt.Errorf("invalid file name %q", p)
	case path.IsAbs(p) || c == ".." || strings.HasPrefix(c, "../"):
		return "", fmt.Errorf("%q must be inside the pipeline directory, relative to it", p)
	case ext != ".yaml" && ext != ".yml":
		return "", fmt.Errorf("%q must be a .yaml or .yml file", p)
	}
	return c, nil
}

// ReadFile reads a pipeline file from disk and merges the files it includes.
func ReadFile(file string) ([]byte, error) {
	data, err := os.ReadFile(file) //nolint:gosec // the operator names their own local file
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	out, err := ResolveIncludes(data, func(name string) ([]byte, error) {
		root, err := os.OpenRoot(filepath.Dir(file))
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		f, err := root.Open(filepath.FromSlash(name))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errIncludeNotFound
		}
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		return io.ReadAll(io.LimitReader(f, maxSyncFileSize+1))
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return out, nil
}

var errIncludeNotFound = errors.New("file not found in the pipeline directory")
