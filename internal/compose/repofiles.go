package compose

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/spec"
)

var (
	errRepoPath = errors.New("must be a relative path inside the repository")
	// One message for missing and outside paths, so the answer never reveals what exists on the host.
	errRepoFileUnavailable = errors.New("not found in the repository; for data the app writes, use a named volume")
)

type repoFile struct {
	configName string
	path       string // from the checkout root, slash separated
	content    string
	executable bool
}

// repoFiles reads single text files through os.Root, so neither .. nor a
// symlink in an untrusted checkout can reach outside it.
type repoFiles struct {
	root  *os.Root
	dir   string
	lim   spec.FileLimits
	total int
	seen  map[string]repoFile
}

func newRepoFiles(root, composeDir string) (*repoFiles, error) {
	// ref: 020e1d71ef8c
	h, err := os.OpenRoot(root)
	if err != nil {
		return nil, errors.New("compose: the repository checkout cannot be opened")
	}
	return &repoFiles{root: h, dir: composeDir, lim: spec.FileLimitsFromEnv(), seen: map[string]repoFile{}}, nil
}

func (r *repoFiles) close() { _ = r.root.Close() }

// rel resolves p against the compose file's directory, as a path from the checkout root.
func (r *repoFiles) rel(p string) (string, error) {
	joined := filepath.Join(r.dir, filepath.FromSlash(p))
	if p == "" || filepath.IsAbs(p) || !filepath.IsLocal(joined) {
		return "", errRepoPath
	}
	return joined, nil
}

func (r *repoFiles) read(p string) (repoFile, error) {
	rel, err := r.rel(p)
	if err != nil {
		return repoFile{}, err
	}
	if f, ok := r.seen[rel]; ok {
		return f, nil
	}
	// Stat first: opening a device or pipe could block.
	st, err := r.root.Stat(rel)
	if err != nil {
		return repoFile{}, errRepoFileUnavailable
	}
	if st.IsDir() {
		return repoFile{}, errors.New("is a directory; only single files can come from the repository, list each file or build them into an image")
	}
	if !st.Mode().IsRegular() {
		return repoFile{}, errors.New("is not a regular file")
	}
	fh, err := r.root.Open(rel)
	if err != nil {
		return repoFile{}, errRepoFileUnavailable
	}
	defer func() { _ = fh.Close() }()
	body, err := io.ReadAll(io.LimitReader(fh, int64(r.lim.MaxBytes)+1))
	if err != nil {
		return repoFile{}, errors.New("cannot be read")
	}
	r.total += len(body)
	switch {
	case len(body) > r.lim.MaxBytes:
		return repoFile{}, fmt.Errorf("is over the %d byte limit for one file (APP_SERVICE_FILE_MAX_BYTES)", r.lim.MaxBytes)
	case r.total > r.lim.MaxTotal:
		return repoFile{}, fmt.Errorf("the repository files of this compose app are over the %d byte limit (APP_SERVICE_FILES_MAX_TOTAL_BYTES)", r.lim.MaxTotal)
	case len(body) == 0:
		return repoFile{}, errors.New("is empty")
	case !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0:
		return repoFile{}, errors.New("is not a UTF-8 text file")
	}
	sum := sha256.Sum256([]byte(filepath.ToSlash(rel)))
	f := repoFile{configName: "levelrail-repo-" + hex.EncodeToString(sum[:8]), path: filepath.ToSlash(rel), content: string(body), executable: st.Mode().Perm()&0o100 != 0}
	r.seen[rel] = f
	return f, nil
}

// Caps on alias expansion, so a small file cannot unfold into a huge document.
const (
	maxRepoNodes = 200_000
	maxRepoDepth = 100
)

// expandNode copies n with aliases and merge keys resolved, so an edit to one
// service never leaks into another that shares the anchor.
func expandNode(n *yaml.Node, budget *int, depth int) (*yaml.Node, error) {
	*budget--
	if *budget < 0 || depth > maxRepoDepth {
		return nil, errors.New("compose: the file is too deeply nested or expands to too many entries")
	}
	if n.Kind == yaml.AliasNode {
		return expandNode(n.Alias, budget, depth+1)
	}
	out := &yaml.Node{Kind: n.Kind, Tag: n.Tag, Value: n.Value, Style: n.Style}
	kids := make([]*yaml.Node, 0, len(n.Content))
	for _, c := range n.Content {
		e, err := expandNode(c, budget, depth+1)
		if err != nil {
			return nil, err
		}
		kids = append(kids, e)
	}
	if n.Kind != yaml.MappingNode {
		out.Content = kids
		return out, nil
	}
	set := map[string]bool{}
	var merges []*yaml.Node
	for i := 0; i+1 < len(kids); i += 2 {
		if kids[i].Tag != "!!merge" {
			set[kids[i].Value] = true
			out.Content = append(out.Content, kids[i], kids[i+1])
			continue
		}
		if kids[i+1].Kind == yaml.SequenceNode {
			merges = append(merges, kids[i+1].Content...)
		} else {
			merges = append(merges, kids[i+1])
		}
	}
	for _, m := range merges {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if !set[m.Content[i].Value] {
				set[m.Content[i].Value] = true
				out.Content = append(out.Content, m.Content[i], m.Content[i+1])
			}
		}
	}
	return out, nil
}

func mapGet(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mapString(m *yaml.Node, key string) string {
	if v := mapGet(m, key); v != nil && v.Kind == yaml.ScalarNode && v.Tag != "!!null" {
		return v.Value
	}
	return ""
}

func mapSet(m *yaml.Node, key string, val *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = val
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, val)
}

func mapDelete(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func quotedNode(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: v}
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
